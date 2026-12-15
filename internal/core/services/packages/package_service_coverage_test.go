//nolint:testpackage // Testing internal functions
package packages

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/hashload/boss/internal/adapters/secondary/filesystem"
	"github.com/hashload/boss/internal/adapters/secondary/repository"
	"github.com/hashload/boss/internal/core/domain"
)

func coverageTestService() *PackageService {
	fs := filesystem.NewOSFileSystem()
	return NewPackageService(
		repository.NewFilePackageRepository(fs),
		repository.NewFileLockRepository(fs),
	)
}

func coverageTestPackage() *domain.Package {
	pkg := domain.NewPackage()
	pkg.Name = "myapp"
	pkg.Version = "1.0.0"
	pkg.Description = "test app"
	pkg.Dependencies["github.com/hashload/horse"] = "^1.0.0"
	pkg.AddProject("myapp.dproj")
	return pkg
}

func TestPackageService_SaveLoadRoundTrip(t *testing.T) {
	svc := coverageTestService()
	dir := t.TempDir()
	path := filepath.Join(dir, "boss.json")

	if err := svc.Save(coverageTestPackage(), path); err != nil {
		t.Fatalf("Save() error: %v", err)
	}
	loaded, err := svc.Load(path)
	if err != nil {
		t.Fatalf("Load() error: %v", err)
	}
	if loaded.Name != "myapp" || loaded.Version != "1.0.0" || loaded.Description != "test app" {
		t.Fatalf("Load() = %+v, want myapp 1.0.0", loaded)
	}
	if got := loaded.Dependencies["github.com/hashload/horse"]; got != "^1.0.0" {
		t.Fatalf("Load() dependencies = %v, want horse ^1.0.0", loaded.Dependencies)
	}
	if len(loaded.Projects) != 1 || loaded.Projects[0] != "myapp.dproj" {
		t.Fatalf("Load() projects = %v, want [myapp.dproj]", loaded.Projects)
	}
}

func TestPackageService_LoadMissingFile(t *testing.T) {
	svc := coverageTestService()
	if _, err := svc.Load(filepath.Join(t.TempDir(), "boss.json")); err == nil {
		t.Fatal("Load() on a missing file should return an error")
	}
}

func TestPackageService_LoadInvalidJSON(t *testing.T) {
	svc := coverageTestService()
	dir := t.TempDir()
	path := filepath.Join(dir, "boss.json")
	if err := os.WriteFile(path, []byte("{not json"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Load(path); err == nil {
		t.Fatal("Load() on invalid JSON should return an error")
	}
}

func TestPackageService_LoadCurrent_NoFile(t *testing.T) {
	svc := coverageTestService()
	t.Chdir(t.TempDir())
	pkg, err := svc.LoadCurrent()
	if err != nil {
		t.Fatalf("LoadCurrent() error: %v", err)
	}
	if pkg == nil {
		t.Fatal("LoadCurrent() returned nil package")
	}
	if pkg.Name != "" || len(pkg.Dependencies) != 0 {
		t.Fatalf("LoadCurrent() with no boss.json = %+v, want an empty package", pkg)
	}
	if pkg.Lock.Installed == nil {
		t.Fatal("LoadCurrent() should initialize an empty lock")
	}
}

func TestPackageService_SaveCurrentAndLoadCurrent(t *testing.T) {
	svc := coverageTestService()
	dir := t.TempDir()
	t.Chdir(dir)
	if err := svc.SaveCurrent(coverageTestPackage()); err != nil {
		t.Fatalf("SaveCurrent() error: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "boss.json")); err != nil {
		t.Fatalf("SaveCurrent() did not write boss.json: %v", err)
	}
	loaded, err := svc.LoadCurrent()
	if err != nil {
		t.Fatalf("LoadCurrent() error: %v", err)
	}
	if loaded.Name != "myapp" {
		t.Fatalf("LoadCurrent() name = %q, want %q", loaded.Name, "myapp")
	}
}

func TestPackageService_SaveLockRoundTrip(t *testing.T) {
	svc := coverageTestService()
	dir := t.TempDir()
	path := filepath.Join(dir, "boss.json")

	pkg := coverageTestPackage()
	dep := domain.ParseDependency("github.com/hashload/horse", "1.0.0")
	pkg.Lock.Installed = map[string]domain.LockedDependency{
		dep.GetKey(): {Name: dep.Name(), Version: "1.0.0", Changed: true},
	}
	if err := svc.Save(pkg, path); err != nil {
		t.Fatalf("Save() error: %v", err)
	}
	if err := svc.SaveLock(pkg, path); err != nil {
		t.Fatalf("SaveLock() error: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "boss-lock.json")); err != nil {
		t.Fatalf("SaveLock() did not write boss-lock.json: %v", err)
	}

	loaded, err := svc.Load(path)
	if err != nil {
		t.Fatalf("Load() error: %v", err)
	}
	installed := loaded.Lock.GetInstalled(dep)
	if installed.Version != "1.0.0" {
		t.Fatalf("reloaded lock version = %q, want 1.0.0", installed.Version)
	}
}
