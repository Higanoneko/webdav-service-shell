package shell

import (
	"fmt"
	"os"
	"path/filepath"
	"time"

	"golang.org/x/sys/windows/svc/eventlog"
)

// Logger is an immutable handle to the webdav.log file and, on a best-effort
// basis, to the Windows Application event log. All wrapper messages are
// written from the single service-loop goroutine, so the record needs no
// internal lock. The child process writes to the same file handle directly.
type Logger struct {
	file *os.File
	ev   *eventlog.Log
}

// openLogger creates logs\<file> in append mode and returns a Logger. The
// same *os.File is handed to the child as its stdout/stderr target, so no
// pipe buffering is involved and nothing is lost.
func openLogger(logFile string) (*Logger, error) {
	dir := filepath.Dir(logFile)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, fmt.Errorf("create log directory %q: %w", dir, err)
	}
	f, err := os.OpenFile(logFile, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		return nil, fmt.Errorf("open log file %q: %w", logFile, err)
	}
	// Newly created files start with a UTF-8 BOM so legacy viewers that
	// default to the system ANSI codepage (e.g. Windows PowerShell 5.1,
	// old Notepad) detect UTF-8 instead of misreading it as GBK. Existing
	// files are left untouched.
	if fi, statErr := f.Stat(); statErr == nil && fi.Size() == 0 {
		_, _ = f.Write([]byte{0xEF, 0xBB, 0xBF})
	}
	l := &Logger{file: f}
	l.ev, _ = eventlog.Open(EventSource)
	if l.ev == nil { // source not registered yet: try once, then open again
		_ = eventlog.InstallAsEventCreate(EventSource, eventlog.Error|eventlog.Warning|eventlog.Info)
		l.ev, _ = eventlog.Open(EventSource)
	}
	return l, nil
}

func (l *Logger) Info(format string, args ...any)    { writeLog(l, "INFO", format, args...) }
func (l *Logger) Warning(format string, args ...any) { writeLog(l, "WARN", format, args...) }
func (l *Logger) Error(format string, args ...any)   { writeLog(l, "ERROR", format, args...) }

func writeLog(l *Logger, level, format string, args ...any) {
	if l == nil {
		return
	}
	msg := fmt.Sprintf(format, args...)
	line := fmt.Sprintf("[wrapper] %s %s %s\n", time.Now().Format("2006-01-02 15:04:05.000"), level, msg)
	if l.file != nil {
		_, _ = l.file.WriteString(line)
	}
	if l.ev != nil {
		switch level {
		case "ERROR":
			_ = l.ev.Error(1, msg)
		case "WARN":
			_ = l.ev.Warning(2, msg)
		default:
			_ = l.ev.Info(3, msg)
		}
	}
}

// Close closes the event log and the log file. It must be called only after
// the child process has fully exited, otherwise the child may write to a
// closed handle.
func (l *Logger) Close() error {
	if l == nil {
		return nil
	}
	var first error
	if l.ev != nil {
		if err := l.ev.Close(); err != nil {
			first = err
		}
		l.ev = nil
	}
	if l.file != nil {
		if err := l.file.Close(); err != nil && first == nil {
			first = err
		}
		l.file = nil
	}
	return first
}
