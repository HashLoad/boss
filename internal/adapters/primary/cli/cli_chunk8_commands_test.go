//nolint:testpackage // exercises unexported command plumbing
package cli

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/spf13/cobra"
)

// chunk8NewRootCmd builds the root command the same way Execute does, but
// without setup.Initialize, the GC run, or the os.Exit on error, so cobra
// commands can be exercised in-process.
func chunk8NewRootCmd() *cobra.Command {
	root := &cobra.Command{
		Use:   appName,
		Short: appDescription,
		Long:  appDescription,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return cmd.Help()
		},
	}
	registerCommands(root)
	applyCommandGroups(root)
	return root
}

// TestChunk8RegisterCommands checks that every command and group is wired.
func TestChunk8RegisterCommands(t *testing.T) {
	root := chunk8NewRootCmd()

	var found []string
	var walk func(cmd *cobra.Command)
	walk = func(cmd *cobra.Command) {
		found = append(found, cmd.Name())
		for _, sub := range cmd.Commands() {
			walk(sub)
		}
	}
	walk(root)

	for _, want := range []string{
		"boss", "install", "update", "uninstall", "new", "init", "run", "version",
		"dependencies", "cache", "cra", "login", "logout", "upgrade", "workspace",
		"pkg", "config", "contribute", "clone", "commit", "diff", "list", "pull",
		"push", "search", "status", "sbom", "spec", "delphi", "git", "alias",
	} {
		hit := false
		for _, name := range found {
			if name == want {
				hit = true
				break
			}
		}
		if !hit {
			t.Errorf("command %q was not registered (found %v)", want, found)
		}
	}

	// Grouping is applied without errors and keeps the commands.
	for _, cmd := range root.Commands() {
		if cmd.GroupID == "" {
			t.Errorf("command %q has no group after applyCommandGroups", cmd.Name())
		}
	}
	if len(root.Groups()) == 0 {
		t.Error("no command groups were registered")
	}

	// Registering twice into a fresh root is idempotent.
	registerCommands(chunk8NewRootCmd())
}

// TestChunk8IsHelpOrVersionInvocation covers the invocation classifier.
// The function is called with os.Args, so the first element is the program
// name and only the second element is inspected.
func TestChunk8IsHelpOrVersionInvocation(t *testing.T) {
	cases := []struct {
		args []string
		want bool
	}{
		{[]string{"boss"}, true},
		{nil, true},
		{[]string{"boss", "--help"}, true},
		{[]string{"boss", "-h"}, true},
		{[]string{"boss", "help"}, true},
		{[]string{"boss", "--version"}, true},
		{[]string{"boss", "-v"}, true},
		{[]string{"boss", "version"}, true},
		{[]string{"boss", "--quiet"}, false},
		{[]string{"boss", "install"}, false},
		{[]string{"boss", "install", "--help"}, false},
		{[]string{"boss", "dependencies", "-v"}, false},
	}
	for _, tc := range cases {
		if got := isHelpOrVersionInvocation(tc.args); got != tc.want {
			t.Errorf("isHelpOrVersionInvocation(%v) = %v, want %v", tc.args, got, tc.want)
		}
	}
}

// chunk8RunRoot executes the root cobra command with args and returns the
// captured stdout; the command is expected to succeed (no os.Exit).
func chunk8RunRoot(t *testing.T, args ...string) string {
	t.Helper()

	root := chunk8NewRootCmd()
	root.SetArgs(args)
	root.SilenceErrors = true
	root.SilenceUsage = true
	return captureChunk8Stdout(t, func() {
		if err := root.Execute(); err != nil {
			t.Errorf("root.Execute(%v) error: %v", args, err)
		}
	})
}

// TestChunk8VersionCommand covers 'boss version' and its alias.
func TestChunk8VersionCommand(t *testing.T) {
	for _, args := range [][]string{{"version"}, {"v"}} {
		out := chunk8RunRoot(t, args...)
		if !strings.Contains(out, "Boss") {
			t.Errorf("version output for %v = %q, want it to mention Boss", args, out)
		}
	}
}

