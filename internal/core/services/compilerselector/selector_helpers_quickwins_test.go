//nolint:testpackage // Testing the unexported findCompiler default platform
package compilerselector

import (
	"path/filepath"
	"testing"

	registryadapter "github.com/hashload/boss/internal/adapters/secondary/registry"
)

// TestFindCompiler_QuickWins_EmptyPlatformDefaultsWin32 covers the
// platform default of findCompiler. It is only reachable by calling the
// helper directly: resolveTargetPlatform never returns an empty platform
// through the public SelectCompiler API.
func TestFindCompiler_QuickWins_EmptyPlatformDefaultsWin32(t *testing.T) {
	installations := []registryadapter.DelphiInstallation{
		{Version: "35.0", Path: filepath.Join("C:", "Delphi35", "bin", "dcc32.exe"), Arch: "Win32"},
		{Version: "35.0", Path: filepath.Join("C:", "Delphi35", "bin", "dcc64.exe"), Arch: "Win64"},
	}

	selected, err := findCompiler(installations, "35.0", "")
	if err != nil {
		t.Fatalf("findCompiler() error = %v", err)
	}
	if selected.Arch != "Win32" {
		t.Errorf("findCompiler() arch = %q, want Win32 as the default platform", selected.Arch)
	}
	if selected.Path != filepath.Join("C:", "Delphi35", "bin", "dcc32.exe") {
		t.Errorf("findCompiler() path = %q, want the Win32 compiler", selected.Path)
	}
}
