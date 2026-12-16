package utils_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/hashload/boss/utils"
)

// TestHashDir_QuickWins_NonexistentDir covers the os.IsNotExist branch of
// the walk callback: a missing directory hashes as if it were empty.
func TestHashDir_QuickWins_NonexistentDir(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "does-not-exist")

	first := utils.HashDir(missing)
	if first == "" {
		t.Fatal("HashDir() on a missing directory returned an empty hash")
	}
	if second := utils.HashDir(missing); second != first {
		t.Errorf("HashDir() not deterministic: %q vs %q", first, second)
	}
}

// TestHashDir_QuickWins_NotADirectory covers the walk-error branch of
// HashDir: walking below a regular file fails the stat with ENOTDIR, which
// is not a not-exist error, so the callback warns and continues.
func TestHashDir_QuickWins_NotADirectory(t *testing.T) {
	file := filepath.Join(t.TempDir(), "plain.txt")
	if err := os.WriteFile(file, []byte("data"), 0600); err != nil {
		t.Fatalf("failed to write fixture: %v", err)
	}

	hash := utils.HashDir(filepath.Join(file, "sub"))
	if hash == "" {
		t.Fatal("HashDir() below a regular file returned an empty hash")
	}
}
