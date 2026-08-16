package manager

import (
	"context"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"golang.org/x/sys/windows/svc"

	"github.com/Higanoneko/webdav-service-shell/internal/shell"
	"github.com/Higanoneko/webdav-service-shell/internal/version"
)

const usageTemplate = `WebDAV-Service-Manager %s

Manages a WebDAV Service Shell deployment: installs/uninstalls the Windows
service and keeps the Shell and WebDAV binaries up to date (GitHub releases,
optionally through a GitHub proxy).

Usage:
  WebDAV-Service-Manager <command> [options]

Commands:
  install     Install the WebDAV service (auto-elevates)
  uninstall   Uninstall the WebDAV service (auto-elevates)
  start       Start the WebDAV service (auto-elevates)
  stop        Stop the WebDAV service (auto-elevates)
  restart     Restart the WebDAV service (auto-elevates)
  status      Show service state and local component versions
  check       Check for Shell/WebDAV updates (no changes)
  update      Download and apply Shell/WebDAV updates (auto-elevates)
  version     Print the Manager version
  help        Show this help

Global options:
  --base-dir DIR  Deployment directory (default: Manager executable directory)
  --config FILE   Manager config file (default: <baseDir>\manager.yaml)

Run 'WebDAV-Service-Manager <command> --help' for command-specific options.
`

// Run dispatches a Manager command line and returns the process exit code.
func Run(args []string) int {
	globals, rest, err := splitGlobalFlags(args)
	if err != nil {
		return fail(err)
	}
	if len(rest) == 0 {
		fmt.Fprintf(os.Stderr, usageTemplate, version.Version)
		return 2
	}
	cmd, cmdRest := rest[0], rest[1:]
	cmdRest = append(append([]string{}, globals...), cmdRest...)
	switch cmd {
	case "install":
		return runServiceCommandWithConfig(cmdRest, "install", func(cfg Config, webdavConfig string) error {
			webdavConfig = resolveWebDAVConfig(webdavConfig, cfg.WebDAV.Config)
			if err := InstallService(cfg.BaseDir, webdavConfig); err != nil {
				return err
			}
			fmt.Printf("Service %q installed and started.\n", shell.ServiceName)
			return nil
		})
	case "uninstall":
		return runServiceCommand(cmdRest, "uninstall", func(Config) error {
			removed, err := UninstallService()
			if err != nil {
				return err
			}
			if removed {
				fmt.Printf("Service %q uninstalled.\n", shell.ServiceName)
			} else {
				fmt.Println("Service is not installed; nothing to do.")
			}
			return nil
		})
	case "start":
		return runServiceCommand(cmdRest, "start", func(Config) error {
			if err := ControlService("start"); err != nil {
				return err
			}
			fmt.Printf("Service %q started.\n", shell.ServiceName)
			return nil
		})
	case "stop":
		return runServiceCommand(cmdRest, "stop", func(Config) error {
			if err := ControlService("stop"); err != nil {
				return err
			}
			fmt.Printf("Service %q stopped.\n", shell.ServiceName)
			return nil
		})
	case "restart":
		return runServiceCommand(cmdRest, "restart", func(Config) error {
			if err := ControlService("restart"); err != nil {
				return err
			}
			fmt.Printf("Service %q restarted.\n", shell.ServiceName)
			return nil
		})
	case "status":
		return runStatus(cmdRest)
	case "check":
		return runCheckOrUpdate(cmdRest, true)
	case "update":
		return runCheckOrUpdate(cmdRest, false)
	case "version":
		fmt.Printf("WebDAV-Service-Manager %s\n", version.Version)
		return 0
	case "help", "--help", "-h":
		fmt.Printf(usageTemplate, version.Version)
		return 0
	default:
		fmt.Fprintf(os.Stderr, "unknown command %q\n\n", cmd)
		fmt.Fprintf(os.Stderr, usageTemplate, version.Version)
		return 2
	}
}

// splitGlobalFlags accepts --base-dir/--config before or after the command
// name and returns them as a flag slice plus the remaining positional args.
func splitGlobalFlags(args []string) (globals, rest []string, err error) {
	i := 0
scan:
	for i < len(args) {
		a := args[i]
		if !strings.HasPrefix(a, "--") {
			break
		}
		switch {
		case a == "--base-dir" || a == "--config":
			if i+1 >= len(args) {
				return nil, nil, fmt.Errorf("%s requires a value", a)
			}
			globals = append(globals, a, args[i+1])
			i += 2
		case strings.HasPrefix(a, "--base-dir=") || strings.HasPrefix(a, "--config="):
			globals = append(globals, a)
			i++
		default:
			break scan
		}
	}
	rest = args[i:]
	return globals, rest, nil
}

