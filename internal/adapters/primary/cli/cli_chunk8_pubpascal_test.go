//nolint:testpackage // exercises unexported command plumbing
package cli

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// TestChunk8PubPascalConfig covers loading and saving the portal config.
func TestChunk8PubPascalConfig(t *testing.T) {
	home := chunk8Home(t)

	t.Run("missing file returns defaults", func(t *testing.T) {
		cfg, err := LoadPubPascalConfig()
		if err != nil {
			t.Fatalf("LoadPubPascalConfig() error: %v", err)
		}
		if cfg.PortalBaseURL != "https://www.pubpascal.dev" || cfg.AuthToken != "" {
			t.Errorf("default config = %+v", cfg)
		}
		if got := GetPubPascalConfigPath(); got != filepath.Join(home, ".pubpascal", "config.json") {
			t.Errorf("config path = %q, want it under the temp HOME", got)
		}
	})

	t.Run("round trip", func(t *testing.T) {
		want := &PubPascalConfig{PortalBaseURL: "https://example.invalid", AuthToken: "secret"}
		if err := SavePubPascalConfig(want); err != nil {
			t.Fatalf("SavePubPascalConfig() error: %v", err)
		}
		got, err := LoadPubPascalConfig()
		if err != nil {
			t.Fatalf("LoadPubPascalConfig() error: %v", err)
		}
		if *got != *want {
			t.Errorf("loaded %+v, want %+v", got, want)
		}
	})

	t.Run("corrupt file", func(t *testing.T) {
		dir := filepath.Join(home, ".pubpascal")
		if err := os.MkdirAll(dir, 0o750); err != nil {
			t.Fatalf("mkdir: %v", err)
		}
		if err := os.WriteFile(filepath.Join(dir, "config.json"), []byte("{nope"), 0o600); err != nil {
			t.Fatalf("write: %v", err)
		}
		if _, err := LoadPubPascalConfig(); err == nil {
			t.Error("corrupt config should return an error")
		}
	})
}

// TestChunk8IsWorkspaceUUID covers the UUID shape check.
func TestChunk8IsWorkspaceUUID(t *testing.T) {
	cases := []struct {
		in   string
		want bool
	}{
		{"aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa", true},
		{"AAAAAAAA-AAAA-4AAA-8AAA-AAAAAAAAAAAA", true},
		{"aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaa", false},
		{"aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaaa", false},
		{"aaaaaaaa_aaaa-4aaa-8aaa-aaaaaaaaaaaa", false},
		{"gggggggg-aaaa-4aaa-8aaa-aaaaaaaaaaaa", false},
		{"janus@1.0", false},
		{"", false},
	}
	for _, tc := range cases {
		if got := isWorkspaceUUID(tc.in); got != tc.want {
			t.Errorf("isWorkspaceUUID(%q) = %v, want %v", tc.in, got, tc.want)
		}
	}
}

// TestChunk8ResolveWorkspaceRef covers the UUID passthrough and the portal
// resolve call; the error statuses die and live in the child harness.
func TestChunk8ResolveWorkspaceRef(t *testing.T) {
	home := chunk8Home(t)
	uuid := "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa"

	t.Run("uuid passes through", func(t *testing.T) {
		if got := resolveWorkspaceRef(t.Context(), &PubPascalConfig{}, uuid); got != uuid {
			t.Errorf("UUID should pass through, got %q", got)
		}
	})

	t.Run("slug resolves", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if !strings.HasPrefix(r.URL.Path, "/api/workspaces/resolve") {
				t.Errorf("unexpected path %s", r.URL.Path)
			}
			if got := r.URL.Query().Get("ref"); got != "janus@1.0" {
				t.Errorf("resolve ref = %q, want janus@1.0", got)
			}
			if r.Header.Get("Authorization") != "Bearer token" {
				t.Errorf("resolve Authorization = %q", r.Header.Get("Authorization"))
			}
			_, _ = w.Write([]byte(`{"id":"` + uuid + `","name":"Janus"}`))
		}))
		defer srv.Close()
		writePubPascalConfig(t, home, "token", srv.URL)

		cfg, err := LoadPubPascalConfig()
		if err != nil {
			t.Fatalf("LoadPubPascalConfig: %v", err)
		}
		if got := resolveWorkspaceRef(t.Context(), cfg, "janus@1.0"); got != uuid {
			t.Errorf("resolved ref = %q, want %q", got, uuid)
		}
	})
}

