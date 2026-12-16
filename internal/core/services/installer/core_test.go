//nolint:testpackage // Testing internal implementation details
package installer

import (
	"bytes"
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
	"github.com/hashload/boss/internal/core/domain"
	"github.com/hashload/boss/internal/core/services/tracker"
	"github.com/hashload/boss/pkg/env"
	"github.com/hashload/boss/pkg/msg"
	"github.com/hashload/boss/utils"
	"github.com/pterm/pterm"
)

func TestCollectAllDependencies(t *testing.T) {
	tests := []struct {
		name     string
		pkg      *domain.Package
		expected int
	}{
		{
			name: "empty dependencies",
			pkg: &domain.Package{
				Dependencies: nil,
			},
			expected: 0,
		},
		{
			name: "single dependency",
			pkg: &domain.Package{
				Dependencies: map[string]string{
					"dep1": "github.com/example/dep1",
				},
			},
			expected: 1,
		},
		{
			name: "multiple dependencies",
			pkg: &domain.Package{
				Dependencies: map[string]string{
					"dep1": "github.com/example/dep1",
					"dep2": "github.com/example/dep2",
					"dep3": "github.com/example/dep3",
				},
			},
			expected: 3,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := collectAllDependencies(tt.pkg)
			if len(result) != tt.expected {
				t.Errorf("Expected %d dependencies, got %d", tt.expected, len(result))
			}
		})
	}
}

func TestAddWarning(t *testing.T) {
	ctx := &installContext{
		warnings: make([]string, 0),
	}

	initialLen := len(ctx.warnings)
	ctx.addWarning("Test warning")

	if len(ctx.warnings) != initialLen+1 {
		t.Errorf("Expected %d warnings, got %d", initialLen+1, len(ctx.warnings))
	}

	if ctx.warnings[0] != "Test warning" {
		t.Errorf("Expected warning 'Test warning', got %q", ctx.warnings[0])
	}
}

func TestCollectDependenciesToInstall_WithFilter(t *testing.T) {
	pkg := &domain.Package{
		Dependencies: map[string]string{
			"github.com/hashload/horse": "^1.0.0",
			"github.com/hashload/boss":  "^2.0.0",
		},
	}

	// Test empty filter (should return all)
	all := collectDependenciesToInstall(pkg, []string{})
	if len(all) != 2 {
		t.Errorf("Expected 2 dependencies, got %d", len(all))
	}

	// Test with filter (should return only matching)
	filtered := collectDependenciesToInstall(pkg, []string{"horse"})
	if len(filtered) != 1 {
		t.Errorf("Expected 1 dependency, got %d", len(filtered))
	}
	if filtered[0].Repository != "github.com/hashload/horse" {
		t.Errorf("Expected horse dependency, got %q", filtered[0].Repository)
	}
}

func tagRef(tag, hash string) *plumbing.Reference {
	return plumbing.NewHashReference(plumbing.NewTagReferenceName(tag), plumbing.NewHash(hash))
}

func TestGetVersionSemantic_FourPartTags(t *testing.T) {
	ctx := &installContext{}

	tests := []struct {
		name       string
		tags       []*plumbing.Reference
		constraint string
		wantTag    string
	}{
		{
			name:       "four-part tag matches wildcard",
			tags:       []*plumbing.Reference{tagRef("v0.1.0.1", "1111111111111111111111111111111111111111")},
			constraint: "*",
			wantTag:    "v0.1.0.1",
		},
		{
			name:       "four-part tag matches exact four-part pin",
			tags:       []*plumbing.Reference{tagRef("v0.1.0.1", "1111111111111111111111111111111111111111")},
			constraint: "0.1.0.1",
			wantTag:    "v0.1.0.1",
		},
		{
			name: "higher build wins over three-part base",
			tags: []*plumbing.Reference{
				tagRef("v0.1.0", "1111111111111111111111111111111111111111"),
				tagRef("v0.1.0.1", "2222222222222222222222222222222222222222"),
			},
			constraint: ">=0.1.0",
			wantTag:    "v0.1.0.1",
		},
		{
			name: "higher three-part version still wins over four-part tag",
			tags: []*plumbing.Reference{
				tagRef("v0.1.0.1", "1111111111111111111111111111111111111111"),
				tagRef("v0.2.0", "2222222222222222222222222222222222222222"),
			},
			constraint: "*",
			wantTag:    "v0.2.0",
		},
		{
			name:       "four-part tag does not match unrelated constraint",
			tags:       []*plumbing.Reference{tagRef("v0.1.0.1", "1111111111111111111111111111111111111111")},
			constraint: "^0.2.0",
			wantTag:    "",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			constraints, err := domain.ParseConstraint(tt.constraint)
			if err != nil {
				t.Fatalf("ParseConstraint() failed: %v", err)
			}

			got := ctx.getVersionSemantic(tt.tags, constraints)
			if tt.wantTag == "" {
				if got != nil {
					t.Errorf("getVersionSemantic() = %q, want nil", got.Name().Short())
				}
				return
			}
			if got == nil {
				t.Fatalf("getVersionSemantic() = nil, want %q", tt.wantTag)
			}
			if got.Name().Short() != tt.wantTag {
				t.Errorf("getVersionSemantic() = %q, want %q", got.Name().Short(), tt.wantTag)
			}
		})
	}
}

