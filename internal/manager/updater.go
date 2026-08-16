package manager

import (
	"archive/zip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
)

const (
	// ComponentShell is the WebDAV-Service-Shell binary.
	ComponentShell = "shell"
	// ComponentWebDAV is the hacdias/webdav binary.
	ComponentWebDAV = "webdav"
)

// UpdateOptions controls one check or apply run.
type UpdateOptions struct {
	Components []string
	Target     string
	Force      bool
}

// ComponentReport describes the outcome for one binary.
type ComponentReport struct {
	Component string
	Local     string
	Remote    string
	Updated   bool
	Skipped   bool
	Reason    string
	Asset     string
	Bytes     int64
}

// UpdateReport collects the outcome for both components.
type UpdateReport struct {
	Shell  ComponentReport
	WebDAV ComponentReport
}

// ServiceController is the minimal service interface the updater needs to
// stop/start the Shell service around binary replacement.
type ServiceController interface {
	Running() (bool, error)
	Stop() error
	Start() error
}

// Updater downloads, verifies and atomically swaps Shell and WebDAV
// binaries in the deployment directory.
type Updater struct {
	Config       Config
	GitHub       *GitHubClient
	Probe        VersionProbe
	BaseDir      string
	VersionsFile string
	UpdatesDir   string
}

// VersionProbe reads the version reported by a deployed binary.
type VersionProbe interface {
	Query(exePath, comp string) (string, error)
}

// ExecVersionProbe runs the binary and parses its version output.
type ExecVersionProbe struct{}

func (ExecVersionProbe) Query(exePath, comp string) (string, error) {
	return runVersionQuery(exePath, comp)
}

// NewUpdater builds an updater. proxyMode overrides the config file; an
// empty proxyMode uses the config default (auto).
func NewUpdater(cfg Config, proxyMode string) (*Updater, error) {
	mode := proxyMode
	if mode == "" {
		mode = cfg.GitHub.Mode
	}
	if mode == "" {
		mode = ProxyModeAuto
	}
	if mode != ProxyModeOff && mode != ProxyModeAuto && !strings.Contains(mode, "://") {
		return nil, fmt.Errorf("invalid proxy mode %q (use off, auto or a proxy URL)", mode)
	}
	return &Updater{
		Config:       cfg,
		GitHub:       &GitHubClient{Mode: mode, Proxies: cfg.GitHub.Proxies},
		Probe:        ExecVersionProbe{},
		BaseDir:      cfg.BaseDir,
		VersionsFile: filepath.Join(cfg.BaseDir, "versions.json"),
		UpdatesDir:   filepath.Join(cfg.BaseDir, "updates"),
	}, nil
}

// Check reports local vs remote versions without changing anything.
func (u *Updater) Check(ctx context.Context, opts UpdateOptions) (UpdateReport, error) {
	var report UpdateReport
	for _, comp := range opts.Components {
		rep, err := u.planComponent(ctx, comp, opts)
		if err != nil {
			return report, err
		}
		setComponentReport(&report, comp, rep)
	}
	return report, nil
}

// Apply updates each requested component. The service is stopped once before
// replacement and restarted afterwards if it was running.
func (u *Updater) Apply(ctx context.Context, opts UpdateOptions, svc ServiceController) (UpdateReport, error) {
	var report UpdateReport
	if err := os.MkdirAll(u.UpdatesDir, 0o755); err != nil {
		return report, fmt.Errorf("create updates dir %s: %w", u.UpdatesDir, err)
	}

	var pending []string
	for _, comp := range opts.Components {
		rep, err := u.planComponent(ctx, comp, opts)
		if err != nil {
			return report, err
		}
		setComponentReport(&report, comp, rep)
		if !rep.Skipped {
			pending = append(pending, comp)
		}
	}
	if len(pending) == 0 {
		return report, nil
	}

	wasRunning, err := svc.Running()
	if err != nil {
		return report, err
	}
	if wasRunning {
		if err := svc.Stop(); err != nil {
			return report, fmt.Errorf("stop service before update: %w", err)
		}
	}
	defer func() {
		if !wasRunning {
			return
		}
		if err := svc.Start(); err != nil {
			fmt.Fprintf(os.Stderr, "warning: failed to restart service after update: %v\n", err)
		}
	}()

	for _, comp := range pending {
		rep, err := u.updateComponent(ctx, comp, opts)
		if err != nil {
			return report, fmt.Errorf("update %s: %w", comp, err)
		}
		setComponentReport(&report, comp, rep)
	}
	return report, nil
}

