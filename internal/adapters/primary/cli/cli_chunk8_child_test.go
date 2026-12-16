//nolint:testpackage // exercises unexported command plumbing
package cli

import (
	"bytes"
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

// The scenarios in this file exercise the paths that end in msg.Die or
// os.Exit, which cannot run in-process: they would kill the test binary.
// Each scenario runs in a child copy of the test binary (chunk-6 pattern):
// the parent spawns os.Args[0] with -test.run ^TestCliChunk8Child$ and a
// BOSS_CHUNK8_SCENARIO environment variable, then asserts the exit code and
// the message on the combined output.
//
// Coverage note: when the parent runs under `go test -coverprofile`, the
// child processes do not contribute to the profile (only a -test.gocoverdir
// run merges them); the scenarios still validate the behavior.

// TestCliChunk8Child is the child-process dispatcher. It only runs when the
// BOSS_CHUNK8_SCENARIO environment variable names a scenario.
func TestCliChunk8Child(t *testing.T) {
	scenario := os.Getenv("BOSS_CHUNK8_SCENARIO")
	if scenario == "" {
		t.Skip("only runs as a child process with BOSS_CHUNK8_SCENARIO set")
	}

	// Every scenario is expected to die (exit 1) or to succeed (exit 0).
	// If a dying scenario returns, it did not die: exit 2 so the parent can
	// tell it apart from the expected exit 1.
	if fn, ok := chunk8ChildDieScenarios[scenario]; ok {
		fn(t)
		os.Exit(2)
	}
	if fn, ok := chunk8ChildOKScenarios[scenario]; ok {
		fn(t)
		return
	}
	t.Fatalf("unknown chunk-8 child scenario %q", scenario)
}

// chunk8ChildDieScenarios maps each scenario that must end in msg.Die or
// os.Exit to its function. chunk8ChildOKScenarios holds the success paths.
//
//nolint:gochecknoglobals // test-only dispatch tables, never mutated after init.
var chunk8ChildDieScenarios = map[string]func(t *testing.T){
	"clone-no-token":           chunk8ChildCloneNoToken,
	"clone-corrupt-config":     chunk8ChildCloneCorruptConfig,
	"clone-no-root":            chunk8ChildCloneNoRoot,
	"clone-fail":               chunk8ChildCloneFail,
	"resolve-error":            chunk8ChildResolveError,
	"resolve-no-id":            chunk8ChildResolveNoID,
	"manifest-error":           chunk8ChildManifestError,
	"manifest-bad-json":        chunk8ChildManifestBadJSON,
	"sbom-bad-format":          func(t *testing.T) { runPkgSbom("x.dproj", "spdxx", t.TempDir()) },
	"sbom-no-dproj":            func(t *testing.T) { runPkgSbom("", "cyclonedx", t.TempDir()) },
	"sbom-no-boss-json":        chunk8ChildSbomNoBossJSON,
	"sbom-bad-boss-json":       chunk8ChildSbomBadBossJSON,
	"spec-empty-id":            func(_ *testing.T) { runPkgSpec("", "1.0.0") },
	"portal-login-empty-token": func(_ *testing.T) { runPortalLogin("") },
	"list-no-token":            func(t *testing.T) { runWorkspaceList(t.Context(), false) },
	"list-portal-error":        chunk8ChildListPortalError,
	"list-bad-json":            chunk8ChildListBadJSON,
	"search-portal-error":      chunk8ChildSearchPortalError,
	"search-bad-json":          chunk8ChildSearchBadJSON,
	"status-no-token": func(t *testing.T) {
		runWorkspaceStatusCommand(t.Context(), "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa", false)
	},
	"status-brace-ref":          chunk8ChildStatusBraceRef,
	"status-no-root":            chunk8ChildStatusNoRoot,
	"require-no-repos":          func(t *testing.T) { runWorkspaceDiff(t.Context(), false) },
	"pull-failed":               func(t *testing.T) { chunk8ChildPullFailed(t) },
	"commit-empty-message":      func(t *testing.T) { runWorkspaceCommit(t.Context(), "") },
	"commit-all-pinned":         chunk8ChildCommitAllPinned,
	"commit-failed":             chunk8ChildCommitFailed,
	"update-failed":             func(t *testing.T) { chunk8ChildPullFailed(t, true) },
	"cra-non-compliant":         func(_ *testing.T) { runCraCheck() },
	"cra-init-stdin-eof":        func(_ *testing.T) { runCraInit("") },
	"new-invalid-type":          func(_ *testing.T) { doCreateProject("myapp", "weird", "delphi", true) },
	"new-existing-dir":          chunk8ChildNewExistingDir,
	"new-empty-name":            func(_ *testing.T) { doCreateProject("", "app", "delphi", true) },
	"printdeps-no-instance":     func(_ *testing.T) { printDependencies(false) },
	"update-no-instance":        func(_ *testing.T) { updateWithSelect(false) },
	"uninstall-no-instance":     func(_ *testing.T) { uninstallWithSelect(false) },
	"printjson-marshal-error":   func(_ *testing.T) { printJSONPayload(func() {}) },
	"contribute-no-token":       func(t *testing.T) { chunk8ChildContribute(t, "janus", "") },
	"contribute-missing-module": func(t *testing.T) { chunk8ChildContribute(t, "nosuch", "token") },
	"contribute-not-a-git-repo": chunk8ChildContributeNotGit,
}

//nolint:gochecknoglobals // test-only dispatch table, never mutated after init.
var chunk8ChildOKScenarios = map[string]func(t *testing.T){
	"login-rm":          chunk8ChildLogin,
	"login-with-params": chunk8ChildLoginWithParams,
}

func chunk8ChildSbomNoBossJSON(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	_ = os.WriteFile(filepath.Join(dir, "x.dproj"), []byte("<Project/>"), 0o600)
	runPkgSbom("x.dproj", "cyclonedx", filepath.Join(dir, "out"))
}

func chunk8ChildSbomBadBossJSON(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	_ = os.WriteFile(filepath.Join(dir, "x.dproj"), []byte("<Project/>"), 0o600)
	_ = os.WriteFile(filepath.Join(dir, "boss.json"), []byte("{nope"), 0o600)
	runPkgSbom("x.dproj", "cyclonedx", filepath.Join(dir, "out"))
}

func chunk8ChildStatusBraceRef(t *testing.T) {
	// The token is checked before the brace check, so this needs a token
	// to reach the brace rejection.
	chunk8ChildConfig(t, "token", "https://example.invalid")
	runWorkspaceStatusCommand(t.Context(), "{aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa}", false)
}

func chunk8ChildNewExistingDir(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	if err := os.Mkdir(filepath.Join(dir, "myapp"), 0o750); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	doCreateProject("myapp", "app", "delphi", true)
}

// chunk8ChildLogin runs a login command that must succeed (exit 0).
func chunk8ChildLogin(t *testing.T) {
	root := chunk8NewRootCmd()
	root.SetArgs([]string{"login", "github.com", "--rm"})
	root.SilenceErrors = true
	root.SilenceUsage = true
	if err := root.Execute(); err != nil {
		t.Fatalf("login --rm error: %v", err)
	}
}

func chunk8ChildLoginWithParams(t *testing.T) {
	root := chunk8NewRootCmd()
	root.SetArgs([]string{"login", "github.com", "-u", "user", "-p", "pass"})
	root.SilenceErrors = true
	root.SilenceUsage = true
	if err := root.Execute(); err != nil {
		t.Fatalf("login with params error: %v", err)
	}
}

// chunk8ChildConfig writes a portal config pointing at srv into the temp
// HOME the child runs with.
func chunk8ChildConfig(t *testing.T, token, baseURL string) {
	t.Helper()

	home := os.Getenv("HOME")
	if home == "" {
		t.Fatal("HOME is not set in the child")
	}
	dir := filepath.Join(home, ".pubpascal")
	if err := os.MkdirAll(dir, 0o750); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, "config.json"),
		[]byte(`{"portalBaseUrl":`+strconv.Quote(baseURL)+`,"authToken":`+strconv.Quote(token)+`}`), 0o600); err != nil {
		t.Fatalf("write config: %v", err)
	}
}

