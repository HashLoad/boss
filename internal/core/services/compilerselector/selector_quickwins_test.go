package compilerselector_test

import (
	"path/filepath"
	"testing"

	registryadapter "github.com/hashload/boss/internal/adapters/secondary/registry"
	"github.com/hashload/boss/internal/core/domain"
	"github.com/hashload/boss/internal/core/services/compilerselector"
)

// quickWinsInstallations is the shared fixture: two Delphi versions, each
// with a Win32 and a Win64 compiler.
func quickWinsInstallations() []registryadapter.DelphiInstallation {
	return []registryadapter.DelphiInstallation{
		{Version: "35.0", Path: filepath.Join("C:", "Delphi35", "bin", "dcc32.exe"), Arch: "Win32"},
		{Version: "35.0", Path: filepath.Join("C:", "Delphi35", "bin", "dcc64.exe"), Arch: "Win64"},
		{Version: "36.0", Path: filepath.Join("C:", "Delphi36", "bin", "dcc32.exe"), Arch: "Win32"},
		{Version: "36.0", Path: filepath.Join("C:", "Delphi36", "bin", "dcc64.exe"), Arch: "Win64"},
	}
}

// TestSelectCompiler_QuickWins_NoInstallations covers the "no Delphi
// installation found" error of SelectCompiler.
func TestSelectCompiler_QuickWins_NoInstallations(t *testing.T) {
	service := compilerselector.NewService(&mockRegistryAdapter{}, &mockConfigProvider{})

	if _, err := service.SelectCompiler(compilerselector.SelectionContext{}); err == nil {
		t.Error("SelectCompiler() should return an error when no Delphi is installed")
	}
}

// TestSelectCompiler_QuickWins_GlobalPathMatch covers the match branch of
// findGlobalPathCompiler: the configured Delphi path is the directory of
// a detected installation, so that installation is selected.
func TestSelectCompiler_QuickWins_GlobalPathMatch(t *testing.T) {
	globalPath := filepath.Join("C:", "Delphi35", "bin")
	config := &mockConfigProvider{delphiPath: globalPath}
	service := compilerselector.NewService(&mockRegistryAdapter{installations: quickWinsInstallations()}, config)

	selected, err := service.SelectCompiler(compilerselector.SelectionContext{})
	if err != nil {
		t.Fatalf("SelectCompiler() error = %v", err)
	}
	if selected.Version != "35.0" || selected.Arch != "Win32" {
		t.Errorf("SelectCompiler() = %s/%s, want 35.0/Win32", selected.Version, selected.Arch)
	}
	if selected.Path != filepath.Join("C:", "Delphi35", "bin", "dcc32.exe") {
		t.Errorf("SelectCompiler() path = %q, want the detected compiler", selected.Path)
	}
}

// TestSelectCompiler_QuickWins_GlobalPathWin32Fallback covers the Win32
// default of findGlobalPathCompiler: the configured path matches no
// installation, so the Win32 compiler binary under it is selected.
func TestSelectCompiler_QuickWins_GlobalPathWin32Fallback(t *testing.T) {
	globalPath := filepath.Join("C:", "CustomDelphi", "bin")
	config := &mockConfigProvider{delphiPath: globalPath}
	service := compilerselector.NewService(&mockRegistryAdapter{installations: quickWinsInstallations()}, config)

	ctx := compilerselector.SelectionContext{
		Package: &domain.Package{
			Toolchain: &domain.PackageToolchain{Platform: "Win32"},
		},
	}

	selected, err := service.SelectCompiler(ctx)
	if err != nil {
		t.Fatalf("SelectCompiler() error = %v", err)
	}
	if want := filepath.Join(globalPath, "dcc32.exe"); selected.Path != want {
		t.Errorf("SelectCompiler() path = %q, want %q", selected.Path, want)
	}
	if selected.Arch != "Win32" {
		t.Errorf("SelectCompiler() arch = %q, want Win32", selected.Arch)
	}
}

// TestSelectCompiler_QuickWins_LatestFallbackNoArchMatch covers the
// fallback loop of findLatestCompiler and the default platform of
// resolveTargetPlatform: with no platform requested and no installation
// matching Win32, the newest installation overall wins.
func TestSelectCompiler_QuickWins_LatestFallbackNoArchMatch(t *testing.T) {
	installations := []registryadapter.DelphiInstallation{
		{Version: "35.0", Path: filepath.Join("C:", "Delphi35", "bin", "dcc64.exe"), Arch: "Win64"},
		{Version: "36.0", Path: filepath.Join("C:", "Delphi36", "bin", "dcc64.exe"), Arch: "Win64"},
	}
	service := compilerselector.NewService(&mockRegistryAdapter{installations: installations}, &mockConfigProvider{})

	selected, err := service.SelectCompiler(compilerselector.SelectionContext{})
	if err != nil {
		t.Fatalf("SelectCompiler() error = %v", err)
	}
	if selected.Version != "36.0" {
		t.Errorf("SelectCompiler() version = %q, want the newest installation 36.0", selected.Version)
	}
}

// TestSelectCompiler_QuickWins_VersionNotFound covers the not-found error
// of findCompiler: the requested version is not installed.
func TestSelectCompiler_QuickWins_VersionNotFound(t *testing.T) {
	service := compilerselector.NewService(
		&mockRegistryAdapter{installations: quickWinsInstallations()}, &mockConfigProvider{})

	ctx := compilerselector.SelectionContext{
		CliCompilerVersion: "99.0",
		CliPlatform:        "Win32",
	}

	if _, err := service.SelectCompiler(ctx); err == nil {
		t.Error("SelectCompiler() should return an error for an unknown compiler version")
	}
}

// TestSelectCompiler_QuickWins_DefaultService covers NewDefaultService,
// the default registry adapter and the package-level SelectCompiler: on
// Linux no Delphi is detected, so selection fails with "no Delphi
// installation found".
func TestSelectCompiler_QuickWins_DefaultService(t *testing.T) {
	if _, err := compilerselector.NewDefaultService().SelectCompiler(compilerselector.SelectionContext{}); err == nil {
		t.Error("NewDefaultService().SelectCompiler() should fail on Linux without Delphi")
	}

	if _, err := compilerselector.SelectCompiler(compilerselector.SelectionContext{}); err == nil {
		t.Error("SelectCompiler() should fail on Linux without Delphi")
	}
}
