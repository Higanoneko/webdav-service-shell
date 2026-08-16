package manager

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

type fakeVersionProbe struct {
	version string
}

func (p fakeVersionProbe) Query(exePath, comp string) (string, error) {
	return p.version, nil
}

type fakeServiceController struct {
	running bool
	stops   int
	starts  int
}

func (f *fakeServiceController) Running() (bool, error) { return f.running, nil }
func (f *fakeServiceController) Stop() error {
	f.stops++
	f.running = false
	return nil
}
func (f *fakeServiceController) Start() error {
	f.starts++
	f.running = true
	return nil
}

func TestUpdaterApplyDownloadsVerifiesAndReplaces(t *testing.T) {
	const newTag = "v9.9.9"
	zipBytes, checksum := webdavFixtureZip(t, "NEW-WEBDAV-EXE")
	server := newFakeGitHubServer(t, newTag, "windows-amd64-webdav.zip", zipBytes, checksum)
	defer server.Close()

	oldBase := githubAPIBase
	githubAPIBase = server.URL
	defer func() { githubAPIBase = oldBase }()

	base := t.TempDir()
	oldExe := filepath.Join(base, "webdav.exe")
	if err := os.WriteFile(oldExe, []byte("OLD-WEBDAV-EXE"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := writeLocalVersions(filepath.Join(base, "versions.json"), LocalVersions{WebDAV: "v1.0.0"}); err != nil {
		t.Fatal(err)
	}

	cfg := DefaultConfig(base)
	cfg.GitHub.Mode = ProxyModeOff
	u, err := NewUpdater(cfg, ProxyModeOff)
	if err != nil {
		t.Fatalf("NewUpdater error: %v", err)
	}
	u.Probe = fakeVersionProbe{version: newTag}

	ctrl := &fakeServiceController{running: true}
	report, err := u.Apply(context.Background(), UpdateOptions{
		Components: []string{ComponentWebDAV},
		Force:      true,
	}, ctrl)
	if err != nil {
		t.Fatalf("Apply error: %v", err)
	}
	if !report.WebDAV.Updated {
		t.Errorf("WebDAV.Updated = false, want true: %+v", report.WebDAV)
	}
	if report.WebDAV.Remote != newTag {
		t.Errorf("WebDAV.Remote = %q, want %q", report.WebDAV.Remote, newTag)
	}
	if ctrl.stops != 1 || ctrl.starts != 1 {
		t.Errorf("service control calls = stop:%d start:%d, want 1/1", ctrl.stops, ctrl.starts)
	}

	got, err := os.ReadFile(oldExe)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != "NEW-WEBDAV-EXE" {
		t.Errorf("webdav.exe content = %q, want NEW-WEBDAV-EXE", got)
	}
	if _, err := os.Stat(oldExe + ".old"); !os.IsNotExist(err) {
		t.Errorf("backup file should be removed, stat error: %v", err)
	}
	versions, err := readLocalVersions(filepath.Join(base, "versions.json"))
	if err != nil {
		t.Fatal(err)
	}
	if versions.WebDAV != newTag {
		t.Errorf("versions.json webdav = %q, want %q", versions.WebDAV, newTag)
	}
}

func TestUpdaterApplySkipsWhenUpToDate(t *testing.T) {
	const newTag = "v9.9.9"
	zipBytes, checksum := webdavFixtureZip(t, "NEW-WEBDAV-EXE")
	server := newFakeGitHubServer(t, newTag, "windows-amd64-webdav.zip", zipBytes, checksum)
	defer server.Close()

	oldBase := githubAPIBase
	githubAPIBase = server.URL
	defer func() { githubAPIBase = oldBase }()

	base := t.TempDir()
	oldExe := filepath.Join(base, "webdav.exe")
	if err := os.WriteFile(oldExe, []byte("OLD-WEBDAV-EXE"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := writeLocalVersions(filepath.Join(base, "versions.json"), LocalVersions{WebDAV: newTag}); err != nil {
		t.Fatal(err)
	}

	cfg := DefaultConfig(base)
	cfg.GitHub.Mode = ProxyModeOff
	u, err := NewUpdater(cfg, ProxyModeOff)
	if err != nil {
		t.Fatal(err)
	}
	u.Probe = fakeVersionProbe{version: newTag}

	ctrl := &fakeServiceController{running: true}
	report, err := u.Apply(context.Background(), UpdateOptions{
		Components: []string{ComponentWebDAV},
	}, ctrl)
	if err != nil {
		t.Fatalf("Apply error: %v", err)
	}
	if !report.WebDAV.Skipped {
		t.Errorf("WebDAV.Skipped = false, want true: %+v", report.WebDAV)
	}
	if ctrl.stops != 0 || ctrl.starts != 0 {
		t.Errorf("service control calls = stop:%d start:%d, want 0/0", ctrl.stops, ctrl.starts)
	}
	got, err := os.ReadFile(oldExe)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != "OLD-WEBDAV-EXE" {
		t.Errorf("webdav.exe content changed: %q", got)
	}
}

func TestUpdaterApplyDoesNotRestartWhenServiceWasStopped(t *testing.T) {
	const newTag = "v9.9.9"
	zipBytes, checksum := webdavFixtureZip(t, "NEW-WEBDAV-EXE")
	server := newFakeGitHubServer(t, newTag, "windows-amd64-webdav.zip", zipBytes, checksum)
	defer server.Close()

	oldBase := githubAPIBase
	githubAPIBase = server.URL
	defer func() { githubAPIBase = oldBase }()

	base := t.TempDir()
	if err := os.WriteFile(filepath.Join(base, "webdav.exe"), []byte("OLD-WEBDAV-EXE"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := writeLocalVersions(filepath.Join(base, "versions.json"), LocalVersions{WebDAV: "v1.0.0"}); err != nil {
		t.Fatal(err)
	}

	cfg := DefaultConfig(base)
	cfg.GitHub.Mode = ProxyModeOff
	u, err := NewUpdater(cfg, ProxyModeOff)
	if err != nil {
		t.Fatal(err)
	}
	u.Probe = fakeVersionProbe{version: newTag}

	ctrl := &fakeServiceController{running: false}
	if _, err := u.Apply(context.Background(), UpdateOptions{
		Components: []string{ComponentWebDAV},
		Force:      true,
	}, ctrl); err != nil {
		t.Fatalf("Apply error: %v", err)
	}
	if ctrl.stops != 0 || ctrl.starts != 0 {
		t.Errorf("service control calls = stop:%d start:%d, want 0/0", ctrl.stops, ctrl.starts)
	}
}

func TestUpdaterApplyBootstrapsMissingBinary(t *testing.T) {
	const newTag = "v9.9.9"
	zipBytes, checksum := webdavFixtureZip(t, "NEW-WEBDAV-EXE")
	server := newFakeGitHubServer(t, newTag, "windows-amd64-webdav.zip", zipBytes, checksum)
	defer server.Close()

	oldBase := githubAPIBase
	githubAPIBase = server.URL
	defer func() { githubAPIBase = oldBase }()

	base := t.TempDir() // no webdav.exe and no versions.json yet
	cfg := DefaultConfig(base)
	cfg.GitHub.Mode = ProxyModeOff
	u, err := NewUpdater(cfg, ProxyModeOff)
	if err != nil {
		t.Fatal(err)
	}
	u.Probe = fakeVersionProbe{version: newTag}

	report, err := u.Apply(context.Background(), UpdateOptions{
		Components: []string{ComponentWebDAV},
		Force:      true,
	}, &fakeServiceController{running: false})
	if err != nil {
		t.Fatalf("Apply error: %v", err)
	}
	if !report.WebDAV.Updated {
		t.Errorf("WebDAV.Updated = false, want true: %+v", report.WebDAV)
	}
	got, err := os.ReadFile(filepath.Join(base, "webdav.exe"))
	if err != nil {
		t.Fatalf("webdav.exe not installed: %v", err)
	}
	if string(got) != "NEW-WEBDAV-EXE" {
		t.Errorf("webdav.exe content = %q, want NEW-WEBDAV-EXE", got)
	}
}

func newFakeGitHubServer(t *testing.T, tag, assetName string, zipBytes []byte, checksum string) *httptest.Server {
	t.Helper()
	mux := http.NewServeMux()
	var server *httptest.Server
	mux.HandleFunc("/repos/hacdias/webdav/releases/latest", func(w http.ResponseWriter, r *http.Request) {
		base := "http://example.invalid"
		if server != nil {
			base = server.URL
		}
		rel := Release{
			TagName: tag,
			Assets: []Asset{
				{Name: assetName, Size: int64(len(zipBytes)), BrowserDownloadURL: base + "/releases/download/" + tag + "/" + assetName},
				{Name: "webdav_9.9.9_checksums.txt", BrowserDownloadURL: base + "/releases/download/" + tag + "/checksums.txt"},
			},
		}
		_ = json.NewEncoder(w).Encode(rel)
	})
	mux.HandleFunc("/releases/download/", func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/releases/download/" + tag + "/" + assetName:
			w.Header().Set("Content-Type", "application/zip")
			_, _ = w.Write(zipBytes)
		case "/releases/download/" + tag + "/checksums.txt":
			_, _ = fmt.Fprintf(w, "%s  %s\n", checksum, assetName)
		default:
			http.NotFound(w, r)
		}
	})
	server = httptest.NewServer(mux)
	return server
}

func webdavFixtureZip(t *testing.T, exeContent string) ([]byte, string) {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	w, err := zw.Create("webdav.exe")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.Write([]byte(exeContent)); err != nil {
		t.Fatal(err)
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(buf.Bytes())
	return buf.Bytes(), hex.EncodeToString(sum[:])
}
