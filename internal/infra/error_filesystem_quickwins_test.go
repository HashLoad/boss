//nolint:testpackage // Testing internal implementation details
package infra

import (
	"os"
	"strings"
	"testing"
)

func TestErrorFileSystem_QuickWins_AllMethodsReturnError(t *testing.T) {
	fs := NewErrorFileSystem()
	if fs == nil {
		t.Fatal("NewErrorFileSystem() returned nil")
	}

	if _, err := fs.ReadFile("somefile.txt"); err == nil {
		t.Error("ReadFile() expected error, got nil")
	} else if !strings.Contains(err.Error(), "ReadFile") {
		t.Errorf("ReadFile() error = %v, want it to mention ReadFile", err)
	}

	if err := fs.WriteFile("somefile.txt", []byte("data"), 0600); err == nil {
		t.Error("WriteFile() expected error, got nil")
	}

	if _, err := fs.Stat("somefile.txt"); err == nil {
		t.Error("Stat() expected error, got nil")
	}

	if err := fs.MkdirAll("somedir", 0755); err == nil {
		t.Error("MkdirAll() expected error, got nil")
	}

	if err := fs.Remove("somefile.txt"); err == nil {
		t.Error("Remove() expected error, got nil")
	}

	if err := fs.RemoveAll("somedir"); err == nil {
		t.Error("RemoveAll() expected error, got nil")
	}

	if err := fs.Rename("old.txt", "new.txt"); err == nil {
		t.Error("Rename() expected error, got nil")
	}

	if _, err := fs.Open("somefile.txt"); err == nil {
		t.Error("Open() expected error, got nil")
	}

	if _, err := fs.Create("somefile.txt"); err == nil {
		t.Error("Create() expected error, got nil")
	}

	if fs.Exists("somefile.txt") {
		t.Error("Exists() expected false, got true")
	}

	if fs.IsDir("somedir") {
		t.Error("IsDir() expected false, got true")
	}

	if _, err := fs.ReadDir("somedir"); err == nil {
		t.Error("ReadDir() expected error, got nil")
	}
}

func TestErrorFileSystem_QuickWins_MethodsIgnoreRealPaths(t *testing.T) {
	fs := NewErrorFileSystem()
	dir := t.TempDir()

	// Even for paths that exist on disk, every operation must refuse I/O.
	existing := dir + string(os.PathSeparator) + "real.txt"
	if err := os.WriteFile(existing, []byte("x"), 0600); err != nil {
		t.Fatalf("failed to set up fixture: %v", err)
	}

	if _, err := fs.ReadFile(existing); err == nil {
		t.Error("ReadFile() on an existing file expected error, got nil")
	}
	if fs.Exists(existing) {
		t.Error("Exists() on an existing file expected false, got true")
	}
	if fs.IsDir(dir) {
		t.Error("IsDir() on an existing directory expected false, got true")
	}
}
