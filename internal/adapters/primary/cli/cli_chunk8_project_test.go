//nolint:testpackage // exercises unexported command plumbing
package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/hashload/boss/internal/core/domain"
	"github.com/hashload/boss/pkg/env"
	"github.com/xlab/treeprint"
)

// TestChunk8CraCheck covers the compliant path of 'cra'; the non-compliant
// path exits the process and lives in the child harness.
func TestChunk8CraCheck(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	if err := os.WriteFile(filepath.Join(dir, "SECURITY.md"), []byte("# Policy\n"), 0o600); err != nil {
		t.Fatalf("write SECURITY.md: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, "sbom.cdx.json"), []byte(`{}`), 0o600); err != nil {
		t.Fatalf("write sbom: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, "boss.json"), []byte(`{"name":"x"}`), 0o600); err != nil {
		t.Fatalf("write boss.json: %v", err)
	}

	out := captureChunk8Stdout(t, func() { runCraCheck() })
	if !strings.Contains(out, "100% CRA compliant") {
		t.Errorf("compliant project should pass the check, got %q", out)
	}
}

// TestChunk8CraInit covers the wizard with an explicit email.
func TestChunk8CraInit(t *testing.T) {
	t.Run("generates security policy", func(t *testing.T) {
		dir := t.TempDir()
		t.Chdir(dir)

		captureChunk8Stdout(t, func() { runCraInit("security@example.invalid") })

		data, err := os.ReadFile(filepath.Join(dir, "SECURITY.md"))
		if err != nil {
			t.Fatalf("read SECURITY.md: %v", err)
		}
		if !strings.Contains(string(data), "security@example.invalid") {
			t.Errorf("SECURITY.md does not carry the email:\n%s", data)
		}
	})

	t.Run("keeps an existing policy", func(t *testing.T) {
		dir := t.TempDir()
		t.Chdir(dir)
		if err := os.WriteFile(filepath.Join(dir, "SECURITY.md"), []byte("mine\n"), 0o600); err != nil {
			t.Fatalf("write SECURITY.md: %v", err)
		}

		out := captureChunk8Stdout(t, func() { runCraInit("security@example.invalid") })
		if !strings.Contains(out, "already exists and was left untouched") {
			t.Errorf("existing policy should be kept, got %q", out)
		}
		if data, _ := os.ReadFile(filepath.Join(dir, "SECURITY.md")); string(data) != "mine\n" {
			t.Errorf("existing SECURITY.md was overwritten: %q", data)
		}
	})

	t.Run("generates sbom from boss.json", func(t *testing.T) {
		dir := t.TempDir()
		t.Chdir(dir)
		bossJSON := `{"name":"myapp","version":"1.0.0","dependencies":{"github.com/foo/bar":"^1.0.0"}}`
		if err := os.WriteFile(filepath.Join(dir, "boss.json"), []byte(bossJSON), 0o600); err != nil {
			t.Fatalf("write boss.json: %v", err)
		}

		out := captureChunk8Stdout(t, func() { runCraInit("security@example.invalid") })
		if !strings.Contains(out, "Created 'sbom.cdx.json'") {
			t.Errorf("wizard should generate the SBOM, got %q", out)
		}
		if _, err := os.Stat(filepath.Join(dir, "sbom.cdx.json")); err != nil {
			t.Errorf("sbom.cdx.json was not created: %v", err)
		}
	})
}

// TestChunk8DoCreateProject covers the quiet project scaffolding.
func TestChunk8DoCreateProject(t *testing.T) {
	setChunk8Pkgmanager(t)

	t.Run("delphi app", chunk8CreateDelphiApp)
	t.Run("delphi package", chunk8CreateDelphiPkg)
	t.Run("lazarus app and package", chunk8CreateLazarus)
	t.Run("guid shape", chunk8GUIDShape)
}

func chunk8CreateDelphiApp(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)

	doCreateProject("myapp", "app", "delphi", true)

	for _, want := range []string{"myapp.dpr", "myapp.dproj", "boss.json"} {
		if _, err := os.Stat(filepath.Join(dir, "myapp", want)); err != nil {
			t.Errorf("missing %s: %v", want, err)
		}
	}
	data, err := os.ReadFile(filepath.Join(dir, "myapp", "boss.json"))
	if err != nil {
		t.Fatalf("read boss.json: %v", err)
	}
	var pkg domain.Package
	if err := json.Unmarshal(data, &pkg); err != nil {
		t.Fatalf("boss.json is not valid JSON: %v", err)
	}
	if pkg.Name != "myapp" || pkg.Version != defaultPackageVersion {
		t.Errorf("boss.json = %+v", pkg)
	}
}

func chunk8CreateDelphiPkg(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)

	doCreateProject("mypkg", "pkg", "delphi", true)

	for _, want := range []string{"mypkg.dpk", "mypkg.dproj"} {
		if _, err := os.Stat(filepath.Join(dir, "mypkg", want)); err != nil {
			t.Errorf("missing %s: %v", want, err)
		}
	}
}