// TestChunk8FetchWorkspaceManifest covers the success path of the manifest
// fetch; the error statuses die and live in the child harness.
func TestChunk8FetchWorkspaceManifest(t *testing.T) {
	manifest := chunk8Manifest("https://example.invalid/janus.git")
	srv := chunk8ManifestServer(t, manifest)
	defer srv.Close()

	got := fetchWorkspaceManifest(t.Context(), &PubPascalConfig{AuthToken: "token", PortalBaseURL: srv.URL},
		manifest.Workspace.ID)
	if got.Workspace.ID != manifest.Workspace.ID || len(got.Repos) != 1 || !got.Repos[0].IsRoot {
		t.Errorf("manifest = %+v, want the served one", got)
	}
}

// TestChunk8WorkspaceCloneHelpers covers the pure manifest helpers.
func TestChunk8WorkspaceCloneHelpers(t *testing.T) {
	repos := []ManifestRepo{
		{Name: "acme/dep", Slug: "dep"},
		{Name: "acme/root", Slug: "root", IsRoot: true},
		{Name: "acme/other", Slug: "other"},
	}
	if got := resolveRootRepoName(repos); got != "root" {
		t.Errorf("resolveRootRepoName = %q, want root", got)
	}
	if got := resolveRootRepoName(repos[:1]); got != "" {
		t.Errorf("resolveRootRepoName without a root = %q, want empty", got)
	}

	ordered := orderReposRootFirst(repos)
	if len(ordered) != 3 || ordered[0].Name != "acme/root" {
		t.Errorf("orderReposRootFirst did not move the root first: %+v", ordered)
	}

	cases := []struct {
		ref  ManifestRef
		want bool
	}{
		{ManifestRef{}, true},
		{ManifestRef{Kind: "branch", Value: "main"}, true},
		{ManifestRef{Kind: refKindTag, Value: "v1.0.0"}, false},
		{ManifestRef{Kind: refKindVersion, Value: "1.0.0"}, false},
	}
	for _, tc := range cases {
		if got := isBranchOrDefaultRef(tc.ref); got != tc.want {
			t.Errorf("isBranchOrDefaultRef(%+v) = %v, want %v", tc.ref, got, tc.want)
		}
	}

	if isDirPopulated(t.TempDir()) {
		t.Error("an empty directory should not be populated")
	}
	if isDirPopulated("/nonexistent/chunk8") {
		t.Error("a missing path should not be populated")
	}
	populated := t.TempDir()
	if err := os.WriteFile(filepath.Join(populated, "f"), []byte("x"), 0o600); err != nil {
		t.Fatalf("write: %v", err)
	}
	if !isDirPopulated(populated) {
		t.Error("a directory with a file should be populated")
	}
}

