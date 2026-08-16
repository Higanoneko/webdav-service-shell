package manager

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/svc"
	"golang.org/x/sys/windows/svc/mgr"

	"github.com/Higanoneko/webdav-service-shell/internal/shell"
)

const (
	serviceOpTimeout = 60 * time.Second
	servicePollEvery = 500 * time.Millisecond
)

// ServiceStatus is a snapshot of the Shell service in SCM.
type ServiceStatus struct {
	Exists bool
	State  svc.State
	PID    uint32
}

// SCMServiceController adapts service operations for the updater.
type SCMServiceController struct{}

func (SCMServiceController) Running() (bool, error) {
	st, err := QueryServiceStatus()
	if err != nil {
		return false, err
	}
	return st.Exists && st.State == svc.Running, nil
}

func (SCMServiceController) Stop() error {
	return ControlService("stop")
}

func (SCMServiceController) Start() error {
	return ControlService("start")
}

// InstallService validates the deployment directory, recreates the Shell
// service (removing the previous release's service name too), configures
// Automatic startup and SCM Recovery, then starts it. The resolved webdav
// config path (webdavConfig, or <baseDir>/config.yaml when empty) is always
// written into the SCM binary path as "--config <path>", so the service
// starts webdav.exe with an explicit config file that follows the actual
// deployment location instead of a hardcoded directory.
func InstallService(baseDir, webdavConfig string) error {
	configPath, err := resolveWebDAVConfigPath(webdavConfig, baseDir)
	if err != nil {
		return fmt.Errorf("resolve webdav config path: %w", err)
	}
	required := []struct{ name, label, path string }{
		{shell.ShellExeName, "Shell executable", filepath.Join(baseDir, shell.ShellExeName)},
		{shell.WebDAVExeName, "WebDAV executable", filepath.Join(baseDir, shell.WebDAVExeName)},
		{"config", "WebDAV config file", configPath},
	}
	for _, r := range required {
		if fi, err := os.Stat(r.path); err != nil || fi.IsDir() {
			return fmt.Errorf("%s not found at %s", r.label, r.path)
		}
	}

	m, err := mgr.Connect()
	if err != nil {
		return fmt.Errorf("connect to SCM: %w", err)
	}
	defer m.Disconnect()

	for _, name := range []string{shell.ServiceName, shell.LegacyServiceName} {
		if _, err := removeServiceIfPresent(m, name); err != nil {
			return err
		}
	}

	s, err := m.CreateService(shell.ServiceName, filepath.Join(baseDir, shell.ShellExeName), mgr.Config{
		ServiceType:  windows.SERVICE_WIN32_OWN_PROCESS,
		StartType:    mgr.StartAutomatic,
		ErrorControl: mgr.ErrorNormal,
		DisplayName:  shell.DisplayName,
		Description:  shell.Description,
	}, serviceArgs(configPath)...)
	if err != nil {
		return fmt.Errorf("create service %q: %w", shell.ServiceName, err)
	}
	defer s.Close()

	if err := s.SetRecoveryActions([]mgr.RecoveryAction{
		{Type: mgr.ServiceRestart, Delay: time.Duration(shell.RecoveryRestartSeconds) * time.Second},
		{Type: mgr.ServiceRestart, Delay: time.Duration(shell.RecoveryRestartSeconds) * time.Second},
		{Type: mgr.ServiceRestart, Delay: time.Duration(shell.RecoveryRestartSeconds) * time.Second},
	}, shell.RecoveryResetSeconds); err != nil {
		_ = s.Delete()
		return fmt.Errorf("set SCM recovery actions: %w", err)
	}

	if err := s.Start(); err != nil {
		_ = s.Delete()
		return fmt.Errorf("start service %q: %w", shell.ServiceName, err)
	}
	if err := waitServiceState(m, shell.ServiceName, svc.Running); err != nil {
		_ = s.Delete()
		return err
	}
	return nil
}

