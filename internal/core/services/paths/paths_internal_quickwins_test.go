//nolint:testpackage // Testing internal implementation details
package paths

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/hashload/boss/internal/core/domain"
)

// TestCleanArtifacts_QuickWins_RemovesUnlistedKeepsListedSkipsDirs
// covers cleanArtifacts: files not listed in the lock are removed,
// listed files are kept, and subdirectories are skipped entirely.
func TestCleanArtifacts_QuickWins_RemovesUnlistedKeepsListedSkipsDirs(t *testing.T) {
	dir := t.TempDir()

	if err := os.WriteFile(filepath.Join(dir, "keep.txt"), []byte("keep"), 0644); err != nil {
		t.Fatalf("Failed to create listed artifact: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, "stale.txt"), []byte("stale"), 0644); err != nil {
		t.Fatalf("Failed to create unlisted artifact: %v", err)
	}
	nestedDir := filepath.Join(dir, "nested")
	if err := os.MkdirAll(nestedDir, 0755); err != nil {
		t.Fatalf("Failed to create nested dir: %v", err)
	}
	if err := os.WriteFile(filepath.Join(nestedDir, "inner.txt"), []byte("inner"), 0644); err != nil {
		t.Fatalf("Failed to create nested file: %v", err)
	}

	lock := domain.PackageLock{
		Installed: map[string]domain.LockedDependency{
			"example.com/foo": {
				Artifacts: domain.DependencyArtifacts{Bin: []string{"keep.txt"}},
			},
		},
	}

	cleanArtifacts(dir, lock)

	if _, err := os.Stat(filepath.Join(dir, "keep.txt")); os.IsNotExist(err) {
		t.Error("cleanArtifacts() should keep artifacts listed in the lock")
	}
	if _, err := os.Stat(filepath.Join(dir, "stale.txt")); !os.IsNotExist(err) {
		t.Error("cleanArtifacts() should remove artifacts not listed in the lock")
	}
	if _, err := os.Stat(filepath.Join(nestedDir, "inner.txt")); os.IsNotExist(err) {
		t.Error("cleanArtifacts() should skip subdirectories")
	}
}

// TestCleanArtifacts_QuickWins_ReadDirError_WarnsAndReturns covers the
// ReadDir-error path of cleanArtifacts: a missing directory only logs a
// warning and returns instead of panicking.
func TestCleanArtifacts_QuickWins_ReadDirError_WarnsAndReturns(t *testing.T) {
	lock := domain.PackageLock{
		Installed: map[string]domain.LockedDependency{},
	}

	// Must not panic.
	cleanArtifacts(filepath.Join(t.TempDir(), "missing"), lock)
}

// TestCreatePath_QuickWins_ExistingAndNested covers createPath for a
// directory that already exists and for a new nested path.
func TestCreatePath_QuickWins_ExistingAndNested(t *testing.T) {
	base := t.TempDir()

	existing := filepath.Join(base, "existing")
	if err := os.MkdirAll(existing, 0755); err != nil {
		t.Fatalf("Failed to create existing dir: %v", err)
	}
	createPath(existing)
	if fi, err := os.Stat(existing); err != nil || !fi.IsDir() {
		t.Errorf("createPath() on an existing dir should leave it in place: %v", err)
	}

	nested := filepath.Join(base, "a", "b", "c")
	createPath(nested)
	if fi, err := os.Stat(nested); err != nil || !fi.IsDir() {
		t.Errorf("createPath() should create nested path %s: %v", nested, err)
	}
}
