//nolint:testpackage // Testing internal functions
package upgrade

import (
	"archive/tar"
	"compress/gzip"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/google/go-github/v69/github"
	"github.com/hashload/boss/internal/version"
)

// roundTripperFunc adapts a function to http.RoundTripper.
type roundTripperFunc func(*http.Request) (*http.Response, error)

// RoundTrip implements http.RoundTripper.
func (f roundTripperFunc) RoundTrip(req *http.Request) (*http.Response, error) {
	return f(req)
}

// redirectGitHubAPI rewrites requests to api.github.com to the given test
// server. getBossReleases builds its client with github.NewClient(nil),
// which ends up using http.DefaultTransport, so swapping it is the only
// seam available without touching production code.
//
//nolint:reassign // the swap is scoped to the test and restored in t.Cleanup.
func redirectGitHubAPI(t *testing.T, srv *httptest.Server) {
	t.Helper()

	old := http.DefaultTransport
	http.DefaultTransport = roundTripperFunc(func(req *http.Request) (*http.Response, error) {
		if req.URL.Host == "api.github.com" {
			clone := req.Clone(req.Context())
			target, err := url.Parse(srv.URL)
			if err != nil {
				return nil, err
			}
			clone.URL.Scheme = target.Scheme
			clone.URL.Host = target.Host
			return old.RoundTrip(clone)
		}
		return old.RoundTrip(req)
	})
	t.Cleanup(func() { http.DefaultTransport = old })
}

// releasesServer serves the given pages of releases as the GitHub API
// would, honouring the ?page= query param and emitting a Link header with
// rel="next" while more pages remain.
func releasesServer(t *testing.T, pages [][]*github.RepositoryRelease) *httptest.Server {
	t.Helper()

	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		page := 1
		if p := r.URL.Query().Get("page"); p != "" {
			if n, err := strconv.Atoi(p); err == nil && n > 0 {
				page = n
			}
		}
		if page < 1 || page > len(pages) {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		if page < len(pages) {
			next := fmt.Sprintf("<%s%s?page=%d&per_page=20>; rel=\"next\"", srv.URL, r.URL.Path, page+1)
			w.Header().Set("Link", next)
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(pages[page-1])
	}))
	t.Cleanup(srv.Close)
	return srv
}

func strPtr(s string) *string { return &s }

func boolPtr(b bool) *bool { return &b }

func intPtr(n int) *int { return &n }

func makeRelease(tag string, assets ...*github.ReleaseAsset) *github.RepositoryRelease {
	return &github.RepositoryRelease{
		TagName:    strPtr(tag),
		Prerelease: boolPtr(false),
		Assets:     assets,
	}
}

func makeAsset(name, downloadURL string, size int) *github.ReleaseAsset {
	return &github.ReleaseAsset{
		Name:               strPtr(name),
		BrowserDownloadURL: strPtr(downloadURL),
		Size:               intPtr(size),
	}
}

// TestGetBossReleases_SinglePage tests fetching a single page of releases.
func TestGetBossReleases_SinglePage(t *testing.T) {
	srv := releasesServer(t, [][]*github.RepositoryRelease{
		{makeRelease("v1.0.0"), makeRelease("v2.0.0")},
	})
	redirectGitHubAPI(t, srv)

	releases, err := getBossReleases()
	if err != nil {
		t.Fatalf("getBossReleases() error: %v", err)
	}
	if len(releases) != 2 {
		t.Errorf("getBossReleases() returned %d releases, want 2", len(releases))
	}
}

// TestGetBossReleases_Pagination tests fetching multiple pages of releases.
func TestGetBossReleases_Pagination(t *testing.T) {
	srv := releasesServer(t, [][]*github.RepositoryRelease{
		{makeRelease("v1.0.0"), makeRelease("v2.0.0")},
		{makeRelease("v3.0.0")},
	})
	redirectGitHubAPI(t, srv)

	releases, err := getBossReleases()
	if err != nil {
		t.Fatalf("getBossReleases() error: %v", err)
	}
	if len(releases) != 3 {
		t.Errorf("getBossReleases() returned %d releases, want 3", len(releases))
	}
	if got := releases[2].GetTagName(); got != "v3.0.0" {
		t.Errorf("getBossReleases() last release tag = %q, want %q", got, "v3.0.0")
	}
}

// TestGetBossReleases_ServerError tests the error path when GitHub fails.
func TestGetBossReleases_ServerError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	}))
	t.Cleanup(srv.Close)
	redirectGitHubAPI(t, srv)

	_, err := getBossReleases()
	if err == nil {
		t.Error("getBossReleases() should return error on server failure")
	} else if !strings.Contains(err.Error(), "failed to get releases") {
		t.Errorf("getBossReleases() error = %v, want it to mention getting releases", err)
	}
}

