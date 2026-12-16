//nolint:testpackage // Testing internal functions
package dcc32

import (
	"os"
	"path/filepath"
	"testing"
)

// TestGetDcc32DirByCmd_QuickWins_FakeWhere covers the success path of
// GetDcc32DirByCmd: a `where` command on PATH that reports compiler paths
// yields their directories. The fake is a shell script in a temp dir
// prepended to PATH, so no real Delphi installation is needed.
func TestGetDcc32DirByCmd_QuickWins_FakeWhere(t *testing.T) {
	dir := t.TempDir()
	script := filepath.Join(dir, "where")
	content := "#!/bin/sh\nprintf '%s\\n' '/opt/delphi/bin/dcc32.exe' '/opt/other/dcc32.exe'\n"
	if err := os.WriteFile(script, []byte(content), 0755); err != nil {
		t.Fatalf("failed to write fake where: %v", err)
	}

	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))

	got := GetDcc32DirByCmd()
	want := []string{"/opt/delphi/bin", "/opt/other"}
	if len(got) != len(want) {
		t.Fatalf("GetDcc32DirByCmd() = %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("GetDcc32DirByCmd()[%d] = %q, want %q", i, got[i], want[i])
		}
	}
}

// TestGetDcc32DirByCmd_QuickWins_EmptyWhere covers the success path with no
// installations: `where` runs but reports nothing.
func TestGetDcc32DirByCmd_QuickWins_EmptyWhere(t *testing.T) {
	dir := t.TempDir()
	script := filepath.Join(dir, "where")
	if err := os.WriteFile(script, []byte("#!/bin/sh\n"), 0755); err != nil {
		t.Fatalf("failed to write fake where: %v", err)
	}

	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))

	if got := GetDcc32DirByCmd(); len(got) != 0 {
		t.Errorf("GetDcc32DirByCmd() = %v, want empty", got)
	}
}

// TestGetDcc32DirByCmd_QuickWins_MissingWhere covers the error path: with no
// `where` on PATH at all, the command fails and an empty list is returned.
func TestGetDcc32DirByCmd_QuickWins_MissingWhere(t *testing.T) {
	t.Setenv("PATH", t.TempDir())

	if got := GetDcc32DirByCmd(); len(got) != 0 {
		t.Errorf("GetDcc32DirByCmd() = %v, want empty", got)
	}
}