// TestChunk8CloneWorkspaceRepo covers cloning one workspace repository.
func TestChunk8CloneWorkspaceRepo(t *testing.T) {
	requireGit(t)

	t.Run("skips populated directory", func(t *testing.T) {
		dir := t.TempDir()
		repoPath := filepath.Join(dir, "janus")
		initRepo(t, repoPath)

		got := cloneWorkspaceRepo(t.Context(), ManifestRepo{
			Name: "acme/janus", CloneURL: "https://example.invalid/janus.git",
		}, repoPath, "janus", workspaceCloneOptions{})
		if got != cloneSkipped {
			t.Errorf("populated directory should be skipped, got %v", got)
		}
	})

	t.Run("clone failure", func(t *testing.T) {
		dir := t.TempDir()
		got := cloneWorkspaceRepo(t.Context(), ManifestRepo{
			Name: "acme/janus", CloneURL: "/nonexistent/chunk8.git",
		}, filepath.Join(dir, "janus"), "janus", workspaceCloneOptions{})
		if got != cloneFailed {
			t.Errorf("unclonable URL should fail, got %v", got)
		}
	})

	t.Run("clone success with ref and codename", func(t *testing.T) {
		root := t.TempDir()
		origin, _ := chunk8BareRemote(t, root)
		runGit(t, filepath.Join(root, "seed"), "tag", "v1.0.0")
		runGit(t, filepath.Join(root, "seed"), "push", "origin", "v1.0.0")
		chunk8FakeBoss(t, 0)

		dir := filepath.Join(root, "out")
		out := captureChunk8Stdout(t, func() {
			got := cloneWorkspaceRepo(t.Context(), ManifestRepo{
				Name: "acme/janus", CloneURL: origin, IsRoot: true, Writable: true,
				Ref: ManifestRef{Kind: refKindTag, Value: "v1.0.0"},
			}, filepath.Join(dir, "janus"), "janus", workspaceCloneOptions{codename: "dev"})
			if got != cloneSucceeded {
				t.Errorf("clone should succeed, got %v", got)
			}
		})
		_ = out
		// The tag checkout leaves a detached HEAD, so no codename branch is
		// created for a tag ref; the clone itself must exist at the tag.
		head, err := runGitOutput(t, filepath.Join(dir, "janus"), "describe", "--tags", "--exact-match")
		if err != nil || head != "v1.0.0" {
			t.Errorf("cloned repo HEAD = %q (%v), want the v1.0.0 tag", head, err)
		}
	})

	t.Run("clone success with codename branch", func(t *testing.T) {
		root := t.TempDir()
		origin, _ := chunk8BareRemote(t, root)
		chunk8FakeBoss(t, 0)

		dir := filepath.Join(root, "out")
		got := cloneWorkspaceRepo(t.Context(), ManifestRepo{
			Name: "acme/janus", CloneURL: origin, IsRoot: true, Writable: true,
			Ref: ManifestRef{Kind: "branch", Value: "main"},
		}, filepath.Join(dir, "janus"), "janus", workspaceCloneOptions{codename: "dev"})
		if got != cloneSucceeded {
			t.Errorf("clone should succeed, got %v", got)
		}
		branch, err := runGitOutput(t, filepath.Join(dir, "janus"), "rev-parse", "--abbrev-ref", "HEAD")
		if err != nil || branch != "main-dev" {
			t.Errorf("codename branch = %q (%v), want main-dev", branch, err)
		}
	})

	t.Run("create codename branch on detached HEAD is a no-op", func(t *testing.T) {
		dir := filepath.Join(t.TempDir(), "janus")
		initRepo(t, dir)
		runGit(t, dir, "tag", "v1.0.0")
		runGit(t, dir, "checkout", "v1.0.0")

		createCodenameBranch(t.Context(), dir, "dev")
		if branch, _ := runGitOutput(t, dir, "rev-parse", "--abbrev-ref", "HEAD"); branch != "HEAD" {
			t.Errorf("detached HEAD should stay detached, got branch %q", branch)
		}
	})
}

// TestChunk8RunBossInstall covers the boss install step of a clone.
func TestChunk8RunBossInstall(t *testing.T) {
	t.Run("no boss.json is a no-op", func(t *testing.T) {
		runBossInstall(t.Context(), t.TempDir(), "janus")
	})

	t.Run("fake boss runs", func(t *testing.T) {
		chunk8FakeBoss(t, 0)
		dir := t.TempDir()
		if err := os.WriteFile(filepath.Join(dir, "boss.json"), []byte(`{"name":"janus"}`), 0o600); err != nil {
			t.Fatalf("write boss.json: %v", err)
		}
		runBossInstall(t.Context(), dir, "janus")
	})

	t.Run("failing boss only warns", func(t *testing.T) {
		chunk8FakeBoss(t, 1)
		dir := t.TempDir()
		if err := os.WriteFile(filepath.Join(dir, "boss.json"), []byte(`{"name":"janus"}`), 0o600); err != nil {
			t.Fatalf("write boss.json: %v", err)
		}
		runBossInstall(t.Context(), dir, "janus")
	})
}