// planComponent resolves the local and remote versions and decides whether
// an update is needed.
func (u *Updater) planComponent(ctx context.Context, comp string, opts UpdateOptions) (ComponentReport, error) {
	cfgComp := u.component(comp)
	local, err := u.detectLocalVersion(comp, cfgComp)
	if err != nil {
		return ComponentReport{}, fmt.Errorf("%s local version: %w", comp, err)
	}
	rel, err := u.remoteRelease(ctx, cfgComp, opts.Target)
	if err != nil {
		return ComponentReport{}, fmt.Errorf("%s remote release: %w", comp, err)
	}
	rep := ComponentReport{Component: comp, Local: local, Remote: rel.TagName}
	if !opts.Force && versionsMatch(local, rel.TagName) {
		rep.Skipped = true
		rep.Reason = "up to date"
	} else {
		rep.Reason = "update available"
	}
	return rep, nil
}

func (u *Updater) updateComponent(ctx context.Context, comp string, opts UpdateOptions) (ComponentReport, error) {
	cfgComp := u.component(comp)
	rep := ComponentReport{Component: comp}

	local, err := u.detectLocalVersion(comp, cfgComp)
	if err != nil {
		return rep, err
	}
	rep.Local = local

	rel, err := u.remoteRelease(ctx, cfgComp, opts.Target)
	if err != nil {
		return rep, err
	}
	rep.Remote = rel.TagName

	if !opts.Force && versionsMatch(local, rel.TagName) {
		rep.Skipped = true
		rep.Reason = "already at " + rel.TagName
		return rep, nil
	}

	asset, err := SelectAsset(rel, cfgComp.Asset, runtime.GOOS, runtime.GOARCH)
	if err != nil {
		return rep, err
	}
	rep.Asset = asset.Name
	rep.Bytes = asset.Size

	archivePath := filepath.Join(u.UpdatesDir, sanitizeName(asset.Name))
	if err := os.Remove(archivePath); err != nil && !errors.Is(err, os.ErrNotExist) {
		return rep, err
	}
	if err := u.downloadAndVerify(ctx, rel, asset, archivePath); err != nil {
		return rep, err
	}

	exeTmp, err := extractExe(archivePath, cfgComp.File, u.UpdatesDir)
	if err != nil {
		return rep, err
	}
	if err := verifyExeVersion(u.Probe, exeTmp, comp, rel.TagName); err != nil {
		return rep, err
	}

	finalPath := filepath.Join(u.BaseDir, cfgComp.File)
	if err := replaceFile(finalPath, exeTmp); err != nil {
		return rep, err
	}
	if err := u.recordVersion(comp, rel.TagName); err != nil {
		return rep, err
	}

	rep.Updated = true
	return rep, nil
}

func (u *Updater) downloadAndVerify(ctx context.Context, rel Release, asset Asset, dest string) error {
	n, err := u.GitHub.Download(ctx, asset.BrowserDownloadURL, dest)
	if err != nil {
		return err
	}
	if asset.Size > 0 && n != asset.Size {
		return fmt.Errorf("asset %s size mismatch: downloaded %d bytes, expected %d", asset.Name, n, asset.Size)
	}
	ca, err := SelectChecksumAsset(rel)
	if err != nil {
		return nil // no checksums published for this release; skip verification
	}
	sum, err := u.fetchChecksum(ctx, ca, asset.Name)
	if err != nil {
		return fmt.Errorf("fetch checksum for %s: %w", asset.Name, err)
	}
	if err := verifySHA256(dest, sum); err != nil {
		return err
	}
	return nil
}

func (u *Updater) fetchChecksum(ctx context.Context, ca Asset, assetName string) (string, error) {
	b, err := u.GitHub.fetch(ctx, ca.BrowserDownloadURL)
	if err != nil {
		return "", err
	}
	return ChecksumFor(string(b), assetName)
}

func (u *Updater) remoteRelease(ctx context.Context, cfg ComponentConfig, target string) (Release, error) {
	if target == "" {
		return u.GitHub.LatestRelease(ctx, cfg.Repo)
	}
	return u.GitHub.ReleaseByTag(ctx, cfg.Repo, target)
}

func (u *Updater) detectLocalVersion(comp string, cfg ComponentConfig) (string, error) {
	if v, err := readLocalVersions(u.VersionsFile); err == nil {
		if comp == ComponentShell && v.Shell != "" {
			return v.Shell, nil
		}
		if comp == ComponentWebDAV && v.WebDAV != "" {
			return v.WebDAV, nil
		}
	}
	exePath := filepath.Join(u.BaseDir, cfg.File)
	if _, err := os.Stat(exePath); err != nil {
		if os.IsNotExist(err) {
			return "", nil // not installed yet: update can bootstrap it
		}
		return "", err
	}
	return queryLocalVersion(u.Probe, exePath, comp)
}

