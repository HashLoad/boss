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

func TestEnsureCacheDir(t *testing.T) {
	// Create a temp directory for BOSS_HOME
	tempDir := t.TempDir()

	// Set BOSS_HOME to temp/.boss to match expected structure
	bossHome := filepath.Join(tempDir, consts.FolderBossHome)
	t.Setenv("BOSS_HOME", bossHome)

	// Create the boss home folder structure
	if err := os.MkdirAll(bossHome, 0755); err != nil {
		t.Fatalf("Failed to create boss home: %v", err)
	}

	// Create a dependency
	dep := domain.ParseDependency("github.com/hashload/horse", "^1.0.0")

	// Ensure cache dir (should not panic)
	paths.EnsureCacheDir(env.GlobalConfiguration(), dep)

	// Verify the cache dir was created if GitEmbedded is true
	config := env.GlobalConfiguration()
	if config.GitEmbedded {
		cacheDir := filepath.Join(bossHome, "cache", dep.HashName())
		if _, err := os.Stat(cacheDir); os.IsNotExist(err) {
			t.Error("EnsureCacheDir() should create cache directory when GitEmbedded is true")
		}
	}
}

func TestEnsureCleanModulesDir_CreatesDir(t *testing.T) {
	// Create a temp directory for workspace
	tempDir := t.TempDir()

	// Save original state and set not global
	originalGlobal := env.GetGlobal()
	defer env.SetGlobal(originalGlobal)
	env.SetGlobal(false)

	// Change to temp directory
	t.Chdir(tempDir)

	// Create empty dependencies and lock
	deps := []domain.Dependency{}
	lock := domain.PackageLock{
		Installed: map[string]domain.LockedDependency{},
	}

	// EnsureCleanModulesDir should create the modules directory
	paths.EnsureCleanModulesDir(deps, lock, true)

	// Verify modules directory was created
	modulesDir := filepath.Join(tempDir, consts.FolderDependencies)
	if _, err := os.Stat(modulesDir); os.IsNotExist(err) {
		t.Error("EnsureCleanModulesDir() should create modules directory")
	}

	// Verify default paths were created
	for _, path := range consts.DefaultPaths() {
		pathDir := filepath.Join(modulesDir, path)
		if _, err := os.Stat(pathDir); os.IsNotExist(err) {
			t.Errorf("EnsureCleanModulesDir() should create default path: %s", path)
		}
	}
}

func TestEnsureCleanModulesDir_RemovesOldDependencies(t *testing.T) {
	// Create a temp directory for workspace
	tempDir := t.TempDir()

	// Save original state and set not global
	originalGlobal := env.GetGlobal()
	defer env.SetGlobal(originalGlobal)
	env.SetGlobal(false)

	// Change to temp directory
	t.Chdir(tempDir)

	// Create modules directory with old dependency
	modulesDir := filepath.Join(tempDir, consts.FolderDependencies)
	if err := os.MkdirAll(modulesDir, 0755); err != nil {
		t.Fatalf("Failed to create modules dir: %v", err)
	}

	// Define current dependencies
	dep := domain.ParseDependency("github.com/hashload/horse", "^1.0.0")
	deps := []domain.Dependency{dep}

	// Create an old dependency directory that should be removed
	oldDepDir := filepath.Join(modulesDir, "old-dependency")
	if err := os.MkdirAll(oldDepDir, 0755); err != nil {
		t.Fatalf("Failed to create old dependency dir: %v", err)
	}

	// Create a current dependency directory that should be kept
	currentDepDir := filepath.Join(modulesDir, dep.Name())
	if err := os.MkdirAll(currentDepDir, 0755); err != nil {
		t.Fatalf("Failed to create current dependency dir: %v", err)
	}
	lock := domain.PackageLock{
		Installed: map[string]domain.LockedDependency{},
	}

	// EnsureCleanModulesDir should remove old dependency
	paths.EnsureCleanModulesDir(deps, lock, true)

	// Verify old dependency was removed
	if _, err := os.Stat(oldDepDir); !os.IsNotExist(err) {
		t.Error("EnsureCleanModulesDir() should remove old dependency directories")
	}

	// Verify current dependency was kept
	if _, err := os.Stat(currentDepDir); os.IsNotExist(err) {
		t.Error("EnsureCleanModulesDir() should keep current dependency directories")
	}
}