// TestChunk8DprojPaths covers the .dproj search-path injection.
func TestChunk8DprojPaths(t *testing.T) {
	t.Run("merge paths", chunk8DprojMerge)
	t.Run("inject into cloned root", chunk8DprojInject)
	t.Run("collect search paths", chunk8DprojCollect)
}

const chunk8Dproj = `<Project><PropertyGroup>` +
	`<DCC_UnitSearchPath>$(BDS)\lib;.\src</DCC_UnitSearchPath>` +
	`</PropertyGroup></Project>`

func chunk8DprojMerge(t *testing.T) {
	merged, ok := mergeDprojSearchPaths(chunk8Dproj, []string{`modules\fluentquery\src`, `modules\other`})
	if !ok {
		t.Fatal("merge should succeed")
	}
	if !strings.Contains(merged, `$(BDS)\lib;.\src;modules\fluentquery\src;modules\other`) {
		t.Errorf("merged dproj = %q", merged)
	}
	// Existing entries are not duplicated.
	merged, _ = mergeDprojSearchPaths(chunk8Dproj, []string{`modules\fluentquery\src`})
	if strings.Count(merged, `modules\fluentquery\src`) != 1 {
		t.Errorf("merged dproj duplicated an entry: %q", merged)
	}
	if _, ok := mergeDprojSearchPaths(`<Project/>`, []string{"x"}); ok {
		t.Error("a document without the element should not merge")
	}
	if _, ok := mergeDprojSearchPaths(`<Project><DCC_UnitSearchPath>open`, []string{"x"}); ok {
		t.Error("a document without the closing tag should not merge")
	}
}

func chunk8DprojInject(t *testing.T) {
	cwd := t.TempDir()
	root := filepath.Join(cwd, "janus")
	if err := os.MkdirAll(filepath.Join(root, modulesDirName, "fluentquery", "src"), 0o750); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	if err := os.WriteFile(filepath.Join(root, "janus.dproj"), []byte(chunk8Dproj), 0o600); err != nil {
		t.Fatalf("write dproj: %v", err)
	}
	repos := []ManifestRepo{
		{Name: "acme/janus", IsRoot: true},
		{Name: "acme/fluentquery"},
	}
	injectDprojPaths(cwd, repos, "janus")

	data, err := os.ReadFile(filepath.Join(root, "janus.dproj"))
	if err != nil {
		t.Fatalf("read dproj: %v", err)
	}
	if !strings.Contains(string(data), `modules\fluentquery\src`) {
		t.Errorf("injected dproj = %q", data)
	}
}

func chunk8DprojCollect(t *testing.T) {
	root := t.TempDir()
	for _, name := range []string{"withsrc", "withsource", "plain"} {
		if err := os.MkdirAll(filepath.Join(root, modulesDirName, name), 0o750); err != nil {
			t.Fatalf("mkdir: %v", err)
		}
	}
	if err := os.MkdirAll(filepath.Join(root, modulesDirName, "withsrc", "src"), 0o750); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	if err := os.MkdirAll(filepath.Join(root, modulesDirName, "withsource", "Source"), 0o750); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	repos := []ManifestRepo{
		{Name: "acme/root", IsRoot: true},
		{Name: "acme/withsrc"},
		{Name: "acme/withsource"},
		{Name: "acme/plain"},
		{Name: ""},
	}
	got := collectDependencySearchPaths(root, repos)
	want := []string{
		filepath.Join(modulesDirName, "withsrc", "src"),
		filepath.Join(modulesDirName, "withsource", "Source"),
		filepath.Join(modulesDirName, "plain"),
	}
	if len(got) != len(want) {
		t.Fatalf("paths = %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("paths[%d] = %q, want %q", i, got[i], want[i])
		}
	}
}