// TestChunk8RunNoArgs covers 'boss run' without a script name: the command
// prints the error and returns nil (cobra sees no error to report).
func TestChunk8RunNoArgs(t *testing.T) {
	root := chunk8NewRootCmd()
	root.SetArgs([]string{"run"})
	root.SilenceErrors = true
	root.SilenceUsage = true

	out := captureChunk8Stdout(t, func() {
		if err := root.Execute(); err != nil {
			t.Errorf("run without arguments should not return an error, got %v", err)
		}
	})
	if !strings.Contains(out, "no script name provided") {
		t.Errorf("run usage output = %q", out)
	}
}

// TestChunk8UpgradeEarlyReturn covers 'boss upgrade' when the local version
// already matches the latest release; the command returns before downloading.
func TestChunk8UpgradeEarlyReturn(t *testing.T) {
	chunk8Home(t)
	srv := chunk8ReleasesServer(t, "v0.0.1")
	defer srv.Close()
	redirectGitHubAPI(t, srv)

	root := chunk8NewRootCmd()
	root.SetArgs([]string{"upgrade"})
	root.SilenceErrors = true
	root.SilenceUsage = true

	out := captureChunk8Stdout(t, func() {
		if err := root.Execute(); err != nil {
			t.Errorf("upgrade error: %v", err)
		}
	})
	if !strings.Contains(out, "boss is already up to date") {
		t.Errorf("upgrade should report the latest version, got %q", out)
	}
}

// TestChunk8NewQuiet covers 'boss new' in quiet mode.
func TestChunk8NewQuiet(t *testing.T) {
	setChunk8Pkgmanager(t)

	t.Run("delphi app", func(t *testing.T) {
		dir := t.TempDir()
		t.Chdir(dir)

		chunk8RunRoot(t, "new", "myapp", "--quiet")
		if _, err := os.Stat(filepath.Join(dir, "myapp", "myapp.dpr")); err != nil {
			t.Errorf("new did not scaffold the app: %v", err)
		}
	})

	t.Run("lazarus package", func(t *testing.T) {
		dir := t.TempDir()
		t.Chdir(dir)

		chunk8RunRoot(t, "new", "mypkg", "--type", "pkg", "--ide", "lazarus", "-q")
		if _, err := os.Stat(filepath.Join(dir, "mypkg", "mypkg.lpk")); err != nil {
			t.Errorf("new did not scaffold the lazarus package: %v", err)
		}
	})
}

// TestChunk8InitQuiet covers 'boss init --quiet'.
func TestChunk8InitQuiet(t *testing.T) {
	setChunk8Pkgmanager(t)

	dir := t.TempDir()
	t.Chdir(dir)

	chunk8RunRoot(t, "init", "-q")
	if _, err := os.Stat(filepath.Join(dir, "boss.json")); err != nil {
		t.Errorf("init did not create boss.json: %v", err)
	}
}

// TestChunk8CraCommands covers 'boss cra' and 'boss cra init'.
func TestChunk8CraCommands(t *testing.T) {
	t.Run("compliant check", func(t *testing.T) {
		dir := t.TempDir()
		t.Chdir(dir)
		for _, name := range []string{"SECURITY.md", "sbom.cdx.json", "boss.json"} {
			if err := os.WriteFile(filepath.Join(dir, name), []byte(`{}`), 0o600); err != nil {
				t.Fatalf("write %s: %v", name, err)
			}
		}

		out := chunk8RunRoot(t, "cra")
		if !strings.Contains(out, "100% CRA compliant") {
			t.Errorf("cra output = %q", out)
		}
	})

	t.Run("init wizard with email", func(t *testing.T) {
		dir := t.TempDir()
		t.Chdir(dir)

		out := chunk8RunRoot(t, "cra", "init", "--email", "security@example.invalid")
		if !strings.Contains(out, "Created 'SECURITY.md'") {
			t.Errorf("cra init output = %q", out)
		}
	})
}

// TestChunk8LoginToken covers 'boss login --token'.
func TestChunk8LoginToken(t *testing.T) {
	home := chunk8Home(t)

	chunk8RunRoot(t, "login", "--token", "tok-xyz")

	cfg, err := LoadPubPascalConfig()
	if err != nil {
		t.Fatalf("LoadPubPascalConfig: %v", err)
	}
	if cfg.AuthToken != "tok-xyz" {
		t.Errorf("saved token = %q, want tok-xyz", cfg.AuthToken)
	}
	_ = home
}

