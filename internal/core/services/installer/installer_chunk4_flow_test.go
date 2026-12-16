//nolint:testpackage // Testing internal implementation details
package installer

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/go-git/go-billy/v5/osfs"
	goGit "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"
	gitcache "github.com/go-git/go-git/v5/plumbing/cache"
	"github.com/go-git/go-git/v5/plumbing/object"
	gitfilesystem "github.com/go-git/go-git/v5/storage/filesystem"
	git "github.com/hashload/boss/internal/adapters/secondary/git"
	"github.com/hashload/boss/internal/core/domain"
	"github.com/hashload/boss/internal/core/ports"
	"github.com/hashload/boss/internal/core/services/cache"
	"github.com/hashload/boss/pkg/env"
	"github.com/hashload/boss/pkg/msg"
	"github.com/hashload/boss/utils"
)

// chunk4NewContext builds an install context for a temp project directory
// with an embedded-git config and a Null progress tracker. The caller must
// have chdir'd into the project directory first: newInstallContext reads
// the modules directory from the environment.
//
//nolint:staticcheck // Test helper mirrors NewDependencyManager's GitClient parameter
func chunk4NewContext(
	t *testing.T, pkg *domain.Package, options InstallOptions, gitClient ports.GitClient,
) *installContext {
	t.Helper()
	if pkg.Lock.Installed == nil {
		pkg.Lock.Installed = make(map[string]domain.LockedDependency)
	}
	ctx := newInstallContext(&env.Configuration{GitEmbedded: true}, pkg, options, nullProgress())
	if gitClient != nil {
		ctx.depManager = NewDependencyManager(
			&env.Configuration{GitEmbedded: true},
			gitClient,
			NewDependencyCache(),
			cache.NewCacheService(newCountingFileSystem()),
		)
	}
	return ctx
}

// chunk4ErrorGitClient is a GitClient whose clone and update always fail.
type chunk4ErrorGitClient struct{}

func (chunk4ErrorGitClient) CloneCache(domain.Dependency) (*goGit.Repository, error) {
	return nil, errors.New("clone failed")
}

func (chunk4ErrorGitClient) UpdateCache(domain.Dependency) (*goGit.Repository, error) {
	return nil, errors.New("update failed")
}

func (chunk4ErrorGitClient) GetRepository(domain.Dependency) *goGit.Repository { return nil }
func (chunk4ErrorGitClient) GetVersions(*goGit.Repository, domain.Dependency) []*plumbing.Reference {
	return nil
}
func (chunk4ErrorGitClient) GetByTag(*goGit.Repository, string) *plumbing.Reference { return nil }
func (chunk4ErrorGitClient) GetMain(*goGit.Repository) (ports.Branch, error) {
	return nil, errors.New("no main branch")
}
func (chunk4ErrorGitClient) GetTagsShortName(*goGit.Repository) []string { return nil }
func (chunk4ErrorGitClient) CloneCacheWithContext(context.Context, domain.Dependency) (*goGit.Repository, error) {
	return nil, errors.New("clone failed")
}
func (chunk4ErrorGitClient) UpdateCacheWithContext(context.Context, domain.Dependency) (*goGit.Repository, error) {
	return nil, errors.New("update failed")
}

func TestCloneDependency_Success(t *testing.T) {
	chunk4TestEnv(t)
	dep := domain.ParseDependency("example.com/test/dep", "^1.0.0")
	gitClient := &fakeGitClient{}
	pkg := &domain.Package{Dependencies: map[string]string{dep.Repository: "^1.0.0"}}
	ctx := chunk4NewContext(t, pkg, InstallOptions{}, gitClient)

	if err := ctx.cloneDependency(dep, dep.Name()); err != nil {
		t.Fatalf("cloneDependency() error = %v", err)
	}
	if gitClient.cloneCalls != 1 {
		t.Errorf("cloneDependency() should clone once, got %d clone calls", gitClient.cloneCalls)
	}
}

func TestCloneDependency_FailingClient(t *testing.T) {
	chunk4TestEnv(t)
	dep := domain.ParseDependency("example.com/test/dep", "^1.0.0")
	pkg := &domain.Package{Dependencies: map[string]string{dep.Repository: "^1.0.0"}}
	ctx := chunk4NewContext(t, pkg, InstallOptions{}, chunk4ErrorGitClient{})

	if err := ctx.cloneDependency(dep, dep.Name()); err == nil {
		t.Error("cloneDependency() with a failing git client should return an error")
	}
}