// chunk8ChildStatusServer serves one status code and body for every request.
func chunk8ChildStatusServer(t *testing.T, status int, body string) *httptest.Server {
	t.Helper()

	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(status)
		_, _ = w.Write([]byte(body))
	}))
}

func chunk8ChildCloneNoToken(t *testing.T) {
	t.Helper()

	chunk8ChildConfig(t, "", "https://example.invalid")
	runWorkspaceClone(t.Context(), "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa", "", true)
}

func chunk8ChildCloneCorruptConfig(t *testing.T) {
	t.Helper()

	home := os.Getenv("HOME")
	dir := filepath.Join(home, ".pubpascal")
	if err := os.MkdirAll(dir, 0o750); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, "config.json"), []byte("{nope"), 0o600); err != nil {
		t.Fatalf("write config: %v", err)
	}
	runWorkspaceClone(t.Context(), "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa", "", true)
}

func chunk8ChildCloneNoRoot(t *testing.T) {
	t.Helper()

	manifest := WorkspaceManifest{
		Workspace: WorkspaceInfo{ID: "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa", Name: "janus"},
		Repos: []ManifestRepo{
			{Name: "acme/dep", Slug: "dep", CloneURL: "https://example.invalid/dep.git"},
		},
	}
	srv := chunk8ManifestServer(t, manifest)
	defer srv.Close()
	chunk8ChildConfig(t, "token", srv.URL)
	runWorkspaceClone(t.Context(), manifest.Workspace.ID, "", true)
}