func TestInstallContext_ReportCounts(t *testing.T) {
	// Quiet mode keeps the per-dependency lines out of the test output.
	msg.SetQuietMode(true)
	defer msg.SetQuietMode(false)

	ctx := &installContext{
		progress: &ProgressTracker{
			Tracker: tracker.NewNull[DependencyStatus](),
		},
		warnings: make([]string, 0),
	}

	ctx.reportSkipped("dep-a", "already installed")
	ctx.reportSkipped("dep-b", "up to date")
	ctx.reportInstallResult(domain.Dependency{Repository: "github.com/example/dep-c"}, "dep-c", "")
	ctx.reportInstallResult(domain.Dependency{Repository: "github.com/example/dep-d"}, "dep-d", "platform not supported")

	if ctx.skipped != 2 {
		t.Errorf("Expected 2 skipped, got %d", ctx.skipped)
	}
	if ctx.installed != 2 {
		t.Errorf("Expected 2 installed, got %d", ctx.installed)
	}
	if len(ctx.warnings) != 1 {
		t.Fatalf("Expected 1 accumulated warning, got %d", len(ctx.warnings))
	}
}

func TestInstallContext_WarnSave_QuietAccumulates(t *testing.T) {
	ctx := &installContext{
		options:  InstallOptions{Quiet: true},
		warnings: make([]string, 0),
	}

	ctx.warnSave("package", errors.New("disk full"))

	if len(ctx.warnings) != 1 {
		t.Fatalf("Expected 1 accumulated warning, got %d", len(ctx.warnings))
	}
	if ctx.warnings[0] != "Failed to save package: disk full" {
		t.Errorf("Unexpected warning: %q", ctx.warnings[0])
	}
}

func TestDoInstall_Quiet_NoDependencies(t *testing.T) {
	// Capture pterm output so the summary line does not leak into test output.
	buf := &bytes.Buffer{}
	pterm.SetDefaultOutput(buf)
	defer pterm.SetDefaultOutput(os.Stdout)

	pkg := &domain.Package{}
	if err := DoInstall(nil, InstallOptions{Quiet: true}, pkg); err != nil {
		t.Fatalf("DoInstall with no dependencies should return nil, got %v", err)
	}
	if msg.IsQuietMode() {
		t.Error("DoInstall should restore quiet mode to off on return")
	}
	if buf.Len() == 0 {
		t.Error("Expected the one-line summary in quiet mode")
	}
	if !bytes.Contains(buf.Bytes(), []byte("No dependencies to install")) {
		t.Errorf("Expected summary to mention no dependencies, got %q", buf.String())
	}
}

// newLockedInstallContext builds an installContext with the given dependency
// locked at lockedVersion, optionally marked as explicitly requested.
func newLockedInstallContext(dep domain.Dependency, lockedVersion string, explicit bool) *installContext {
	requestedDeps := make(map[string]bool)
	if explicit {
		requestedDeps[strings.ToLower(dep.Name())] = true
	}
	return &installContext{
		config:           env.GlobalConfiguration(),
		useLockedVersion: true,
		rootLocked: &domain.PackageLock{
			Installed: map[string]domain.LockedDependency{
				dep.GetKey(): {Name: dep.Name(), Version: lockedVersion},
			},
		},
		requestedDeps: requestedDeps,
	}
}

