package manager

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/Higanoneko/webdav-service-shell/internal/version"
)

const (
	// ProxyModeOff uses GitHub URLs directly.
	ProxyModeOff = "off"
	// ProxyModeAuto tries direct URLs first, then each configured proxy.
	ProxyModeAuto = "auto"

	maxBodyBytes = 32 << 20
)

// githubAPIBase is a variable so tests can point the client at a local
// server.
var githubAPIBase = "https://api.github.com"

// GitHubClient fetches releases and assets from GitHub. Download failures
// fall through the candidate URL list (direct + proxies), so a blocked or
// slow GitHub connection does not stop an update.
type GitHubClient struct {
	HTTPClient *http.Client
	Mode       string
	Proxies    []string
}

// Release is the subset of the GitHub releases API response we use.
type Release struct {
	TagName string  `json:"tag_name"`
	Assets  []Asset `json:"assets"`
}

// Asset is one downloadable release asset.
type Asset struct {
	Name               string `json:"name"`
	Size               int64  `json:"size"`
	BrowserDownloadURL string `json:"browser_download_url"`
}

// candidateURLs returns the ordered list of URLs to try for raw: the direct
// URL first in auto mode, then one URL per configured proxy.
func (g *GitHubClient) candidateURLs(raw string) []string {
	switch g.Mode {
	case ProxyModeOff:
		return []string{raw}
	case ProxyModeAuto:
		out := []string{raw}
		for _, p := range g.Proxies {
			out = append(out, joinProxy(p, raw))
		}
		return out
	default:
		return []string{joinProxy(g.Mode, raw)}
	}
}

// joinProxy prefixes a GitHub URL with a proxy base such as
// "https://gh-proxy.com/".
func joinProxy(prefix, raw string) string {
	prefix = strings.TrimRight(prefix, "/")
	if prefix == "" {
		return raw
	}
	return prefix + "/" + strings.TrimLeft(raw, "/")
}

// LatestRelease fetches the newest release for owner/repo.
func (g *GitHubClient) LatestRelease(ctx context.Context, repo string) (Release, error) {
	return g.release(ctx, githubAPIBase+"/repos/"+repo+"/releases/latest")
}

// ReleaseByTag fetches a specific release tag for owner/repo.
func (g *GitHubClient) ReleaseByTag(ctx context.Context, repo, tag string) (Release, error) {
	return g.release(ctx, githubAPIBase+"/repos/"+repo+"/releases/tags/"+url.PathEscape(tag))
}

func (g *GitHubClient) release(ctx context.Context, rawURL string) (Release, error) {
	body, err := g.fetch(ctx, rawURL)
	if err != nil {
		return Release{}, err
	}
	var rel Release
	if err := json.Unmarshal(body, &rel); err != nil {
		return Release{}, fmt.Errorf("parse release JSON from %s: %w", rawURL, err)
	}
	if rel.TagName == "" {
		return Release{}, fmt.Errorf("release response from %s has no tag_name", rawURL)
	}
	return rel, nil
}

// fetch reads a small payload (API responses, checksum files) through the
// candidate URL list.
func (g *GitHubClient) fetch(ctx context.Context, rawURL string) ([]byte, error) {
	urls := g.candidateURLs(rawURL)
	var lastErr error
	for _, u := range urls {
		body, err := g.fetchOnce(ctx, u)
		if err == nil {
			return body, nil
		}
		lastErr = err
	}
	return nil, fmt.Errorf("all %d GitHub endpoints failed: %w", len(urls), lastErr)
}

func (g *GitHubClient) fetchOnce(ctx context.Context, rawURL string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "WebDAV-Service-Manager/"+version.Version)
	resp, err := g.http().Do(req)
	if err != nil {
		return nil, fmt.Errorf("GET %s: %w", rawURL, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("GET %s: %s", rawURL, resp.Status)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxBodyBytes))
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", rawURL, err)
	}
	return body, nil
}

