//nolint:testpackage // Testing internal functions
package librarypath

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/beevik/etree"
	"github.com/hashload/boss/internal/adapters/secondary/filesystem"
	"github.com/hashload/boss/internal/adapters/secondary/repository"
	"github.com/hashload/boss/internal/core/domain"
	"github.com/hashload/boss/internal/core/services/packages"
	"github.com/hashload/boss/pkg/env"
	"github.com/hashload/boss/pkg/pkgmanager"
)

// chunk7InitPkgManager wires the file package service into the pkgmanager
// singleton, so loadPackageIfPresent can read boss.json files from the temp
// modules directory (same setup as the dproj tests).
func chunk7InitPkgManager(t *testing.T) {
	t.Helper()

	fs := filesystem.NewOSFileSystem()
	packageRepo := repository.NewFilePackageRepository(fs)
	lockRepo := repository.NewFileLockRepository(fs)
	pkgmanager.SetInstance(packages.NewPackageService(packageRepo, lockRepo))
}

// chunk7WriteDep creates modules/<name> with the given boss.json and files
// (relative path -> contents) inside dir.
func chunk7WriteDep(t *testing.T, dir, name, bossJSON string, files map[string]string) {
	t.Helper()

	depDir := filepath.Join(dir, "modules", name)
	for rel, contents := range files {
		full := filepath.Join(depDir, rel)
		if err := os.MkdirAll(filepath.Dir(full), 0755); err != nil {
			t.Fatalf("MkdirAll(%s): %v", full, err)
		}
		if err := os.WriteFile(full, []byte(contents), 0600); err != nil {
			t.Fatalf("WriteFile(%s): %v", full, err)
		}
	}
	if err := os.WriteFile(filepath.Join(depDir, "boss.json"), []byte(bossJSON), 0600); err != nil {
		t.Fatalf("WriteFile(boss.json): %v", err)
	}
}

func chunk7WriteFile(t *testing.T, path, contents string) {
	t.Helper()

	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		t.Fatalf("MkdirAll(%s): %v", path, err)
	}
	if err := os.WriteFile(path, []byte(contents), 0600); err != nil {
		t.Fatalf("WriteFile(%s): %v", path, err)
	}
}