// TestCheckIfUpToDateFromLock_ExplicitlyRequestedVersionWins ports the
// #82 coverage of the removed shouldSkipDependency to the fast path:
// the requested version still wins over the lock, and a requested
// version newer than the locked one still upgrades instead of skipping.
// The fixture below only has tags v1.0.0/v1.1.0, so the table uses those.
func TestCheckIfUpToDateFromLock_ExplicitlyRequestedVersionWins(t *testing.T) {
	f := newUpToDateFixture(t)

	tests := []struct {
		name         string
		requestedVer string
		installedVer string
		explicit     bool
		wantSkip     bool
	}{
		// Issue #82: asking for an older version than the installed one must
		// reinstall instead of silently keeping the installed (latest) one.
		// Requested versions carry no "v" prefix here on purpose: the
		// command-line parsing (requestedDependencyName) only recognises
		// a version without it, so a "v"-prefixed request would not be
		// recorded as explicitly requested at all (pre-existing behaviour
		// shared with getVersion's explicit-version check).
		{
			name:         "explicit downgrade is not skipped",
			requestedVer: "1.0.0",
			installedVer: "v1.1.0",
			explicit:     true,
			wantSkip:     false,
		},
		{
			name:         "non-requested newer installed is skipped",
			requestedVer: "1.0.0",
			installedVer: "v1.1.0",
			explicit:     false,
			wantSkip:     true,
		},
		{
			name:         "explicit same version is skipped",
			requestedVer: "1.1.0",
			installedVer: "v1.1.0",
			explicit:     true,
			wantSkip:     true,
		},
		{
			name:         "explicit upgrade is not skipped",
			requestedVer: "1.1.0",
			installedVer: "v1.0.0",
			explicit:     true,
			wantSkip:     false,
		},
		{
			name:         "non-requested upgrade is not skipped",
			requestedVer: "1.1.0",
			installedVer: "v1.0.0",
			explicit:     false,
			wantSkip:     false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// Check out the locked tag, as a locked install would.
			if err := f.wt.Checkout(&goGit.CheckoutOptions{Branch: plumbing.NewTagReferenceName(tt.installedVer)}); err != nil {
				t.Fatalf("Checkout(%s) error = %v", tt.installedVer, err)
			}
			defer func() {
				_ = f.wt.Checkout(&goGit.CheckoutOptions{Branch: plumbing.NewTagReferenceName("v1.0.0")})
			}()

			dep := domain.ParseDependency("example.com/test/dep", tt.requestedVer)
			var args []string
			if tt.explicit {
				args = []string{"example.com/test/dep@" + tt.requestedVer}
			}
			ctx := f.newContext(tt.installedVer, true, args...)

			if got := ctx.checkIfUpToDateFromLock(dep, dep.Name()); got != tt.wantSkip {
				t.Errorf("checkIfUpToDateFromLock() = %v, want %v", got, tt.wantSkip)
			}
		})
	}
}

// newTestRepoWithTags creates a throwaway on-disk git repository with a
// single commit tagged with each of the given tag names.
func newTestRepoWithTags(t *testing.T, tags ...string) *goGit.Repository {
	t.Helper()

	repo, err := goGit.PlainInit(t.TempDir(), false)
	if err != nil {
		t.Fatalf("Failed to create repo: %v", err)
	}

	wt, err := repo.Worktree()
	if err != nil {
		t.Fatalf("Failed to get worktree: %v", err)
	}

	file, err := wt.Filesystem.Create("README.md")
	if err != nil {
		t.Fatalf("Failed to create file: %v", err)
	}
	if _, writeErr := file.Write([]byte("test")); writeErr != nil {
		t.Fatalf("Failed to write file: %v", writeErr)
	}
	if closeErr := file.Close(); closeErr != nil {
		t.Fatalf("Failed to close file: %v", closeErr)
	}
	if _, addErr := wt.Add("README.md"); addErr != nil {
		t.Fatalf("Failed to add file: %v", addErr)
	}

	commit, err := wt.Commit("initial commit", &goGit.CommitOptions{
		Author: &object.Signature{Name: "test", Email: "test@example.com", When: time.Now()},
	})
	if err != nil {
		t.Fatalf("Failed to commit: %v", err)
	}

	for _, tag := range tags {
		if _, err := repo.CreateTag(tag, commit, nil); err != nil {
			t.Fatalf("Failed to create tag %q: %v", tag, err)
		}
	}

	return repo
}

