package shell

import (
	"path/filepath"
	"time"
)

const (
	// ShellExeName is the service binary next to the Manager.
	ShellExeName = "WebDAV-Service-Shell.exe"
	// WebDAVExeName is the hacdias/webdav binary next to the Shell.
	WebDAVExeName = "webdav.exe"
	// ConfigFileName is the hacdias/webdav configuration file.
	ConfigFileName = "config.yaml"

	// ServiceName is the SCM service name.
	ServiceName = "webdav_service_shell"
	// LegacyServiceName is the service name used by the previous
	// tiny_webdav_service release; install/uninstall also clean it up.
	LegacyServiceName = "tiny_webdav_server"
	// DisplayName is shown in services.msc.
	DisplayName = "WebDAV Service Shell"
	// Description is the service description shown by `sc qc`.
	Description = "WebDAV Service Shell: runs hacdias/webdav as a managed Windows service."
	// EventSource is the Windows Application event log source name.
	EventSource = "webdav_service_shell"
	// RecoveryResetSeconds resets the SCM failure counter after 24h.
	RecoveryResetSeconds = 86400
	// RecoveryRestartSeconds is the SCM delay before restarting after a failure.
	RecoveryRestartSeconds = 60
)

// Config holds every path and timing knob used by the wrapper. All paths are
// derived from the wrapper executable's own location; nothing is hardcoded.
type Config struct {
	BaseDir          string
	WebDAVExecutable string
	ConfigFile       string
	LogFile          string
	ShutdownTimeout  time.Duration
	StartupGrace     time.Duration
}

// DefaultConfig returns the standard layout next to WebDAV-Service-Shell.exe:
// webdav.exe, config.yaml and logs\webdav.log.
func DefaultConfig(baseDir string) Config {
	return Config{
		BaseDir:          baseDir,
		WebDAVExecutable: filepath.Join(baseDir, "webdav.exe"),
		ConfigFile:       filepath.Join(baseDir, "config.yaml"),
		LogFile:          filepath.Join(baseDir, "logs", "webdav.log"),
		ShutdownTimeout:  12 * time.Second,
		StartupGrace:     2 * time.Second,
	}
}
