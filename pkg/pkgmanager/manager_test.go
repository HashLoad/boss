//nolint:testpackage // Testing internal implementation details
package pkgmanager

import (
	"strings"
	"testing"

	"github.com/hashload/boss/internal/adapters/secondary/filesystem"
	"github.com/hashload/boss/internal/adapters/secondary/repository"
	"github.com/hashload/boss/internal/core/domain"
	"github.com/hashload/boss/internal/core/services/packages"
)

// resetInstance clears the singleton so the test starts uninitialized,
// and restores the previous value afterwards, keeping tests independent
// of execution order.
func resetInstance(t *testing.T) {
	t.Helper()
	instanceMu.Lock()
	prev := instance
	instance = nil
	instanceMu.Unlock()
	t.Cleanup(func() {
		instanceMu.Lock()
		instance = prev
		instanceMu.Unlock()
	})
}

func TestLoadPackage_UninitializedReturnsError(t *testing.T) {
	resetInstance(t)
	if _, err := LoadPackage(); err == nil {
		t.Fatal("LoadPackage() with uninitialized singleton error = nil, want an error")
	} else if !strings.Contains(err.Error(), "not initialized") {
		t.Fatalf("LoadPackage() error = %q, want it to mention not initialized", err.Error())
	}
}

func TestLoadPackageOther_UninitializedReturnsError(t *testing.T) {
	resetInstance(t)
	if _, err := LoadPackageOther("some/path/boss.json"); err == nil {
		t.Fatal("LoadPackageOther() with uninitialized singleton error = nil, want an error")
	}
}

func TestSavePackage_UninitializedReturnsError(t *testing.T) {
	resetInstance(t)
	if err := SavePackage(&domain.Package{}, "some/path/boss.json"); err == nil {
		t.Fatal("SavePackage() with uninitialized singleton error = nil, want an error")
	}
}

func TestSavePackageCurrent_UninitializedReturnsError(t *testing.T) {
	resetInstance(t)
	if err := SavePackageCurrent(&domain.Package{}); err == nil {
		t.Fatal("SavePackageCurrent() with uninitialized singleton error = nil, want an error")
	}
}

func TestLoadPackage_InitializedRoundTrip(t *testing.T) {
	// The guard must not break the normal path: with a real instance,
	// save and load round-trip through the current directory.
	resetInstance(t)
	dir := t.TempDir()
	t.Chdir(dir)
	fs := filesystem.NewOSFileSystem()
	SetInstance(packages.NewPackageService(
		repository.NewFilePackageRepository(fs),
		repository.NewFileLockRepository(fs),
	))

	pkg := domain.NewPackage()
	pkg.Name = "testapp"
	if err := SavePackageCurrent(pkg); err != nil {
		t.Fatalf("SavePackageCurrent() error = %v", err)
	}
	loaded, err := LoadPackage()
	if err != nil {
		t.Fatalf("LoadPackage() error = %v", err)
	}
	if loaded.Name != "testapp" {
		t.Fatalf("LoadPackage() name = %q, want testapp", loaded.Name)
	}
}
