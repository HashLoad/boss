//nolint:testpackage // Testing internal dproj utility functions
package librarypath

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/beevik/etree"
	"github.com/hashload/boss/internal/adapters/secondary/filesystem"
	"github.com/hashload/boss/internal/adapters/secondary/repository"
	"github.com/hashload/boss/internal/core/services/packages"
	"github.com/hashload/boss/pkg/pkgmanager"
)

const mockDprojContent = `<?xml version="1.0" encoding="utf-8"?>
<Project xmlns="http://schemas.microsoft.com/developer/msbuild/2003">
  <PropertyGroup Condition="'$(Base)'!=''">
    <DCC_UnitSearchPath>$(DCC_UnitSearchPath)</DCC_UnitSearchPath>
  </PropertyGroup>
</Project>
`

const mockDprojMultiPlatformContent = `<?xml version="1.0" encoding="utf-8"?>
<Project xmlns="http://schemas.microsoft.com/developer/msbuild/2003">
  <PropertyGroup Condition="'$(Base)'!=''">
    <DCC_UnitSearchPath>$(DCC_UnitSearchPath)</DCC_UnitSearchPath>
  </PropertyGroup>
  <PropertyGroup Condition="'$(Base_Win32)'!=''">
    <DCC_UnitSearchPath>$(DCC_UnitSearchPath)</DCC_UnitSearchPath>
  </PropertyGroup>
  <PropertyGroup Condition="'$(Base_Win64)'!=''">
    <DCC_UnitSearchPath>$(DCC_UnitSearchPath)</DCC_UnitSearchPath>
  </PropertyGroup>
</Project>
`

// readDprojSearchPaths reads the DCC_UnitSearchPath of every PropertyGroup in
// a .dproj file, keyed by the group's Condition.
func readDprojSearchPaths(t *testing.T, dprojPath string) map[string]string {
	t.Helper()
	doc := etree.NewDocument()
	if err := doc.ReadFromFile(dprojPath); err != nil {
		t.Fatalf("Failed to read updated dproj: %v", err)
	}
	result := make(map[string]string)
	for _, group := range doc.Root().FindElements("PropertyGroup") {
		condition := group.SelectAttr("Condition")
		if condition == nil {
			continue
		}
		if el := group.SelectElement("DCC_UnitSearchPath"); el != nil {
			result[condition.Value] = el.Text()
		}
	}
	return result
}

// pathListContains reports whether the semicolon-separated path list contains
// the given entry (compared after filepath.Clean).
func pathListContains(list, entry string) bool {
	for _, p := range strings.Split(list, ";") {
		if filepath.Clean(p) == filepath.Clean(entry) {
			return true
		}
	}
	return false
}