// TestChunk8PkgCommands covers 'boss sbom' and 'boss pkg spec'. Note the
// sbom command is registered at the root, not under pkg.
func TestChunk8PkgCommands(t *testing.T) {
	t.Run("sbom", func(t *testing.T) {
		dir := t.TempDir()
		t.Chdir(dir)
		if err := os.WriteFile(filepath.Join(dir, "app.dproj"), []byte("<Project/>"), 0o600); err != nil {
			t.Fatalf("write dproj: %v", err)
		}
		bossJSON := `{"name":"myapp","version":"1.0.0","dependencies":{"github.com/foo/bar":"^1.0.0"}}`
		if err := os.WriteFile(filepath.Join(dir, "boss.json"), []byte(bossJSON), 0o600); err != nil {
			t.Fatalf("write boss.json: %v", err)
		}

		chunk8RunRoot(t, "sbom")
		if _, err := os.Stat(filepath.Join(dir, "sbom", "app.cdx.json")); err != nil {
			t.Errorf("boss sbom did not write the SBOM: %v", err)
		}
	})

	t.Run("spec", func(t *testing.T) {
		dir := t.TempDir()
		t.Chdir(dir)

		chunk8RunRoot(t, "pkg", "spec", "--id", "janus")
		if _, err := os.Stat(filepath.Join(dir, "pubpascal.json")); err != nil {
			t.Errorf("pkg spec did not write the manifest: %v", err)
		}
	})
}

// TestChunk8DependenciesCommand covers 'boss dependencies' end to end.
func TestChunk8DependenciesCommand(t *testing.T) {
	setChunk8Pkgmanager(t)
	chunk8Home(t)

	dir := t.TempDir()
	t.Chdir(dir)
	if err := os.WriteFile(filepath.Join(dir, "boss.json"),
		[]byte(`{"name":"myapp","version":"1.0.0","dependencies":{}}`), 0o600); err != nil {
		t.Fatalf("write boss.json: %v", err)
	}

	out := chunk8RunRoot(t, "dependencies")
	if !strings.Contains(out, "myapp") {
		t.Errorf("dependencies output = %q", out)
	}
}

// TestChunk8InstallUpdateUninstallNoDeps covers the empty-dependency paths of
// the install/update/uninstall commands (no select prompt, no work to do).
func TestChunk8InstallUpdateUninstallNoDeps(t *testing.T) {
	setChunk8Pkgmanager(t)
	chunk8Home(t)

	dir := t.TempDir()
	t.Chdir(dir)
	if err := os.WriteFile(filepath.Join(dir, "boss.json"),
		[]byte(`{"name":"myapp","version":"1.0.0","dependencies":{}}`), 0o600); err != nil {
		t.Fatalf("write boss.json: %v", err)
	}

	out := chunk8RunRoot(t, "install")
	if !strings.Contains(out, "No dependencies to install") {
		t.Errorf("install output = %q", out)
	}

	out = chunk8RunRoot(t, "update")
	if !strings.Contains(out, "No dependencies to install") {
		t.Errorf("update output = %q", out)
	}

	out = chunk8RunRoot(t, "uninstall")
	if !strings.Contains(out, "No dependencies to install") {
		t.Errorf("uninstall output = %q", out)
	}
}

// TestChunk8CobraWorkspaceList covers 'boss workspace list' against the fake portal.
func TestChunk8CobraWorkspaceList(t *testing.T) {
	home := chunk8Home(t)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/workspaces" {
			t.Errorf("unexpected path %s", r.URL.Path)
		}
		_, _ = w.Write([]byte(`{"workspaces":[{"id":"aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa","name":"janus"}]}`))
	}))
	defer srv.Close()
	writePubPascalConfig(t, home, "token", srv.URL)

	out := chunk8RunRoot(t, "workspace", "list")
	if !strings.Contains(out, "janus") {
		t.Errorf("workspace list output = %q", out)
	}
}

