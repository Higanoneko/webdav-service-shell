//go:build windows

package manager

import (
	"fmt"
	"os"
	"strings"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	shell32             = windows.NewLazySystemDLL("shell32.dll")
	procShellExecuteExW = shell32.NewProc("ShellExecuteExW")
)

const (
	seeMaskNoCloseProcess = 0x00000040
	seeMaskFlagNoUI       = 0x00000400
	swShowNormal          = 1
)

type shellExecuteInfoW struct {
	cbSize         uint32
	fMask          uint32
	hwnd           uintptr
	lpVerb         *uint16
	lpFile         *uint16
	lpParameters   *uint16
	lpDirectory    *uint16
	nShow          int32
	hInstApp       uintptr
	lpIDList       uintptr
	lpClass        *uint16
	hkeyClass      uintptr
	dwHotKey       uint32
	hIconOrMonitor uintptr
	hProcess       uintptr
}

// IsAdmin reports whether the current process token is elevated. It uses
// TokenElevation instead of CheckTokenMembership: the latter can fail with
// ERROR_CANNOT_IMPERSONATE when the process runs under an impersonation
// token (for example when launched from a desktop app host).
func IsAdmin() (bool, error) {
	var token windows.Token
	if err := windows.OpenProcessToken(windows.CurrentProcess(), windows.TOKEN_QUERY, &token); err != nil {
		return false, err
	}
	defer token.Close()
	return token.IsElevated(), nil
}

// elevate relaunches the current executable with UAC (runas) using the same
// arguments and working directory, waits for it to finish and returns its
// exit code.
func elevate(args []string) (int, error) {
	exe, err := os.Executable()
	if err != nil {
		return 1, err
	}
	verb, _ := windows.UTF16PtrFromString("runas")
	file, _ := windows.UTF16PtrFromString(exe)
	params, _ := windows.UTF16PtrFromString(quoteCommandLine(args))
	var dir *uint16
	if cwd, err := os.Getwd(); err == nil {
		dir, _ = windows.UTF16PtrFromString(cwd)
	}

	info := shellExecuteInfoW{
		cbSize:       uint32(unsafe.Sizeof(shellExecuteInfoW{})),
		fMask:        seeMaskNoCloseProcess | seeMaskFlagNoUI,
		lpVerb:       verb,
		lpFile:       file,
		lpParameters: params,
		lpDirectory:  dir,
		nShow:        swShowNormal,
	}
	r1, _, e1 := procShellExecuteExW.Call(uintptr(unsafe.Pointer(&info)))
	if r1 == 0 {
		if e1 != nil {
			return 1, fmt.Errorf("elevate: %w", e1)
		}
		return 1, fmt.Errorf("elevate: ShellExecuteExW failed")
	}
	if info.hProcess == 0 {
		return 1, fmt.Errorf("elevate: no process handle returned")
	}
	defer windows.CloseHandle(windows.Handle(info.hProcess))

	if _, err := windows.WaitForSingleObject(windows.Handle(info.hProcess), windows.INFINITE); err != nil {
		return 1, fmt.Errorf("wait for elevated process: %w", err)
	}
	var code uint32
	if err := windows.GetExitCodeProcess(windows.Handle(info.hProcess), &code); err != nil {
		return 1, fmt.Errorf("read elevated process exit code: %w", err)
	}
	return int(code), nil
}

func quoteCommandLine(args []string) string {
	quoted := make([]string, len(args))
	for i, a := range args {
		quoted[i] = syscall.EscapeArg(a)
	}
	return strings.Join(quoted, " ")
}
