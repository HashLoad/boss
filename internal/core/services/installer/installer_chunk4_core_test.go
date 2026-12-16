//nolint:testpackage // Testing internal implementation details
package installer

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/hashload/boss/internal/core/domain"
	"github.com/hashload/boss/internal/core/services/cache"
	"github.com/hashload/boss/internal/core/services/tracker"
	"github.com/hashload/boss/pkg/env"
	"github.com/hashload/boss/pkg/msg"
)

func nullProgress() *ProgressTracker {
	return &ProgressTracker{Tracker: tracker.NewNull[DependencyStatus]()}
}

func TestNewInstallProgressTracker_QuietDebugAndLive(t *testing.T) {
	dep := domain.ParseDependency("github.com/example/dep", "^1.0.0")

	// Quiet mode: no live tracker, whatever the dependencies.
	if got := newInstallProgressTracker([]domain.Dependency{dep}, true); got.IsEnabled() {
		t.Error("newInstallProgressTracker(quiet) should return a disabled tracker")
	}

	// Debug mode: same, even without quiet.
	msg.LogLevel(msg.DEBUG)
	defer msg.LogLevel(msg.INFO)
	if got := newInstallProgressTracker([]domain.Dependency{dep}, false); got.IsEnabled() {
		t.Error("newInstallProgressTracker(debug) should return a disabled tracker")
	}
	msg.LogLevel(msg.INFO)

	// Normal mode: a live tracker for the dependencies.
	if got := newInstallProgressTracker([]domain.Dependency{dep}, false); !got.IsEnabled() {
		t.Error("newInstallProgressTracker(normal) should return an enabled tracker")
	}
}

func TestStartInstallProgress_QuietAndLiveNull(t *testing.T) {
	// Quiet mode: only the deferred handler is wired, the tracker is not
	// started and quiet mode is left exactly as it was (off here).
	progress := nullProgress()
	ic := &installContext{progress: progress, warnings: make([]string, 0)}
	if msg.IsQuietMode() {
		t.Fatal("test setup: quiet mode should start off")
	}
	startInstallProgress(progress, ic, true)
	msg.SetDeferredHandler(nil)
	defer msg.SetQuietMode(false)
	if msg.IsQuietMode() {
		t.Error("startInstallProgress(quiet) should not change quiet mode")
	}
	ic.addDeferredMessagef("deferred %s", "warning")
	if len(ic.warnings) != 1 {
		t.Errorf("deferred handler should accumulate warnings, got %d", len(ic.warnings))
	}

	// Normal mode with a Null tracker: Start is a no-op, so the tracker is
	// wired and quiet mode is switched on for the run.
	msg.LogLevel(msg.INFO)
	startInstallProgress(progress, ic, false)
	defer func() {
		msg.SetQuietMode(false)
		msg.SetProgressTracker(nil)
		msg.SetDeferredHandler(nil)
	}()
	if !msg.IsQuietMode() {
		t.Error("startInstallProgress(normal) should switch quiet mode on while the tracker runs")
	}
	if !progress.IsEnabled() {
		// The Null tracker stays disabled; only the wiring matters here.
		t.Log("Null tracker stays disabled, as expected")
	}

	// Debug mode: neither branch runs, nothing is wired.
	msg.LogLevel(msg.DEBUG)
	defer msg.LogLevel(msg.INFO)
	msg.SetQuietMode(false)
	startInstallProgress(progress, ic, false)
	if msg.IsQuietMode() {
		t.Error("startInstallProgress(debug) should not switch quiet mode on")
	}
}

func TestInstallContext_AddDeferredMessagef(t *testing.T) {
	ic := &installContext{warnings: make([]string, 0)}
	ic.addDeferredMessagef("failed %s: %v", "dep", "boom")
	if len(ic.warnings) != 1 || ic.warnings[0] != "failed dep: boom" {
		t.Errorf("addDeferredMessagef() warnings = %v, want [failed dep: boom]", ic.warnings)
	}
}

func TestIsModuleDir(t *testing.T) {
	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, "realdir"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "plainfile"), []byte("x"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(dir, "realdir"), filepath.Join(dir, "linkdir")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(dir, "plainfile"), filepath.Join(dir, "linkfile")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(dir, "missing"), filepath.Join(dir, "brokenlink")); err != nil {
		t.Fatal(err)
	}

	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	byName := make(map[string]bool)
	for _, entry := range entries {
		byName[entry.Name()] = isModuleDir(dir, entry)
	}

	want := map[string]bool{
		"realdir":    true,
		"plainfile":  false,
		"linkdir":    true,
		"linkfile":   false,
		"brokenlink": false,
	}
	for name, wantIsDir := range want {
		if got, ok := byName[name]; !ok || got != wantIsDir {
			t.Errorf("isModuleDir(%s) = %v, want %v", name, got, wantIsDir)
		}
	}
}