// TestUpdateLibraryPathProject_PerPlatformSetup verifies that a dependency
// declaring per-platform setup directories gets each directory registered
// only in its platforms' PropertyGroup, and that the shared base group keeps
// the mainsrc directory but not the per-platform ones.
func TestUpdateLibraryPathProject_PerPlatformSetup(t *testing.T) {
	tempDir := t.TempDir()
	t.Chdir(tempDir)

	fs := filesystem.NewOSFileSystem()
	packageRepo := repository.NewFilePackageRepository(fs)
	lockRepo := repository.NewFileLockRepository(fs)
	packageService := packages.NewPackageService(packageRepo, lockRepo)
	pkgmanager.SetInstance(packageService)

	depDir := filepath.Join(tempDir, "modules", "mydep")
	for _, dir := range []string{"src", filepath.Join("src", "win32"), filepath.Join("src", "win64")} {
		full := filepath.Join(depDir, dir)
		if err := os.MkdirAll(full, 0755); err != nil {
			t.Fatalf("Failed to create dependency dir %s: %v", full, err)
		}
		if err := os.WriteFile(filepath.Join(full, "dummy.pas"), []byte("unit dummy;"), 0600); err != nil {
			t.Fatalf("Failed to write dummy.pas: %v", err)
		}
	}
	depBossJSON := `{"name": "mydep", "mainsrc": "src", "setup": [
		{"dir": "src/win32", "platforms": ["Win32"]},
		{"dir": "src/win64", "platforms": ["Win64"]}
	]}`
	if err := os.WriteFile(filepath.Join(depDir, "boss.json"), []byte(depBossJSON), 0600); err != nil {
		t.Fatalf("Failed to write dependency boss.json: %v", err)
	}

	projectDir := filepath.Join(tempDir, "app")
	if err := os.MkdirAll(projectDir, 0755); err != nil {
		t.Fatalf("Failed to create project dir: %v", err)
	}
	dprojPath := filepath.Join(projectDir, "project.dproj")
	if err := os.WriteFile(dprojPath, []byte(mockDprojMultiPlatformContent), 0600); err != nil {
		t.Fatalf("Failed to write mock dproj: %v", err)
	}

	updateLibraryPathProject(dprojPath)

	searchPaths := readDprojSearchPaths(t, dprojPath)

	base := searchPaths[`'$(Base)'!=''`]
	win32 := searchPaths[`'$(Base_Win32)'!=''`]
	win64 := searchPaths[`'$(Base_Win64)'!=''`]

	srcDir := filepath.Join("..", "modules", "mydep", "src")
	win32Dir := filepath.Join("..", "modules", "mydep", "src", "win32")
	win64Dir := filepath.Join("..", "modules", "mydep", "src", "win64")

	if !pathListContains(base, srcDir) {
		t.Errorf("base group should contain mainsrc %q, got %q", srcDir, base)
	}
	if pathListContains(base, win32Dir) || pathListContains(base, win64Dir) {
		t.Errorf("base group must not contain per-platform dirs, got %q", base)
	}
	if !pathListContains(win32, win32Dir) {
		t.Errorf("Win32 group should contain %q, got %q", win32Dir, win32)
	}
	if pathListContains(win32, win64Dir) {
		t.Errorf("Win32 group must not contain the Win64 dir, got %q", win32)
	}
	if !pathListContains(win64, win64Dir) {
		t.Errorf("Win64 group should contain %q, got %q", win64Dir, win64)
	}
	if pathListContains(win64, win32Dir) {
		t.Errorf("Win64 group must not contain the Win32 dir, got %q", win64)
	}
}

// TestUpdateLibraryPathProject_NoSetupLeavesPlatformGroupsUntouched verifies
// backward compatibility: a dependency without setup does not change the
// per-platform PropertyGroups at all.
func TestUpdateLibraryPathProject_NoSetupLeavesPlatformGroupsUntouched(t *testing.T) {
	tempDir := t.TempDir()
	t.Chdir(tempDir)

	fs := filesystem.NewOSFileSystem()
	packageRepo := repository.NewFilePackageRepository(fs)
	lockRepo := repository.NewFileLockRepository(fs)
	packageService := packages.NewPackageService(packageRepo, lockRepo)
	pkgmanager.SetInstance(packageService)

	depSrcDir := filepath.Join(tempDir, "modules", "mydep", "src")
	if err := os.MkdirAll(depSrcDir, 0755); err != nil {
		t.Fatalf("Failed to create dependency src dir: %v", err)
	}
	if err := os.WriteFile(filepath.Join(depSrcDir, "dummy.pas"), []byte("unit dummy;"), 0600); err != nil {
		t.Fatalf("Failed to write dummy.pas: %v", err)
	}
	depBossJSON := `{"name": "mydep", "mainsrc": "src"}`
	depBossJSONPath := filepath.Join(tempDir, "modules", "mydep", "boss.json")
	if err := os.WriteFile(depBossJSONPath, []byte(depBossJSON), 0600); err != nil {
		t.Fatalf("Failed to write dependency boss.json: %v", err)
	}

	projectDir := filepath.Join(tempDir, "app")
	if err := os.MkdirAll(projectDir, 0755); err != nil {
		t.Fatalf("Failed to create project dir: %v", err)
	}
	dprojPath := filepath.Join(projectDir, "project.dproj")
	if err := os.WriteFile(dprojPath, []byte(mockDprojMultiPlatformContent), 0600); err != nil {
		t.Fatalf("Failed to write mock dproj: %v", err)
	}

	updateLibraryPathProject(dprojPath)

	searchPaths := readDprojSearchPaths(t, dprojPath)
	for _, condition := range []string{`'$(Base_Win32)'!=''`, `'$(Base_Win64)'!=''`} {
		if got := searchPaths[condition]; got != "$(DCC_UnitSearchPath)" {
			t.Errorf("platform group %s should be untouched, got %q", condition, got)
		}
	}
}