func (u *Updater) recordVersion(comp, ver string) error {
	v, err := readLocalVersions(u.VersionsFile)
	if err != nil {
		v = LocalVersions{}
	}
	if comp == ComponentShell {
		v.Shell = ver
	} else {
		v.WebDAV = ver
	}
	return writeLocalVersions(u.VersionsFile, v)
}

func (u *Updater) component(comp string) ComponentConfig {
	if comp == ComponentShell {
		return u.Config.Shell
	}
	return u.Config.WebDAV
}

func setComponentReport(report *UpdateReport, comp string, rep ComponentReport) {
	if comp == ComponentShell {
		report.Shell = rep
	} else {
		report.WebDAV = rep
	}
}

func versionsMatch(a, b string) bool {
	c, err := CompareVersions(a, b)
	return err == nil && c == 0
}

func queryLocalVersion(probe VersionProbe, exePath, comp string) (string, error) {
	out, err := probe.Query(exePath, comp)
	if err != nil {
		return "", err
	}
	raw, err := ExtractVersion(out)
	if err != nil {
		return "", fmt.Errorf("cannot read version from %s: %w", exePath, err)
	}
	return raw, nil
}

func verifyExeVersion(probe VersionProbe, exePath, comp, wantTag string) error {
	out, err := probe.Query(exePath, comp)
	if err != nil {
		return err
	}
	got, err := ExtractVersion(out)
	if err != nil {
		return fmt.Errorf("new binary %s: %w", exePath, err)
	}
	if c, err := CompareVersions(got, wantTag); err != nil || c != 0 {
		return fmt.Errorf("new binary %s reports version %q, expected %q", exePath, got, wantTag)
	}
	return nil
}

func runVersionQuery(exePath, comp string) (string, error) {
	var argSets [][]string
	if comp == ComponentWebDAV {
		argSets = [][]string{{"version"}, {"--version"}}
	} else {
		argSets = [][]string{{"--version"}}
	}
	var lastErr error
	for _, args := range argSets {
		cmd := exec.Command(exePath, args...)
		out, err := cmd.CombinedOutput()
		if err == nil {
			return string(out), nil
		}
		lastErr = fmt.Errorf("run %s %s: %v (output: %s)", exePath, strings.Join(args, " "), err, strings.TrimSpace(string(out)))
	}
	return "", lastErr
}

func verifySHA256(path, wantHex string) error {
	got, err := sha256File(path)
	if err != nil {
		return err
	}
	if got != strings.ToLower(wantHex) {
		return fmt.Errorf("sha256 mismatch for %s: got %s, expected %s", path, got, strings.ToLower(wantHex))
	}
	return nil
}

func sha256File(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

func extractExe(archivePath, wantName, updatesDir string) (string, error) {
	zr, err := zip.OpenReader(archivePath)
	if err != nil {
		return "", fmt.Errorf("open archive %s: %w", archivePath, err)
	}
	defer zr.Close()

	for _, f := range zr.File {
		if !strings.EqualFold(filepath.Base(f.Name), wantName) {
			continue
		}
		src, err := f.Open()
		if err != nil {
			return "", fmt.Errorf("open %s in archive: %w", f.Name, err)
		}
		dst, err := os.CreateTemp(updatesDir, "exe-*.exe")
		if err != nil {
			src.Close()
			return "", err
		}
		_, copyErr := io.Copy(dst, src)
		src.Close()
		closeErr := dst.Close()
		if copyErr != nil {
			os.Remove(dst.Name())
			return "", fmt.Errorf("extract %s: %w", f.Name, copyErr)
		}
		if closeErr != nil {
			os.Remove(dst.Name())
			return "", fmt.Errorf("close extracted file: %w", closeErr)
		}
		return dst.Name(), nil
	}
	return "", fmt.Errorf("archive %s does not contain %s", archivePath, wantName)
}

func replaceFile(final, tmp string) error {
	bak := final + ".old"
	_ = os.Remove(bak)
	if _, err := os.Stat(final); err == nil {
		if err := os.Rename(final, bak); err != nil {
			return fmt.Errorf("back up %s: %w", final, err)
		}
	}
	if err := os.Rename(tmp, final); err != nil {
		_ = os.Rename(bak, final) // rollback
		return fmt.Errorf("replace %s: %w", final, err)
	}
	_ = os.Remove(bak)
	return nil
}

func sanitizeName(name string) string {
	return strings.Map(func(r rune) rune {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9':
			return r
		case r == '.' || r == '-' || r == '_':
			return r
		default:
			return '_'
		}
	}, name)
}