func TestEnsureCleanModulesDir_KeepsFlatFolderAndRemovesOld(t *testing.T) {
	// Flat folder names (issue #315): a dependency installed under its
	// bare name must be kept, while unrelated folders are removed.
	tempDir := t.TempDir()

	originalGlobal := env.GetGlobal()
	defer env.SetGlobal(originalGlobal)
	env.SetGlobal(false)

	t.Chdir(tempDir)

	modulesDir := filepath.Join(tempDir, consts.FolderDependencies)
	if err := os.MkdirAll(modulesDir, 0755); err != nil {
		t.Fatalf("Failed to create modules dir: %v", err)
	}

	dep := domain.ParseDependency("github.com/hashload/horse", "^1.0.0")
	deps := []domain.Dependency{dep}
	lock := domain.PackageLock{
		Installed: map[string]domain.LockedDependency{},
	}

	flatDepDir := filepath.Join(modulesDir, dep.ShortName())
	if err := os.MkdirAll(flatDepDir, 0755); err != nil {
		t.Fatalf("Failed to create flat dependency dir: %v", err)
	}
	oldDepDir := filepath.Join(modulesDir, "old-dependency")
	if err := os.MkdirAll(oldDepDir, 0755); err != nil {
		t.Fatalf("Failed to create old dependency dir: %v", err)
	}

	paths.EnsureCleanModulesDir(deps, lock, true)

	if _, err := os.Stat(oldDepDir); !os.IsNotExist(err) {
		t.Error("EnsureCleanModulesDir() should remove old dependency directories")
	}
	if _, err := os.Stat(flatDepDir); os.IsNotExist(err) {
		t.Error("EnsureCleanModulesDir() should keep the flat dependency directory")
	}
}

func TestEnsureCleanModulesDir_KeepsLegacyEncodedFolder(t *testing.T) {
	// Transition tolerance (issue #315): a dependency still installed
	// under its legacy encoded folder must not be deleted before the
	// installer renames it to the flat name.
	tempDir := t.TempDir()

	originalGlobal := env.GetGlobal()
	defer env.SetGlobal(originalGlobal)
	env.SetGlobal(false)

	t.Chdir(tempDir)

	modulesDir := filepath.Join(tempDir, consts.FolderDependencies)
	if err := os.MkdirAll(modulesDir, 0755); err != nil {
		t.Fatalf("Failed to create modules dir: %v", err)
	}

	dep := domain.ParseDependency("github.com/hashload/horse", "^1.0.0")
	deps := []domain.Dependency{dep}
	lock := domain.PackageLock{
		Installed: map[string]domain.LockedDependency{},
	}

	encodedDepDir := filepath.Join(modulesDir, dep.Name())
	if err := os.MkdirAll(encodedDepDir, 0755); err != nil {
		t.Fatalf("Failed to create encoded dependency dir: %v", err)
	}

	paths.EnsureCleanModulesDir(deps, lock, true)

	if _, err := os.Stat(encodedDepDir); os.IsNotExist(err) {
		t.Error("EnsureCleanModulesDir() should keep the legacy encoded dependency directory")
	}
}

func TestEnsureCleanModulesDir_KeepOldDependenciesOnSelective(t *testing.T) {
	// Create a temp directory for workspace
	tempDir := t.TempDir()

	// Save original state and set not global
	originalGlobal := env.GetGlobal()
	defer env.SetGlobal(originalGlobal)
	env.SetGlobal(false)

	// Change to temp directory
	t.Chdir(tempDir)

	// Create modules directory
	modulesDir := filepath.Join(tempDir, consts.FolderDependencies)
	if err := os.MkdirAll(modulesDir, 0755); err != nil {
		t.Fatalf("Failed to create modules dir: %v", err)
	}

	// Create an old dependency directory that should NOT be removed because cleanAll is false
	oldDepDir := filepath.Join(modulesDir, "old-dependency")
	if err := os.MkdirAll(oldDepDir, 0755); err != nil {
		t.Fatalf("Failed to create old dependency dir: %v", err)
	}

	// Create a current dependency directory that should be kept
	currentDepDir := filepath.Join(modulesDir, "horse")
	if err := os.MkdirAll(currentDepDir, 0755); err != nil {
		t.Fatalf("Failed to create current dependency dir: %v", err)
	}

	// Define current dependencies
	dep := domain.ParseDependency("github.com/hashload/horse", "^1.0.0")
	deps := []domain.Dependency{dep}
	lock := domain.PackageLock{
		Installed: map[string]domain.LockedDependency{},
	}

	// EnsureCleanModulesDir with cleanAll=false should keep the old dependency
	paths.EnsureCleanModulesDir(deps, lock, false)

	// Verify old dependency was NOT removed
	if _, err := os.Stat(oldDepDir); os.IsNotExist(err) {
		t.Error("EnsureCleanModulesDir() with cleanAll=false should NOT remove old dependency directories")
	}

	// Verify current dependency was kept
	if _, err := os.Stat(currentDepDir); os.IsNotExist(err) {
		t.Error("EnsureCleanModulesDir() should keep current dependency directories")
	}
}
