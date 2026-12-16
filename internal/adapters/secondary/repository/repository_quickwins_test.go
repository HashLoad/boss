//nolint:testpackage // Testing internal implementation details
package repository

import (
	"errors"
	"path/filepath"
	"testing"

	"github.com/hashload/boss/internal/core/domain"
	"github.com/hashload/boss/internal/infra"
)

// quickWinsRenameErrorFS wraps the mock filesystem and fails every
// rename, to cover the migration-failure warning in Load.
type quickWinsRenameErrorFS struct {
	*MockFileSystem
}

func (f *quickWinsRenameErrorFS) Rename(_, _ string) error {
	return errors.New("quickwins: rename failed")
}

// TestFileLockRepository_Load_QuickWins_MigrateErrorWarned covers the
// MigrateOldFormat error branch of Load: a failed migration is only
// warned about, and loading continues with an empty lock.
func TestFileLockRepository_Load_QuickWins_MigrateErrorWarned(t *testing.T) {
	fs := &quickWinsRenameErrorFS{NewMockFileSystem()}
	fs.files["/project/boss.lock"] = []byte(`{"hash":"oldhash"}`)

	repo := NewFileLockRepository(fs)

	lock, err := repo.Load("/project/boss-lock.json")
	if err != nil {
		t.Fatalf("Load() should not fail on a migration error, got %v", err)
	}
	if lock == nil {
		t.Fatal("Load() should return an empty lock on a migration error")
	}
	if lock.Installed == nil {
		t.Error("Load() should return an empty lock with an initialized map")
	}
}

// TestFilePackageRepository_Save_QuickWins_WriteError covers the WriteFile
// error branch of Save: a filesystem that refuses the write.
func TestFilePackageRepository_Save_QuickWins_WriteError(t *testing.T) {
	repo := NewFilePackageRepository(infra.NewErrorFileSystem())

	err := repo.Save(domain.NewPackage(), filepath.Join(t.TempDir(), "boss.json"))
	if err == nil {
		t.Error("Save() should return an error when the file cannot be written")
	}
}

// TestFileLockRepository_Save_QuickWins_WriteError covers the WriteFile
// error return of Save: a filesystem that refuses the write.
func TestFileLockRepository_Save_QuickWins_WriteError(t *testing.T) {
	repo := NewFileLockRepository(infra.NewErrorFileSystem())

	err := repo.Save(&domain.PackageLock{Installed: map[string]domain.LockedDependency{}}, "/project/boss-lock.json")
	if err == nil {
		t.Error("Save() should return an error when the file cannot be written")
	}
}
