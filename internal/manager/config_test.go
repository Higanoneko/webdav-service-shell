package manager

import (
	"os"
	"path/filepath"
	"testing"
)

func TestDefaultConfig(t *testing.T) {
	cfg := DefaultConfig(`D:\deploy`)
	if cfg.BaseDir != `D:\deploy` {
		t.Errorf("BaseDir = %q, want D:\\deploy", cfg.BaseDir)
	}
	if cfg.Shell.Repo == "" || cfg.Shell.Asset == "" || cfg.Shell.File == "" {
		t.Errorf("shell component incomplete: %+v", cfg.Shell)
	}
	if cfg.WebDAV.Repo != "hacdias/webdav" || cfg.WebDAV.Asset != "windows-amd64-webdav.zip" {
		t.Errorf("webdav defaults wrong: %+v", cfg.WebDAV)
	}
	if cfg.WebDAV.Config != "" {
		t.Errorf("webdav config default = %q, want empty", cfg.WebDAV.Config)
	}
	if cfg.GitHub.Mode != ProxyModeAuto {
		t.Errorf("GitHub mode = %q, want auto", cfg.GitHub.Mode)
	}
	if len(cfg.GitHub.Proxies) == 0 {
		t.Error("default proxy list is empty")
	}
}

func TestLoadConfigMissingFile(t *testing.T) {
	dir := t.TempDir()
	cfg, err := LoadConfig(filepath.Join(dir, "manager.yaml"))
	if err != nil {
		t.Fatalf("LoadConfig(missing) error: %v", err)
	}
	if cfg.BaseDir != dir {
		t.Errorf("BaseDir = %q, want %q", cfg.BaseDir, dir)
	}
	if cfg.GitHub.Mode != ProxyModeAuto {
		t.Errorf("GitHub mode = %q, want auto", cfg.GitHub.Mode)
	}
}

func TestLoadConfigPartialMerge(t *testing.T) {
	dir := t.TempDir()
	content := `shell:
  repo: "octocat/webdav-shell"
webdav:
  config: "D:\\Tools\\webdav\\config.yaml"
github:
  mode: "off"
`
	path := filepath.Join(dir, "manager.yaml")
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg, err := LoadConfig(path)
	if err != nil {
		t.Fatalf("LoadConfig error: %v", err)
	}
	if cfg.Shell.Repo != "octocat/webdav-shell" {
		t.Errorf("Shell.Repo = %q, want octocat/webdav-shell", cfg.Shell.Repo)
	}
	if cfg.Shell.File != DefaultShellFile {
		t.Errorf("Shell.File = %q, want default %q", cfg.Shell.File, DefaultShellFile)
	}
	if cfg.WebDAV.Repo != DefaultWebDAVRepo {
		t.Errorf("WebDAV.Repo = %q, want default %q", cfg.WebDAV.Repo, DefaultWebDAVRepo)
	}
	if cfg.WebDAV.Config != `D:\Tools\webdav\config.yaml` {
		t.Errorf("WebDAV.Config = %q, want D:\\Tools\\webdav\\config.yaml", cfg.WebDAV.Config)
	}
	if cfg.GitHub.Mode != ProxyModeOff {
		t.Errorf("GitHub.Mode = %q, want off", cfg.GitHub.Mode)
	}
}

func TestLoadConfigAbsoluteBaseDir(t *testing.T) {
	dir := t.TempDir()
	absDeploy := filepath.Join(t.TempDir(), "deploy")
	content := "baseDir: " + absDeploy + "\n"
	path := filepath.Join(dir, "manager.yaml")
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg, err := LoadConfig(path)
	if err != nil {
		t.Fatalf("LoadConfig error: %v", err)
	}
	if cfg.BaseDir != absDeploy {
		t.Errorf("BaseDir = %q, want %q", cfg.BaseDir, absDeploy)
	}
}