// chunk7DprojSearchPaths reads the DCC_UnitSearchPath of every PropertyGroup
// in a .dproj file, keyed by the group's Condition.
func chunk7DprojSearchPaths(t *testing.T, dprojPath string) map[string]string {
	t.Helper()

	doc := etree.NewDocument()
	if err := doc.ReadFromFile(dprojPath); err != nil {
		t.Fatalf("ReadFromFile(%s): %v", dprojPath, err)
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

const chunk7DprojNoLibraryPath = `<?xml version="1.0" encoding="utf-8"?>
<Project xmlns="http://schemas.microsoft.com/developer/msbuild/2003">
  <PropertyGroup Condition="'$(Base)'!=''">
  </PropertyGroup>
</Project>
`

const chunk7DprojUnknownPlatform = `<?xml version="1.0" encoding="utf-8"?>
<Project xmlns="http://schemas.microsoft.com/developer/msbuild/2003">
  <PropertyGroup Condition="'$(Base)'!=''">
    <DCC_UnitSearchPath>$(DCC_UnitSearchPath)</DCC_UnitSearchPath>
  </PropertyGroup>
  <PropertyGroup Condition="'$(Base_FooBar)'!=''">
    <DCC_UnitSearchPath>$(DCC_UnitSearchPath)</DCC_UnitSearchPath>
  </PropertyGroup>
</Project>
`

const chunk7DprojPlatformNoTag = `<?xml version="1.0" encoding="utf-8"?>
<Project xmlns="http://schemas.microsoft.com/developer/msbuild/2003">
  <PropertyGroup Condition="'$(Base)'!=''">
    <DCC_UnitSearchPath>$(DCC_UnitSearchPath)</DCC_UnitSearchPath>
  </PropertyGroup>
  <PropertyGroup Condition="'$(Base_Win64)'!=''">
  </PropertyGroup>
</Project>
`

const chunk7LpiNoOtherUnitFiles = `<?xml version="1.0" encoding="UTF-8"?>
<CONFIG>
  <CompilerOptions>
    <SearchPaths>
    </SearchPaths>
  </CompilerOptions>
</CONFIG>
`

const chunk7LpkNoOtherUnitFiles = `<?xml version="1.0" encoding="UTF-8"?>
<CONFIG>
  <Package Name="MyPackage">
    <CompilerOptions>
      <SearchPaths>
      </SearchPaths>
    </CompilerOptions>
  </Package>
</CONFIG>
`

// TestChunk7UpdateLibraryPath_GlobalUsesUnixStub covers the global branch of
// UpdateLibraryPath: on Linux the global library path update is a stub that
// only warns.
func TestChunk7UpdateLibraryPath_GlobalUsesUnixStub(t *testing.T) {
	tempDir := t.TempDir()
	t.Chdir(tempDir)

	env.SetGlobal(true)
	defer env.SetGlobal(false)

	// Must not panic and must not touch any project file.
	UpdateLibraryPath(&domain.Package{})
}

// TestChunk7UpdateLibraryPath_ProjectAndBrowsing covers the project branch of
// UpdateLibraryPath: the .dproj in the current directory gets its library
// path updated and the global browsing path update runs (unix stub).
func TestChunk7UpdateLibraryPath_ProjectAndBrowsing(t *testing.T) {
	tempDir := t.TempDir()
	t.Chdir(tempDir)
	chunk7InitPkgManager(t)

	chunk7WriteDep(t, tempDir, "mydep", `{"name": "mydep", "mainsrc": "src", "browsingpath": "src"}`,
		map[string]string{"src/dummy.pas": "unit dummy;"})
	chunk7WriteFile(t, filepath.Join(tempDir, "project.dproj"), mockDprojContent)

	UpdateLibraryPath(&domain.Package{})

	searchPaths := chunk7DprojSearchPaths(t, filepath.Join(tempDir, "project.dproj"))
	base := searchPaths[`'$(Base)'!=''`]
	if !strings.Contains(base, filepath.Join("modules", "mydep", "src")) {
		t.Errorf("base group should contain the dependency src dir, got %q", base)
	}
}

// TestChunk7UpdateLibraryPathProject_CreatesLibraryPathTag covers
// createTagLibraryPath: a Base PropertyGroup without a DCC_UnitSearchPath
// element gets one created and filled.
func TestChunk7UpdateLibraryPathProject_CreatesLibraryPathTag(t *testing.T) {
	tempDir := t.TempDir()
	t.Chdir(tempDir)
	chunk7InitPkgManager(t)

	chunk7WriteDep(t, tempDir, "mydep", `{"name": "mydep", "mainsrc": "src"}`,
		map[string]string{"src/dummy.pas": "unit dummy;"})
	dprojPath := filepath.Join(tempDir, "project.dproj")
	chunk7WriteFile(t, dprojPath, chunk7DprojNoLibraryPath)

	updateLibraryPathProject(dprojPath)

	searchPaths := chunk7DprojSearchPaths(t, dprojPath)
	base, ok := searchPaths[`'$(Base)'!=''`]
	if !ok {
		t.Fatal("DCC_UnitSearchPath tag was not created in the Base group")
	}
	if !strings.Contains(base, filepath.Join("modules", "mydep", "src")) {
		t.Errorf("created tag should contain the dependency src dir, got %q", base)
	}
}

// TestChunk7PlatformFromCondition covers platform extraction from .dproj
// PropertyGroup conditions, including unknown platforms (no match) and both
// condition spellings.
func TestChunk7PlatformFromCondition(t *testing.T) {
	cases := []struct {
		condition string
		want      string
	}{
		{`'$(Base)'!=''`, ""},
		{`'$(Base_Win64)'!=''`, "Win64"},
		{`'$(Base_Win32)'!=''`, "Win32"},
		{`'$(Base_FooBar)'!=''`, ""},
		{`'$(Platform)'=='Win64'`, "Win64"},
		{`'$(Platform)'=='FooBar'`, ""},
		{"", ""},
	}
	for _, tc := range cases {
		if got := platformFromCondition(tc.condition); got != tc.want {
			t.Errorf("platformFromCondition(%q) = %q, want %q", tc.condition, got, tc.want)
		}
	}
}

// TestChunk7UpdateLibraryPathProject_UnknownPlatformUntouched covers the
// platformFromCondition "" branch inside updateLibraryPathProject: a group
// for an unknown platform is left exactly as it was.
func TestChunk7UpdateLibraryPathProject_UnknownPlatformUntouched(t *testing.T) {
	tempDir := t.TempDir()
	t.Chdir(tempDir)
	chunk7InitPkgManager(t)

	chunk7WriteDep(t, tempDir, "mydep", `{"name": "mydep", "mainsrc": "src"}`,
		map[string]string{"src/dummy.pas": "unit dummy;"})
	dprojPath := filepath.Join(tempDir, "project.dproj")
	chunk7WriteFile(t, dprojPath, chunk7DprojUnknownPlatform)

	updateLibraryPathProject(dprojPath)

	searchPaths := chunk7DprojSearchPaths(t, dprojPath)
	if got := searchPaths[`'$(Base_FooBar)'!=''`]; got != "$(DCC_UnitSearchPath)" {
		t.Errorf("unknown platform group should be untouched, got %q", got)
	}
}

// TestChunk7ProcessPlatformPath_CreatesTagWhenMissing covers the node == nil
// branch of processPlatformPath: a per-platform group without a
// DCC_UnitSearchPath element gets one created when the dependency declares
// setup directories for that platform.
func TestChunk7ProcessPlatformPath_CreatesTagWhenMissing(t *testing.T) {
	tempDir := t.TempDir()
	t.Chdir(tempDir)
	chunk7InitPkgManager(t)

	chunk7WriteDep(t, tempDir, "mydep", `{"name": "mydep", "mainsrc": "src", "setup": [
		{"dir": "src/win64", "platforms": ["Win64"]}
	]}`,
		map[string]string{
			"src/dummy.pas":       "unit dummy;",
			"src/win64/dummy.pas": "unit dummy;",
		})
	dprojPath := filepath.Join(tempDir, "project.dproj")
	chunk7WriteFile(t, dprojPath, chunk7DprojPlatformNoTag)

	updateLibraryPathProject(dprojPath)

	searchPaths := chunk7DprojSearchPaths(t, dprojPath)
	win64, ok := searchPaths[`'$(Base_Win64)'!=''`]
	if !ok {
		t.Fatal("DCC_UnitSearchPath tag was not created in the Win64 group")
	}
	if !strings.Contains(win64, filepath.Join("modules", "mydep", "src", "win64")) {
		t.Errorf("Win64 group should contain the per-platform setup dir, got %q", win64)
	}
}

// TestChunk7UpdateOtherUnitFilesProject_CreatesTag covers
// createTagOtherUnitFiles: a SearchPaths element without OtherUnitFiles gets
// one created and filled, for both .lpi projects and .lpk packages.
func TestChunk7UpdateOtherUnitFilesProject_CreatesTag(t *testing.T) {
	for _, tc := range []struct {
		name     string
		filename string
		contents string
	}{
		{"lpi", "project.lpi", chunk7LpiNoOtherUnitFiles},
		{"lpk", "package.lpk", chunk7LpkNoOtherUnitFiles},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tempDir := t.TempDir()
			t.Chdir(tempDir)
			chunk7InitPkgManager(t)

			chunk7WriteDep(t, tempDir, "horse", `{"name": "horse", "mainsrc": "src"}`,
				map[string]string{"src/dummy.pas": "unit dummy;"})
			projectPath := filepath.Join(tempDir, tc.filename)
			chunk7WriteFile(t, projectPath, tc.contents)

			updateOtherUnitFilesProject(projectPath)

			value, found := chunk7FindOtherUnitFiles(t, projectPath)
			if !found {
				t.Fatal("OtherUnitFiles tag was not created")
			}
			if !strings.Contains(value, filepath.Join("modules", "horse", "src")) {
				t.Errorf("created OtherUnitFiles should contain the dependency src dir, got %q", value)
			}
		})
	}
}