// resolveWebDAVConfigPath returns the absolute webdav config path: the
// explicitly configured one, or <baseDir>/config.yaml next to the webdav
// executable. Resolving from the actual deployment directory keeps the
// default dynamic for every user's install location.
func resolveWebDAVConfigPath(webdavConfig, baseDir string) (string, error) {
	p := webdavConfig
	if p == "" {
		p = filepath.Join(baseDir, shell.ConfigFileName)
	}
	return filepath.Abs(p)
}

// serviceArgs returns the arguments stored in the SCM binary path so the
// Shell knows which webdav config file to use.
func serviceArgs(webdavConfig string) []string {
	if webdavConfig == "" {
		return nil
	}
	return []string{"--config", webdavConfig}
}

// UninstallService stops and deletes both the current and legacy service
// names. It reports whether any service was actually present.
func UninstallService() (bool, error) {
	m, err := mgr.Connect()
	if err != nil {
		return false, fmt.Errorf("connect to SCM: %w", err)
	}
	defer m.Disconnect()

	removed := false
	for _, name := range []string{shell.ServiceName, shell.LegacyServiceName} {
		present, err := removeServiceIfPresent(m, name)
		if err != nil {
			return removed, err
		}
		removed = removed || present
	}
	return removed, nil
}

// ControlService starts, stops or restarts the Shell service.
func ControlService(action string) error {
	m, err := mgr.Connect()
	if err != nil {
		return fmt.Errorf("connect to SCM: %w", err)
	}
	defer m.Disconnect()

	s, err := m.OpenService(shell.ServiceName)
	if err != nil {
		if errors.Is(err, windows.ERROR_SERVICE_DOES_NOT_EXIST) {
			return fmt.Errorf("service %q is not installed; run 'WebDAV-Service-Manager install'", shell.ServiceName)
		}
		return fmt.Errorf("open service %q: %w", shell.ServiceName, err)
	}
	defer s.Close()

	switch action {
	case "start":
		if err := s.Start(); err != nil && !errors.Is(err, windows.ERROR_SERVICE_ALREADY_RUNNING) {
			return fmt.Errorf("start service %q: %w", shell.ServiceName, err)
		}
		return waitServiceState(m, shell.ServiceName, svc.Running)
	case "stop":
		if _, err := s.Control(svc.Stop); err != nil && !errors.Is(err, windows.ERROR_SERVICE_NOT_ACTIVE) {
			return fmt.Errorf("stop service %q: %w", shell.ServiceName, err)
		}
		return waitServiceState(m, shell.ServiceName, svc.Stopped)
	case "restart":
		if st, err := s.Query(); err == nil && st.State != svc.Stopped {
			if _, err := s.Control(svc.Stop); err != nil && !errors.Is(err, windows.ERROR_SERVICE_NOT_ACTIVE) {
				return fmt.Errorf("stop service %q: %w", shell.ServiceName, err)
			}
			if err := waitServiceState(m, shell.ServiceName, svc.Stopped); err != nil {
				return err
			}
		}
		if err := s.Start(); err != nil && !errors.Is(err, windows.ERROR_SERVICE_ALREADY_RUNNING) {
			return fmt.Errorf("start service %q: %w", shell.ServiceName, err)
		}
		return waitServiceState(m, shell.ServiceName, svc.Running)
	default:
		return fmt.Errorf("unknown service action %q", action)
	}
}

// ServiceStatus reports the Shell service state (or that it is absent).
func QueryServiceStatus() (ServiceStatus, error) {
	scm, err := windows.OpenSCManager(nil, nil, windows.SC_MANAGER_CONNECT)
	if err != nil {
		return ServiceStatus{}, fmt.Errorf("connect to SCM: %w", err)
	}
	defer windows.CloseServiceHandle(scm)

	namePtr, err := windows.UTF16PtrFromString(shell.ServiceName)
	if err != nil {
		return ServiceStatus{}, err
	}
	h, err := windows.OpenService(scm, namePtr, windows.SERVICE_QUERY_STATUS)
	if err != nil {
		if errors.Is(err, windows.ERROR_SERVICE_DOES_NOT_EXIST) {
			return ServiceStatus{}, nil
		}
		return ServiceStatus{}, fmt.Errorf("open service %q: %w", shell.ServiceName, err)
	}
	defer windows.CloseServiceHandle(h)

	const scStatusProcessInfo = 0
	var st serviceStatusProcess
	needed := uint32(0)
	if err := windows.QueryServiceStatusEx(h, scStatusProcessInfo,
		(*byte)(unsafe.Pointer(&st)), uint32(unsafe.Sizeof(st)), &needed); err != nil {
		return ServiceStatus{}, fmt.Errorf("query service %q: %w", shell.ServiceName, err)
	}
	return ServiceStatus{Exists: true, State: svc.State(st.CurrentState), PID: st.ProcessId}, nil
}

