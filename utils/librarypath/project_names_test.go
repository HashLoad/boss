//nolint:testpackage // Testing internal functions
package librarypath

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/hashload/boss/internal/core/domain"
)

func TestGetProjectNames_Explicit(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	pkg := &domain.Package{Projects: []string{"sub/app.dproj", "/abs/other.dproj"}}
	names := GetProjectNames(pkg)
	if len(names) != 2 {
		t.Fatalf("GetProjectNames() = %v, want 2 entries", names)
	}
	if names[0] != filepath.Join(dir, "sub/app.dproj") {
		t.Fatalf("GetProjectNames()[0] = %q, want %q", names[0], filepath.Join(dir, "sub/app.dproj"))
	}
	if names[1] != "/abs/other.dproj" {
		t.Fatalf("GetProjectNames()[1] = %q, want /abs/other.dproj", names[1])
	}
}

func TestGetProjectNames_Discover(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	for _, name := range []string{"app.dproj", "lib.lpi", "pkg.lpk", "readme.txt", "app.dpr", "notes.md"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("x"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	names := GetProjectNames(&domain.Package{})
	if len(names) != 3 {
		t.Fatalf("GetProjectNames() discovered %v, want the .dproj/.lpi/.lpk files only", names)
	}
	for _, name := range names {
		base := filepath.Base(name)
		if base != "app.dproj" && base != "lib.lpi" && base != "pkg.lpk" {
			t.Errorf("GetProjectNames() discovered unexpected file %q", name)
		}
	}
}

func TestIsLazarusFile(t *testing.T) {
	cases := []struct {
		name string
		want bool
	}{
		{"app.lpi", true},
		{"app.lpk", true},
		{"APP.LPI", true},
		{"app.dproj", false},
		{"app.dpr", false},
		{"app.lpi.bak", false},
	}
	for _, tc := range cases {
		if got := isLazarusFile(tc.name); got != tc.want {
			t.Errorf("isLazarusFile(%q) = %v, want %v", tc.name, got, tc.want)
		}
	}
}

const coverageDprojContent = `<?xml version="1.0" encoding="utf-8"?>
<Project xmlns="http://schemas.microsoft.com/developer/msbuild/2003">
  <PropertyGroup Condition="'$(Base)'!=''">
    <DCC_UnitSearchPath>$(BDS)\lib;.\src</DCC_UnitSearchPath>
  </PropertyGroup>
</Project>
`

func TestUpdateDprojLibraryPath_KeepsProjectValid(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	dprojPath := filepath.Join(dir, "app.dproj")
	if err := os.WriteFile(dprojPath, []byte(coverageDprojContent), 0600); err != nil {
		t.Fatal(err)
	}
	pkg := &domain.Package{Projects: []string{dprojPath}}
	updateDprojLibraryPath(pkg)

	updated, err := os.ReadFile(dprojPath)
	if err != nil {
		t.Fatalf("reading updated .dproj: %v", err)
	}
	if !strings.Contains(string(updated), "DCC_UnitSearchPath") {
		t.Fatalf("updateDprojLibraryPath() removed the DCC_UnitSearchPath tag:\n%s", updated)
	}
	if !strings.Contains(string(updated), `$(BDS)\lib`) {
		t.Fatalf("updateDprojLibraryPath() dropped the existing search path entries:\n%s", updated)
	}
}

func TestUpdateDprojLibraryPath_MissingFileIsNoop(t *testing.T) {
	t.Chdir(t.TempDir())
	pkg := &domain.Package{Projects: []string{filepath.Join(t.TempDir(), "missing.dproj")}}
	// Missing project file: reported as an error, no panic.
	updateDprojLibraryPath(pkg)
}
