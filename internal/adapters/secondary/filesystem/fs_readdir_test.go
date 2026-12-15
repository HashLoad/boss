package filesystem_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/hashload/boss/internal/adapters/secondary/filesystem"
)

func TestOSFileSystem_ReadDir(t *testing.T) {
	fs := filesystem.NewOSFileSystem()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "a.txt"), []byte("a"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(dir, "sub"), 0755); err != nil {
		t.Fatal(err)
	}

	entries, err := fs.ReadDir(dir)
	if err != nil {
		t.Fatalf("ReadDir() error: %v", err)
	}
	if len(entries) != 2 {
		t.Fatalf("ReadDir() returned %d entries, want 2", len(entries))
	}
	byName := map[string]bool{}
	for _, e := range entries {
		byName[e.Name()] = true
		if e.Name() == "a.txt" && e.IsDir() {
			t.Error("a.txt entry reports IsDir() = true")
		}
		if e.Name() == "sub" && !e.IsDir() {
			t.Error("sub entry reports IsDir() = false")
		}
	}
	if !byName["a.txt"] || !byName["sub"] {
		t.Fatalf("ReadDir() entries = %v, want a.txt and sub", byName)
	}

	if _, err := fs.ReadDir(filepath.Join(dir, "missing")); err == nil {
		t.Fatal("ReadDir() on a missing directory should return an error")
	}
}

func TestOSFileSystem_ReadDir_EntryDetails(t *testing.T) {
	fs := filesystem.NewOSFileSystem()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "a.txt"), []byte("a"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(dir, "sub"), 0755); err != nil {
		t.Fatal(err)
	}

	entries, err := fs.ReadDir(dir)
	if err != nil {
		t.Fatalf("ReadDir() error: %v", err)
	}
	for _, e := range entries {
		// A regular file has no type bits set, so Type() is 0; a directory
		// carries the ModeDir bit.
		if e.Name() == "a.txt" && e.Type() != 0 {
			t.Errorf("a.txt entry Type() = %v, want 0 for a regular file", e.Type())
		}
		if e.Name() == "sub" && !e.Type().IsDir() {
			t.Errorf("sub entry Type() = %v, want the ModeDir bit set", e.Type())
		}
		info, err := e.Info()
		if err != nil {
			t.Errorf("entry %q Info() error: %v", e.Name(), err)
		} else if info.Name() != e.Name() {
			t.Errorf("entry %q Info().Name() = %q", e.Name(), info.Name())
		}
	}
}