func TestCheckIfUpToDate_TagFastPath(t *testing.T) {
	fx := newUpToDateFixture(t)
	ctx := fx.newContext("v1.0.0", true)
	repository := git.TryGetRepository(fx.dep)
	if repository == nil {
		t.Fatal("TryGetRepository() returned nil for the fixture")
	}
	// A tag checkout leaves HEAD detached (Head().Name() is "HEAD"), so
	// point HEAD at the tag reference to build the state the fast path
	// checks for: HEAD already at the resolved tag.
	tagRef := plumbing.NewTagReferenceName("v1.0.0")
	if err := repository.Storer.SetReference(plumbing.NewSymbolicReference(plumbing.HEAD, tagRef)); err != nil {
		t.Fatal(err)
	}

	skip, err := ctx.checkIfUpToDate(fx.dep, fx.dep.Name(), repository, tagRef)
	if err != nil {
		t.Fatalf("checkIfUpToDate() error = %v", err)
	}
	if !skip {
		t.Error("checkIfUpToDate() should skip a clean checkout at the locked tag")
	}
	if ctx.skipped != 1 {
		t.Errorf("skipped = %d, want 1", ctx.skipped)
	}
}

func TestCheckIfUpToDate_DirtyWorktree(t *testing.T) {
	fx := newUpToDateFixture(t)
	ctx := fx.newContext("v1.0.0", true)
	repository := git.TryGetRepository(fx.dep)
	if repository == nil {
		t.Fatal("TryGetRepository() returned nil for the fixture")
	}
	if err := os.WriteFile(filepath.Join(fx.depDir, "unit.pas"), []byte("unit one;\n// modified\n"), 0644); err != nil {
		t.Fatal(err)
	}

	skip, err := ctx.checkIfUpToDate(fx.dep, fx.dep.Name(), repository, plumbing.NewTagReferenceName("v1.0.0"))
	if err != nil {
		t.Fatalf("checkIfUpToDate() error = %v", err)
	}
	if skip {
		t.Error("checkIfUpToDate() should not skip a dirty worktree")
	}
}

func TestCheckIfUpToDate_BareRepoAndEmptyRepo(t *testing.T) {
	fx := newUpToDateFixture(t)
	ctx := fx.newContext("v1.0.0", true)

	bare, err := goGit.PlainInit(t.TempDir(), true)
	if err != nil {
		t.Fatal(err)
	}
	_, err = ctx.checkIfUpToDate(fx.dep, fx.dep.Name(), bare, plumbing.NewTagReferenceName("v1.0.0"))
	if err == nil {
		t.Error("checkIfUpToDate() on a bare repository should return an error")
	}

	empty, err := goGit.PlainInit(t.TempDir(), false)
	if err != nil {
		t.Fatal(err)
	}
	_, err = ctx.checkIfUpToDate(fx.dep, fx.dep.Name(), empty, plumbing.NewTagReferenceName("v1.0.0"))
	if err == nil {
		t.Error("checkIfUpToDate() on a repository without commits should return an error")
	}
}

// chunk4PrunedFixture is an up-to-date fixture whose dependency declares
// mainsrc "src/" and whose docs/ file was deleted after the lock hash was
// taken: the only git change is a deleted file outside mainsrc.
type chunk4PrunedFixture struct {
	dep        domain.Dependency
	depDir     string
	newContext func(lockedVersion string, useLocked bool, args ...string) *installContext
}