// TestDownloadAsset_SuccessChunk3 tests downloading an asset from a fake server.
// (Renamed during the rebase onto main ea894a9: main merged the #351 fix,
// whose github_fix351_test.go defines its own TestDownloadAsset_Success
// covering the same happy path; both tests are kept.)
func TestDownloadAsset_SuccessChunk3(t *testing.T) {
	payload := []byte("fake boss binary")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write(payload)
	}))
	t.Cleanup(srv.Close)

	asset := makeAsset("boss_Linux_x86_64.tar.gz", srv.URL+"/boss.tar.gz", len(payload))

	file, err := downloadAsset(asset)
	if err != nil {
		t.Fatalf("downloadAsset() error: %v", err)
	}
	defer func() { _ = file.Close() }()
	defer func() { _ = os.Remove(file.Name()) }()

	if _, err = file.Seek(0, io.SeekStart); err != nil {
		t.Fatalf("downloadAsset() file seek error: %v", err)
	}
	content, err := io.ReadAll(file)
	if err != nil {
		t.Fatalf("downloadAsset() file read error: %v", err)
	}
	if string(content) != string(payload) {
		t.Errorf("downloadAsset() content = %q, want %q", content, payload)
	}
}

// TestDownloadAsset_BadURL tests the error path for an invalid asset URL.
func TestDownloadAsset_BadURL(t *testing.T) {
	asset := makeAsset("boss.tar.gz", "http://\x7f.invalid", 0)

	_, err := downloadAsset(asset)
	if err == nil {
		t.Error("downloadAsset() should return error for an invalid URL")
	} else if !strings.Contains(err.Error(), "failed to create request") {
		t.Errorf("downloadAsset() error = %v, want it to mention creating the request", err)
	}
}

// TestDownloadAsset_ServerDown tests the error path when the server is gone.
func TestDownloadAsset_ServerDown(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("x"))
	}))
	downloadURL := srv.URL + "/boss.tar.gz"
	srv.Close()

	asset := makeAsset("boss.tar.gz", downloadURL, 1)

	_, err := downloadAsset(asset)
	if err == nil {
		t.Error("downloadAsset() should return error when the server is down")
	} else if !strings.Contains(err.Error(), "failed to download asset") {
		t.Errorf("downloadAsset() error = %v, want it to mention downloading the asset", err)
	}
}

// TestDownloadAsset_ShortBody tests the error path when the body is truncated.
func TestDownloadAsset_ShortBody(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Length", "100")
		_, _ = w.Write([]byte("short body"))
	}))
	t.Cleanup(srv.Close)

	asset := makeAsset("boss.tar.gz", srv.URL+"/boss.tar.gz", 100)

	_, err := downloadAsset(asset)
	if err == nil {
		t.Error("downloadAsset() should return error on a truncated body")
	} else if !strings.Contains(err.Error(), "failed to copy asset") {
		t.Errorf("downloadAsset() error = %v, want it to mention copying the asset", err)
	}
}

// TestDownloadAsset_TempDirError tests the error path when no temp file can
// be created (TMPDIR points at a regular file instead of a directory).
func TestDownloadAsset_TempDirError(t *testing.T) {
	payload := []byte("fake boss binary")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write(payload)
	}))
	t.Cleanup(srv.Close)

	notADir := filepath.Join(t.TempDir(), "not-a-dir")
	if err := os.WriteFile(notADir, []byte("x"), 0o600); err != nil {
		t.Fatalf("failed to create blocker file: %v", err)
	}
	t.Setenv("TMPDIR", notADir)

	asset := makeAsset("boss.tar.gz", srv.URL+"/boss.tar.gz", len(payload))

	_, err := downloadAsset(asset)
	if err == nil {
		t.Error("downloadAsset() should return error when the temp file cannot be created")
	} else if !strings.Contains(err.Error(), "failed to create temp file") {
		t.Errorf("downloadAsset() error = %v, want it to mention creating the temp file", err)
	}
}

// TestBossUpgrade_ReleasesError tests the error path when releases fail.
func TestBossUpgrade_ReleasesError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	}))
	t.Cleanup(srv.Close)
	redirectGitHubAPI(t, srv)

	err := BossUpgrade(false)
	if err == nil {
		t.Error("BossUpgrade() should return error when releases cannot be fetched")
	} else if !strings.Contains(err.Error(), "failed to get boss releases") {
		t.Errorf("BossUpgrade() error = %v, want it to mention getting boss releases", err)
	}
}

// TestBossUpgrade_NoReleases tests the error path when no releases exist.
func TestBossUpgrade_NoReleases(t *testing.T) {
	srv := releasesServer(t, [][]*github.RepositoryRelease{{}})
	redirectGitHubAPI(t, srv)

	err := BossUpgrade(false)
	if err == nil {
		t.Error("BossUpgrade() should return error when no releases exist")
	} else if !strings.Contains(err.Error(), "failed to find latest boss release") {
		t.Errorf("BossUpgrade() error = %v, want it to mention finding the latest release", err)
	}
}

// TestBossUpgrade_NoAsset tests the error path when the release has no asset.
func TestBossUpgrade_NoAsset(t *testing.T) {
	srv := releasesServer(t, [][]*github.RepositoryRelease{
		{makeRelease("v9.9.9")},
	})
	redirectGitHubAPI(t, srv)

	err := BossUpgrade(false)
	if err == nil {
		t.Error("BossUpgrade() should return error when the release has no asset")
	} else if !strings.Contains(err.Error(), "no asset found") {
		t.Errorf("BossUpgrade() error = %v, want it to mention the missing asset", err)
	}
}

