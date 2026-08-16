// Command WebDAV-Service-Shell wraps a plain long-running console EXE
// (webdav.exe) into a real Windows service managed by the SCM. It is the
// service half of the dual-binary design; the manager half is
// WebDAV-Service-Manager.
package main

import (
	"flag"
	"fmt"
	"log"
	"os"
	"os/signal"
	"path/filepath"
	"time"

	"golang.org/x/sys/windows/svc"
	"golang.org/x/sys/windows/svc/eventlog"

	"github.com/Higanoneko/webdav-service-shell/internal/shell"
	"github.com/Higanoneko/webdav-service-shell/internal/version"
)

func main() {
	var (
		foreground = flag.Bool("foreground", false, "run in the foreground instead of as a Windows service (debugging)")
		stopAfter  = flag.Duration("stop-after", 0, "foreground only: request a graceful stop after this duration")
		configFile = flag.String("config", "", "path to the webdav config file (default: <baseDir>/config.yaml)")
		showHelp   = flag.Bool("help", false, "show usage")
		showVer    = flag.Bool("version", false, "print version and exit")
	)
	flag.Usage = func() {
		fmt.Fprintf(os.Stderr, "Usage: %s [--config FILE] [--foreground] [--stop-after DURATION] [--version]\n\n", filepath.Base(os.Args[0]))
		fmt.Fprintf(os.Stderr, "Minimal Windows service wrapper that runs: webdav.exe --config FILE\n")
		fmt.Fprintf(os.Stderr, "When started by the Service Control Manager it automatically runs as service %q.\n\n", shell.ServiceName)
		flag.PrintDefaults()
	}
	flag.Parse()
	if *showVer {
		fmt.Printf("WebDAV-Service-Shell %s\n", version.Version)
		return
	}
	if *showHelp {
		flag.Usage()
		return
	}

	exePath, err := os.Executable()
	if err != nil {
		log.Fatalf("locate executable: %v", err)
	}
	cfg := shell.DefaultConfig(filepath.Dir(exePath))
	if *configFile != "" {
		cfg.ConfigFile = *configFile
	}

	isService, err := svc.IsWindowsService()
	if err != nil {
		log.Fatalf("determine whether running as a service: %v", err)
	}

	if !*foreground && isService {
		if err := svc.Run(shell.ServiceName, shell.New(cfg)); err != nil {
			reportEventError("service terminated with error", err)
			os.Exit(1)
		}
		return
	}

	runForeground(cfg, *stopAfter)
}

// runForeground is a debugging mode that exercises the exact same child
// process logic without SCM. Ctrl+C triggers the graceful stop path.
func runForeground(cfg shell.Config, stopAfter time.Duration) {
	logger, proc, err := shell.Boot(cfg)
	if err != nil {
		log.Fatalf("start failed: %v", err)
	}
	defer logger.Close()

	fmt.Printf("running in foreground (base dir: %s)\n", cfg.BaseDir)
	fmt.Printf("webdav.exe started (pid %d); press Ctrl+C to stop gracefully\n", proc.Pid())

	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, os.Interrupt)
	defer signal.Stop(sigCh)

	var stopTimer <-chan time.Time
	if stopAfter > 0 {
		t := time.NewTimer(stopAfter)
		defer t.Stop()
		stopTimer = t.C
	}

	select {
	case <-sigCh:
		fmt.Println("interrupt received, stopping webdav.exe gracefully")
	case <-stopTimer:
		fmt.Println("--stop-after elapsed, stopping webdav.exe gracefully")
	case exit := <-proc.Exited():
		logger.Error("webdav.exe exited unexpectedly: %v", exit.Err)
		fmt.Fprintf(os.Stderr, "webdav.exe exited unexpectedly: %v\n", exit.Err)
		os.Exit(1)
	}

	if err := shell.Stop(logger, proc, cfg.ShutdownTimeout); err != nil {
		logger.Error("failed to stop webdav.exe: %v", err)
		fmt.Fprintf(os.Stderr, "failed to stop webdav.exe: %v\n", err)
		os.Exit(1)
	}
	fmt.Println("webdav.exe stopped; exiting")
}

// reportEventError writes a last-ditch error to the Application event log.
func reportEventError(msg string, err error) {
	if l, e := eventlog.Open(shell.EventSource); e == nil {
		_ = l.Error(1, msg+": "+err.Error())
		_ = l.Close()
	}
	fmt.Fprintf(os.Stderr, "%s: %v\n", msg, err)
}