// TestChunk8WorkspaceClone covers the full clone flow against a fake portal.
func TestChunk8WorkspaceClone(t *testing.T) {
	requireGit(t)
	home := chunk8Home(t)
	chunk8FakeBoss(t, 0)

	root := t.TempDir()
	origin, _ := chunk8BareRemote(t, root)
	depOrigin, _ := chunk8BareRemote(t, filepath.Join(root, "dep"))

	manifest := chunk8Manifest(origin,
		ManifestRepo{
			NodeID: "22222222-2222-4222-8222-222222222222",
			Name:   "fluentquery", Slug: "fluentquery",
			CloneURL: depOrigin, Writable: true,
			Ref: ManifestRef{Kind: "branch", Value: "main"},
		},
		ManifestRepo{
			NodeID: "33333333-3333-4333-8333-333333333333",
			Name:   "...", Slug: "...", CloneURL: "https://example.invalid/nope.git",
		},
	)
	srv := chunk8ManifestServer(t, manifest)
	defer srv.Close()
	writePubPascalConfig(t, home, "token", srv.URL)

	cwd := t.TempDir()
	t.Chdir(cwd)

	out := captureChunk8Stdout(t, func() {
		runWorkspaceClone(t.Context(), manifest.Workspace.ID, "", true)
	})
	if !strings.Contains(out, "Clone summary: 2 succeeded, 1 skipped, 0 failed") {
		t.Errorf("clone summary wrong: %q", out)
	}
	if _, err := os.Stat(filepath.Join(cwd, "janus", ".git")); err != nil {
		t.Errorf("root repo was not cloned: %v", err)
	}
	if _, err := os.Stat(filepath.Join(cwd, "janus", modulesDirName, "fluentquery", ".git")); err != nil {
		t.Errorf("dependency repo was not cloned: %v", err)
	}
}

// chunk8SbomFixture builds a project directory with a .dproj, a boss.json
// declaring two dependencies, and optionally a lock file pinning one of them.
func chunk8SbomFixture(t *testing.T, withLock bool) string {
	t.Helper()

	dir := t.TempDir()
	t.Chdir(dir)
	if err := os.WriteFile(filepath.Join(dir, "test.dproj"), []byte("<Project/>"), 0o600); err != nil {
		t.Fatalf("write dproj: %v", err)
	}
	bossJSON := `{"name":"myapp","version":"1.0.0","description":"d",` +
		`"dependencies":{"github.com/foo/bar":"^1.0.0","github.com/acme/unlocked":"^2.0.0"}}`
	if err := os.WriteFile(filepath.Join(dir, "boss.json"), []byte(bossJSON), 0o600); err != nil {
		t.Fatalf("write boss.json: %v", err)
	}
	if withLock {
		lock := `{"installedModules":{` +
			`"https://github.com/foo/bar":{"name":"bar","version":"1.2.3","hash":"abc"}}}` +
			"\n"
		if err := os.WriteFile(filepath.Join(dir, "boss-lock.json"), []byte(lock), 0o600); err != nil {
			t.Fatalf("write lock: %v", err)
		}
	}
	return dir
}

// TestChunk8Sbom covers SBOM generation in both formats.
func TestChunk8Sbom(t *testing.T) {
	chunk8Home(t)

	t.Run("cyclonedx with lock", chunk8SbomCycloneDx)
	t.Run("spdx without lock", chunk8SbomSpdx)
	t.Run("resolve components", chunk8SbomResolve)
}

func chunk8SbomCycloneDx(t *testing.T) {
	dir := chunk8SbomFixture(t, true)
	outDir := filepath.Join(dir, "sbom")
	captureChunk8Stdout(t, func() { runPkgSbom("test.dproj", "cyclonedx", outDir) })

	data, err := os.ReadFile(filepath.Join(outDir, "test.cdx.json"))
	if err != nil {
		t.Fatalf("read sbom: %v", err)
	}
	var doc map[string]any
	if err := json.Unmarshal(data, &doc); err != nil {
		t.Fatalf("sbom is not JSON: %v", err)
	}
	if doc["bomFormat"] != "CycloneDX" {
		t.Errorf("sbom format = %v", doc["bomFormat"])
	}
	components, _ := doc["components"].([]any)
	if len(components) != 2 {
		t.Fatalf("sbom has %d components, want 2", len(components))
	}
	byName := map[string]map[string]any{}
	for _, c := range components {
		m := c.(map[string]any)
		byName[m["name"].(string)] = m
	}
	if byName["github.com/foo/bar"]["version"] != "1.2.3" {
		t.Errorf("locked component version = %v, want 1.2.3", byName["github.com/foo/bar"]["version"])
	}
	if _, hasVersion := byName["github.com/acme/unlocked"]["version"]; hasVersion {
		t.Error("an unlocked dependency must not carry a version")
	}
}

