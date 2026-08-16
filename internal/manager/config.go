package manager

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"gopkg.in/yaml.v3"

	"github.com/Higanoneko/webdav-service-shell/internal/shell"
)

const (
	// DefaultShellRepo is the GitHub owner/repo that publishes Shell
	// releases. Override it in manager.yaml when publishing from your own
	// repository.
	DefaultShellRepo = "higanoneko/webdav-service-shell"
	// DefaultShellAsset is the Windows release archive name.
	DefaultShellAsset = "webdav-service-shell-windows-amd64.zip"
	// DefaultShellFile is the binary expected inside that archive.
	DefaultShellFile = shell.ShellExeName

	// DefaultWebDAVRepo is the upstream hacdias/webdav repository.
	DefaultWebDAVRepo = "hacdias/webdav"
	// DefaultWebDAVAsset is the Windows amd64 release archive name.
	DefaultWebDAVAsset = "windows-amd64-webdav.zip"
	// DefaultWebDAVFile is the binary expected inside that archive.
	DefaultWebDAVFile = shell.WebDAVExeName
)

// Config is the optional manager.yaml content. Missing fields fall back to
// defaults, so a minimal file only overrides what it needs to.
type Config struct {
	BaseDir string          `yaml:"baseDir"`
	Shell   ComponentConfig `yaml:"shell"`
	WebDAV  ComponentConfig `yaml:"webdav"`
	GitHub  GitHubConfig    `yaml:"github"`
}

// ComponentConfig describes one updatable binary.
type ComponentConfig struct {
	Repo   string `yaml:"repo"`
	Asset  string `yaml:"asset"`
	File   string `yaml:"file"`
	Config string `yaml:"config"`
}

// GitHubConfig controls how GitHub requests are routed.
type GitHubConfig struct {
	Mode    string   `yaml:"mode"`
	Proxies []string `yaml:"proxies"`
}

// DefaultConfig returns the standard deployment layout next to the Manager
// executable, with direct-first + proxy fallback enabled.
func DefaultConfig(baseDir string) Config {
	return Config{
		BaseDir: baseDir,
		Shell: ComponentConfig{
			Repo:  DefaultShellRepo,
			Asset: DefaultShellAsset,
			File:  DefaultShellFile,
		},
		WebDAV: ComponentConfig{
			Repo:  DefaultWebDAVRepo,
			Asset: DefaultWebDAVAsset,
			File:  DefaultWebDAVFile,
		},
		GitHub: GitHubConfig{
			Mode: ProxyModeAuto,
			Proxies: []string{
				"https://gh-proxy.com/",
				"https://ghfast.top/",
				"https://mirror.ghproxy.com/",
			},
		},
	}
}

// LoadConfig reads manager.yaml. A missing file is not an error: defaults
// are returned with baseDir set to the config file's directory.
func LoadConfig(path string) (Config, error) {
	cfg := DefaultConfig(filepath.Dir(path))
	b, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return cfg, nil
	}
	if err != nil {
		return Config{}, fmt.Errorf("read config %s: %w", path, err)
	}
	var raw Config
	if err := yaml.Unmarshal(b, &raw); err != nil {
		return Config{}, fmt.Errorf("parse config %s: %w", path, err)
	}
	cfg.merge(raw)
	if abs, err := filepath.Abs(cfg.BaseDir); err == nil {
		cfg.BaseDir = abs
	}
	return cfg, nil
}

// merge overlays only the non-empty fields from raw onto the defaults.
func (c *Config) merge(raw Config) {
	if raw.BaseDir != "" {
		c.BaseDir = raw.BaseDir
	}
	mergeComponent(&c.Shell, raw.Shell)
	mergeComponent(&c.WebDAV, raw.WebDAV)
	if raw.GitHub.Mode != "" {
		c.GitHub.Mode = raw.GitHub.Mode
	}
	if len(raw.GitHub.Proxies) > 0 {
		c.GitHub.Proxies = raw.GitHub.Proxies
	}
}

func mergeComponent(dst *ComponentConfig, src ComponentConfig) {
	if src.Repo != "" {
		dst.Repo = src.Repo
	}
	if src.Asset != "" {
		dst.Asset = src.Asset
	}
	if src.File != "" {
		dst.File = src.File
	}
	if src.Config != "" {
		dst.Config = src.Config
	}
}