func TestGetVersion_ExplicitlyRequestedVersionWins(t *testing.T) {
	repo := newTestRepoWithTags(t, "1.0.0", "2.0.0")
	dep := domain.ParseDependency("github.com/hashload/horse", "1.0.0")

	// Explicitly requested 1.0.0 with 2.0.0 locked: must resolve 1.0.0,
	// not the locked (latest) version (issue #82).
	ctx := newLockedInstallContext(dep, "2.0.0", true)
	ref := ctx.getVersion(dep, repo)
	if ref == nil {
		t.Fatal("getVersion() = nil, want tag 1.0.0")
	}
	if got := ref.Name().Short(); got != "1.0.0" {
		t.Errorf("getVersion() = %q, want %q", got, "1.0.0")
	}

	// Same lock, but the dependency was NOT explicitly requested (transitive):
	// the locked version still wins.
	ctx = newLockedInstallContext(dep, "2.0.0", false)
	ref = ctx.getVersion(dep, repo)
	if ref == nil {
		t.Fatal("getVersion() = nil, want tag 2.0.0")
	}
	if got := ref.Name().Short(); got != "2.0.0" {
		t.Errorf("getVersion() = %q, want %q", got, "2.0.0")
	}
}

// upToDateFixture is a real on-disk repository in the boss cache/modules
// layout, checked out at the lightweight tag v1.0.0, with an annotated tag
// v1.1.0 on the next commit.
type upToDateFixture struct {
	dep        domain.Dependency
	depDir     string
	wt         *goGit.Worktree
	newContext func(lockedVersion string, useLocked bool, args ...string) *installContext
}

// writeWorktreeFile creates name with content in the worktree.
func writeWorktreeFile(t *testing.T, wt *goGit.Worktree, name, content string) {
	t.Helper()
	file, err := wt.Filesystem.Create(name)
	if err != nil {
		t.Fatalf("Create(%s) error = %v", name, err)
	}
	if _, err = file.Write([]byte(content)); err != nil {
		t.Fatalf("Write(%s) error = %v", name, err)
	}
	if err = file.Close(); err != nil {
		t.Fatalf("Close(%s) error = %v", name, err)
	}
}

// commitWorktreeFiles stages the named files and commits them.
func commitWorktreeFiles(t *testing.T, wt *goGit.Worktree, message string, names ...string) plumbing.Hash {
	t.Helper()
	for _, name := range names {
		if _, err := wt.Add(name); err != nil {
			t.Fatalf("Add(%s) error = %v", name, err)
		}
	}
	hash, err := wt.Commit(message, &goGit.CommitOptions{
		Author: &object.Signature{Name: "test", Email: "test@example.com", When: time.Now()},
	})
	if err != nil {
		t.Fatalf("Commit() error = %v", err)
	}
	return hash
}

