//nolint:testpackage // Testing internal implementation details
package cache

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/hashload/boss/internal/core/domain"
	"github.com/hashload/boss/pkg/env"
)

// quickWinsFailingFS wraps the mock filesystem and fails a single
// operation on demand, to cover the error returns of SaveRepositoryDetails.
type quickWinsFailingFS struct {
	*MockFileSystem
	mkdirErr error
	writeErr error
}

func (f *quickWinsFailingFS) MkdirAll(path string, perm os.FileMode) error {
	if f.mkdirErr != nil {
		return f.mkdirErr
	}
	return f.MockFileSystem.MkdirAll(path, perm)
}

func (f *quickWinsFailingFS) WriteFile(name string, data []byte, perm os.FileMode) error {
	if f.writeErr != nil {
		return f.writeErr
	}
	return f.MockFileSystem.WriteFile(name, data, perm)
}

// TestCacheService_QuickWins_SaveMkdirError covers the MkdirAll error
// return of SaveRepositoryDetails.
func TestCacheService_QuickWins_SaveMkdirError(t *testing.T) {
	t.Setenv("BOSS_HOME", t.TempDir())

	fs := &quickWinsFailingFS{
		MockFileSystem: NewMockFileSystem(),
		mkdirErr:       errors.New("quickwins: mkdir failed"),
	}
	service := NewCacheService(fs)

	dep := domain.ParseDependency("example.com/test/dep", "^1.0.0")
	if err := service.SaveRepositoryDetails(dep, []string{"1.0.0"}); err == nil {
		t.Error("SaveRepositoryDetails() should return the MkdirAll error")
	}
}

// TestCacheService_QuickWins_SaveWriteError covers the WriteFile error
// return of SaveRepositoryDetails.
func TestCacheService_QuickWins_SaveWriteError(t *testing.T) {
	t.Setenv("BOSS_HOME", t.TempDir())

	fs := &quickWinsFailingFS{
		MockFileSystem: NewMockFileSystem(),
		writeErr:       errors.New("quickwins: write failed"),
	}
	service := NewCacheService(fs)

	dep := domain.ParseDependency("example.com/test/dep", "^1.0.0")
	if err := service.SaveRepositoryDetails(dep, []string{"1.0.0"}); err == nil {
		t.Error("SaveRepositoryDetails() should return the WriteFile error")
	}
}

// TestCacheService_QuickWins_LoadCorruptJSON covers the unmarshal error
// return of LoadRepositoryData: a cache file that is not valid JSON.
func TestCacheService_QuickWins_LoadCorruptJSON(t *testing.T) {
	t.Setenv("BOSS_HOME", t.TempDir())

	fs := NewMockFileSystem()
	cachePath := filepath.Join(env.GetCacheDir(), "info", "badkey.json")
	fs.files[cachePath] = []byte("{not json")
	service := NewCacheService(fs)

	if _, err := service.LoadRepositoryData("badkey"); err == nil {
		t.Error("LoadRepositoryData() should return an error for a corrupt cache file")
	}
}