func TestGetVersion_ConstraintParseError(t *testing.T) {
	repo := newTestRepoWithTags(t, "1.0.0", "bogus")
	ctx := &installContext{
		config:     &env.Configuration{GitEmbedded: true},
		progress:   nullProgress(),
		rootLocked: &domain.PackageLock{},
	}

	// Unparseable constraint that matches a tag exactly: the tag wins.
	dep := domain.ParseDependency("github.com/example/dep", "bogus")
	if got := ctx.getVersion(dep, repo); got == nil || got.Name().Short() != "bogus" {
		t.Errorf("getVersion(bogus) = %v, want tag bogus", got)
	}

	// Unparseable constraint with no exact match: no version at all.
	dep = domain.ParseDependency("github.com/example/dep", "zzz")
	if got := ctx.getVersion(dep, repo); got != nil {
		t.Errorf("getVersion(zzz) = %q, want nil", got.Name().Short())
	}
}

func TestGetVersions_WasUpdatedUsesLocal(t *testing.T) {
	home := t.TempDir()
	t.Setenv("BOSS_HOME", home)
	repo := newTestRepoWithTags(t, "1.0.0", "2.0.0")
	dep := domain.ParseDependency("github.com/example/dep", "^1.0.0")
	config := &env.Configuration{GitEmbedded: true}

	manager := NewDependencyManager(config, &fakeGitClient{}, NewDependencyCache(),
		cache.NewCacheService(newCountingFileSystem()))
	manager.cache.MarkUpdated(dep.HashName())

	ctx := &installContext{
		config:     config,
		progress:   nullProgress(),
		depManager: manager,
		rootLocked: &domain.PackageLock{},
	}
	versions := ctx.getVersions(dep, repo)
	found := map[string]bool{}
	for _, ref := range versions {
		found[ref.Name().Short()] = true
	}
	if !found["1.0.0"] || !found["2.0.0"] {
		t.Errorf("getVersions() with updated cache = %v, want tags 1.0.0 and 2.0.0", versions)
	}
}

func TestGetVersions_FetchesWhenNotUpdated(t *testing.T) {
	t.Setenv("BOSS_HOME", t.TempDir())
	repo := newTestRepoWithTags(t, "1.0.0")
	dep := domain.ParseDependency("github.com/example/dep", "^1.0.0")

	// No depManager: the remote is fetched first. The repo has no remote,
	// so the fetch only warns and the local tags are listed anyway.
	ctx := &installContext{
		config:     &env.Configuration{GitEmbedded: true},
		progress:   nullProgress(),
		rootLocked: &domain.PackageLock{},
	}
	versions := ctx.getVersions(dep, repo)
	found := false
	for _, ref := range versions {
		if ref.Name().Short() == "1.0.0" {
			found = true
		}
	}
	if !found {
		t.Errorf("getVersions() without updated cache = %v, want tag 1.0.0", versions)
	}
}

func TestGetReferenceName(t *testing.T) {
	msg.SetQuietMode(true)
	defer msg.SetQuietMode(false)

	repo := newTestRepoWithTags(t, "1.0.0", "2.0.0")
	ctx := &installContext{
		config:     &env.Configuration{GitEmbedded: true},
		progress:   nullProgress(),
		rootLocked: &domain.PackageLock{},
		warnings:   make([]string, 0),
	}

	// A matching version resolves to its tag.
	pkg := &domain.Package{Dependencies: map[string]string{}}
	dep := domain.ParseDependency("github.com/example/dep", "^1.0.0")
	if got := ctx.getReferenceName(pkg, dep, repo); got.Short() != "1.0.0" {
		t.Errorf("getReferenceName(^1.0.0) = %q, want 1.0.0", got.Short())
	}

	// The minimal version constraint rewrites boss.json to the resolved tag.
	dep = domain.ParseDependency("github.com/example/dep", ">0.0.0")
	if got := ctx.getReferenceName(pkg, dep, repo); got.Short() != "2.0.0" {
		t.Errorf("getReferenceName(>0.0.0) = %q, want 2.0.0", got.Short())
	}
	if pkg.Dependencies[dep.Repository] != "^2.0.0" {
		t.Errorf("minimal version should pin boss.json to ^2.0.0, got %q", pkg.Dependencies[dep.Repository])
	}

	// No matching version: fall back to the main branch, with a warning.
	// The fallback needs a repository with branch config (a local
	// PlainInit repo has none, so GetMain fails there): use the cloned
	// remote fixture, whose main branch is configured.
	fx := chunk4SetupRemote(t)
	cloned, err := NewDefaultGitClient(&env.Configuration{GitEmbedded: true}).CloneCache(fx.dep)
	if err != nil {
		t.Fatalf("CloneCache() error = %v", err)
	}
	dep = domain.ParseDependency("github.com/example/dep", "^9.9.9")
	got := ctx.getReferenceName(pkg, dep, cloned)
	if !got.IsBranch() || got.Short() != "main" {
		t.Errorf("getReferenceName(^9.9.9) = %q, want branch main", got.String())
	}
	if len(ctx.warnings) == 0 {
		t.Error("getReferenceName with no match should record warnings")
	}
}

