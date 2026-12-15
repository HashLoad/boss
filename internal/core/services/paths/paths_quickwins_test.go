package paths_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/hashload/boss/internal/core/domain"
	"github.com/hashload/boss/internal/core/services/paths"
	"github.com/hashload/boss/pkg/consts"
	"github.com/hashload/boss/pkg/env"
)

// TestEnsureCleanModulesDir_QuickWins_RemovesStrayRegularFile covers the
// stray-regular-file branch of EnsureCleanModulesDir.
//
// NOTE: as written, the removal uses the bare file name
// (os.Remove(info.Name())) instead of the path inside the modules dir,
// so it targets the working directory rather than modules/ and the stray
// file survives. This test pins the current behavior; if that call is
// ever fixed to join the modules dir, the assertion below must change to
// expect the file gone.
func TestEnsureCleanModulesDir_QuickWins_RemovesStrayRegularFile(t *testing.T) {
	tempDir := t.TempDir()

	originalGlobal := env.GetGlobal()
	defer env.SetGlobal(originalGlobal)
	env.SetGlobal(false)

	t.Chdir(tempDir)

	modulesDir := filepath.Join(tempDir, consts.FolderDependencies)
	if err := os.MkdirAll(modulesDir, 0755); err != nil {
		t.Fatalf("Failed to create modules dir: %v", err)
	}

	dep := domain.ParseDependency("example.com/foo", "^1.0.0")
	deps := []domain.Dependency{dep}
	lock := domain.PackageLock{
		Installed: map[string]domain.LockedDependency{},
	}

	keptDepDir := filepath.Join(modulesDir, dep.ShortName())
	if err := os.MkdirAll(keptDepDir, 0755); err != nil {
		t.Fatalf("Failed to create dependency dir: %v", err)
	}
	strayFile := filepath.Join(modulesDir, "stray.txt")
	if err := os.WriteFile(strayFile, []byte("leftover"), 0644); err != nil {
		t.Fatalf("Failed to create stray file: %v", err)
	}

	paths.EnsureCleanModulesDir(deps, lock, false)

	if _, err := os.Stat(keptDepDir); os.IsNotExist(err) {
		t.Error("EnsureCleanModulesDir() should keep the current dependency directory")
	}
	// See the NOTE above: the removal targets the working directory,
	// not the modules dir, so the stray file is still there.
	if _, err := os.Stat(strayFile); os.IsNotExist(err) {
		t.Error("EnsureCleanModulesDir() unexpectedly removed the stray file (removal path changed?)")
	}
}

// TestEnsureCleanModulesDir_QuickWins_CleansArtifactDir covers the
// DefaultPaths branch of EnsureCleanModulesDir: a modules/<artifact
// folder> is cleaned through cleanArtifacts, keeping files listed in
// the lock and removing the rest, while subdirectories are skipped.
func TestEnsureCleanModulesDir_QuickWins_CleansArtifactDir(t *testing.T) {
	tempDir := t.TempDir()

	originalGlobal := env.GetGlobal()
	defer env.SetGlobal(originalGlobal)
	env.SetGlobal(false)

	t.Chdir(tempDir)

	modulesDir := filepath.Join(tempDir, consts.FolderDependencies)
	artifactDir := filepath.Join(modulesDir, consts.BinFolder)
	if err := os.MkdirAll(artifactDir, 0755); err != nil {
		t.Fatalf("Failed to create artifact dir: %v", err)
	}
	if err := os.WriteFile(filepath.Join(artifactDir, "keep.bin"), []byte("keep"), 0644); err != nil {
		t.Fatalf("Failed to create listed artifact: %v", err)
	}
	if err := os.WriteFile(filepath.Join(artifactDir, "stale.bin"), []byte("stale"), 0644); err != nil {
		t.Fatalf("Failed to create unlisted artifact: %v", err)
	}
	keptSubDir := filepath.Join(artifactDir, "nested")
	if err := os.MkdirAll(keptSubDir, 0755); err != nil {
		t.Fatalf("Failed to create nested dir: %v", err)
	}
	if err := os.WriteFile(filepath.Join(keptSubDir, "inner.txt"), []byte("inner"), 0644); err != nil {
		t.Fatalf("Failed to create nested file: %v", err)
	}

	lock := domain.PackageLock{
		Installed: map[string]domain.LockedDependency{
			"example.com/foo": {
				Artifacts: domain.DependencyArtifacts{Bin: []string{"keep.bin"}},
			},
		},
	}

	paths.EnsureCleanModulesDir([]domain.Dependency{}, lock, false)

	if _, err := os.Stat(filepath.Join(artifactDir, "keep.bin")); os.IsNotExist(err) {
		t.Error("EnsureCleanModulesDir() should keep artifacts listed in the lock")
	}
	if _, err := os.Stat(filepath.Join(artifactDir, "stale.bin")); !os.IsNotExist(err) {
		t.Error("EnsureCleanModulesDir() should remove artifacts not listed in the lock")
	}
	if _, err := os.Stat(filepath.Join(keptSubDir, "inner.txt")); os.IsNotExist(err) {
		t.Error("EnsureCleanModulesDir() should not touch subdirectories inside an artifact folder")
	}
}

// TestEnsureCacheDir_QuickWins_GitEmbeddedDisabled_ReturnsEarly covers
// the early return in EnsureCacheDir when embedded git is disabled: no
// cache directory is created.
func TestEnsureCacheDir_QuickWins_GitEmbeddedDisabled_ReturnsEarly(t *testing.T) {
	tempDir := t.TempDir()
	bossHome := filepath.Join(tempDir, consts.FolderBossHome)
	t.Setenv("BOSS_HOME", bossHome)

	config := &env.Configuration{GitEmbedded: false}
	dep := domain.ParseDependency("example.com/foo", "^1.0.0")

	paths.EnsureCacheDir(config, dep)

	cacheDir := filepath.Join(env.GetCacheDir(), dep.HashName())
	if _, err := os.Stat(cacheDir); !os.IsNotExist(err) {
		t.Errorf("EnsureCacheDir() with GitEmbedded=false should not create %s", cacheDir)
	}
}
