package manager

import (
	"os"
	"path/filepath"
	"testing"
)

func TestLocalVersionsRoundTrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), "versions.json")
	want := LocalVersions{Shell: "v1.2.3", WebDAV: "5.14.2"}
	if err := writeLocalVersions(path, want); err != nil {
		t.Fatalf("writeLocalVersions error: %v", err)
	}
	got, err := readLocalVersions(path)
	if err != nil {
		t.Fatalf("readLocalVersions error: %v", err)
	}
	if got != want {
		t.Errorf("readLocalVersions = %+v, want %+v", got, want)
	}
}

func TestReadLocalVersionsMissingFile(t *testing.T) {
	got, err := readLocalVersions(filepath.Join(t.TempDir(), "versions.json"))
	if err != nil {
		t.Fatalf("readLocalVersions(missing) error: %v", err)
	}
	if got != (LocalVersions{}) {
		t.Errorf("readLocalVersions(missing) = %+v, want empty", got)
	}
}

func TestReadLocalVersionsCorrupt(t *testing.T) {
	path := filepath.Join(t.TempDir(), "versions.json")
	if err := os.WriteFile(path, []byte("{not json"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := readLocalVersions(path); err == nil {
		t.Error("readLocalVersions(corrupt) succeeded, want error")
	}
}
