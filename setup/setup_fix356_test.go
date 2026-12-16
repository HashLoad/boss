//nolint:testpackage // Testing internal implementation details
package setup

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/hashload/boss/pkg/consts"
	"github.com/hashload/boss/pkg/env"
)

// TestMoveBptIdentifier_DestinationDirIsTraversable proves that the
// directory moveBptIdentifier creates for BplIdentifier.exe is
// traversable (issue #356): it used to be created with mode 0600, which
// has no execute bit, so on Linux a non-root user could not traverse it
// or rename the executable into it — the rename failed with permission
// denied and the executable stayed in place.
func TestMoveBptIdentifier_DestinationDirIsTraversable(t *testing.T) {
	t.Setenv("BOSS_HOME", t.TempDir())
	t.Chdir(t.TempDir())

	// moveBptIdentifier resolves the modules dir from the working
	// directory; make sure the global flag is off and restore it after.
	wasGlobal := env.GetGlobal()
	env.SetGlobal(false)
	t.Cleanup(func() { env.SetGlobal(wasGlobal) })

	// Seed the executable where moveBptIdentifier looks for it.
	binPath := env.GetGlobalBinPath()
	if err := os.MkdirAll(binPath, 0755); err != nil {
		t.Fatalf("MkdirAll(%q) = %v", binPath, err)
	}
	src := filepath.Join(binPath, consts.BplIdentifierName)
	if err := os.WriteFile(src, []byte("fake exe"), 0755); err != nil {
		t.Fatalf("WriteFile(%q) = %v", src, err)
	}

	moveBptIdentifier()

	dstDir := filepath.Join(env.GetModulesDir(), consts.BinFolder)
	dst := filepath.Join(dstDir, consts.BplIdentifierName)
	if _, err := os.Stat(dst); err != nil {
		t.Fatalf("expected %q to exist after moveBptIdentifier: %v", dst, err)
	}
	info, err := os.Stat(dstDir)
	if err != nil {
		t.Fatalf("Stat(%q) = %v", dstDir, err)
	}
	if info.Mode().Perm()&0111 == 0 {
		t.Errorf("destination dir %q has mode %04o, want the execute bit set so it is traversable",
			dstDir, info.Mode().Perm())
	}
}
