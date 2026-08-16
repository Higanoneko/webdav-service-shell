package shell

import (
	"fmt"
	"os"
	"os/exec"
	"syscall"
	"time"

	"golang.org/x/sys/windows"
)

// AttachConsole/FreeConsole are not exposed by x/sys, so P/Invoke them.
var (
	kernel32          = windows.NewLazySystemDLL("kernel32.dll")
	procAttachConsole = kernel32.NewProc("AttachConsole")
	procFreeConsole   = kernel32.NewProc("FreeConsole")
)

func attachConsole(pid uint32) error {
	r1, _, e1 := procAttachConsole.Call(uintptr(pid))
	if r1 == 0 {
		if e1 != nil {
			return e1
		}
		return syscall.EINVAL
	}
	return nil
}

func freeConsole() {
	_, _, _ = procFreeConsole.Call()
}

// Exit is an immutable snapshot describing a terminated child process.
type Exit struct {
	Err error
}

// Process is an immutable record for a running child process. Lifecycle
// events are observed exclusively through the Exited channel, so multiple
// consumers (startup grace, stop flow, service loop) never race on mutable
// state: whoever receives the single Exit value owns the outcome.
type Process struct {
	cmd    *exec.Cmd
	pid    int
	exited <-chan Exit
}

// Exited returns the channel that receives the Exit snapshot exactly once,
// when the child terminates. Several goroutines may select on it safely.
func (p *Process) Exited() <-chan Exit {
	return p.exited
}

// Pid returns the child process id.
func (p *Process) Pid() int {
	return p.pid
}

// startProcess launches webdav.exe --config <config> with an explicit working
// directory, redirects stdout/stderr into the log file and hides the console.
// The child is created in its own process group so CTRL_BREAK can be targeted
// at it later. We do NOT use CREATE_NO_WINDOW: that would remove the console
// entirely and make graceful Ctrl+Break delivery impossible.
func startProcess(cfg Config, logFile *os.File) (*Process, error) {
	cmd := exec.Command(cfg.WebDAVExecutable, "--config", cfg.ConfigFile)
	cmd.Dir = cfg.BaseDir
	cmd.Stdout = logFile
	cmd.Stderr = logFile
	cmd.SysProcAttr = &syscall.SysProcAttr{
		CreationFlags: windows.CREATE_NEW_PROCESS_GROUP,
		HideWindow:    true,
	}
	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("start webdav.exe: %w", err)
	}

	exited := make(chan Exit, 1)
	go func() {
		exited <- Exit{Err: cmd.Wait()}
	}()

	return &Process{cmd: cmd, pid: cmd.Process.Pid, exited: exited}, nil
}

// waitStartup blocks until the child exits or the grace period elapses, so an
// immediate crash is reported as a start failure instead of SERVICE_RUNNING.
func waitStartup(p *Process, grace time.Duration) error {
	select {
	case exit := <-p.Exited():
		return fmt.Errorf("webdav.exe exited immediately: %w", exit.Err)
	case <-time.After(grace):
		return nil
	}
}

// sendCtrlBreak delivers CTRL_BREAK_EVENT to the child's process group.
//
// Foreground mode: the child shares our console, so the event can be targeted
// directly at the child's group (created with CREATE_NEW_PROCESS_GROUP).
//
// Service mode: the wrapper has no console. AttachConsole temporarily binds
// us to the child's hidden console, the event is sent to the child's group
// (and only that group), then we detach.
func sendCtrlBreak(pid uint32) error {
	if err := windows.GenerateConsoleCtrlEvent(windows.CTRL_BREAK_EVENT, pid); err == nil {
		return nil
	}
	if err := attachConsole(pid); err != nil {
		return fmt.Errorf("AttachConsole(%d): %w", pid, err)
	}
	defer freeConsole()
	return windows.GenerateConsoleCtrlEvent(windows.CTRL_BREAK_EVENT, pid)
}

// stopProcess asks webdav.exe to shut down gracefully by sending
// CTRL_BREAK_EVENT to its process group, then waits up to timeout. If the
// child ignores the signal it is force-terminated. onProgress is invoked
// every 2 seconds so the SCM can receive StopPending checkpoints.
func stopProcess(log *Logger, p *Process, timeout time.Duration, onProgress func()) error {
	if p == nil {
		return nil
	}

	if err := sendCtrlBreak(uint32(p.Pid())); err != nil {
		log.Warning("graceful signal to webdav.exe failed (will terminate after timeout): %v", err)
	}

	timer := time.NewTimer(timeout)
	ticker := time.NewTicker(2 * time.Second)
	defer timer.Stop()
	defer ticker.Stop()

	for {
		select {
		case exit := <-p.Exited():
			log.Info("webdav.exe exited (err=%v)", exit.Err)
			return nil
		case <-ticker.C:
			if onProgress != nil {
				onProgress()
			}
		case <-timer.C:
			log.Warning("graceful shutdown timed out after %s, terminating webdav.exe (pid %d)", timeout, p.Pid())
			if err := p.cmd.Process.Kill(); err != nil {
				select {
				case <-p.Exited():
					return nil // exited between the timeout and the kill
				default:
					return fmt.Errorf("TerminateProcess failed for webdav.exe (pid %d): %w", p.Pid(), err)
				}
			}
			select {
			case <-p.Exited():
				log.Warning("webdav.exe (pid %d) was force-terminated", p.Pid())
				return nil
			case <-time.After(5 * time.Second):
				return fmt.Errorf("webdav.exe (pid %d) did not exit after TerminateProcess", p.Pid())
			}
		}
	}
}
