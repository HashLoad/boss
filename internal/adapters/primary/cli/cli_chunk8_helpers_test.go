//nolint:testpackage // exercises unexported command plumbing
package cli

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/hashload/boss/internal/adapters/secondary/filesystem"
	"github.com/hashload/boss/internal/adapters/secondary/repository"
	"github.com/hashload/boss/internal/core/services/packages"
	"github.com/hashload/boss/pkg/msg"
	"github.com/hashload/boss/pkg/pkgmanager"
	"github.com/pterm/pterm"
)

// Shared helpers for the chunk 8 (CLI handlers) coverage tests. The handlers
// under test read the real HOME/BOSS_HOME and the real working directory, so
// every test that touches them isolates itself with a temp HOME and t.Chdir.

// chunk8Home points HOME and BOSS_HOME at a fresh temp directory and returns it.
func chunk8Home(t *testing.T) string {
	t.Helper()

	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("BOSS_HOME", home)

	return home
}

// writePubPascalConfig stores a PubPascal config under home/.pubpascal.
func writePubPascalConfig(t *testing.T, home, token, baseURL string) {
	t.Helper()

	dir := filepath.Join(home, ".pubpascal")
	if err := os.MkdirAll(dir, 0o750); err != nil {
		t.Fatalf("mkdir .pubpascal: %v", err)
	}
	data, err := json.Marshal(PubPascalConfig{PortalBaseURL: baseURL, AuthToken: token})
	if err != nil {
		t.Fatalf("marshal config: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, "config.json"), data, 0o600); err != nil {
		t.Fatalf("write config: %v", err)
	}
}

// captureChunk8Stdout runs fn with os.Stdout redirected to a pipe and returns
// everything fn wrote there. msg output goes through pterm, which resolves
// its output once, so the pterm default output is redirected too. It also
// resets the global quiet mode afterwards: runWorkspaceStatusCommand turns
// it on for --json output and never turns it off, so without the reset every
// later test in the package would lose its msg output.
//
//nolint:reassign // the swaps are scoped to the test and restored below.
func captureChunk8Stdout(t *testing.T, fn func()) string {
	t.Helper()

	old := os.Stdout
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatalf("pipe: %v", err)
	}
	os.Stdout = w
	pterm.SetDefaultOutput(w)

	done := make(chan string, 1)
	go func() {
		var buf bytes.Buffer
		_, _ = io.Copy(&buf, r)
		done <- buf.String()
	}()

	fn()

	_ = w.Close()
	os.Stdout = old
	pterm.SetDefaultOutput(old)
	msg.SetQuietMode(false)
	// Read the buffered output before closing the read end: closing it
	// first discards whatever the pipe still holds.
	out := <-done
	_ = r.Close()

	return out
}

// setChunk8Pkgmanager wires a real package service (OS filesystem, current
// directory) into the pkgmanager singleton for the duration of the test.
func setChunk8Pkgmanager(t *testing.T) {
	t.Helper()

	fs := filesystem.NewOSFileSystem()
	svc := packages.NewPackageService(
		repository.NewFilePackageRepository(fs),
		repository.NewFileLockRepository(fs),
	)
	pkgmanager.SetInstance(svc)
	t.Cleanup(func() { pkgmanager.SetInstance(nil) })
}

// chunk8RoundTripperFunc adapts a function to http.RoundTripper.
type chunk8RoundTripperFunc func(*http.Request) (*http.Response, error)

func (f chunk8RoundTripperFunc) RoundTrip(req *http.Request) (*http.Response, error) {
	return f(req)
}

// redirectGitHubAPI rewrites requests for api.github.com to srv, so
// BossUpgrade can be exercised without the network (same pattern as the
// chunk 3 upgrade tests).
//
//nolint:reassign // the swap is scoped to the test and restored in t.Cleanup.
func redirectGitHubAPI(t *testing.T, srv *httptest.Server) {
	t.Helper()

	old := http.DefaultTransport
	http.DefaultTransport = chunk8RoundTripperFunc(func(req *http.Request) (*http.Response, error) {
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

// chunk8ReleasesServer serves a single release page as the GitHub API would.
func chunk8ReleasesServer(t *testing.T, tag string) *httptest.Server {
	t.Helper()

	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`[{"tag_name":` + strconv.Quote(tag) + `,"prerelease":false,` +
			`"assets":[{"name":"boss_Linux_x86_64.tar.gz",` +
			`"browser_download_url":"http://example.invalid/boss.tar.gz","size":1}]}]`))
	}))
}

// chunk8ManifestServer serves the portal manifest and resolve endpoints for
// one workspace manifest. A resolve request answers with the manifest's
// workspace id.
func chunk8ManifestServer(t *testing.T, manifest WorkspaceManifest) *httptest.Server {
	t.Helper()

	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if strings.HasPrefix(r.URL.Path, "/api/workspaces/resolve") {
			_, _ = w.Write([]byte(`{"id":` + strconv.Quote(manifest.Workspace.ID) +
				`,"name":` + strconv.Quote(manifest.Workspace.Name) + `}`))
			return
		}
		data, err := json.Marshal(manifest)
		if err != nil {
			t.Errorf("marshal manifest: %v", err)
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		_, _ = w.Write(data)
	}))
}

// chunk8WorkspaceID is the workspace UUID every chunk-8 manifest uses.
const chunk8WorkspaceID = "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa"

// chunk8Manifest builds a manifest with one root repo and the given extra repos.
func chunk8Manifest(rootURL string, extras ...ManifestRepo) WorkspaceManifest {
	repos := append([]ManifestRepo{{
		NodeID:   "11111111-1111-4111-8111-111111111111",
		Name:     "acme/janus",
		Slug:     "janus",
		CloneURL: rootURL,
		IsRoot:   true,
		Writable: true,
	}}, extras...)

	return WorkspaceManifest{
		Workspace: WorkspaceInfo{ID: chunk8WorkspaceID, Name: "ws", Description: "test workspace"},
		Repos:     repos,
	}
}

// chunk8BareRemote creates a bare repository seeded with one commit on main
// and returns its path plus the seed working copy.
func chunk8BareRemote(t *testing.T, root string) (string, string) {
	t.Helper()
	requireGit(t)

	origin := filepath.Join(root, "origin.git")
	if err := os.MkdirAll(origin, 0o750); err != nil {
		t.Fatalf("mkdir origin: %v", err)
	}
	runGit(t, origin, "-c", "init.defaultBranch="+testMainBranch, "init", "--bare")

	seed := filepath.Join(root, "seed")
	initRepo(t, seed)
	runGit(t, seed, "remote", "add", "origin", origin)
	runGit(t, seed, "push", "-u", "origin", testMainBranch)

	return origin, seed
}

// chunk8FakeBoss installs an executable "boss" shell script that exits with
// the given code, and prepends its directory to PATH.
func chunk8FakeBoss(t *testing.T, exitCode int) {
	t.Helper()

	dir := t.TempDir()
	script := "#!/bin/sh\nexit " + strconv.Itoa(exitCode) + "\n"
	if err := os.WriteFile(filepath.Join(dir, "boss"), []byte(script), 0o750); err != nil {
		t.Fatalf("write fake boss: %v", err)
	}
	t.Setenv("PATH", dir+":"+os.Getenv("PATH"))
}