// chunk4BuildPrunedRepo creates the repository for the pruned fixture:
// two commits, tags v1.0.0 and v1.1.0, checked out at v1.0.0, with the
// docs/ file deleted afterwards (it lies outside mainsrc "src/").
func chunk4BuildPrunedRepo(t *testing.T, depDir, cacheDir string) *goGit.Worktree {
	t.Helper()
	storage := gitfilesystem.NewStorage(osfs.New(cacheDir), gitcache.NewObjectLRUDefault())
	repo, err := goGit.Init(storage, osfs.New(depDir))
	if err != nil {
		t.Fatal(err)
	}
	wt, err := repo.Worktree()
	if err != nil {
		t.Fatal(err)
	}
	writeFile := func(name, content string) {
		t.Helper()
		file, err := wt.Filesystem.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := file.Write([]byte(content)); err != nil {
			t.Fatal(err)
		}
		if err := file.Close(); err != nil {
			t.Fatal(err)
		}
	}
	commit := func(message string) plumbing.Hash {
		t.Helper()
		for _, name := range []string{"boss.json", "src/unit.pas", "docs/readme.txt"} {
			if _, err := wt.Add(name); err != nil {
				t.Fatal(err)
			}
		}
		hash, err := wt.Commit(message, &goGit.CommitOptions{
			Author: &object.Signature{Name: "test", Email: "test@example.com", When: time.Now()},
		})
		if err != nil {
			t.Fatal(err)
		}
		return hash
	}

	writeFile("boss.json", `{"name": "dep", "version": "1.0.0", "mainsrc": "src/"}`+"\n")
	writeFile("src/unit.pas", "unit one;\n")
	writeFile("docs/readme.txt", "docs\n")
	commitV1 := commit("v1.0.0")
	if _, err := repo.CreateTag("v1.0.0", commitV1, nil); err != nil {
		t.Fatal(err)
	}
	writeFile("src/unit.pas", "unit one;\n// v1.1 change\n")
	commitV2 := commit("v1.1.0")
	if _, err := repo.CreateTag("v1.1.0", commitV2, &goGit.CreateTagOptions{
		Tagger:  &object.Signature{Name: "test", Email: "test@example.com", When: time.Now()},
		Message: "release v1.1.0",
	}); err != nil {
		t.Fatal(err)
	}
	if err := wt.Checkout(&goGit.CheckoutOptions{Branch: plumbing.NewTagReferenceName("v1.0.0")}); err != nil {
		t.Fatal(err)
	}
	// Delete the file outside mainsrc, then take the lock hash: the pruned
	// tree is the hash the lock records.
	if err := os.Remove(filepath.Join(depDir, "docs", "readme.txt")); err != nil {
		t.Fatal(err)
	}
	return wt
}