func chunk8CreateLazarus(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)

	doCreateProject("lazapp", "app", "lazarus", true)
	for _, want := range []string{"lazapp.lpr", "lazapp.lpi"} {
		if _, err := os.Stat(filepath.Join(dir, "lazapp", want)); err != nil {
			t.Errorf("missing %s: %v", want, err)
		}
	}

	doCreateProject("lazpkg", "pkg", "lazarus", true)
	if _, err := os.Stat(filepath.Join(dir, "lazpkg", "lazpkg.lpk")); err != nil {
		t.Errorf("missing lazpkg.lpk: %v", err)
	}

	// "l" is accepted as an alias for lazarus.
	doCreateProject("lazalias", "app", "l", true)
	if _, err := os.Stat(filepath.Join(dir, "lazalias", "lazalias.lpr")); err != nil {
		t.Errorf("missing lazalias.lpr: %v", err)
	}
}

func chunk8GUIDShape(t *testing.T) {
	guid := generateGUID()
	if len(guid) != 38 || guid[0] != '{' || guid[37] != '}' {
		t.Errorf("generateGUID() = %q", guid)
	}
	if generateGUID() == guid {
		t.Error("two GUIDs should not be identical")
	}
}

// TestChunk8DoInitialization covers 'init --quiet'.
func TestChunk8DoInitialization(t *testing.T) {
	setChunk8Pkgmanager(t)

	t.Run("fresh directory", func(t *testing.T) {
		dir := t.TempDir()
		t.Chdir(dir)

		out := captureChunk8Stdout(t, func() { doInitialization(true) })
		if !strings.Contains(out, `"name"`) {
			t.Errorf("init should print the package JSON, got %q", out)
		}
		data, err := os.ReadFile(filepath.Join(dir, "boss.json"))
		if err != nil {
			t.Fatalf("read boss.json: %v", err)
		}
		var pkg domain.Package
		if err := json.Unmarshal(data, &pkg); err != nil {
			t.Fatalf("boss.json is not valid JSON: %v", err)
		}
		if pkg.Version != defaultPackageVersion || pkg.MainSrc != "./src" {
			t.Errorf("boss.json = %+v", pkg)
		}
	})

	t.Run("print head", func(t *testing.T) {
		out := captureChunk8Stdout(t, func() { printHead() })
		if !strings.Contains(out, "walk you through creating a boss.json") {
			t.Errorf("printHead output wrong: %q", out)
		}
	})
}

// chunk8WriteBossJSON writes a boss.json with the given content into dir.
func chunk8WriteBossJSON(t *testing.T, dir, content string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, "boss.json"), []byte(content), 0o600); err != nil {
		t.Fatalf("write boss.json: %v", err)
	}
}

// TestChunk8PrintDependencies covers the dependencies report.
func TestChunk8PrintDependencies(t *testing.T) {
	setChunk8Pkgmanager(t)
	chunk8Home(t)

	t.Run("no dependencies", chunk8PrintDepsNoDeps)
	t.Run("dependency without installed module", chunk8PrintDepsWithoutModule)
	t.Run("dependency with installed module", chunk8PrintDepsWithModule)
	t.Run("circular dependency", chunk8PrintDepsCircular)
	t.Run("missing boss.json reports no dependencies", chunk8PrintDepsMissingBossJSON)
}

func chunk8PrintDepsNoDeps(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	chunk8WriteBossJSON(t, dir, `{"name":"myapp","version":"1.0.0","dependencies":{}}`)

	out := captureChunk8Stdout(t, func() { printDependencies(false) })
	if !strings.Contains(out, "myapp") {
		t.Errorf("dependencies output should name the project, got %q", out)
	}
}

func chunk8PrintDepsWithoutModule(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	chunk8WriteBossJSON(t, dir, `{"name":"myapp","version":"1.0.0",`+
		`"dependencies":{"github.com/foo/bar":"^1.0.0"}}`)

	out := captureChunk8Stdout(t, func() { printDependencies(true) })
	if !strings.Contains(out, "foo/bar") {
		t.Errorf("dependencies output should list foo/bar, got %q", out)
	}
}

func chunk8PrintDepsWithModule(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	chunk8WriteBossJSON(t, dir, `{"name":"myapp","version":"1.0.0",`+
		`"dependencies":{"github.com/foo/bar":"^1.0.0"}}`)
	moduleDir := filepath.Join(dir, "modules", "bar")
	if err := os.MkdirAll(moduleDir, 0o750); err != nil {
		t.Fatalf("mkdir module: %v", err)
	}
	chunk8WriteBossJSON(t, moduleDir, `{"name":"bar","version":"1.0.0",`+
		`"dependencies":{"github.com/acme/baz":"^2.0.0"}}`)

	out := captureChunk8Stdout(t, func() { printDependencies(false) })
	if !strings.Contains(out, "foo/bar") || !strings.Contains(out, "acme/baz") {
		t.Errorf("dependencies output should nest the module deps, got %q", out)
	}
}