func chunk8ChildCloneFail(t *testing.T) {
	t.Helper()

	manifest := chunk8Manifest("/nonexistent/chunk8.git")
	srv := chunk8ManifestServer(t, manifest)
	defer srv.Close()
	chunk8ChildConfig(t, "token", srv.URL)
	runWorkspaceClone(t.Context(), manifest.Workspace.ID, "", true)
}

func chunk8ChildResolveError(t *testing.T) {
	t.Helper()

	status, err := strconv.Atoi(os.Getenv("BOSS_CHUNK8_ARG"))
	if err != nil {
		t.Fatalf("BOSS_CHUNK8_ARG is not a status code: %v", err)
	}
	srv := chunk8ChildStatusServer(t, status, `{"hint":"try again"}`)
	defer srv.Close()
	chunk8ChildConfig(t, "token", srv.URL)
	resolveWorkspaceRef(t.Context(), &PubPascalConfig{AuthToken: "token", PortalBaseURL: srv.URL}, "janus@1.0")
}

func chunk8ChildResolveNoID(t *testing.T) {
	t.Helper()

	srv := chunk8ChildStatusServer(t, http.StatusOK, `{}`)
	defer srv.Close()
	chunk8ChildConfig(t, "token", srv.URL)
	resolveWorkspaceRef(t.Context(), &PubPascalConfig{AuthToken: "token", PortalBaseURL: srv.URL}, "janus@1.0")
}

func chunk8ChildManifestError(t *testing.T) {
	t.Helper()

	status, err := strconv.Atoi(os.Getenv("BOSS_CHUNK8_ARG"))
	if err != nil {
		t.Fatalf("BOSS_CHUNK8_ARG is not a status code: %v", err)
	}
	srv := chunk8ChildStatusServer(t, status, `{"error":"boom"}`)
	defer srv.Close()
	chunk8ChildConfig(t, "token", srv.URL)
	fetchWorkspaceManifest(t.Context(), &PubPascalConfig{AuthToken: "token", PortalBaseURL: srv.URL},
		"aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa")
}