func chunk4NewPrunedFixture(t *testing.T) *chunk4PrunedFixture {
	t.Helper()
	projDir := t.TempDir()
	bossHome := t.TempDir()
	t.Setenv("BOSS_HOME", bossHome)
	t.Chdir(projDir)

	dep := domain.ParseDependency("example.com/test/dep", "^1.0.0")
	depDir := filepath.Join(projDir, "modules", dep.Name())
	cacheDir := filepath.Join(bossHome, "cache", dep.HashName())
	if err := os.MkdirAll(depDir, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(cacheDir, 0755); err != nil {
		t.Fatal(err)
	}
	chunk4BuildPrunedRepo(t, depDir, cacheDir)

	progress := nullProgress()
	newContext := func(lockedVersion string, useLocked bool, args ...string) *installContext {
		pkg := &domain.Package{
			Lock: domain.PackageLock{Installed: map[string]domain.LockedDependency{}},
		}
		if lockedVersion != "" {
			pkg.Lock.Installed[dep.GetKey()] = domain.LockedDependency{
				Name:    dep.Name(),
				Version: lockedVersion,
				Hash:    utils.HashDir(depDir),
			}
		}
		return newInstallContext(env.GlobalConfiguration(), pkg,
			InstallOptions{LockedVersion: useLocked, Args: args}, progress)
	}
	return &chunk4PrunedFixture{dep: dep, depDir: depDir, newContext: newContext}
}

func TestCheckIfUpToDate_PrunedFilesDoNotForceReinstall(t *testing.T) {
	fx := chunk4NewPrunedFixture(t)
	ctx := fx.newContext("v1.0.0", true)
	repository := git.TryGetRepository(fx.dep)
	if repository == nil {
		t.Fatal("TryGetRepository() returned nil for the fixture")
	}
	// Same HEAD setup as the tag fast-path test: point HEAD at the tag
	// reference so the resolved reference matches the current one.
	tagRef := plumbing.NewTagReferenceName("v1.0.0")
	if err := repository.Storer.SetReference(plumbing.NewSymbolicReference(plumbing.HEAD, tagRef)); err != nil {
		t.Fatal(err)
	}

	skip, err := ctx.checkIfUpToDate(fx.dep, fx.dep.Name(), repository, tagRef)
	if err != nil {
		t.Fatalf("checkIfUpToDate() error = %v", err)
	}
	if !skip {
		t.Error("checkIfUpToDate() should skip when the only change is a deleted file outside mainsrc")
	}
}

func TestCheckIfUpToDateFromLock_Chunk4FastPath(t *testing.T) {
	t.Run("up to date", func(t *testing.T) {
		fx := newUpToDateFixture(t)
		ctx := fx.newContext("v1.0.0", true)
		if !ctx.checkIfUpToDateFromLock(fx.dep, fx.dep.Name()) {
			t.Error("checkIfUpToDateFromLock() should return true for a clean checkout at the locked tag")
		}
	})

	t.Run("locked version off", func(t *testing.T) {
		fx := newUpToDateFixture(t)
		ctx := fx.newContext("v1.0.0", false)
		if ctx.checkIfUpToDateFromLock(fx.dep, fx.dep.Name()) {
			t.Error("checkIfUpToDateFromLock() should return false when LockedVersion is off")
		}
	})

	t.Run("force update", func(t *testing.T) {
		fx := newUpToDateFixture(t)
		pkg := &domain.Package{
			Lock: domain.PackageLock{Installed: map[string]domain.LockedDependency{
				fx.dep.GetKey(): {Name: fx.dep.Name(), Version: "v1.0.0", Hash: utils.HashDir(fx.depDir)},
			}},
		}
		ctx := newInstallContext(env.GlobalConfiguration(), pkg,
			InstallOptions{LockedVersion: true, ForceUpdate: []string{fx.dep.Repository}}, nullProgress())
		if ctx.checkIfUpToDateFromLock(fx.dep, fx.dep.Name()) {
			t.Error("checkIfUpToDateFromLock() should return false for a force-updated dependency")
		}
	})

	t.Run("unparseable requested version", func(t *testing.T) {
		fx := newUpToDateFixture(t)
		ctx := fx.newContext("v1.0.0", true)
		dep := domain.ParseDependency("example.com/test/dep", "bogus")
		if ctx.checkIfUpToDateFromLock(dep, dep.Name()) {
			t.Error("checkIfUpToDateFromLock() should return false for an unparseable requested version")
		}
	})
}

func TestCheckIfUpToDateFromLock_Chunk4MissingState(t *testing.T) {
	t.Run("missing module dir", func(t *testing.T) {
		fx := newUpToDateFixture(t)
		ctx := fx.newContext("v1.0.0", true)
		if err := os.RemoveAll(fx.depDir); err != nil {
			t.Fatal(err)
		}
		if ctx.checkIfUpToDateFromLock(fx.dep, fx.dep.Name()) {
			t.Error("checkIfUpToDateFromLock() should return false when the module directory is missing")
		}
	})

	t.Run("missing cache dir", func(t *testing.T) {
		fx := newUpToDateFixture(t)
		ctx := fx.newContext("v1.0.0", true)
		if err := os.RemoveAll(filepath.Join(env.GetCacheDir(), fx.dep.HashName())); err != nil {
			t.Fatal(err)
		}
		if ctx.checkIfUpToDateFromLock(fx.dep, fx.dep.Name()) {
			t.Error("checkIfUpToDateFromLock() should return false when the cache directory is missing")
		}
	})

	t.Run("unopenable cache", func(t *testing.T) {
		fx := newUpToDateFixture(t)
		ctx := fx.newContext("v1.0.0", true)
		cacheDir := filepath.Join(env.GetCacheDir(), fx.dep.HashName())
		if err := os.RemoveAll(cacheDir); err != nil {
			t.Fatal(err)
		}
		if err := os.MkdirAll(cacheDir, 0755); err != nil {
			t.Fatal(err)
		}
		if ctx.checkIfUpToDateFromLock(fx.dep, fx.dep.Name()) {
			t.Error("checkIfUpToDateFromLock() should return false when the cache cannot be opened")
		}
	})

	t.Run("head at another tag", func(t *testing.T) {
		fx := newUpToDateFixture(t)
		ctx := fx.newContext("v1.0.0", true)
		if err := fx.wt.Checkout(&goGit.CheckoutOptions{Branch: plumbing.NewTagReferenceName("v1.1.0")}); err != nil {
			t.Fatal(err)
		}
		if ctx.checkIfUpToDateFromLock(fx.dep, fx.dep.Name()) {
			t.Error("checkIfUpToDateFromLock() should return false when HEAD is at a different tag")
		}
	})

	t.Run("missing artifacts", func(t *testing.T) {
		fx := newUpToDateFixture(t)
		pkg := &domain.Package{
			Lock: domain.PackageLock{Installed: map[string]domain.LockedDependency{
				fx.dep.GetKey(): {
					Name:    fx.dep.Name(),
					Version: "v1.0.0",
					Hash:    utils.HashDir(fx.depDir),
					Artifacts: domain.DependencyArtifacts{
						Bin: []string{"missing.exe"},
					},
				},
			}},
		}
		ctx := newInstallContext(env.GlobalConfiguration(), pkg,
			InstallOptions{LockedVersion: true}, nullProgress())
		if ctx.checkIfUpToDateFromLock(fx.dep, fx.dep.Name()) {
			t.Error("checkIfUpToDateFromLock() should return false when a locked artifact is missing")
		}
	})
}

func TestInstallDependency_TagAndBranch(t *testing.T) {
	installPackageManager(t)
	home := chunk4TestEnv(t)
	_ = home
	fx := chunk4SetupRemote(t)
	config := &env.Configuration{GitEmbedded: true}
	client := NewDefaultGitClient(config)
	repo, err := client.CloneCache(fx.dep)
	if err != nil {
		t.Fatalf("CloneCache() error = %v", err)
	}
	pkg := &domain.Package{Dependencies: map[string]string{fx.dep.Repository: "1.0.0"}}
	ctx := chunk4NewContext(t, pkg, InstallOptions{}, nil)

	if err := ctx.installDependency(fx.dep, fx.dep.Name(), repo, plumbing.NewTagReferenceName("v1.0.0")); err != nil {
		t.Fatalf("installDependency(tag) error = %v", err)
	}
	if _, err := os.Stat(filepath.Join(env.GetModulesDir(), fx.dep.ShortName(), "boss.json")); err != nil {
		t.Errorf("installDependency(tag) should check the module out under modules/: %v", err)
	}
	if got := ctx.progress.Summary(); got.Installed != 1 {
		t.Errorf("installDependency(tag) summary = %+v, want Installed 1", got)
	}

	// A branch reference additionally pulls the latest commits.
	if err := ctx.installDependency(fx.dep, fx.dep.Name(), repo, plumbing.NewBranchReferenceName("main")); err != nil {
		t.Fatalf("installDependency(branch) error = %v", err)
	}
}

func TestInstallDependency_BadReference(t *testing.T) {
	installPackageManager(t)
	chunk4TestEnv(t)
	fx := chunk4SetupRemote(t)
	config := &env.Configuration{GitEmbedded: true}
	client := NewDefaultGitClient(config)
	repo, err := client.CloneCache(fx.dep)
	if err != nil {
		t.Fatalf("CloneCache() error = %v", err)
	}
	pkg := &domain.Package{Dependencies: map[string]string{fx.dep.Repository: "1.0.0"}}
	ctx := chunk4NewContext(t, pkg, InstallOptions{}, nil)

	if err := ctx.installDependency(fx.dep, fx.dep.Name(), repo, plumbing.NewTagReferenceName("nope")); err == nil {
		t.Error("installDependency() with an unknown tag should return an error")
	}
}

func TestEnsureSingleModule_VisitedDuplicateAndFastPath(t *testing.T) {
	t.Run("remote install then duplicate is a no-op", func(t *testing.T) {
		installPackageManager(t)
		chunk4TestEnv(t)
		fx := chunk4SetupRemote(t)
		pkg := &domain.Package{Dependencies: map[string]string{fx.dep.Repository: "1.0.0"}}
		ctx := chunk4NewContext(t, pkg, InstallOptions{}, nil)

		if err := ctx.ensureSingleModule(pkg, fx.dep); err != nil {
			t.Fatalf("ensureSingleModule() error = %v", err)
		}
		if _, err := os.Stat(filepath.Join(env.GetModulesDir(), fx.dep.ShortName(), "boss.json")); err != nil {
			t.Errorf("ensureSingleModule() should install the module: %v", err)
		}
		installed := ctx.progress.Summary().Installed
		if installed != 1 {
			t.Errorf("summary after first install = %+v, want Installed 1", ctx.progress.Summary())
		}
		if err := ctx.ensureSingleModule(pkg, fx.dep); err != nil {
			t.Fatalf("second ensureSingleModule() error = %v", err)
		}
		if got := ctx.progress.Summary().Installed; got != installed {
			t.Errorf("second ensureSingleModule() should be a no-op, Installed went %d -> %d", installed, got)
		}
	})

	t.Run("locked fast path skips", func(t *testing.T) {
		fx := newUpToDateFixture(t)
		ctx := fx.newContext("v1.0.0", true)
		pkg := &domain.Package{}
		if err := ctx.ensureSingleModule(pkg, fx.dep); err != nil {
			t.Fatalf("ensureSingleModule() error = %v", err)
		}
		if ctx.skipped != 1 {
			t.Errorf("skipped = %d, want 1", ctx.skipped)
		}
	})
}

func TestEnsureSingleModule_Local(t *testing.T) {
	installPackageManager(t)
	root := t.TempDir()
	projectDir := filepath.Join(root, "sample")
	modulesDir := filepath.Join(projectDir, "modules")
	libDir := filepath.Join(root, "mylib")
	writeBossJSON(t, libDir, "mylib", "1.2.3", `{}`)
	if err := os.MkdirAll(projectDir, 0755); err != nil {
		t.Fatal(err)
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
	if _, ok := pkg.Lock.Installed["../mylib"]; !ok {
		t.Errorf("local install should record a lock entry, got keys: %v", lockKeys(pkg))
	}
}

func TestEnsureDependencies(t *testing.T) {
	t.Run("nil dependencies", func(t *testing.T) {
		chunk4TestEnv(t)
		pkg := &domain.Package{}
		ctx := chunk4NewContext(t, pkg, InstallOptions{}, &fakeGitClient{})
		deps, err := ctx.ensureDependencies(pkg)
		if err != nil {
			t.Fatalf("ensureDependencies() error = %v", err)
		}
		if len(deps) != 0 {
			t.Errorf("ensureDependencies() with no dependencies = %v, want empty", deps)
		}
	})

	t.Run("requested filter installs only the requested dependency", func(t *testing.T) {
		installPackageManager(t)
		chunk4TestEnv(t)
		fx := chunk4SetupRemote(t)
		other := domain.ParseDependency("example.com/other/dep", "^1.0.0")
		pkg := &domain.Package{Dependencies: map[string]string{
			fx.dep.Repository: "1.0.0",
			other.Repository:  "^1.0.0",
		}}
		ctx := chunk4NewContext(t, pkg, InstallOptions{Args: []string{fx.dep.Repository}}, nil)
		deps, err := ctx.ensureDependencies(pkg)
		if err != nil {
			t.Fatalf("ensureDependencies() error = %v", err)
		}
		if len(deps) != 1 || deps[0].Name() != fx.dep.Name() {
			t.Errorf("ensureDependencies() with a filter = %v, want only %s", deps, fx.dep.Name())
		}
		if _, err := os.Stat(filepath.Join(env.GetModulesDir(), other.ShortName())); !os.IsNotExist(err) {
			t.Error("ensureDependencies() with a filter should not install the other dependency")
		}
	})

	t.Run("no filter installs all dependencies", func(t *testing.T) {
		installPackageManager(t)
		chunk4TestEnv(t)
		fx := chunk4SetupRemote(t)
		pkg := &domain.Package{Dependencies: map[string]string{fx.dep.Repository: "1.0.0"}}
		ctx := chunk4NewContext(t, pkg, InstallOptions{}, nil)
		deps, err := ctx.ensureDependencies(pkg)
		if err != nil {
			t.Fatalf("ensureDependencies() error = %v", err)
		}
		if len(deps) != 1 || deps[0].Name() != fx.dep.Name() {
			t.Errorf("ensureDependencies() = %v, want [%s]", deps, fx.dep.Name())
		}
	})
}

func TestProcessOthers_MissingModulesDir(t *testing.T) {
	chunk4TestEnv(t)
	pkg := &domain.Package{}
	ctx := chunk4NewContext(t, pkg, InstallOptions{}, &fakeGitClient{})
	if _, err := ctx.processOthers(); err == nil {
		t.Error("processOthers() with no modules directory should return an error")
	}
}

// chunk4ModulesWithEntries builds a modules directory with a plain file,
// a module with a boss.json, a module without one, a symlink to a module
// directory, and a module with a malformed boss.json.
func chunk4ModulesWithEntries(t *testing.T) string {
	t.Helper()
	chunk4TestEnv(t)
	modulesDir := env.GetModulesDir()
	if err := os.MkdirAll(modulesDir, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(modulesDir, "readme.txt"), []byte("x"), 0644); err != nil {
		t.Fatal(err)
	}
	writeModule(t, modulesDir, domain.ParseDependency("example.com/mod/a", "1.0.0"),
		`{"name": "a", "version": "1.0.0"}`)
	writeModule(t, modulesDir, domain.ParseDependency("example.com/mod/b", "1.0.0"), "")
	target := filepath.Join(modulesDir, "example_com_mod_a")
	if err := os.Symlink(target, filepath.Join(modulesDir, "linkmod")); err != nil {
		t.Fatal(err)
	}
	writeModule(t, modulesDir, domain.ParseDependency("example.com/mod/broken", "1.0.0"), `{invalid json`)
	return modulesDir
}

func TestProcessOthers_SkipsAndProcesses(t *testing.T) {
	installPackageManager(t)
	chunk4ModulesWithEntries(t)

	pkg := &domain.Package{}
	ctx := chunk4NewContext(t, pkg, InstallOptions{}, &fakeGitClient{})
	// Pretend the "a" module was already processed.
	ctx.processed = append(ctx.processed, "example_com_mod_a")

	deps, err := ctx.processOthers()
	if err != nil {
		t.Fatalf("processOthers() error = %v", err)
	}
	if len(deps) != 0 {
		t.Errorf("processOthers() = %v, want no dependencies (no nested deps)", deps)
	}
	for _, name := range []string{"example_com_mod_b", "linkmod", "example_com_mod_broken"} {
		found := false
		for _, p := range ctx.processed {
			if p == name {
				found = true
			}
		}
		if !found {
			t.Errorf("processOthers() should mark %q as processed", name)
		}
	}
	for _, p := range ctx.processed {
		if p == "readme.txt" {
			t.Error("processOthers() should not mark a plain file as processed")
		}
	}
	count := 0
	for _, p := range ctx.processed {
		if p == "example_com_mod_a" {
			count++
		}
	}
	if count != 1 {
		t.Errorf("already-processed module should appear once, got %d", count)
	}
}

func TestEnsureModules_Error(t *testing.T) {
	installPackageManager(t)
	root := t.TempDir()
	projectDir := filepath.Join(root, "sample")
	if err := os.MkdirAll(projectDir, 0755); err != nil {
		t.Fatal(err)
	}
	t.Chdir(projectDir)

	pkg := domain.NewPackage()
	pkg.Lock = domain.PackageLock{Installed: make(map[string]domain.LockedDependency)}
	ctx := newLocalInstallContext(pkg, filepath.Join(projectDir, "modules"))
	dep := domain.Dependency{Repository: "../missing-lib"}
	if err := ctx.ensureModules(pkg, []domain.Dependency{dep}); err == nil {
		t.Error("ensureModules() with a missing local folder should return an error")
	}
}

func TestMarkBuildFailures(t *testing.T) {
	dep := domain.ParseDependency("example.com/test/dep", "^1.0.0")
	ctx := &installContext{
		progress: nullProgress(),
		rootLocked: &domain.PackageLock{Installed: map[string]domain.LockedDependency{
			dep.GetKey(): {Name: dep.Name(), Version: "1.0.0", Failed: true},
		}},
	}
	ctx.markBuildFailures([]domain.Dependency{dep})
	if got := ctx.progress.Summary(); got.Failed != 1 {
		t.Errorf("markBuildFailures() summary = %+v, want Failed 1", got)
	}
}

func TestDoInstall_NoDependencies(t *testing.T) {
	chunk4TestEnv(t)
	installPackageManager(t)
	pkg := domain.NewPackage()
	if err := DoInstall(&env.Configuration{GitEmbedded: true}, InstallOptions{}, pkg); err != nil {
		t.Fatalf("DoInstall() with no dependencies error = %v", err)
	}
}

func TestDoInstall_NoDependenciesQuiet(t *testing.T) {
	chunk4TestEnv(t)
	installPackageManager(t)
	pkg := domain.NewPackage()
	if err := DoInstall(&env.Configuration{GitEmbedded: true}, InstallOptions{Quiet: true}, pkg); err != nil {
		t.Fatalf("DoInstall() quiet with no dependencies error = %v", err)
	}
	if msg.IsQuietMode() {
		t.Error("DoInstall() quiet should restore quiet mode afterwards")
	}
}

// chunk4RemotePackage returns a package with a single dependency on the
// local HTTP remote fixture, with the lock map initialized (DoInstall
// records the install in the lock).
func chunk4RemotePackage(t *testing.T, fx *chunk4RemoteFixture) *domain.Package {
	t.Helper()
	pkg := domain.NewPackage()
	pkg.Lock = domain.PackageLock{Installed: make(map[string]domain.LockedDependency)}
	pkg.Dependencies = map[string]string{fx.dep.Repository: "1.0.0"}
	return pkg
}

func TestDoInstall_RemoteDependencyQuiet(t *testing.T) {
	installPackageManager(t)
	chunk4TestEnv(t)
	fx := chunk4SetupRemote(t)
	pkg := chunk4RemotePackage(t, fx)
	if err := DoInstall(&env.Configuration{GitEmbedded: true}, InstallOptions{Quiet: true}, pkg); err != nil {
		t.Fatalf("DoInstall() error = %v", err)
	}
	if _, err := os.Stat(filepath.Join(env.GetModulesDir(), fx.dep.ShortName(), "boss.json")); err != nil {
		t.Errorf("DoInstall() should install the module: %v", err)
	}
	if _, err := os.Stat(filepath.Join(env.GetCurrentDir(), "boss-lock.json")); err != nil {
		t.Errorf("DoInstall() should write the lock file: %v", err)
	}
	if _, ok := pkg.Lock.Installed[fx.dep.GetKey()]; !ok {
		t.Errorf("DoInstall() should record a lock entry, got keys: %v", lockKeys(pkg))
	}
}

func TestDoInstall_RemoteDependencyLiveTracker(t *testing.T) {
	installPackageManager(t)
	chunk4TestEnv(t)
	fx := chunk4SetupRemote(t)
	pkg := chunk4RemotePackage(t, fx)
	if err := DoInstall(&env.Configuration{GitEmbedded: true}, InstallOptions{}, pkg); err != nil {
		t.Fatalf("DoInstall() error = %v", err)
	}
	if _, err := os.Stat(filepath.Join(env.GetModulesDir(), fx.dep.ShortName(), "boss.json")); err != nil {
		t.Errorf("DoInstall() should install the module: %v", err)
	}
}

func TestDoInstall_FailingDependency(t *testing.T) {
	installPackageManager(t)
	root := t.TempDir()
	projectDir := filepath.Join(root, "sample")
	if err := os.MkdirAll(projectDir, 0755); err != nil {
		t.Fatal(err)
	}
	t.Chdir(projectDir)
	pkg := domain.NewPackage()
	pkg.Dependencies = map[string]string{"../missing-lib": ">0.0.0"}
	err := DoInstall(&env.Configuration{GitEmbedded: true}, InstallOptions{}, pkg)
	if err == nil {
		t.Fatal("DoInstall() with a missing local folder should return an error")
	}
	if !strings.Contains(err.Error(), "Installation failed") {
		t.Errorf("DoInstall() error = %q, want it to mention Installation failed", err.Error())
	}
}

func TestInstallModules_NoDependencies(t *testing.T) {
	installPackageManager(t)
	workDir := t.TempDir()
	t.Chdir(workDir)
	writeBossJSON(t, workDir, "sample", "1.0.0", `{}`)
	InstallModules(InstallOptions{})
}

func TestUninstallModules(t *testing.T) {
	installPackageManager(t)
	workDir := t.TempDir()
	t.Chdir(workDir)
	writeBossJSON(t, workDir, "sample", "1.0.0", `{"example.com/test/dep": "^1.0.0"}`)

	UninstallModules([]string{"example.com/test/dep"}, false)

	data, err := os.ReadFile(filepath.Join(workDir, "boss.json"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(data), "example.com/test/dep") {
		t.Errorf("UninstallModules() should remove the dependency from boss.json, got %s", data)
	}
}

func TestGlobalInstall_NoDependencies(t *testing.T) {
	installPackageManager(t)
	workDir := t.TempDir()
	t.Chdir(workDir)
	pkg := domain.NewPackage()
	GlobalInstall(&env.Configuration{GitEmbedded: true}, InstallOptions{}, pkg)
}

func TestLocalInstall_NoDependencies(t *testing.T) {
	installPackageManager(t)
	workDir := t.TempDir()
	t.Chdir(workDir)
	pkg := domain.NewPackage()
	LocalInstall(&env.Configuration{GitEmbedded: true}, InstallOptions{}, pkg)
}

func TestVSCWrappers(t *testing.T) {
	installPackageManager(t)
	chunk4TestEnv(t)
	fx := chunk4SetupRemote(t)

	if err := GetDependency(fx.dep); err != nil {
		t.Fatalf("GetDependency() error = %v", err)
	}
	if err := GetDependencyWithProgress(fx.dep, nullProgress()); err != nil {
		t.Fatalf("GetDependencyWithProgress() error = %v", err)
	}
}
