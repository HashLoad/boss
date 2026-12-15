//nolint:testpackage // Testing internal implementation details
package installer

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/hashload/boss/internal/core/domain"
)

func writeBossJSON(t *testing.T, dir, name, version, dependencies string) {
	t.Helper()

	if err := os.MkdirAll(dir, 0755); err != nil {
		t.Fatalf("failed to create dir %s: %v", dir, err)
	}
	content := `{"name": "` + name + `", "version": "` + version + `", "dependencies": ` + dependencies + `}`
	if err := os.WriteFile(filepath.Join(dir, "boss.json"), []byte(content), 0600); err != nil {
		t.Fatalf("failed to write boss.json in %s: %v", dir, err)
	}
}

func newLocalInstallContext(pkg *domain.Package, modulesDir string) *installContext {
	return &installContext{
		rootLocked:    &pkg.Lock,
		root:          pkg,
		visited:       make(map[string]bool),
		progress:      NewProgressTracker(nil),
		lockSvc:       createLockService(),
		modulesDir:    modulesDir,
		options:       InstallOptions{},
		requestedDeps: map[string]bool{"mylib": true},
	}
}

// TestInstallLocalModule_LinksFolderAndInstallsSubDependencies covers the
// issue #109 flow end to end: `cd sample && boss install ../mylib` links
// modules/mylib to the parent folder without copying its files, installs
// the folder's own dependencies, and records the local path in the lock.
//
// The library's sub-dependency is a nested local folder ("./sublib",
// relative to the library), and the project has a decoy folder with the
// same name but a different version: the link and the lock must point at
// the library's folder, proving the key was rebased to the project dir.
func TestInstallLocalModule_LinksFolderAndInstallsSubDependencies(t *testing.T) {
	installPackageManager(t)

	root := t.TempDir()
	projectDir := filepath.Join(root, "sample")
	modulesDir := filepath.Join(projectDir, "modules")
	libDir := filepath.Join(root, "mylib")

	writeBossJSON(t, libDir, "mylib", "1.2.3", `{"./sublib": ">0.0.0"}`)
	writeBossJSON(t, filepath.Join(libDir, "sublib"), "sublib", "9.9.9", `{}`)
	writeBossJSON(t, filepath.Join(projectDir, "sublib"), "sublib", "0.0.1", `{}`)
	if err := os.WriteFile(filepath.Join(libDir, "mylib.pas"), []byte("unit mylib;"), 0600); err != nil {
		t.Fatalf("failed to write library source: %v", err)
	}
	t.Chdir(projectDir)

	pkg := domain.NewPackage()
	pkg.Name = "sample"
	pkg.Lock = domain.PackageLock{Installed: make(map[string]domain.LockedDependency)}

	ctx := newLocalInstallContext(pkg, modulesDir)
	dep := domain.Dependency{Repository: "../mylib"}
	if err := ctx.ensureSingleModule(pkg, dep); err != nil {
		t.Fatalf("ensureSingleModule() for a local folder failed: %v", err)
	}

	assertSymlinkTo(t, filepath.Join(modulesDir, "mylib"), libDir)
	assertSymlinkTo(t, filepath.Join(modulesDir, "sublib"), filepath.Join(libDir, "sublib"))

	// The library source is visible through the link, but modules/mylib is
	// a link, not a copy of the folder.
	if _, err := os.Stat(filepath.Join(modulesDir, "mylib", "mylib.pas")); err != nil {
		t.Errorf("expected library source to be visible under modules/mylib: %v", err)
	}

	locked, ok := pkg.Lock.Installed["../mylib"]
	if !ok {
		t.Fatalf("expected lock entry for %q, got keys: %v", "../mylib", lockKeys(pkg))
	}
	if locked.Name != "mylib" {
		t.Errorf("lock entry name = %q, want %q", locked.Name, "mylib")
	}
	if locked.Version != "1.2.3" {
		t.Errorf("lock entry version = %q, want %q (the library's own boss.json version)", locked.Version, "1.2.3")
	}

	subLocked, ok := pkg.Lock.Installed["../mylib/sublib"]
	if !ok {
		t.Fatalf("expected lock entry for the nested local dependency %q, got keys: %v", "../mylib/sublib", lockKeys(pkg))
	}
	if subLocked.Version != "9.9.9" {
		t.Errorf("nested lock entry version = %q, want %q (the library's sublib, not the project's decoy)",
			subLocked.Version, "9.9.9")
	}

	// A second install keeps the same links instead of failing or copying.
	ctx2 := newLocalInstallContext(pkg, modulesDir)
	if err := ctx2.ensureSingleModule(pkg, domain.Dependency{Repository: "../mylib"}); err != nil {
		t.Fatalf("second ensureSingleModule() failed: %v", err)
	}
	assertSymlinkTo(t, filepath.Join(modulesDir, "mylib"), libDir)
}