// Download streams an asset into dest through the candidate URL list and
// returns the number of bytes written. A failed candidate is removed before
// the next one is tried.
func (g *GitHubClient) Download(ctx context.Context, rawURL, dest string) (int64, error) {
	urls := g.candidateURLs(rawURL)
	var lastErr error
	for _, u := range urls {
		n, err := g.downloadOnce(ctx, u, dest)
		if err == nil {
			return n, nil
		}
		_ = os.Remove(dest)
		lastErr = err
	}
	return 0, fmt.Errorf("all %d GitHub endpoints failed: %w", len(urls), lastErr)
}

func (g *GitHubClient) downloadOnce(ctx context.Context, rawURL, dest string) (int64, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return 0, err
	}
	req.Header.Set("User-Agent", "WebDAV-Service-Manager/"+version.Version)
	resp, err := g.http().Do(req)
	if err != nil {
		return 0, fmt.Errorf("GET %s: %w", rawURL, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return 0, fmt.Errorf("GET %s: %s", rawURL, resp.Status)
	}
	f, err := os.Create(dest)
	if err != nil {
		return 0, fmt.Errorf("create %s: %w", dest, err)
	}
	n, copyErr := io.Copy(f, resp.Body)
	closeErr := f.Close()
	if copyErr != nil {
		return n, fmt.Errorf("download %s: %w", rawURL, copyErr)
	}
	if closeErr != nil {
		return n, fmt.Errorf("close %s: %w", dest, closeErr)
	}
	return n, nil
}

func (g *GitHubClient) http() *http.Client {
	if g.HTTPClient != nil {
		return g.HTTPClient
	}
	return &http.Client{Timeout: 2 * time.Minute}
}

// SelectAsset picks a release asset: the configured exact name first, or the
// first zip whose name contains GOOS and GOARCH.
func SelectAsset(rel Release, wantName, goos, goarch string) (Asset, error) {
	if wantName != "" {
		for _, a := range rel.Assets {
			if strings.EqualFold(a.Name, wantName) {
				return a, nil
			}
		}
		return Asset{}, fmt.Errorf("release %s has no asset %q", rel.TagName, wantName)
	}
	wantOS, wantArch := goos, goarch
	if wantOS == "" {
		wantOS = runtime.GOOS
	}
	if wantArch == "" {
		wantArch = runtime.GOARCH
	}
	var best *Asset
	for i := range rel.Assets {
		a := &rel.Assets[i]
		n := strings.ToLower(a.Name)
		if strings.Contains(n, wantOS) && strings.Contains(n, wantArch) && strings.HasSuffix(n, ".zip") {
			if best == nil || a.Size > best.Size {
				best = a
			}
		}
	}
	if best == nil {
		return Asset{}, fmt.Errorf("release %s has no %s-%s zip asset", rel.TagName, wantOS, wantArch)
	}
	return *best, nil
}

// SelectChecksumAsset finds the release asset containing sha256 sums.
func SelectChecksumAsset(rel Release) (Asset, error) {
	for _, a := range rel.Assets {
		if strings.Contains(strings.ToLower(a.Name), "checksum") {
			return a, nil
		}
	}
	return Asset{}, fmt.Errorf("release %s has no checksum asset", rel.TagName)
}

// ChecksumFor parses standard "sha256  filename" checksum lines (optional
// binary marker "*" before the name) and returns the hash for assetName.
func ChecksumFor(content, assetName string) (string, error) {
	want := filepath.Base(assetName)
	for _, line := range strings.Split(content, "\n") {
		fields := strings.Fields(line)
		if len(fields) < 2 {
			continue
		}
		hash := strings.ToLower(fields[0])
		name := fields[1]
		if name == "*" && len(fields) >= 3 {
			name = fields[2]
		} else {
			name = strings.TrimPrefix(name, "*")
		}
		if strings.EqualFold(name, assetName) || strings.EqualFold(filepath.Base(name), want) {
			return hash, nil
		}
	}
	return "", fmt.Errorf("no checksum found for %s", assetName)
}
