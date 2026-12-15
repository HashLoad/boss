//nolint:testpackage // Testing internal implementation details
package lock

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/hashload/boss/internal/core/domain"
	"github.com/hashload/boss/pkg/consts"
	"github.com/hashload/boss/utils"
)

// quickWinsLockSetup builds a LockService backed by the mock filesystem
// plus a real dependency directory on disk, so utils.HashDir (which reads
// the real filesystem) and paths.ModuleDir (which stats it) agree with
// the mock. The locked entry's hash matches the directory contents.
func quickWinsLockSetup(t *testing.T) (*LockService, *MockFileSystem, *domain.PackageLock, domain.Dependency, string) {
	t.Helper()

	modulesDir := t.TempDir()
	dep := domain.ParseDependency("example.com/test/dep", "1.0.0")

	depDir := filepath.Join(modulesDir, dep.ShortName())
	if err := os.MkdirAll(depDir, 0755); err != nil {
		t.Fatalf("Failed to create the dependency directory: %v", err)
	}
	if err := os.WriteFile(filepath.Join(depDir, "dep.pas"), []byte("unit Dep;"), 0644); err != nil {
		t.Fatalf("Failed to write a file in the dependency directory: %v", err)
	}

	fs := NewMockFileSystem()
	fs.AddDir(depDir)
	service := NewLockService(NewMockLockRepository(), fs)

	lock := &domain.PackageLock{
		Installed: map[string]domain.LockedDependency{
			dep.GetKey(): {
				Name:    dep.Name(),
				Version: "1.0.0",
				Hash:    utils.HashDir(depDir),
			},
		},
	}

	return service, fs, lock, dep, modulesDir
}

// TestLockService_NeedUpdate_QuickWins_HashMismatch covers the hash
// branch of NeedUpdate: the directory exists, but its contents changed.
func TestLockService_NeedUpdate_QuickWins_HashMismatch(t *testing.T) {
	service, _, lock, dep, modulesDir := quickWinsLockSetup(t)
	lock.Installed[dep.GetKey()] = domain.LockedDependency{
		Name:    dep.Name(),
		Version: "1.0.0",
		Hash:    "stale-hash",
	}

	if !service.NeedUpdate(lock, dep, "1.0.0", modulesDir) {
		t.Error("NeedUpdate() should be true when the directory hash changed")
	}
}

// TestLockService_NeedUpdate_QuickWins_VersionUpdate covers the version
// branch of NeedUpdate: hash matches, but a newer version is requested.
func TestLockService_NeedUpdate_QuickWins_VersionUpdate(t *testing.T) {
	service, _, lock, dep, modulesDir := quickWinsLockSetup(t)

	if !service.NeedUpdate(lock, dep, "2.0.0", modulesDir) {
		t.Error("NeedUpdate() should be true when a newer version is requested")
	}
}

// TestLockService_NeedUpdate_QuickWins_MissingArtifact covers the
// artifacts branch of NeedUpdate: hash and version match, but a recorded
// artifact is no longer on disk.
func TestLockService_NeedUpdate_QuickWins_MissingArtifact(t *testing.T) {
	service, _, lock, dep, modulesDir := quickWinsLockSetup(t)
	locked := lock.Installed[dep.GetKey()]
	locked.Artifacts = domain.DependencyArtifacts{Bpl: []string{"dep.bpl"}}
	lock.Installed[dep.GetKey()] = locked

	if !service.NeedUpdate(lock, dep, "1.0.0", modulesDir) {
		t.Error("NeedUpdate() should be true when a recorded artifact is missing")
	}
}

// TestLockService_NeedUpdate_QuickWins_UpToDate covers the final false
// return of NeedUpdate: hash and version match and every recorded
// artifact exists, including the unparseable-version case, where the
// version comparison falls back to plain string equality.
func TestLockService_NeedUpdate_QuickWins_UpToDate(t *testing.T) {
	service, fs, lock, dep, modulesDir := quickWinsLockSetup(t)

	t.Run("no artifacts recorded", func(t *testing.T) {
		if service.NeedUpdate(lock, dep, "1.0.0", modulesDir) {
			t.Error("NeedUpdate() should be false when everything matches")
		}
	})

	t.Run("recorded artifact present", func(t *testing.T) {
		fs.AddFile(filepath.Join(modulesDir, consts.BplFolder, "dep.bpl"))
		locked := lock.Installed[dep.GetKey()]
		locked.Artifacts = domain.DependencyArtifacts{Bpl: []string{"dep.bpl"}}
		lock.Installed[dep.GetKey()] = locked

		if service.NeedUpdate(lock, dep, "1.0.0", modulesDir) {
			t.Error("NeedUpdate() should be false when the recorded artifact exists")
		}
	})

	t.Run("unparseable equal versions", func(t *testing.T) {
		locked := lock.Installed[dep.GetKey()]
		locked.Version = "not-a-version"
		lock.Installed[dep.GetKey()] = locked

		if service.NeedUpdate(lock, dep, "not-a-version", modulesDir) {
			t.Error("NeedUpdate() should be false when the unparseable versions are equal")
		}
	})
}