func runServiceCommand(rest []string, name string, fn func(Config) error) int {
	return runServiceCommandImpl(rest, name, false, func(cfg Config, _ string) error {
		return fn(cfg)
	})
}

func runServiceCommandWithConfig(rest []string, name string, fn func(Config, string) error) int {
	return runServiceCommandImpl(rest, name, true, fn)
}

func runServiceCommandImpl(rest []string, name string, withWebDAVConfig bool, fn func(Config, string) error) int {
	fs := flag.NewFlagSet(name, flag.ContinueOnError)
	baseDir := fs.String("base-dir", "", "deployment directory (default: Manager executable directory)")
	configPath := fs.String("config", "", "manager config file (default: <baseDir>/manager.yaml)")
	var webdavConfig *string
	if withWebDAVConfig {
		webdavConfig = fs.String("webdav-config", "", "path to the webdav config file passed to the service (default: <baseDir>/config.yaml)")
	}
	fs.Usage = func() {
		if withWebDAVConfig {
			fmt.Fprintf(os.Stderr, "Usage: WebDAV-Service-Manager %s [--base-dir DIR] [--config FILE] [--webdav-config FILE]\n", name)
		} else {
			fmt.Fprintf(os.Stderr, "Usage: WebDAV-Service-Manager %s [--base-dir DIR] [--config FILE]\n", name)
		}
		fs.PrintDefaults()
	}
	if err := fs.Parse(rest); err != nil {
		return 2
	}
	cfg, err := loadManagerConfig(*baseDir, *configPath)
	if err != nil {
		return fail(err)
	}
	if code, done, err := ensureElevated(); err != nil {
		return fail(err)
	} else if done {
		return code
	}
	webdavCfg := ""
	if webdavConfig != nil {
		webdavCfg = *webdavConfig
	}
	if err := fn(cfg, webdavCfg); err != nil {
		return fail(err)
	}
	return 0
}

// resolveWebDAVConfig gives the command-line flag precedence over the
// webdav.config value from manager.yaml.
func resolveWebDAVConfig(flagValue, configValue string) string {
	if flagValue != "" {
		return flagValue
	}
	return configValue
}

func runStatus(rest []string) int {
	fs := flag.NewFlagSet("status", flag.ContinueOnError)
	baseDir := fs.String("base-dir", "", "deployment directory (default: Manager executable directory)")
	configPath := fs.String("config", "", "manager config file (default: <baseDir>/manager.yaml)")
	if err := fs.Parse(rest); err != nil {
		return 2
	}
	cfg, err := loadManagerConfig(*baseDir, *configPath)
	if err != nil {
		return fail(err)
	}

	st, err := QueryServiceStatus()
	if err != nil {
		return fail(err)
	}
	fmt.Printf("Service: %s (%s)\n", shell.ServiceName, shell.DisplayName)
	if !st.Exists {
		fmt.Println("  State: not installed")
	} else {
		fmt.Printf("  State: %s", stateString(st.State))
		if st.State == svc.Running && st.PID > 0 {
			fmt.Printf(" (PID %d)", st.PID)
		}
		fmt.Println()
	}

	u, err := NewUpdater(cfg, "")
	if err != nil {
		return fail(err)
	}
	fmt.Println("Components:")
	fmt.Printf("  Shell:  %s\n", localVersionOrUnknown(u, ComponentShell, cfg.Shell))
	fmt.Printf("  WebDAV: %s\n", localVersionOrUnknown(u, ComponentWebDAV, cfg.WebDAV))
	return 0
}