// TestChunk8CobraWorkspaceSearch covers 'boss workspace search' against the fake portal.
func TestChunk8CobraWorkspaceSearch(t *testing.T) {
	home := chunk8Home(t)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/packages/catalog" {
			t.Errorf("unexpected path %s", r.URL.Path)
		}
		if got := r.URL.Query().Get("q"); got != "jan" {
			t.Errorf("catalog query = %q, want jan", got)
		}
		_, _ = w.Write([]byte(`{"packages":[{"name":"janus","version":"1.0.0"}]}`))
	}))
	defer srv.Close()
	writePubPascalConfig(t, home, "token", srv.URL)

	out := chunk8RunRoot(t, "workspace", "search", "jan")
	if !strings.Contains(out, "janus") {
		t.Errorf("workspace search output = %q", out)
	}
}

// TestChunk8WorkspaceStatusCommand covers 'boss workspace status --json'.
func TestChunk8CobraWorkspaceStatusCommand(t *testing.T) {
	requireGit(t)
	home := chunk8Home(t)
	chunk8FakeBoss(t, 0)

	// A status run needs a manifest from the portal; point it at the fake
	// portal and give it a workspace the manifest server knows.
	manifest := chunk8Manifest("https://example.invalid/janus.git")
	srv := chunk8ManifestServer(t, manifest)
	defer srv.Close()
	writePubPascalConfig(t, home, "token", srv.URL)

	cwd := t.TempDir()
	t.Chdir(cwd)
	initRepo(t, filepath.Join(cwd, "janus"))

	out := chunk8RunRoot(t, "workspace", "status", "--json")
	if !strings.Contains(out, "janus") {
		t.Errorf("workspace status output = %q", out)
	}
}

// TestChunk8ContributeSuccess covers the fork flow and the PR flow against
// a fake portal, with the package installed in modules/ from a local bare
// remote (the fork target is the same bare remote).
func TestChunk8ContributeSuccess(t *testing.T) {
	requireGit(t)
	home := chunk8Home(t)

	root := t.TempDir()
	origin, _ := chunk8BareRemote(t, root)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/packages/contribute/fork":
			_, _ = w.Write([]byte(`{"success":true,"clone_url":` + strconv.Quote(origin) +
				`,"ssh_url":"git@example.invalid:acme/janus.git","github_username":"tester",` +
				`"upstream_owner":"acme","upstream_repo":"janus"}`))
		case "/api/packages/contribute/pr":
			_, _ = w.Write([]byte(`{"success":true,"pr_url":"https://example.invalid/pr/1","head":"x","base":"main"}`))
		default:
			t.Errorf("unexpected path %s", r.URL.Path)
		}
	}))
	defer srv.Close()
	writePubPascalConfig(t, home, "token", srv.URL)

	cwd := t.TempDir()
	t.Chdir(cwd)
	pkgDir := filepath.Join(cwd, "modules", "janus")
	runGit(t, cwd, "clone", origin, pkgDir)
	chunk8SetIdentity(t, pkgDir)

	// Fork flow: renames origin to upstream, adds the fork as origin, and
	// checks out a contribution branch.
	out := chunk8RunRoot(t, "contribute", "janus")
	if !strings.Contains(out, "Fork created on GitHub") {
		t.Errorf("contribute output = %q", out)
	}
	if !strings.Contains(out, "Contribution environment successfully configured") {
		t.Errorf("contribute output = %q", out)
	}
	branch, err := runGitOutput(t, pkgDir, "rev-parse", "--abbrev-ref", "HEAD")
	if err != nil || !strings.HasPrefix(branch, "pubpascal/patch-") {
		t.Errorf("contribution branch = %q (%v)", branch, err)
	}
	if upstream, err := runGitOutput(t, pkgDir, "remote", "get-url", "upstream"); err != nil || upstream != origin {
		t.Errorf("upstream remote = %q (%v), want %q", upstream, err, origin)
	}
	if fork, err := runGitOutput(t, pkgDir, "remote", "get-url", "origin"); err != nil || fork != origin {
		t.Errorf("origin remote = %q (%v), want %q", fork, err, origin)
	}

	// PR flow: pushes the branch to the fork and submits the PR.
	out = chunk8RunRoot(t, "contribute", "janus", "--pr", "--title", "Add feature", "--body", "Please review")
	if !strings.Contains(out, "Pull Request successfully created") {
		t.Errorf("contribute --pr output = %q", out)
	}
	if !strings.Contains(out, "https://example.invalid/pr/1") {
		t.Errorf("contribute --pr output = %q", out)
	}
}
