//nolint:testpackage // Testing internal implementation details
package packages

import (
	"errors"
	"testing"

	"github.com/hashload/boss/internal/core/domain"
)

// quickWinsFakePackageRepo is a PackageRepository fake with injectable
// errors, to cover the error returns of the service.
type quickWinsFakePackageRepo struct {
	loadErr error
	saveErr error
	pkg     *domain.Package
	exists  bool
}

func (f *quickWinsFakePackageRepo) Load(_ string) (*domain.Package, error) {
	if f.loadErr != nil {
		return nil, f.loadErr
	}
	if f.pkg != nil {
		return f.pkg, nil
	}
	return domain.NewPackage(), nil
}

func (f *quickWinsFakePackageRepo) Save(_ *domain.Package, _ string) error {
	return f.saveErr
}

func (f *quickWinsFakePackageRepo) Exists(_ string) bool {
	return f.exists
}

// quickWinsFakeLockRepo is a LockRepository fake with injectable errors
// and a controllable Load result, to cover loadOrCreateLock.
type quickWinsFakeLockRepo struct {
	lock    *domain.PackageLock
	loadErr error
	saveErr error
}

func (f *quickWinsFakeLockRepo) Load(_ string) (*domain.PackageLock, error) {
	if f.loadErr != nil {
		return nil, f.loadErr
	}
	return f.lock, nil
}

func (f *quickWinsFakeLockRepo) Save(_ *domain.PackageLock, _ string) error {
	return f.saveErr
}

func (f *quickWinsFakeLockRepo) MigrateOldFormat(_, _ string) error {
	return nil
}

// TestPackageService_LoadCurrent_QuickWins_LoadError covers the Load
// error branch of LoadCurrent: the boss file exists but cannot be read.
func TestPackageService_LoadCurrent_QuickWins_LoadError(t *testing.T) {
	t.Chdir(t.TempDir())
	svc := NewPackageService(
		&quickWinsFakePackageRepo{exists: true, loadErr: errors.New("quickwins: load failed")},
		&quickWinsFakeLockRepo{},
	)

	if _, err := svc.LoadCurrent(); err == nil {
		t.Error("LoadCurrent() should return an error when the package cannot be loaded")
	}
}

// TestPackageService_Save_QuickWins_SaveError covers the Save error
// branch of the service.
func TestPackageService_Save_QuickWins_SaveError(t *testing.T) {
	svc := NewPackageService(
		&quickWinsFakePackageRepo{saveErr: errors.New("quickwins: save failed")},
		&quickWinsFakeLockRepo{},
	)

	if err := svc.Save(domain.NewPackage(), "/project/boss.json"); err == nil {
		t.Error("Save() should return an error when the repository cannot save")
	}
}

// TestPackageService_SaveLock_QuickWins_SaveError covers the Save error
// branch of SaveLock.
func TestPackageService_SaveLock_QuickWins_SaveError(t *testing.T) {
	svc := NewPackageService(
		&quickWinsFakePackageRepo{},
		&quickWinsFakeLockRepo{saveErr: errors.New("quickwins: save failed")},
	)

	if err := svc.SaveLock(domain.NewPackage(), "/project/boss.json"); err == nil {
		t.Error("SaveLock() should return an error when the lock cannot be saved")
	}
}

// TestPackageService_LoadOrCreateLock_QuickWins_LoadError covers the
// fallback of loadOrCreateLock: a lock that cannot be loaded is replaced
// by a fresh empty lock.
func TestPackageService_LoadOrCreateLock_QuickWins_LoadError(t *testing.T) {
	svc := NewPackageService(
		&quickWinsFakePackageRepo{},
		&quickWinsFakeLockRepo{loadErr: errors.New("quickwins: load failed")},
	)

	lock := svc.loadOrCreateLock("/project/boss.json")
	if lock.Installed == nil {
		t.Error("loadOrCreateLock() should return an empty lock with an initialized map on load error")
	}
	if len(lock.Installed) != 0 {
		t.Errorf("loadOrCreateLock() installed = %d entries, want an empty lock", len(lock.Installed))
	}
}

// TestPackageService_LoadOrCreateLock_QuickWins_NilLock covers the nil
// half of the loadOrCreateLock fallback: a repository that returns a nil
// lock without an error still yields a fresh empty lock.
func TestPackageService_LoadOrCreateLock_QuickWins_NilLock(t *testing.T) {
	svc := NewPackageService(
		&quickWinsFakePackageRepo{},
		&quickWinsFakeLockRepo{lock: nil},
	)

	lock := svc.loadOrCreateLock("/project/boss.json")
	if lock.Installed == nil {
		t.Error("loadOrCreateLock() should return an empty lock with an initialized map on a nil lock")
	}
}