func TestInstallLocalModule_WithoutBossJSON(t *testing.T) {
	installPackageManager(t)

	root := t.TempDir()
	projectDir := filepath.Join(root, "sample")
	modulesDir := filepath.Join(projectDir, "modules")
	if err := os.MkdirAll(filepath.Join(root, "noboss"), 0755); err != nil {
		t.Fatalf("failed to create folder without boss.json: %v", err)
	}
	if err := os.MkdirAll(projectDir, 0755); err != nil {
		t.Fatalf("failed to create project dir: %v", err)
	}
	t.Chdir(projectDir)

	pkg := domain.NewPackage()
	pkg.Lock = domain.PackageLock{Installed: make(map[string]domain.LockedDependency)}
	ctx := newLocalInstallContext(pkg, modulesDir)

	err := ctx.installLocalModule(domain.Dependency{Repository: "../noboss"}, "noboss")
	if err == nil {
		t.Fatal("expected an error for a local folder without boss.json, got nil")
	}
	if !strings.Contains(err.Error(), "boss.json") {
		t.Errorf("error = %q, want it to mention boss.json", err.Error())
	}
}

func TestInstallLocalModule_ProjectItself(t *testing.T) {
	installPackageManager(t)

	root := t.TempDir()
	projectDir := filepath.Join(root, "sample")
	modulesDir := filepath.Join(projectDir, "modules")
	if err := os.MkdirAll(projectDir, 0755); err != nil {
		t.Fatalf("failed to create project dir: %v", err)
	}
	t.Chdir(projectDir)

	pkg := domain.NewPackage()
	pkg.Lock = domain.PackageLock{Installed: make(map[string]domain.LockedDependency)}
	ctx := newLocalInstallContext(pkg, modulesDir)

	err := ctx.installLocalModule(domain.Dependency{Repository: "."}, "sample")
	if err == nil {
		t.Fatal("expected an error for installing the project itself, got nil")
	}
	if !strings.Contains(err.Error(), "project itself") {
		t.Errorf("error = %q, want it to say the folder is the project itself", err.Error())
	}
}

func TestInstallLocalModule_MissingFolder(t *testing.T) {
	installPackageManager(t)

	root := t.TempDir()
	projectDir := filepath.Join(root, "sample")
	modulesDir := filepath.Join(projectDir, "modules")
	if err := os.MkdirAll(projectDir, 0755); err != nil {
		t.Fatalf("failed to create project dir: %v", err)
	}
	t.Chdir(projectDir)

	pkg := domain.NewPackage()
	pkg.Lock = domain.PackageLock{Installed: make(map[string]domain.LockedDependency)}
	ctx := newLocalInstallContext(pkg, modulesDir)

	err := ctx.installLocalModule(domain.Dependency{Repository: "../does-not-exist"}, "does-not-exist")
	if err == nil {
		t.Fatal("expected an error for a missing local folder, got nil")
	}
}