func runCheckOrUpdate(rest []string, checkOnly bool) int {
	name := "update"
	if checkOnly {
		name = "check"
	}
	fs := flag.NewFlagSet(name, flag.ContinueOnError)
	baseDir := fs.String("base-dir", "", "deployment directory (default: Manager executable directory)")
	configPath := fs.String("config", "", "manager config file (default: <baseDir>/manager.yaml)")
	component := fs.String("component", "all", "components to process: all, shell or webdav")
	target := fs.String("target", "", "specific release tag, e.g. v1.2.3 (default: latest)")
	force := fs.Bool("force", false, "re-download and replace even when already at the target version")
	proxyMode := fs.String("proxy", "", "GitHub proxy: off, auto, or a proxy base URL")
	fs.Usage = func() {
		fmt.Fprintf(os.Stderr, "Usage: WebDAV-Service-Manager %s [--base-dir DIR] [--config FILE] [--component all|shell|webdav] [--target TAG] [--force] [--proxy off|auto|URL]\n", name)
		fs.PrintDefaults()
	}
	if err := fs.Parse(rest); err != nil {
		return 2
	}
	components, err := parseComponents(*component)
	if err != nil {
		return fail(err)
	}
	cfg, err := loadManagerConfig(*baseDir, *configPath)
	if err != nil {
		return fail(err)
	}
	if !checkOnly {
		if code, done, err := ensureElevated(); err != nil {
			return fail(err)
		} else if done {
			return code
		}
	}
	updater, err := NewUpdater(cfg, *proxyMode)
	if err != nil {
		return fail(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Minute)
	defer cancel()
	opts := UpdateOptions{Components: components, Target: *target, Force: *force}

	if checkOnly {
		report, err := updater.Check(ctx, opts)
		if err != nil {
			return fail(err)
		}
		printReport(report)
		return 0
	}
	report, err := updater.Apply(ctx, opts, SCMServiceController{})
	if err != nil {
		return fail(err)
	}
	printReport(report)
	return 0
}

func printReport(report UpdateReport) {
	for _, rep := range []ComponentReport{report.Shell, report.WebDAV} {
		if rep.Component == "" {
			continue
		}
		fmt.Printf("%s: local %s -> remote %s", rep.Component, orDash(rep.Local), orDash(rep.Remote))
		switch {
		case rep.Updated:
			fmt.Printf(" [updated: %s, %d bytes]\n", rep.Asset, rep.Bytes)
		case rep.Skipped:
			fmt.Printf(" [skipped: %s]\n", rep.Reason)
		default:
			fmt.Printf(" [%s]\n", rep.Reason)
		}
	}
}

func localVersionOrUnknown(u *Updater, comp string, cfg ComponentConfig) string {
	ver, err := u.detectLocalVersion(comp, cfg)
	if err != nil {
		return "unknown"
	}
	return ver
}

func parseComponents(s string) ([]string, error) {
	switch strings.ToLower(s) {
	case "all":
		return []string{ComponentShell, ComponentWebDAV}, nil
	case ComponentShell:
		return []string{ComponentShell}, nil
	case ComponentWebDAV:
		return []string{ComponentWebDAV}, nil
	default:
		return nil, fmt.Errorf("invalid --component %q (use all, shell or webdav)", s)
	}
}

func loadManagerConfig(baseDirFlag, configFlag string) (Config, error) {
	base := baseDirFlag
	if base == "" {
		exe, err := os.Executable()
		if err != nil {
			return Config{}, fmt.Errorf("locate Manager executable: %w", err)
		}
		base = filepath.Dir(exe)
	}
	abs, err := filepath.Abs(base)
	if err == nil {
		base = abs
	}
	if configFlag == "" {
		configFlag = filepath.Join(base, "manager.yaml")
	}
	return LoadConfig(configFlag)
}

// ensureElevated returns (code, done, err). When the process is already
// elevated done is false. Otherwise it relaunches itself with UAC and done
// is true with the child's exit code.
func ensureElevated() (int, bool, error) {
	admin, err := IsAdmin()
	if err != nil {
		return 0, false, fmt.Errorf("check administrator privileges: %w", err)
	}
	if admin {
		return 0, false, nil
	}
	fmt.Println("Requesting administrator privileges...")
	code, err := elevate(os.Args[1:])
	if err != nil {
		return 0, false, err
	}
	return code, true, nil
}

func orDash(s string) string {
	if s == "" {
		return "-"
	}
	return s
}

func stateString(st svc.State) string {
	switch st {
	case svc.Stopped:
		return "stopped"
	case svc.StartPending:
		return "start pending"
	case svc.StopPending:
		return "stop pending"
	case svc.Running:
		return "running"
	case svc.ContinuePending:
		return "continue pending"
	case svc.PausePending:
		return "pause pending"
	case svc.Paused:
		return "paused"
	default:
		return fmt.Sprintf("unknown (%d)", st)
	}
}

func fail(err error) int {
	fmt.Fprintf(os.Stderr, "error: %v\n", err)
	return 1
}