// chunk7FindOtherUnitFiles returns the Value attribute of the first
// OtherUnitFiles element in the file, wherever it sits in the tree.
func chunk7FindOtherUnitFiles(t *testing.T, path string) (string, bool) {
	t.Helper()

	doc := etree.NewDocument()
	if err := doc.ReadFromFile(path); err != nil {
		t.Fatalf("ReadFromFile(%s): %v", path, err)
	}
	var value string
	var found bool
	var walk func(el *etree.Element)
	walk = func(el *etree.Element) {
		if el.Tag == "OtherUnitFiles" {
			if attr := el.SelectAttr("Value"); attr != nil {
				value, found = attr.Value, true
			}
			return
		}
		for _, child := range el.ChildElements() {
			walk(child)
		}
	}
	walk(doc.Root())
	return value, found
}

// TestChunk7GetNewBrowsingPaths_WithBrowsingPath covers processBrowsingPath
// and getNewBrowsingPathsFromDir: a dependency declaring a browsing path
// contributes the directories under it that contain Delphi artifacts.
func TestChunk7GetNewBrowsingPaths_WithBrowsingPath(t *testing.T) {
	for _, setReadOnly := range []bool{false, true} {
		t.Run(map[bool]string{false: "no-readonly", true: "readonly"}[setReadOnly], func(t *testing.T) {
			tempDir := t.TempDir()
			t.Chdir(tempDir)
			chunk7InitPkgManager(t)

			chunk7BrowsingPathsCase(t, tempDir, setReadOnly)
		})
	}
}

