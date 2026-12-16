package compiler_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/hashload/boss/internal/adapters/secondary/filesystem"
	"github.com/hashload/boss/internal/core/domain"
	"github.com/hashload/boss/internal/core/services/compiler"
	"github.com/hashload/boss/pkg/consts"
)

// TestMoveArtifacts_MovesSubdirectories proves the fix for issue #355:
// movePath used to move only files (it skipped entries where IsDir() is
// true) but still called RemoveAll(oldPath) at the end, silently deleting
// the skipped subdirectories and their contents.
func TestMoveArtifacts_MovesSubdirectories(t *testing.T) {
	projDir := t.TempDir()
	modulesDir := filepath.Join(projDir, "modules")
	dep := domain.Dependency{Repository: "horse"}

	// Module's .bpl folder: one file and one subdirectory with a file inside.
	srcBpl := filepath.Join(modulesDir, "horse", consts.BplFolder)
	if err := os.MkdirAll(filepath.Join(srcBpl, "sub"), 0750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(srcBpl, "Horse.bpl"), []byte("artifact"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(srcBpl, "sub", "inner.txt"), []byte("inner"), 0600); err != nil {
		t.Fatal(err)
	}
	// Destination folder must exist, as in the real build flow.
	if err := os.MkdirAll(filepath.Join(modulesDir, consts.BplFolder), 0750); err != nil {
		t.Fatal(err)
	}

	mgr := compiler.NewDefaultArtifactManager(filesystem.NewOSFileSystem())
	mgr.MoveArtifacts(dep, modulesDir)

	if _, err := os.Stat(filepath.Join(modulesDir, consts.BplFolder, "Horse.bpl")); err != nil {
		t.Errorf("MoveArtifacts() did not move the artifact file: %v", err)
	}
	// The subdirectory and its contents must survive the move.
	inner := filepath.Join(modulesDir, consts.BplFolder, "sub", "inner.txt")
	data, err := os.ReadFile(inner)
	if err != nil {
		t.Errorf("MoveArtifacts() lost the subdirectory contents: %v", err)
	} else if string(data) != "inner" {
		t.Errorf("MoveArtifacts() subdirectory content = %q, want %q", data, "inner")
	}
	if _, err := os.Stat(srcBpl); !os.IsNotExist(err) {
		t.Errorf("MoveArtifacts() left the source folder behind: %v", err)
	}
}
