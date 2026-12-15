//nolint:testpackage // Testing internal functions
package repository

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/hashload/boss/internal/adapters/secondary/filesystem"
	"github.com/hashload/boss/internal/core/domain"
)

func coverageTestPackageRepo() *FilePackageRepository {
	return NewFilePackageRepository(filesystem.NewOSFileSystem())
}

func TestFilePackageRepository_SaveLoadRoundTrip(t *testing.T) {
	repo := coverageTestPackageRepo()
	dir := t.TempDir()
	path := filepath.Join(dir, "boss.json")

	pkg := domain.NewPackage()
	pkg.Name = "myapp"
	pkg.Version = "2.0.0"
	pkg.Dependencies["github.com/hashload/horse"] = "^1.0.0"

	if err := repo.Save(pkg, path); err != nil {
		t.Fatalf("Save() error: %v", err)
	}
	loaded, err := repo.Load(path)
	if err != nil {
		t.Fatalf("Load() error: %v", err)
	}
	if loaded.Name != "myapp" || loaded.Version != "2.0.0" {
		t.Fatalf("Load() = %+v, want myapp 2.0.0", loaded)
	}
	if got := loaded.Dependencies["github.com/hashload/horse"]; got != "^1.0.0" {
		t.Fatalf("Load() dependencies = %v, want horse ^1.0.0", loaded.Dependencies)
	}
}

func TestFilePackageRepository_Exists(t *testing.T) {
	repo := coverageTestPackageRepo()
	dir := t.TempDir()
	path := filepath.Join(dir, "boss.json")
	if repo.Exists(path) {
		t.Fatal("Exists() = true for a missing file")
	}
	if err := os.WriteFile(path, []byte("{}"), 0600); err != nil {
		t.Fatal(err)
	}
	if !repo.Exists(path) {
		t.Fatal("Exists() = false for an existing file")
	}
}

func TestFilePackageRepository_LoadMissingFile(t *testing.T) {
	repo := coverageTestPackageRepo()
	if _, err := repo.Load(filepath.Join(t.TempDir(), "boss.json")); err == nil {
		t.Fatal("Load() on a missing file should return an error")
	}
}

func TestFilePackageRepository_LoadInvalidJSON(t *testing.T) {
	repo := coverageTestPackageRepo()
	dir := t.TempDir()
	path := filepath.Join(dir, "boss.json")
	if err := os.WriteFile(path, []byte("{not json"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := repo.Load(path); err == nil {
		t.Fatal("Load() on invalid JSON should return an error")
	}
}