// chunk7BrowsingPathsCase runs one GetNewBrowsingPaths scenario with a
// dependency that declares a browsing path.
func chunk7BrowsingPathsCase(t *testing.T, tempDir string, setReadOnly bool) {
	t.Helper()

	chunk7WriteDep(t, tempDir, "mydep", `{"name": "mydep", "browsingpath": "src"}`,
		map[string]string{
			"src/dummy.pas":      "unit dummy;",
			"src/sub/nested.pas": "unit nested;",
			"src/readme.txt":     "not an artifact",
		})

	result := GetNewBrowsingPaths([]string{"/existing/path"}, false, tempDir, setReadOnly)

	want := filepath.Join("modules", "mydep", "src")
	found := false
	for _, p := range result {
		if filepath.Clean(p) == want {
			found = true
		}
	}
	if !found {
		t.Errorf("GetNewBrowsingPaths() should contain %q, got %v", want, result)
	}
	if len(result) == 0 || result[0] != "/existing/path" {
		t.Errorf("GetNewBrowsingPaths() should keep the existing path first, got %v", result)
	}

	readonlyBat := filepath.Join(tempDir, "modules", "mydep", "src", "readonly.bat")
	if _, err := os.Stat(readonlyBat); setReadOnly {
		// The .bat cannot run on Linux, so setReadOnlyProperty logs
		// the failure and leaves the file behind.
		if err != nil {
			t.Errorf("readonly.bat should exist after the failed readonly attempt: %v", err)
		}
	} else if err == nil {
		t.Errorf("readonly.bat should not be created when setReadOnly is false")
	}
}

// TestChunk7GetNewBrowsingPaths_NoBrowsingPath covers processBrowsingPath
// returning the paths unchanged when the dependency declares no browsing
// path.
func TestChunk7GetNewBrowsingPaths_NoBrowsingPath(t *testing.T) {
	tempDir := t.TempDir()
	t.Chdir(tempDir)
	chunk7InitPkgManager(t)

	chunk7WriteDep(t, tempDir, "mydep", `{"name": "mydep", "mainsrc": "src"}`,
		map[string]string{"src/dummy.pas": "unit dummy;"})

	result := GetNewBrowsingPaths([]string{"/existing/path"}, false, tempDir, false)

	if len(result) != 1 || result[0] != "/existing/path" {
		t.Errorf("GetNewBrowsingPaths() = %v, want only the existing path", result)
	}
}