func chunk8ChildManifestBadJSON(t *testing.T) {
	t.Helper()

	srv := chunk8ChildStatusServer(t, http.StatusOK, `not json`)
	defer srv.Close()
	chunk8ChildConfig(t, "token", srv.URL)
	fetchWorkspaceManifest(t.Context(), &PubPascalConfig{AuthToken: "token", PortalBaseURL: srv.URL},
		"aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa")
}

func chunk8ChildListPortalError(t *testing.T) {
	t.Helper()

	srv := chunk8ChildStatusServer(t, http.StatusInternalServerError, `{"error":"boom"}`)
	defer srv.Close()
	chunk8ChildConfig(t, "token", srv.URL)
	runWorkspaceList(t.Context(), false)
}

func chunk8ChildListBadJSON(t *testing.T) {
	t.Helper()

	srv := chunk8ChildStatusServer(t, http.StatusOK, `not json`)
	defer srv.Close()
	chunk8ChildConfig(t, "token", srv.URL)
	runWorkspaceList(t.Context(), false)
}

func chunk8ChildSearchPortalError(t *testing.T) {
	t.Helper()

	srv := chunk8ChildStatusServer(t, http.StatusInternalServerError, `{"error":"boom"}`)
	defer srv.Close()
	chunk8ChildConfig(t, "token", srv.URL)
	runWorkspaceSearch(t.Context(), "jan")
}

func chunk8ChildSearchBadJSON(t *testing.T) {
	t.Helper()

	srv := chunk8ChildStatusServer(t, http.StatusOK, `not json`)
	defer srv.Close()
	chunk8ChildConfig(t, "token", srv.URL)
	runWorkspaceSearch(t.Context(), "jan")
}

func chunk8ChildStatusNoRoot(t *testing.T) {
	t.Helper()

	manifest := WorkspaceManifest{
		Workspace: WorkspaceInfo{ID: "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa", Name: "janus"},
		Repos: []ManifestRepo{
			{Name: "acme/dep", Slug: "dep", CloneURL: "https://example.invalid/dep.git"},
		},
	}
	srv := chunk8ManifestServer(t, manifest)
	defer srv.Close()
	chunk8ChildConfig(t, "token", srv.URL)
	runWorkspaceStatusCommand(t.Context(), manifest.Workspace.ID, false)
}

// chunk8ChildBrokenUpstreamRepo builds a workspace whose only repository
// tracks an upstream that no longer exists, so pull fails. When asUpdate is
// true the update command is exercised instead of pull.
func chunk8ChildPullFailed(t *testing.T, asUpdate ...bool) {
	t.Helper()

	requireGit(t)

	root := t.TempDir()
	origin, _ := chunk8BareRemote(t, root)
	cwd := t.TempDir()
	t.Chdir(cwd)
	runGit(t, cwd, "clone", origin, filepath.Join(cwd, "janus"))
	// Remove the remote: the next pull has nowhere to fetch from.
	if err := os.RemoveAll(origin); err != nil {
		t.Fatalf("remove remote: %v", err)
	}

	if len(asUpdate) > 0 && asUpdate[0] {
		runWorkspaceUpdate(t.Context())
		return
	}
	runWorkspacePull(t.Context())
}

func chunk8ChildCommitAllPinned(t *testing.T) {
	t.Helper()

	requireGit(t)

	cwd := t.TempDir()
	t.Chdir(cwd)
	dir := filepath.Join(cwd, "janus")
	initRepo(t, dir)
	runGit(t, dir, "tag", "v1.0.0")
	runGit(t, dir, "checkout", "v1.0.0")
	writeFile(t, filepath.Join(dir, "README.md"), "changed\n")
	runWorkspaceCommit(t.Context(), "change")
}

func chunk8ChildCommitFailed(t *testing.T) {
	t.Helper()

	requireGit(t)

	cwd := t.TempDir()
	t.Chdir(cwd)
	dir := filepath.Join(cwd, "janus")
	initRepo(t, dir)
	writeFile(t, filepath.Join(dir, "README.md"), "changed\n")
	writeFile(t, filepath.Join(dir, ".git", "index.lock"), "")
	runWorkspaceCommit(t.Context(), "change")
}