func newUpToDateFixture(t *testing.T) *upToDateFixture {
	t.Helper()

	projDir := t.TempDir()
	bossHome := t.TempDir()
	t.Setenv("BOSS_HOME", bossHome)
	t.Chdir(projDir)

	dep := domain.ParseDependency("example.com/test/dep", "^1.0.0")
	depDir := filepath.Join(projDir, "modules", dep.Name())
	cacheDir := filepath.Join(bossHome, "cache", dep.HashName())
	if err := os.MkdirAll(depDir, 0755); err != nil {
		t.Fatalf("MkdirAll(depDir) error = %v", err)
	}
	if err := os.MkdirAll(cacheDir, 0755); err != nil {
		t.Fatalf("MkdirAll(cacheDir) error = %v", err)
	}

	// Repository in the boss layout: objects/refs in the cache dir, worktree
	// in modules/<dep>.
	storage := gitfilesystem.NewStorage(osfs.New(cacheDir), gitcache.NewObjectLRUDefault())
	repo, err := goGit.Init(storage, osfs.New(depDir))
	if err != nil {
		t.Fatalf("git.Init() error = %v", err)
	}
	wt, err := repo.Worktree()
	if err != nil {
		t.Fatalf("Worktree() error = %v", err)
	}
	// The module declares a mainsrc and carries a file outside it, so a
	// subtest can simulate the post-install prune (issue #150) by
	// deleting that file from the worktree.
	writeWorktreeFile(t, wt, "unit.pas", "unit one;\n")
	writeWorktreeFile(t, wt, "boss.json", "{\"mainsrc\": \"./src\"}\n")
	writeWorktreeFile(t, wt, "README.md", "# test\n")
	commitV1 := commitWorktreeFiles(t, wt, "v1.0.0", "unit.pas", "boss.json", "README.md")
	if _, err := repo.CreateTag("v1.0.0", commitV1, nil); err != nil {
		t.Fatalf("CreateTag(v1.0.0) error = %v", err)
	}
	writeWorktreeFile(t, wt, "unit.pas", "unit one;\n// v1.1 change\n")
	commitV2 := commitWorktreeFiles(t, wt, "v1.1.0", "unit.pas")
	if _, err := repo.CreateTag("v1.1.0", commitV2, &goGit.CreateTagOptions{
		Tagger:  &object.Signature{Name: "test", Email: "test@example.com", When: time.Now()},
		Message: "release v1.1.0",
	}); err != nil {
		t.Fatalf("CreateTag(v1.1.0) error = %v", err)
	}
	// Check out the lightweight tag, as a locked install would.
	if err := wt.Checkout(&goGit.CheckoutOptions{Branch: plumbing.NewTagReferenceName("v1.0.0")}); err != nil {
		t.Fatalf("Checkout(v1.0.0) error = %v", err)
	}

	progress := &ProgressTracker{Tracker: tracker.NewNull[DependencyStatus]()}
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

	return &upToDateFixture{dep: dep, depDir: depDir, wt: wt, newContext: newContext}
}

// TestCheckIfUpToDateFromLock proves the locked-install fast path skips the
// fetch only when the checkout is exactly at the locked tag.
func TestCheckIfUpToDateFromLock(t *testing.T) {
	f := newUpToDateFixture(t)
	dep := f.dep

	t.Run("up to date at locked lightweight tag", func(t *testing.T) {
		ctx := f.newContext("v1.0.0", true)
		if !ctx.checkIfUpToDateFromLock(dep, dep.Name()) {
			t.Error("checkIfUpToDateFromLock() should skip a clean checkout at the locked tag")
		}
	})

	t.Run("modified file is not up to date", func(t *testing.T) {
		unitPath := filepath.Join(f.depDir, "unit.pas")
		if err := os.WriteFile(unitPath, []byte("tampered"), 0644); err != nil {
			t.Fatalf("WriteFile() error = %v", err)
		}
		defer func() { _ = os.WriteFile(unitPath, []byte("unit one;\n"), 0644) }()

		ctx := f.newContext("v1.0.0", true)
		if ctx.checkIfUpToDateFromLock(dep, dep.Name()) {
			t.Error("checkIfUpToDateFromLock() should not skip a modified worktree")
		}
	})

	t.Run("up to date at locked annotated tag", func(t *testing.T) {
		if err := f.wt.Checkout(&goGit.CheckoutOptions{Branch: plumbing.NewTagReferenceName("v1.1.0")}); err != nil {
			t.Fatalf("Checkout(v1.1.0) error = %v", err)
		}
		defer func() {
			_ = f.wt.Checkout(&goGit.CheckoutOptions{Branch: plumbing.NewTagReferenceName("v1.0.0")})
		}()

		ctx := f.newContext("v1.1.0", true)
		if !ctx.checkIfUpToDateFromLock(dep, dep.Name()) {
			t.Error("checkIfUpToDateFromLock() should skip a clean checkout at the locked annotated tag")
		}
	})

	t.Run("update mode never takes the fast path", func(t *testing.T) {
		ctx := f.newContext("v1.0.0", false)
		if ctx.checkIfUpToDateFromLock(dep, dep.Name()) {
			t.Error("checkIfUpToDateFromLock() should not skip when LockedVersion is off")
		}
	})

	t.Run("locked version without a local tag", func(t *testing.T) {
		ctx := f.newContext("v9.9.9", true)
		if ctx.checkIfUpToDateFromLock(dep, dep.Name()) {
			t.Error("checkIfUpToDateFromLock() should not skip when the locked tag is not cached")
		}
	})

	t.Run("dependency not in lock", func(t *testing.T) {
		ctx := f.newContext("", true)
		if ctx.checkIfUpToDateFromLock(dep, dep.Name()) {
			t.Error("checkIfUpToDateFromLock() should not skip a dependency missing from the lock")
		}
	})

	t.Run("pruned files outside mainsrc still take the fast path", func(t *testing.T) {
		ctx := f.newContext("v1.0.0", true)
		// Simulate the post-install prune (issue #150): a file outside
		// mainsrc is deleted from the worktree without a commit, so git
		// keeps reporting it as deleted and the strict clean check fails.
		readmePath := filepath.Join(f.depDir, "README.md")
		if err := os.Remove(readmePath); err != nil {
			t.Fatalf("Remove(README.md) error = %v", err)
		}
		defer func() { _ = os.WriteFile(readmePath, []byte("# test\n"), 0644) }()

		if !ctx.checkIfUpToDateFromLock(dep, dep.Name()) {
			t.Error("checkIfUpToDateFromLock() should ignore pruned files outside mainsrc")
		}
	})
}