// TestChunk7GetNewPaths_InvalidBossJSON covers the loadPackageIfPresent
// error branch: a dependency whose boss.json does not parse is treated as
// having no package file, so its directory is walked for artifacts directly.
func TestChunk7GetNewPaths_InvalidBossJSON(t *testing.T) {
	tempDir := t.TempDir()
	t.Chdir(tempDir)
	chunk7InitPkgManager(t)

	chunk7WriteDep(t, tempDir, "baddep", `{not valid json`,
		map[string]string{"dummy.pas": "unit dummy;"})

	result := GetNewPaths([]string{}, false, tempDir)

	found := false
	for _, p := range result {
		if filepath.Clean(p) == filepath.Join("modules", "baddep") {
			found = true
		}
	}
	if !found {
		t.Errorf("GetNewPaths() should contain the invalid package dir, got %v", result)
	}
}

// TestChunk7GetNewPaths_EmptyMainSrcEntries covers appendMainSrcPaths with
// empty mainsrc entries: a single empty mainsrc walks the package dir, and
// empty entries among several mainsrcs are skipped.
func TestChunk7GetNewPaths_EmptyMainSrcEntries(t *testing.T) {
	t.Run("single empty mainsrc walks package dir", func(t *testing.T) {
		tempDir := t.TempDir()
		t.Chdir(tempDir)
		chunk7InitPkgManager(t)

		chunk7WriteDep(t, tempDir, "mydep", `{"name": "mydep", "mainsrc": ""}`,
			map[string]string{"dummy.pas": "unit dummy;"})

		result := GetNewPaths([]string{}, false, tempDir)

		found := false
		for _, p := range result {
			if filepath.Clean(p) == filepath.Join("modules", "mydep") {
				found = true
			}
		}
		if !found {
			t.Errorf("GetNewPaths() should contain the package dir, got %v", result)
		}
	})

	t.Run("empty entries among several mainsrcs are skipped", func(t *testing.T) {
		tempDir := t.TempDir()
		t.Chdir(tempDir)
		chunk7InitPkgManager(t)

		chunk7WriteDep(t, tempDir, "mydep", `{"name": "mydep", "mainsrc": "src;;lib"}`,
			map[string]string{
				"src/dummy.pas": "unit dummy;",
				"lib/other.pas": "unit other;",
			})

		result := GetNewPaths([]string{}, false, tempDir)

		for _, want := range []string{
			filepath.Join("modules", "mydep", "src"),
			filepath.Join("modules", "mydep", "lib"),
		} {
			found := false
			for _, p := range result {
				if filepath.Clean(p) == want {
					found = true
				}
			}
			if !found {
				t.Errorf("GetNewPaths() should contain %q, got %v", want, result)
			}
		}
	})
}

// TestChunk7CleanPath_RelativePrefix covers the fullPath=false branch of
// cleanPath: paths under the modules directory (relative prefix) are dropped.
func TestChunk7CleanPath_RelativePrefix(t *testing.T) {
	tempDir := t.TempDir()
	t.Chdir(tempDir)

	result := cleanPath([]string{"modules/foo", "other", "modules/foo"}, false)

	if len(result) != 1 || result[0] != "other" {
		t.Errorf("cleanPath() = %v, want [other]", result)
	}
}

// TestChunk7GetNewPathsFromDir_MissingDir covers the early return of
// getNewPathsFromDir for a directory that does not exist.
func TestChunk7GetNewPathsFromDir_MissingDir(t *testing.T) {
	in := []string{"/keep/me"}
	if got := getNewPathsFromDir("/nonexistent-dir-xyz", in, false, t.TempDir()); len(got) != 1 || got[0] != "/keep/me" {
		t.Errorf("getNewPathsFromDir(missing) = %v, want %v", got, in)
	}
}

