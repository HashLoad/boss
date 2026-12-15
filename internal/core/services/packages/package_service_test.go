//nolint:testpackage // Testing internal implementation details
package packages

import (
	"path/filepath"
	"testing"

	"github.com/hashload/boss/internal/core/domain"
)

// TestPackageService_GetLockPath pins the lock filename the service reads:
// boss-lock.json, the same file the installer writes. Reading the old
// "boss.lock" name instead meant the installed lock was never loaded and
// every install behaved like a fresh one.
func TestPackageService_GetLockPath(t *testing.T) {
	svc := NewPackageService(nil, nil)

	got := svc.getLockPath(filepath.Join("/project", "boss.json"))
	want := filepath.Join("/project", "boss-lock.json")
	if got != want {
		t.Errorf("getLockPath() = %q, want %q", got, want)
	}
}

// fakeLockRepository records the path Load is asked for.
type fakeLockRepository struct {
	loadedPath string
	lock       *domain.PackageLock
}

func (f *fakeLockRepository) Load(lockPath string) (*domain.PackageLock, error) {
	f.loadedPath = lockPath
	if f.lock != nil {
		return f.lock, nil
	}
	return &domain.PackageLock{Installed: map[string]domain.LockedDependency{}}, nil
}

func (f *fakeLockRepository) Save(_ *domain.PackageLock, _ string) error { return nil }

func (f *fakeLockRepository) MigrateOldFormat(_, _ string) error { return nil }

// TestPackageService_LoadCurrent_LoadsLockFromNewPath proves LoadCurrent
// asks the lock repository for boss-lock.json (not the old boss.lock), so a
// previously installed lock is actually visible to the install flow.
func TestPackageService_LoadCurrent_LoadsLockFromNewPath(t *testing.T) {
	lockRepo := &fakeLockRepository{
		lock: &domain.PackageLock{
			Installed: map[string]domain.LockedDependency{
				"example.com/dep": {Name: "dep", Version: "1.0.0"},
			},
		},
	}
	svc := NewPackageService(nil, lockRepo)

	// loadOrCreateLock is exercised through the unexported path helper plus
	// the repository: assert the service asks for the new lock filename.
	lock := svc.loadOrCreateLock(filepath.Join("/project", "boss.json"))
	if lockRepo.loadedPath != filepath.Join("/project", "boss-lock.json") {
		t.Errorf("loadOrCreateLock() asked for %q, want boss-lock.json", lockRepo.loadedPath)
	}
	if _, ok := lock.Installed["example.com/dep"]; !ok {
		t.Error("loadOrCreateLock() did not return the installed dependency from the lock")
	}
}