func TestRebaseLocalDependencies(t *testing.T) {
	root := t.TempDir()
	projectDir := filepath.Join(root, "sample")
	libDir := filepath.Join(root, "mylib")
	if err := os.MkdirAll(projectDir, 0755); err != nil {
		t.Fatalf("failed to create project dir: %v", err)
	}
	t.Chdir(projectDir)

	pkg := &domain.Package{Dependencies: map[string]string{
		"./sublib":              ">0.0.0",
		"../otherlib":           ">0.0.0",
		"github.com/hashload/x": "^1.0.0",
	}}
	rebaseLocalDependencies(pkg, libDir)

	if _, ok := pkg.Dependencies["../mylib/sublib"]; !ok {
		t.Errorf("expected ./sublib to be rebased to ../mylib/sublib, got %v", pkg.Dependencies)
	}
	if _, ok := pkg.Dependencies["../otherlib"]; !ok {
		t.Errorf("expected ../otherlib to stay ../otherlib, got %v", pkg.Dependencies)
	}
	if _, ok := pkg.Dependencies["github.com/hashload/x"]; !ok {
		t.Errorf("expected remote dependency to be untouched, got %v", pkg.Dependencies)
	}
}

func assertSymlinkTo(t *testing.T, linkPath, target string) {
	t.Helper()

	info, err := os.Lstat(linkPath)
	if err != nil {
		t.Fatalf("expected %s to exist: %v", linkPath, err)
	}
	if info.Mode()&os.ModeSymlink == 0 {
		t.Fatalf("expected %s to be a symlink, got mode %v (files must not be copied)", linkPath, info.Mode())
	}
	resolved, err := filepath.EvalSymlinks(linkPath)
	if err != nil {
		t.Fatalf("failed to resolve symlink %s: %v", linkPath, err)
	}
	want, err := filepath.EvalSymlinks(target)
	if err != nil {
		t.Fatalf("failed to resolve target %s: %v", target, err)
	}
	if resolved != want {
		t.Errorf("symlink %s points at %s, want %s", linkPath, resolved, want)
	}
}

func lockKeys(pkg *domain.Package) []string {
	keys := make([]string, 0, len(pkg.Lock.Installed))
	for key := range pkg.Lock.Installed {
		keys = append(keys, key)
	}
	return keys
}

// TestInstallLocalModule_ParentFolder covers the exact issue #109 example:
// `cd sample && boss install ../`, where the sample project lives inside
// the library folder. The stored key is ".." and the module is named after
// the parent folder.
func TestInstallLocalModule_ParentFolder(t *testing.T) {
	installPackageManager(t)

	root := t.TempDir()
	libDir := filepath.Join(root, "mylib")
	projectDir := filepath.Join(libDir, "sample")
	modulesDir := filepath.Join(projectDir, "modules")

	writeBossJSON(t, libDir, "mylib", "1.2.3", `{}`)
	if err := os.WriteFile(filepath.Join(libDir, "mylib.pas"), []byte("unit mylib;"), 0600); err != nil {
		t.Fatalf("failed to write library source: %v", err)
	}
	if err := os.MkdirAll(projectDir, 0755); err != nil {
		t.Fatalf("failed to create project dir: %v", err)
	}
	t.Chdir(projectDir)

	pkg := domain.NewPackage()
	pkg.Name = "sample"
	pkg.Lock = domain.PackageLock{Installed: make(map[string]domain.LockedDependency)}

	ctx := newLocalInstallContext(pkg, modulesDir)
	if err := ctx.ensureSingleModule(pkg, domain.Dependency{Repository: ".."}); err != nil {
		t.Fatalf("ensureSingleModule() for the parent folder failed: %v", err)
	}

	assertSymlinkTo(t, filepath.Join(modulesDir, "mylib"), libDir)

	locked, ok := pkg.Lock.Installed[".."]
	if !ok {
		t.Fatalf("expected lock entry for %q, got keys: %v", "..", lockKeys(pkg))
	}
	if locked.Name != "mylib" {
		t.Errorf("lock entry name = %q, want %q", locked.Name, "mylib")
	}
	if locked.Version != "1.2.3" {
		t.Errorf("lock entry version = %q, want %q", locked.Version, "1.2.3")
	}
}
