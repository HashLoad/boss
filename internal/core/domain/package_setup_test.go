package domain_test

import (
	"testing"

	"github.com/hashload/boss/internal/core/domain"
)

func TestPackage_SetupDirsForPlatform(t *testing.T) {
	pkg := &domain.Package{
		Setup: []domain.PackageSetup{
			{Dir: "src/common"},
			{Dir: "src/win32", Platforms: []string{"Win32"}},
			{Dir: "src/win64", Platforms: []string{"Win64"}},
			{Dir: "  ", Platforms: []string{"Win32"}},
			{Dir: "src/case", Platforms: []string{"win32"}},
		},
	}

	win32 := pkg.SetupDirsForPlatform("Win32")
	wantWin32 := []string{"src/common", "src/win32", "src/case"}
	if len(win32) != len(wantWin32) {
		t.Fatalf("SetupDirsForPlatform(Win32) = %v, want %v", win32, wantWin32)
	}
	for i, dir := range wantWin32 {
		if win32[i] != dir {
			t.Fatalf("SetupDirsForPlatform(Win32) = %v, want %v", win32, wantWin32)
		}
	}

	win64 := pkg.SetupDirsForPlatform("Win64")
	if len(win64) != 2 || win64[0] != "src/common" || win64[1] != "src/win64" {
		t.Fatalf("SetupDirsForPlatform(Win64) = %v, want [src/common src/win64]", win64)
	}

	linux := pkg.SetupDirsForPlatform("Linux64")
	if len(linux) != 1 || linux[0] != "src/common" {
		t.Fatalf("SetupDirsForPlatform(Linux64) = %v, want [src/common]", linux)
	}

	var nilPkg *domain.Package
	if got := nilPkg.SetupDirsForPlatform("Win32"); got != nil {
		t.Fatalf("nil package SetupDirsForPlatform() = %v, want nil", got)
	}
	if got := nilPkg.SetupDirs(); got != nil {
		t.Fatalf("nil package SetupDirs() = %v, want nil", got)
	}
}

func TestPackage_SetupDirs(t *testing.T) {
	pkg := &domain.Package{
		Setup: []domain.PackageSetup{
			{Dir: "src/common"},
			{Dir: "src/win32", Platforms: []string{"Win32"}},
			{Dir: "src/win64", Platforms: []string{"Win64"}},
		},
	}
	dirs := pkg.SetupDirs()
	if len(dirs) != 3 {
		t.Fatalf("SetupDirs() = %v, want all 3 directories", dirs)
	}
}
