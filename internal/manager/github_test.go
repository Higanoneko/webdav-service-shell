package manager

import (
	"reflect"
	"testing"
)

func TestCandidateURLs(t *testing.T) {
	const raw = "https://github.com/hacdias/webdav/releases/download/v5.14.2/windows-amd64-webdav.zip"

	t.Run("off", func(t *testing.T) {
		g := &GitHubClient{Mode: ProxyModeOff}
		got := g.candidateURLs(raw)
		want := []string{raw}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("candidateURLs(off) = %v, want %v", got, want)
		}
	})

	t.Run("single proxy URL", func(t *testing.T) {
		g := &GitHubClient{Mode: "https://gh-proxy.com/"}
		got := g.candidateURLs(raw)
		want := []string{"https://gh-proxy.com/" + raw}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("candidateURLs(url) = %v, want %v", got, want)
		}
	})

	t.Run("auto tries direct then proxies", func(t *testing.T) {
		g := &GitHubClient{
			Mode: ProxyModeAuto,
			Proxies: []string{
				"https://gh-proxy.com/",
				"https://ghfast.top/",
			},
		}
		got := g.candidateURLs(raw)
		want := []string{
			raw,
			"https://gh-proxy.com/" + raw,
			"https://ghfast.top/" + raw,
		}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("candidateURLs(auto) = %v, want %v", got, want)
		}
	})

	t.Run("proxy prefix trailing slash is normalized", func(t *testing.T) {
		g := &GitHubClient{Mode: "https://gh-proxy.com"}
		got := g.candidateURLs(raw)
		want := []string{"https://gh-proxy.com/" + raw}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("candidateURLs(normalized) = %v, want %v", got, want)
		}
	})
}

func TestSelectAsset(t *testing.T) {
	rel := Release{
		TagName: "v5.14.2",
		Assets: []Asset{
			{Name: "linux-amd64-webdav.tar.gz", Size: 100},
			{Name: "windows-amd64-webdav.zip", Size: 200},
			{Name: "windows-386-webdav.zip", Size: 150},
			{Name: "webdav_5.14.2_checksums.txt", Size: 10},
		},
	}

	t.Run("exact configured name wins", func(t *testing.T) {
		got, err := SelectAsset(rel, "windows-amd64-webdav.zip", "windows", "amd64")
		if err != nil {
			t.Fatalf("SelectAsset error: %v", err)
		}
		if got.Name != "windows-amd64-webdav.zip" {
			t.Errorf("SelectAsset = %q, want windows-amd64-webdav.zip", got.Name)
		}
	})

	t.Run("exact match is case-insensitive", func(t *testing.T) {
		got, err := SelectAsset(rel, "Windows-AMD64-WebDAV.ZIP", "windows", "amd64")
		if err != nil {
			t.Fatalf("SelectAsset error: %v", err)
		}
		if got.Name != "windows-amd64-webdav.zip" {
			t.Errorf("SelectAsset = %q, want windows-amd64-webdav.zip", got.Name)
		}
	})

	t.Run("auto detection prefers matching zip", func(t *testing.T) {
		got, err := SelectAsset(rel, "", "windows", "amd64")
		if err != nil {
			t.Fatalf("SelectAsset error: %v", err)
		}
		if got.Name != "windows-amd64-webdav.zip" {
			t.Errorf("SelectAsset = %q, want windows-amd64-webdav.zip", got.Name)
		}
	})

	t.Run("missing configured asset errors", func(t *testing.T) {
		if _, err := SelectAsset(rel, "windows-riscv-webdav.zip", "windows", "riscv64"); err == nil {
			t.Error("SelectAsset succeeded, want error")
		}
	})

	t.Run("no matching asset errors", func(t *testing.T) {
		if _, err := SelectAsset(rel, "", "darwin", "arm64"); err == nil {
			t.Error("SelectAsset succeeded, want error")
		}
	})
}

func TestSelectChecksumAsset(t *testing.T) {
	rel := Release{
		TagName: "v5.14.2",
		Assets: []Asset{
			{Name: "windows-amd64-webdav.zip"},
			{Name: "webdav_5.14.2_checksums.txt"},
		},
	}
	got, err := SelectChecksumAsset(rel)
	if err != nil {
		t.Fatalf("SelectChecksumAsset error: %v", err)
	}
	if got.Name != "webdav_5.14.2_checksums.txt" {
		t.Errorf("SelectChecksumAsset = %q, want checksums asset", got.Name)
	}

	noSum := Release{TagName: "v1.0.0", Assets: []Asset{{Name: "windows-amd64-webdav.zip"}}}
	if _, err := SelectChecksumAsset(noSum); err == nil {
		t.Error("SelectChecksumAsset succeeded without checksum asset, want error")
	}
}

func TestChecksumFor(t *testing.T) {
	content := `f8c0f989a491861775025d125d0a02861b72a0a5e1d841cdbaa98d1f42415c0e  darwin-amd64-webdav.tar.gz
ed945166c5f2867e1761402e9a3693611820a554a579ad2d7cd8a796d3b37052  windows-amd64-webdav.zip
deadbeefdeadbeefdeadbeefdeadbeefdeadbeefdeadbeefdeadbeefdeadbeef * windows-386-webdav.zip
`
	got, err := ChecksumFor(content, "windows-amd64-webdav.zip")
	if err != nil {
		t.Fatalf("ChecksumFor error: %v", err)
	}
	want := "ed945166c5f2867e1761402e9a3693611820a554a579ad2d7cd8a796d3b37052"
	if got != want {
		t.Errorf("ChecksumFor = %q, want %q", got, want)
	}

	got, err = ChecksumFor(content, "windows-386-webdav.zip")
	if err != nil {
		t.Fatalf("ChecksumFor(star entry) error: %v", err)
	}
	if got != "deadbeefdeadbeefdeadbeefdeadbeefdeadbeefdeadbeefdeadbeefdeadbeef" {
		t.Errorf("ChecksumFor(star entry) = %q", got)
	}

	if _, err := ChecksumFor(content, "missing.zip"); err == nil {
		t.Error("ChecksumFor succeeded for missing asset, want error")
	}
}