// TestInstallContext_ReportInstallResult_PreInstalledCountsAsUpdated verifies
// the npm-style summary: a dependency that was already in this project
// before the run (per the pre-run lock) counts as "updated", while a
// dependency added by this run counts as "installed" — regardless of
// whether either came from the global cache.
func TestInstallContext_ReportInstallResult_PreInstalledCountsAsUpdated(t *testing.T) {
	fresh := domain.Dependency{Repository: "github.com/example/fresh"}
	known := domain.Dependency{Repository: "github.com/example/known"}
	// A live tracker (not the Null one): recording through the report
	// methods needs an enabled tracker on this branch — the quiet-mode
	// recording is issue #328, kept separate.
	progress := NewProgressTracker([]domain.Dependency{fresh, known})
	ctx := &installContext{
		progress:     progress,
		warnings:     make([]string, 0),
		preInstalled: map[string]bool{known.GetKey(): true},
	}

	ctx.reportInstallResult(fresh, fresh.Name(), "")
	ctx.reportInstallResult(known, known.Name(), "")

	summary := progress.Summary()
	want := InstallSummary{Installed: 1, Updated: 1}
	if summary != want {
		t.Fatalf("expected summary %+v, got %+v", want, summary)
	}
}

// TestInstallContext_MarkBuildFailures verifies a dependency whose packages
// failed to compile (flagged on the in-memory lock by the build) is counted
// as failed in the summary instead of installed, while a dependency that
// built fine keeps its installed outcome.
func TestInstallContext_MarkBuildFailures(t *testing.T) {
	progress := &ProgressTracker{Tracker: tracker.NewNull[DependencyStatus]()}
	broken := domain.Dependency{Repository: "github.com/example/broken"}
	ok := domain.Dependency{Repository: "github.com/example/ok"}
	ctx := &installContext{
		progress: progress,
		rootLocked: &domain.PackageLock{Installed: map[string]domain.LockedDependency{
			broken.GetKey(): {Name: broken.Name(), Failed: true},
			ok.GetKey():     {Name: ok.Name()},
		}},
	}

	// Both completed in the install phase; only one failed the build.
	progress.SetCompleted(broken.Name())
	progress.SetCompleted(ok.Name())
	ctx.markBuildFailures([]domain.Dependency{broken, ok})

	summary := progress.Summary()
	want := InstallSummary{Installed: 1, Failed: 1}
	if summary != want {
		t.Fatalf("expected summary %+v, got %+v", want, summary)
	}
}
