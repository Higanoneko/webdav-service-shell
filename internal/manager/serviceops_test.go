package manager

import (
	"path/filepath"
	"reflect"
	"testing"
)

func TestServiceArgs(t *testing.T) {
	if got := serviceArgs(""); got != nil {
		t.Errorf("serviceArgs(\"\") = %v, want nil", got)
	}
	want := []string{"--config", `D:\Tools\Enviroments\webdav\config.yaml`}
	if got := serviceArgs(`D:\Tools\Enviroments\webdav\config.yaml`); !reflect.DeepEqual(got, want) {
		t.Errorf("serviceArgs = %v, want %v", got, want)
	}
}

func TestResolveWebDAVConfig(t *testing.T) {
	if got := resolveWebDAVConfig("", ""); got != "" {
		t.Errorf("resolveWebDAVConfig(\"\", \"\") = %q, want empty", got)
	}
	if got := resolveWebDAVConfig("", `D:\cfg.yaml`); got != `D:\cfg.yaml` {
		t.Errorf("resolveWebDAVConfig(\"\", config) = %q, want config value", got)
	}
	if got := resolveWebDAVConfig(`D:\flag.yaml`, `D:\cfg.yaml`); got != `D:\flag.yaml` {
		t.Errorf("resolveWebDAVConfig(flag, config) = %q, want flag value", got)
	}
}

func TestResolveWebDAVConfigPath(t *testing.T) {
	base := t.TempDir()
	got, err := resolveWebDAVConfigPath("", base)
	if err != nil {
		t.Fatalf("resolveWebDAVConfigPath(default) error: %v", err)
	}
	want := filepath.Join(base, "config.yaml")
	if got != want {
		t.Errorf("resolveWebDAVConfigPath(default) = %q, want %q", got, want)
	}

	custom := filepath.Join(t.TempDir(), "custom.yaml")
	got, err = resolveWebDAVConfigPath(custom, base)
	if err != nil {
		t.Fatalf("resolveWebDAVConfigPath(custom) error: %v", err)
	}
	if got != custom {
		t.Errorf("resolveWebDAVConfigPath(custom) = %q, want %q", got, custom)
	}
}