func chunk8ChildContribute(t *testing.T, slug, token string) {
	t.Helper()

	chunk8ChildConfig(t, token, "https://example.invalid")
	root := chunk8NewRootCmd()
	root.SetArgs([]string{"contribute", slug})
	root.SilenceErrors = true
	root.SilenceUsage = true
	_ = root.Execute()
	os.Exit(2) // the command should have died before returning
}

func chunk8ChildContributeNotGit(t *testing.T) {
	t.Helper()

	chunk8ChildConfig(t, "token", "https://example.invalid")
	cwd := t.TempDir()
	t.Chdir(cwd)
	if err := os.MkdirAll(filepath.Join(cwd, "modules", "janus"), 0o750); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	root := chunk8NewRootCmd()
	root.SetArgs([]string{"contribute", "janus"})
	root.SilenceErrors = true
	root.SilenceUsage = true
	_ = root.Execute()
	os.Exit(2) // the command should have died before returning
}

// chunk8ChildCase is one child-process scenario the parent runs.
type chunk8ChildCase struct {
	scenario string
	arg      string // optional BOSS_CHUNK8_ARG value
	expect   string // substring expected in the combined output ("" = any)
	wantExit int    // 1 for a Die/os.Exit path, 0 for a success path
	stdinEOF bool   // feed an empty stdin (EOF on first read)
}

// chunk8RunChild runs one scenario in a child copy of the test binary and
// asserts its exit code and output.
func chunk8RunChild(t *testing.T, c chunk8ChildCase) {
	t.Helper()

	home := t.TempDir()
	cwd := t.TempDir()

	ctx, cancel := context.WithTimeout(t.Context(), 60*time.Second)
	defer cancel()

	cmd := exec.CommandContext(ctx, os.Args[0],
		"-test.run", "^TestCliChunk8Child$", "-test.v")
	cmd.Dir = cwd
	cmd.Env = append(os.Environ(),
		"BOSS_HOME="+home,
		"HOME="+home,
		"BOSS_CHUNK8_SCENARIO="+c.scenario,
		"BOSS_CHUNK8_ARG="+c.arg,
	)
	if c.stdinEOF {
		cmd.Stdin = bytes.NewReader(nil)
	}
	if coverDir := os.Getenv("GOCOVERDIR"); coverDir != "" {
		cmd.Args = append(cmd.Args, "-test.gocoverdir", coverDir)
	}

	out, err := cmd.CombinedOutput()
	exitCode := 0
	if err != nil {
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) {
			exitCode = exitErr.ExitCode()
		} else {
			t.Fatalf("child %s failed to run: %v", c.scenario, err)
		}
	}
	if exitCode != c.wantExit {
		t.Errorf("child %s exited %d, want %d; output:\n%s", c.scenario, exitCode, c.wantExit, out)
		return
	}
	if c.expect != "" && !strings.Contains(string(out), c.expect) {
		t.Errorf("child %s output should contain %q, got:\n%s", c.scenario, c.expect, out)
	}
}