// serviceStatusProcess mirrors the SERVICE_STATUS_PROCESS structure returned
// by QueryServiceStatusEx with SC_STATUS_PROCESS_INFO.
type serviceStatusProcess struct {
	ServiceType             uint32
	CurrentState            uint32
	ControlsAccepted        uint32
	Win32ExitCode           uint32
	ServiceSpecificExitCode uint32
	CheckPoint              uint32
	WaitHint                uint32
	ProcessId               uint32
	ServiceFlags            uint32
}

func removeServiceIfPresent(m *mgr.Mgr, name string) (bool, error) {
	s, err := m.OpenService(name)
	if err != nil {
		if errors.Is(err, windows.ERROR_SERVICE_MARKED_FOR_DELETE) {
			if err := waitServiceGone(m, name); err != nil {
				return false, err
			}
			return false, nil
		}
		if errors.Is(err, windows.ERROR_SERVICE_DOES_NOT_EXIST) {
			return false, nil
		}
		return false, fmt.Errorf("open service %q: %w", name, err)
	}
	defer s.Close()

	st, err := s.Query()
	if err != nil {
		return false, fmt.Errorf("query service %q: %w", name, err)
	}
	if st.State != svc.Stopped {
		if _, err := s.Control(svc.Stop); err != nil && !errors.Is(err, windows.ERROR_SERVICE_NOT_ACTIVE) {
			return false, fmt.Errorf("stop service %q: %w", name, err)
		}
		if err := waitServiceState(m, name, svc.Stopped); err != nil {
			return false, err
		}
	}
	if err := s.Delete(); err != nil && !errors.Is(err, windows.ERROR_SERVICE_MARKED_FOR_DELETE) {
		return false, fmt.Errorf("delete service %q: %w", name, err)
	}
	if err := waitServiceGone(m, name); err != nil {
		return false, err
	}
	return true, nil
}

func waitServiceState(m *mgr.Mgr, name string, want svc.State) error {
	deadline := time.Now().Add(serviceOpTimeout)
	for time.Now().Before(deadline) {
		s, err := m.OpenService(name)
		if err != nil {
			if want == svc.Stopped && errors.Is(err, windows.ERROR_SERVICE_DOES_NOT_EXIST) {
				return nil
			}
			return fmt.Errorf("open service %q: %w", name, err)
		}
		st, err := s.Query()
		s.Close()
		if err != nil {
			return fmt.Errorf("query service %q: %w", name, err)
		}
		if st.State == want {
			return nil
		}
		time.Sleep(servicePollEvery)
	}
	return fmt.Errorf("service %q did not reach %v within %s", name, want, serviceOpTimeout)
}

func waitServiceGone(m *mgr.Mgr, name string) error {
	deadline := time.Now().Add(serviceOpTimeout)
	for time.Now().Before(deadline) {
		_, err := m.OpenService(name)
		if err != nil {
			if errors.Is(err, windows.ERROR_SERVICE_DOES_NOT_EXIST) || errors.Is(err, windows.ERROR_SERVICE_MARKED_FOR_DELETE) {
				return nil
			}
			return fmt.Errorf("open service %q: %w", name, err)
		}
		time.Sleep(servicePollEvery)
	}
	return fmt.Errorf("service %q was not removed by SCM within %s", name, serviceOpTimeout)
}