func TestVerifyDependencyCompatibility_Mismatch(t *testing.T) {
	installPackageManager(t)
	modulesDir := t.TempDir()
	dep := domain.ParseDependency("github.com/example/dep", "^1.0.0")
	writeModule(t, modulesDir, dep, `{"name": "dep", "version": "1.0.0", "engines": {"platforms": ["win64"]}}`)

	// Non-strict: a warning string, no error.
	ctx := newCompatibilityContext(modulesDir)
	warning, err := ctx.verifyDependencyCompatibility(dep)
	if err != nil {
		t.Fatalf("verifyDependencyCompatibility() error = %v", err)
	}
	if !strings.Contains(warning, "does not support platform 'Win32'") {
		t.Errorf("verifyDependencyCompatibility() warning = %q, want a platform mismatch warning", warning)
	}

	// Strict via options: the same mismatch is an error.
	ctx = newCompatibilityContext(modulesDir)
	ctx.options.Strict = true
	if _, err := ctx.verifyDependencyCompatibility(dep); err == nil {
		t.Error("verifyDependencyCompatibility() with Strict should return an error")
	}

	// Strict via the toolchain: same error.
	ctx = newCompatibilityContext(modulesDir)
	ctx.root.Toolchain.Strict = true
	if _, err := ctx.verifyDependencyCompatibility(dep); err == nil {
		t.Error("verifyDependencyCompatibility() with a strict toolchain should return an error")
	}

	// Matching platform: no warning, no error.
	writeModule(t, modulesDir, dep, `{"name": "dep", "version": "1.0.0", "engines": {"platforms": ["Win32"]}}`)
	ctx = newCompatibilityContext(modulesDir)
	if warning, err := ctx.verifyDependencyCompatibility(dep); err != nil || warning != "" {
		t.Errorf("verifyDependencyCompatibility() matching platform = (%q, %v), want (\"\", nil)", warning, err)
	}
}

func TestVerifyDependencyCompatibility_NoTargetPlatform(t *testing.T) {
	installPackageManager(t)
	modulesDir := t.TempDir()
	dep := domain.ParseDependency("github.com/example/dep", "^1.0.0")
	writeModule(t, modulesDir, dep, `{"name": "dep", "version": "1.0.0", "engines": {"platforms": ["win64"]}}`)

	// No platform anywhere (no --platform, no toolchain): no constraint to
	// check, even though the module declares engines.
	ctx := &installContext{
		modulesDir: modulesDir,
		root:       &domain.Package{},
		options:    InstallOptions{},
	}
	if warning, err := ctx.verifyDependencyCompatibility(dep); err != nil || warning != "" {
		t.Errorf("verifyDependencyCompatibility() without target platform = (%q, %v), want (\"\", nil)", warning, err)
	}

	// A malformed boss.json is a hard error, not a missing manifest.
	writeModule(t, modulesDir, dep, `{invalid json`)
	if _, err := ctx.verifyDependencyCompatibility(dep); err == nil {
		t.Error("verifyDependencyCompatibility() with a malformed boss.json should return an error")
	}
}

func TestDependencyManager_GetDependency(t *testing.T) {
	home := t.TempDir()
	t.Setenv("BOSS_HOME", home)
	dep := domain.ParseDependency("example.com/test/dep", "^1.0.0")
	gitClient := &fakeGitClient{tags: []string{"v1.0.0"}}
	manager := NewDependencyManager(
		&env.Configuration{GitEmbedded: true},
		gitClient,
		NewDependencyCache(),
		cache.NewCacheService(newCountingFileSystem()),
	)

	if err := manager.GetDependency(dep); err != nil {
		t.Fatalf("GetDependency() error = %v", err)
	}
	if gitClient.cloneCalls != 1 {
		t.Errorf("GetDependency() should clone once, got %d clone calls", gitClient.cloneCalls)
	}
}

func TestProgressTracker_SetWaiting(t *testing.T) {
	dep := domain.ParseDependency("github.com/example/dep", "^1.0.0")
	progress := NewProgressTracker([]domain.Dependency{dep})
	progress.SetWaiting(dep.Name())
	if got := progress.Summary(); got != (InstallSummary{}) {
		t.Errorf("SetWaiting() should not count in the summary, got %+v", got)
	}
}