// TestBossUpgrade_AlreadyUpToDate tests the early return when the latest
// release matches the running version, so nothing is downloaded.
func TestBossUpgrade_AlreadyUpToDate(t *testing.T) {
	current := version.Get().Version
	srv := releasesServer(t, [][]*github.RepositoryRelease{
		{makeRelease(current, makeAsset(getAssetName(), "http://example.invalid/boss.tar.gz", 1))},
	})
	redirectGitHubAPI(t, srv)

	if err := BossUpgrade(false); err != nil {
		t.Errorf("BossUpgrade() should return nil when already up to date: %v", err)
	}
}

// TestFindLatestRelease_InvalidTagSkipped tests that releases with an
// invalid semver tag are skipped instead of selected.
func TestFindLatestRelease_InvalidTagSkipped(t *testing.T) {
	releases := []*github.RepositoryRelease{
		makeRelease("not-a-version"),
		makeRelease("v1.2.3"),
	}

	release, err := findLatestRelease(releases, false)
	if err != nil {
		t.Fatalf("findLatestRelease() error: %v", err)
	}
	if got := release.GetTagName(); got != "v1.2.3" {
		t.Errorf("findLatestRelease() returned %q, want %q", got, "v1.2.3")
	}
}

// TestFindAsset_Found tests the success path when the asset exists.
func TestFindAsset_Found(t *testing.T) {
	want := getAssetName()
	release := makeRelease("v1.0.0", makeAsset(want, "http://example.invalid/boss.tar.gz", 1))

	asset, err := findAsset(release)
	if err != nil {
		t.Fatalf("findAsset() error: %v", err)
	}
	if got := asset.GetName(); got != want {
		t.Errorf("findAsset() returned asset %q, want %q", got, want)
	}
}

// TestGetAssetFromFile_Targz tests the tar.gz dispatch of getAssetFromFile.
func TestGetAssetFromFile_Targz(t *testing.T) {
	expectedContent := []byte("test content")

	tarPath := filepath.Join(t.TempDir(), "boss.tar.gz")
	tarFile, err := os.Create(tarPath)
	if err != nil {
		t.Fatalf("failed to create tar.gz file: %v", err)
	}
	gzipWriter := gzip.NewWriter(tarFile)
	tarWriter := tar.NewWriter(gzipWriter)
	if err = tarWriter.WriteHeader(&tar.Header{
		Name: binaryName(),
		Mode: 0o755,
		Size: int64(len(expectedContent)),
	}); err != nil {
		t.Fatalf("failed to write tar header: %v", err)
	}
	if _, err = tarWriter.Write(expectedContent); err != nil {
		t.Fatalf("failed to write to tar.gz: %v", err)
	}
	_ = tarWriter.Close()
	_ = gzipWriter.Close()
	_ = tarFile.Close()

	file, err := os.Open(tarPath)
	if err != nil {
		t.Fatalf("failed to open tar.gz: %v", err)
	}
	defer func() { _ = file.Close() }()

	content, err := getAssetFromFile(file, "boss_Linux_x86_64.tar.gz")
	if err != nil {
		t.Fatalf("getAssetFromFile() error: %v", err)
	}
	if string(content) != string(expectedContent) {
		t.Errorf("getAssetFromFile() content = %q, want %q", content, expectedContent)
	}
}

// TestReadFileFromTargz_AssetNotFound tests the error when a valid tar.gz
// does not contain the binary.
func TestReadFileFromTargz_AssetNotFound(t *testing.T) {
	tarPath := filepath.Join(t.TempDir(), "boss.tar.gz")
	tarFile, err := os.Create(tarPath)
	if err != nil {
		t.Fatalf("failed to create tar.gz file: %v", err)
	}
	gzipWriter := gzip.NewWriter(tarFile)
	tarWriter := tar.NewWriter(gzipWriter)
	if err = tarWriter.WriteHeader(&tar.Header{
		Name: "other-file.txt",
		Mode: 0o644,
		Size: 5,
	}); err != nil {
		t.Fatalf("failed to write tar header: %v", err)
	}
	if _, err = tarWriter.Write([]byte("other")); err != nil {
		t.Fatalf("failed to write to tar.gz: %v", err)
	}
	_ = tarWriter.Close()
	_ = gzipWriter.Close()
	_ = tarFile.Close()

	file, err := os.Open(tarPath)
	if err != nil {
		t.Fatalf("failed to open tar.gz: %v", err)
	}
	defer func() { _ = file.Close() }()

	_, err = readFileFromTargz(file, "boss_Linux_x86_64.tar.gz")
	if err == nil {
		t.Error("readFileFromTargz() should return error when the asset is not in the archive")
	} else if !strings.Contains(err.Error(), "failed to find asset") {
		t.Errorf("readFileFromTargz() error = %v, want it to mention the missing asset", err)
	}
}