func chunk8SbomSpdx(t *testing.T) {
	dir := chunk8SbomFixture(t, false)
	outDir := filepath.Join(dir, "sbom")
	captureChunk8Stdout(t, func() { runPkgSbom("", "spdx", outDir) })

	data, err := os.ReadFile(filepath.Join(outDir, "test.spdx"))
	if err != nil {
		t.Fatalf("read spdx: %v", err)
	}
	if !strings.Contains(string(data), "SPDXVersion: SPDX-2.3") ||
		!strings.Contains(string(data), "PackageName: github.com/foo/bar") {
		t.Errorf("spdx document wrong:\n%s", data)
	}
}

func chunk8SbomResolve(t *testing.T) {
	dir := chunk8SbomFixture(t, true)
	t.Chdir(dir)

	locked := loadLockedVersions()
	if dep, ok := locked["github.com/foo/bar"]; !ok || dep.Version != "1.2.3" {
		t.Errorf("locked versions = %+v", locked)
	}

	components := resolveSbomComponents(bossManifest{
		Name:         "myapp",
		Dependencies: map[string]string{"github.com/foo/bar": "^1.0.0"},
	})
	if len(components) != 1 || !components[0].Resolved || components[0].Version != "1.2.3" {
		t.Errorf("components = %+v", components)
	}
	if components[0].Purl != "pkg:github/foo/bar@1.2.3" {
		t.Errorf("purl = %q", components[0].Purl)
	}
}

// TestChunk8PkgSpec covers scaffolding a starter manifest.
func TestChunk8PkgSpec(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)

	captureChunk8Stdout(t, func() { runPkgSpec("janus", "2.0.0") })

	data, err := os.ReadFile(filepath.Join(dir, "pubpascal.json"))
	if err != nil {
		t.Fatalf("read manifest: %v", err)
	}
	var manifest map[string]any
	if err := json.Unmarshal(data, &manifest); err != nil {
		t.Fatalf("manifest is not JSON: %v", err)
	}
	if manifest["name"] != "janus" || manifest["version"] != "2.0.0" {
		t.Errorf("manifest = %v", manifest)
	}
}

// TestChunk8PortalLogin covers saving a portal token.
func TestChunk8PortalLogin(t *testing.T) {
	home := chunk8Home(t)

	captureChunk8Stdout(t, func() { runPortalLogin("tok-123") })

	cfg, err := LoadPubPascalConfig()
	if err != nil {
		t.Fatalf("LoadPubPascalConfig: %v", err)
	}
	if cfg.AuthToken != "tok-123" {
		t.Errorf("saved token = %q, want tok-123", cfg.AuthToken)
	}
	_ = home
}

// TestChunk8SplitRepoRefAndUUID covers the remaining pure helpers.
func TestChunk8SplitRepoRefAndUUID(t *testing.T) {
	cases := []struct {
		in          string
		host, owner string
		repo        string
	}{
		{"janus", "github.com", "", "janus"},
		{"acme/janus", "github.com", "acme", "janus"},
		{"gitlab.com/acme/janus", "gitlab.com", "acme", "janus"},
		{"https://github.com/acme/janus.git", "github.com", "acme", "janus"},
	}
	for _, tc := range cases {
		host, owner, repo := splitRepoRef(tc.in)
		if host != tc.host || owner != tc.owner || repo != tc.repo {
			t.Errorf("splitRepoRef(%q) = (%q,%q,%q), want (%q,%q,%q)",
				tc.in, host, owner, repo, tc.host, tc.owner, tc.repo)
		}
	}

	uuid := generateUUID()
	matched, _ := regexp.MatchString(
		`^[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$`, uuid)
	if !matched {
		t.Errorf("generateUUID() = %q, not a v4 UUID", uuid)
	}
	if got := buildPurl("gitlab.com/acme/janus", "1.0.0"); !strings.HasPrefix(got, "pkg:generic/janus@1.0.0?vcs_url=") {
		t.Errorf("non-github purl = %q", got)
	}
}