// TestChunk8ChildScenarios runs every Die/os.Exit path in a child process.
func TestChunk8ChildScenarios(t *testing.T) {
	cases := []chunk8ChildCase{
		{scenario: "clone-no-token", expect: "You must log in first", wantExit: 1},
		{scenario: "clone-corrupt-config", expect: "Failed to load PubPascal configuration", wantExit: 1},
		{scenario: "clone-no-root", expect: "no root (PAI) repository declared", wantExit: 1},
		{scenario: "clone-fail", expect: "1 failed", wantExit: 1},
		{scenario: "resolve-error", arg: "400", expect: "is not a workspace id nor a valid reference", wantExit: 1},
		{scenario: "resolve-error", arg: "401", expect: "Unauthorized", wantExit: 1},
		{scenario: "resolve-error", arg: "404", expect: "No workspace of yours has", wantExit: 1},
		{scenario: "resolve-error", arg: "409", expect: "Ambiguous reference", wantExit: 1},
		{scenario: "resolve-error", arg: "500", expect: "Portal returned HTTP status 500", wantExit: 1},
		{scenario: "resolve-no-id", expect: "returned no workspace id", wantExit: 1},
		{scenario: "manifest-error", arg: "401", expect: "Unauthorized", wantExit: 1},
		{scenario: "manifest-error", arg: "404", expect: "not found on the portal", wantExit: 1},
		{scenario: "manifest-error", arg: "500", expect: "Portal returned HTTP status 500", wantExit: 1},
		{scenario: "manifest-bad-json", expect: "Failed to parse manifest JSON", wantExit: 1},
		{scenario: "sbom-bad-format", expect: "Unsupported SBOM format", wantExit: 1},
		{scenario: "sbom-no-dproj", expect: "No Delphi project", wantExit: 1},
		{scenario: "sbom-no-boss-json", expect: "No boss.json manifest found", wantExit: 1},
		{scenario: "sbom-bad-boss-json", expect: "Failed to parse boss.json", wantExit: 1},
		{scenario: "spec-empty-id", expect: "Parameter --id is required", wantExit: 1},
		{scenario: "portal-login-empty-token", expect: "missing token", wantExit: 1},
		{scenario: "list-no-token", expect: "You must log in first", wantExit: 1},
		{scenario: "list-portal-error", expect: "Failed to list workspaces", wantExit: 1},
		{scenario: "list-bad-json", expect: "did not return a workspace list", wantExit: 1},
		{scenario: "search-portal-error", expect: "Failed to search the package catalog", wantExit: 1},
		{scenario: "search-bad-json", expect: "did not return a package catalog", wantExit: 1},
		{scenario: "status-no-token", expect: "You must log in first", wantExit: 1},
		{scenario: "status-brace-ref", expect: "contains a brace", wantExit: 1},
		{scenario: "status-no-root", expect: "declares no root", wantExit: 1},
		{scenario: "require-no-repos", expect: "No git repository found", wantExit: 1},
		{scenario: "pull-failed", expect: "could not be fast-forwarded", wantExit: 1},
		{scenario: "commit-empty-message", expect: "A commit message is required", wantExit: 1},
		{scenario: "commit-all-pinned", expect: "all pinned", wantExit: 1},
		{scenario: "commit-failed", expect: "could not be committed", wantExit: 1},
		{scenario: "update-failed", expect: "could not be fast-forwarded", wantExit: 1},
		{scenario: "cra-non-compliant", expect: "Tips to get 100% CRA badge", wantExit: 1},
		{scenario: "cra-init-stdin-eof", expect: "Failed to read email", wantExit: 1, stdinEOF: true},
		{scenario: "new-invalid-type", expect: "Invalid project type", wantExit: 1},
		{scenario: "new-existing-dir", expect: "already exists", wantExit: 1},
		{scenario: "new-empty-name", expect: "Project name is required", wantExit: 1},
		{scenario: "printdeps-no-instance", expect: "pkgmanager not initialized", wantExit: 1},
		{scenario: "update-no-instance", expect: "Fail on open dependencies file", wantExit: 1},
		{scenario: "uninstall-no-instance", expect: "Fail on open dependencies file", wantExit: 1},
		{scenario: "printjson-marshal-error", expect: "Failed to encode the JSON payload", wantExit: 1},
		{scenario: "contribute-no-token", expect: "You must login first", wantExit: 1},
		{scenario: "contribute-missing-module", expect: "Package directory not found", wantExit: 1},
		{scenario: "contribute-not-a-git-repo", expect: "is not a git repository", wantExit: 1},
		{scenario: "login-rm", wantExit: 0},
		{scenario: "login-with-params", wantExit: 0},
	}

	for _, tc := range cases {
		t.Run(tc.scenario+"_"+tc.arg, func(t *testing.T) {
			chunk8RunChild(t, tc)
		})
	}
}
