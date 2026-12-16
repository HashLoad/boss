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

// TestEnsureCleanModulesDir_Fix344_RemovesStrayFileInModulesDir covers the
// fix for issue #344: stray regular files must be removed from inside the
// modules directory, not from the working directory. A sentinel file with
// the same name is placed in the workspace root to prove the removal
// targets modules/ and leaves files outside it untouched.
func TestEnsureCleanModulesDir_Fix344_RemovesStrayFileInModulesDir(t *testing.T) {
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

	// Same name in the workspace root: the buggy code removed this one
	// (os.Remove on the bare name) and left the modules file behind.
	sentinelFile := filepath.Join(tempDir, "stray.txt")
	if err := os.WriteFile(sentinelFile, []byte("do not touch"), 0644); err != nil {
		t.Fatalf("Failed to create sentinel file: %v", err)
	}

	paths.EnsureCleanModulesDir(deps, lock, false)

	if _, err := os.Stat(strayFile); !os.IsNotExist(err) {
		t.Error("EnsureCleanModulesDir() should remove the stray file inside modules/")
	}
	if _, err := os.Stat(sentinelFile); os.IsNotExist(err) {
		t.Error("EnsureCleanModulesDir() should not remove a same-named file outside modules/")
	}
	if _, err := os.Stat(keptDepDir); os.IsNotExist(err) {
		t.Error("EnsureCleanModulesDir() should keep the current dependency directory")
	}
}