func chunk8PrintDepsCircular(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	chunk8WriteBossJSON(t, dir, `{"name":"myapp","version":"1.0.0",`+
		`"dependencies":{"github.com/foo/bar":"^1.0.0"}}`)
	moduleDir := filepath.Join(dir, "modules", "bar")
	if err := os.MkdirAll(moduleDir, 0o750); err != nil {
		t.Fatalf("mkdir module: %v", err)
	}
	chunk8WriteBossJSON(t, moduleDir, `{"name":"bar","version":"1.0.0",`+
		`"dependencies":{"github.com/foo/bar":"^1.0.0"}}`)

	out := captureChunk8Stdout(t, func() { printDependencies(false) })
	if !strings.Contains(out, "circular dependency") {
		t.Errorf("circular dependency should be flagged, got %q", out)
	}
}

// chunk8PrintDepsMissingBossJSON covers the empty-package behavior:
// LoadCurrent returns an empty package (no error) when boss.json is
// missing, so these commands report that there is nothing to do.
func chunk8PrintDepsMissingBossJSON(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)

	out := captureChunk8Stdout(t, func() { printDependencies(false) })
	if !strings.Contains(out, ":") {
		t.Errorf("dependencies output for an empty package = %q", out)
	}

	out = captureChunk8Stdout(t, func() { updateWithSelect(false) })
	if !strings.Contains(out, "No dependencies found in boss.json") {
		t.Errorf("update output = %q", out)
	}

	out = captureChunk8Stdout(t, func() { uninstallWithSelect(false) })
	if !strings.Contains(out, "No dependencies found in boss.json") {
		t.Errorf("uninstall output = %q", out)
	}
}

// chunk8SeedDepCache clones src as a bare repository into the boss cache
// for dep and writes its version list, so GetDependency succeeds offline
// and LoadRepositoryData finds the versions.
func chunk8SeedDepCache(t *testing.T, dep domain.Dependency, versions []string) {
	t.Helper()

	src := filepath.Join(t.TempDir(), "src")
	initRepo(t, src)
	runGit(t, src, "tag", "v1.2.0")

	cacheDir := filepath.Join(env.GetCacheDir(), dep.HashName())
	runGit(t, t.TempDir(), "clone", "--bare", src, cacheDir)

	infoDir := filepath.Join(env.GetCacheDir(), "info")
	if err := os.MkdirAll(infoDir, 0o750); err != nil {
		t.Fatalf("mkdir info: %v", err)
	}
	info, err := json.Marshal(domain.RepoInfo{Key: dep.HashName(), Name: dep.Name(), Versions: versions})
	if err != nil {
		t.Fatalf("marshal info: %v", err)
	}
	if err := os.WriteFile(filepath.Join(infoDir, dep.HashName()+".json"), info, 0o600); err != nil {
		t.Fatalf("write info: %v", err)
	}
}

// TestChunk8IsOutdated covers the outdated check against a seeded local cache.
func TestChunk8IsOutdated(t *testing.T) {
	requireGit(t)
	home := chunk8Home(t)
	_ = home
	dep := domain.ParseDependency("github.com/foo/bar", "^1.0.0")
	chunk8SeedDepCache(t, dep, []string{"1.2.0"})

	t.Run("outdated", func(t *testing.T) {
		status, version := isOutdated(dep, "1.0.0")
		if status != outdated || version != "1.2.0" {
			t.Errorf("isOutdated = (%v, %q), want (outdated, \"1.2.0\")", status, version)
		}
	})

	t.Run("up to date", func(t *testing.T) {
		status, version := isOutdated(dep, "1.2.0")
		if status != updated || version != "" {
			t.Errorf("isOutdated = (%v, %q), want (updated, \"\")", status, version)
		}
	})

	t.Run("non-semver locked version is branch based", func(t *testing.T) {
		status, _ := isOutdated(dep, "main")
		if status != usingBranch {
			t.Errorf("isOutdated with a branch version = %v, want usingBranch", status)
		}
	})

	t.Run("cache update failure is up to date", func(t *testing.T) {
		other := domain.ParseDependency("127.0.0.1:1/foo/baz", "^1.0.0")
		status, version := isOutdated(other, "1.0.0")
		if status != updated || version != "" {
			t.Errorf("isOutdated = (%v, %q), want (updated, \"\")", status, version)
		}
	})

	t.Run("print single dependency statuses", func(t *testing.T) {
		lock := domain.PackageLock{Installed: map[string]domain.LockedDependency{
			dep.GetKey(): {Version: "1.0.0"},
		}}
		tree := treeprint.New()

		out := printSingleDependency(&dep, lock, tree, false)
		if out == nil {
			t.Error("printSingleDependency should return a tree")
		}
		text := tree.String()
		if !strings.Contains(text, "outdated (1.2.0)") {
			t.Errorf("dependency tree should flag the outdated version, got %q", text)
		}
		_ = printSingleDependency(&dep, lock, tree, true)
	})
}