// TestChunk7GetNewPathsFromDir_NoDuplicates covers the no-duplicates
// behavior when the same directory is scanned twice.
func TestChunk7GetNewPathsFromDir_NoDuplicates(t *testing.T) {
	tempDir := t.TempDir()
	t.Chdir(tempDir)

	srcDir := filepath.Join(tempDir, "src")
	if err := os.MkdirAll(srcDir, 0755); err != nil {
		t.Fatalf("MkdirAll: %v", err)
	}
	if err := os.WriteFile(filepath.Join(srcDir, "dummy.pas"), []byte("unit dummy;"), 0600); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}

	first := getNewPathsFromDir(srcDir, []string{}, false, tempDir)
	second := getNewPathsFromDir(srcDir, first, false, tempDir)
	if len(second) != len(first) {
		t.Errorf("second scan added duplicates: first %v, second %v", first, second)
	}
}

// TestChunk7GetNewPathsFromDir_FullPathDefaults covers the fullPath=true
// branch of getNewPathsFromDir: the default paths are absolute.
func TestChunk7GetNewPathsFromDir_FullPathDefaults(t *testing.T) {
	tempDir := t.TempDir()
	t.Chdir(tempDir)

	srcDir := filepath.Join(tempDir, "src")
	if err := os.MkdirAll(srcDir, 0755); err != nil {
		t.Fatalf("MkdirAll: %v", err)
	}
	if err := os.WriteFile(filepath.Join(srcDir, "dummy.pas"), []byte("unit dummy;"), 0600); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}

	result := getNewPathsFromDir(srcDir, []string{}, true, tempDir)
	found := false
	for _, p := range result {
		if filepath.IsAbs(p) && strings.HasSuffix(filepath.Clean(p), filepath.Join("modules", ".dcp")) {
			found = true
		}
	}
	if !found {
		t.Errorf("getNewPathsFromDir(fullPath) should contain the absolute dcp dir, got %v", result)
	}
}

// TestChunk7GetNewPlatformPaths_NoPackageFile covers the continue branch of
// GetNewPlatformPaths: a modules entry without a boss.json is skipped.
func TestChunk7GetNewPlatformPaths_NoPackageFile(t *testing.T) {
	tempDir := t.TempDir()
	t.Chdir(tempDir)
	chunk7InitPkgManager(t)

	emptyDep := filepath.Join(tempDir, "modules", "nodep", "src")
	if err := os.MkdirAll(emptyDep, 0755); err != nil {
		t.Fatalf("MkdirAll: %v", err)
	}
	if err := os.WriteFile(filepath.Join(emptyDep, "dummy.pas"), []byte("unit dummy;"), 0600); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}

	result := GetNewPlatformPaths([]string{"/keep"}, false, tempDir, "Win64")
	if len(result) != 1 || result[0] != "/keep" {
		t.Errorf("GetNewPlatformPaths() = %v, want only the input path", result)
	}
}

// TestChunk7DiscoverProjectNames_ReadDirError covers the error branches of
// discoverProjectNames and isLazarus: when the current directory cannot be
// read, both report nothing instead of panicking.
func TestChunk7DiscoverProjectNames_ReadDirError(t *testing.T) {
	tempDir := t.TempDir()
	t.Chdir(tempDir)
	if err := os.RemoveAll(tempDir); err != nil {
		t.Fatalf("RemoveAll: %v", err)
	}

	if got := discoverProjectNames(); got != nil {
		t.Errorf("discoverProjectNames() = %v, want nil for an unreadable directory", got)
	}
	if isLazarus() {
		t.Error("isLazarus() should be false when the directory is unreadable")
	}
}

// TestChunk7GetNewBrowsingPathsFromDir_MissingDir covers the early return of
// getNewBrowsingPathsFromDir for a directory that does not exist.
func TestChunk7GetNewBrowsingPathsFromDir_MissingDir(t *testing.T) {
	in := []string{"/keep/me"}
	got := getNewBrowsingPathsFromDir("/nonexistent-dir-xyz", in, false, t.TempDir())
	if len(got) != 1 || got[0] != "/keep/me" {
		t.Errorf("getNewBrowsingPathsFromDir(missing) = %v, want %v", got, in)
	}
}
