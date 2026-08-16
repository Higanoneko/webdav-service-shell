package shell

import (
	"fmt"
	"os"
	"time"

	"golang.org/x/sys/windows/svc"
)

// Service implements svc.Handler. It holds only immutable configuration;
// every lifecycle step is a free function composed as a data pipeline:
//
//	Boot (config, log) -> Process | error
//	serve (process, requests) -> stop request | unexpected exit
//	shutdown (process) -> SERVICE_STOPPED
type Service struct {
	Config Config
}

// New creates a service handler for the given immutable configuration.
func New(cfg Config) *Service {
	return &Service{Config: cfg}
}

// Execute is the SCM entry point. It returns only after a clean stop or a
// startup failure; an unexpected child exit never returns here (serve
// terminates the process so SCM Recovery kicks in).
func (s *Service) Execute(args []string, requests <-chan svc.ChangeRequest, changes chan<- svc.Status) (bool, uint32) {
	const cmdsAccepted = svc.AcceptStop | svc.AcceptShutdown

	changes <- svc.Status{State: svc.StartPending}

	logger, proc, err := Boot(s.Config)
	if err != nil {
		return false, 1
	}
	defer logger.Close()

	changes <- svc.Status{State: svc.Running, Accepts: cmdsAccepted}
	logger.Info("service running (wrapper pid %d, webdav pid %d)", os.Getpid(), proc.Pid())

	return serve(s.Config, logger, proc, requests, changes)
}

// Boot validates prerequisites, opens the log file, starts webdav.exe and
// waits the startup grace period. It returns the open Logger and Process on
// success; on failure it closes the logger and returns a descriptive error.
func Boot(cfg Config) (*Logger, *Process, error) {
	logger, err := openLogger(cfg.LogFile)
	if err != nil {
		return nil, nil, err
	}
	proc, err := boot(cfg, logger)
	if err != nil {
		logger.Error("startup failed: %v", err)
		_ = logger.Close()
		return nil, nil, err
	}
	return logger, proc, nil
}

// Stop requests a graceful child shutdown (used by foreground debug mode).
func Stop(logger *Logger, proc *Process, timeout time.Duration) error {
	return stopProcess(logger, proc, timeout, nil)
}

// boot is the internal startup pipeline: validate paths -> start process ->
// wait for the startup grace period.
func boot(cfg Config, logger *Logger) (*Process, error) {
	if err := validatePaths(cfg); err != nil {
		return nil, err
	}
	proc, err := startProcess(cfg, logger.file)
	if err != nil {
		return nil, err
	}
	logger.Info("webdav.exe started (pid %d, config %s)", proc.Pid(), cfg.ConfigFile)
	if err := waitStartup(proc, cfg.StartupGrace); err != nil {
		return nil, err
	}
	return proc, nil
}

// serve is the main event loop: control flows only from channel events. An
// unexpected child exit terminates the wrapper abruptly so SCM Recovery
// restarts the service; a Stop/Shutdown request runs the shutdown pipeline.
func serve(cfg Config, logger *Logger, proc *Process, requests <-chan svc.ChangeRequest, changes chan<- svc.Status) (bool, uint32) {
	const cmdsAccepted = svc.AcceptStop | svc.AcceptShutdown

	for {
		select {
		case exit := <-proc.Exited():
			logger.Error("webdav.exe exited unexpectedly: %v", exit.Err)
			// Do NOT return from Execute: the svc package reports
			// SERVICE_STOPPED when Execute returns, which would suppress
			// SCM Recovery. Terminating abruptly marks the service failed.
			os.Exit(1)
		case req := <-requests:
			switch req.Cmd {
			case svc.Interrogate:
				changes <- req.CurrentStatus
			case svc.Stop, svc.Shutdown:
				return shutdown(cfg, logger, proc, changes)
			}
		}
	}
}

// shutdown is the stop pipeline: StopPending status with progress
// checkpoints, graceful CTRL_BREAK signal, timeout fallback to
// TerminateProcess, then a clean return so SCM records SERVICE_STOPPED.
func shutdown(cfg Config, logger *Logger, proc *Process, changes chan<- svc.Status) (bool, uint32) {
	const cmdsAccepted = svc.AcceptStop | svc.AcceptShutdown

	logger.Info("received stop/shutdown, stopping webdav.exe")
	waitHint := uint32(cfg.ShutdownTimeout.Milliseconds()) + 5000
	changes <- svc.Status{State: svc.StopPending, Accepts: cmdsAccepted, WaitHint: waitHint}

	var checkpoint uint32
	onProgress := func() {
		checkpoint++
		changes <- svc.Status{
			State:      svc.StopPending,
			Accepts:    cmdsAccepted,
			CheckPoint: checkpoint,
			WaitHint:   waitHint,
		}
	}

	if err := stopProcess(logger, proc, cfg.ShutdownTimeout, onProgress); err != nil {
		logger.Error("failed to stop webdav.exe: %v", err)
	} else {
		logger.Info("webdav.exe exited")
	}
	logger.Info("service stopped")
	return false, 0
}

// validatePaths checks that webdav.exe and config.yaml exist next to the
// wrapper.
func validatePaths(cfg Config) error {
	if fi, err := os.Stat(cfg.WebDAVExecutable); err != nil {
		return fmt.Errorf("webdav.exe not found at %s: %w", cfg.WebDAVExecutable, err)
	} else if fi.IsDir() {
		return fmt.Errorf("webdav.exe path is a directory: %s", cfg.WebDAVExecutable)
	}
	if fi, err := os.Stat(cfg.ConfigFile); err != nil {
		return fmt.Errorf("config.yaml not found at %s: %w", cfg.ConfigFile, err)
	} else if fi.IsDir() {
		return fmt.Errorf("config.yaml path is a directory: %s", cfg.ConfigFile)
	}
	return nil
}