// TestUpdateLibraryPathProject_SubdirectoryProject verifies that a .dproj located in a
// subdirectory of the boss.json root gets paths relative to its OWN directory, not to
// the root. dprojName is always an absolute, OS-native path (built via filepath.Join),
// so resolving its parent directory must use filepath.Dir rather than path.Dir -- the
// latter only understands "/" and silently collapses to "." on a Windows backslash path.
func TestUpdateLibraryPathProject_SubdirectoryProject(t *testing.T) {
	tempDir := t.TempDir()
	t.Chdir(tempDir)

	fs := filesystem.NewOSFileSystem()
	packageRepo := repository.NewFilePackageRepository(fs)
	lockRepo := repository.NewFileLockRepository(fs)
	packageService := packages.NewPackageService(packageRepo, lockRepo)
	pkgmanager.SetInstance(packageService)

	depSrcDir := filepath.Join(tempDir, "modules", "mydep", "src")
	if err := os.MkdirAll(depSrcDir, 0755); err != nil {
		t.Fatalf("Failed to create dependency src dir: %v", err)
	}
	if err := os.WriteFile(filepath.Join(depSrcDir, "dummy.pas"), []byte("unit dummy;"), 0600); err != nil {
		t.Fatalf("Failed to write dummy.pas: %v", err)
	}
	depBossJSON := `{"name": "mydep", "mainsrc": "src"}`
	depBossJSONPath := filepath.Join(tempDir, "modules", "mydep", "boss.json")
	if err := os.WriteFile(depBossJSONPath, []byte(depBossJSON), 0600); err != nil {
		t.Fatalf("Failed to write dependency boss.json: %v", err)
	}

	projectDir := filepath.Join(tempDir, "app")
	if err := os.MkdirAll(projectDir, 0755); err != nil {
		t.Fatalf("Failed to create project dir: %v", err)
	}
	dprojPath := filepath.Join(projectDir, "project.dproj")
	if err := os.WriteFile(dprojPath, []byte(mockDprojContent), 0600); err != nil {
		t.Fatalf("Failed to write mock dproj: %v", err)
	}

	updateLibraryPathProject(dprojPath)

	doc := etree.NewDocument()
	if err := doc.ReadFromFile(dprojPath); err != nil {
		t.Fatalf("Failed to read updated dproj: %v", err)
	}

	var searchPath string
	for _, group := range doc.Root().FindElements("PropertyGroup") {
		if el := group.SelectElement("DCC_UnitSearchPath"); el != nil {
			searchPath = el.Text()
		}
	}
	if searchPath == "" {
		t.Fatal("DCC_UnitSearchPath not found in updated dproj")
	}

	expected := filepath.Join("..", "modules", "mydep", "src")
	if !strings.Contains(filepath.Clean(searchPath), expected) {
		t.Errorf("expected DCC_UnitSearchPath to contain %q (relative to the project's own directory), got %q",
			expected, searchPath)
	}

	wrong := filepath.Join("modules", "mydep", "src")
	for _, entry := range strings.Split(searchPath, ";") {
		if filepath.Clean(entry) == wrong {
			t.Errorf("DCC_UnitSearchPath contains %q, which is relative to the boss.json root instead of "+
				"the project's own directory -- rootPath was computed wrong", entry)
		}
	}
}
