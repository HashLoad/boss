package paths_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/hashload/boss/internal/core/domain"
	"github.com/hashload/boss/internal/core/services/paths"
)

func TestModuleDir(t *testing.T) {
	dep := domain.ParseDependency("github.com/hashload/horse", "1.0.0")
	if got := dep.ShortName(); got != "horse" {
		t.Fatalf("ShortName() = %q, want %q", got, "horse")
	}
	if got := dep.Name(); got != "github_com_hashload_horse" {
		t.Fatalf("Name() = %q, want %q", got, "github_com_hashload_horse")
	}

	t.Run("neither layout exists returns flat name", func(t *testing.T) {
		dir := t.TempDir()
		if got := paths.ModuleDir(dir, dep); got != filepath.Join(dir, "horse") {
			t.Fatalf("ModuleDir() = %q, want %q", got, filepath.Join(dir, "horse"))
		}
	})

	t.Run("flat folder wins when it exists", func(t *testing.T) {
		dir := t.TempDir()
		if err := os.Mkdir(filepath.Join(dir, "horse"), 0755); err != nil {
			t.Fatal(err)
		}
		if got := paths.ModuleDir(dir, dep); got != filepath.Join(dir, "horse") {
			t.Fatalf("ModuleDir() = %q, want %q", got, filepath.Join(dir, "horse"))
		}
	})

	t.Run("legacy encoded folder is used when only it exists", func(t *testing.T) {
		dir := t.TempDir()
		if err := os.Mkdir(filepath.Join(dir, "github_com_hashload_horse"), 0755); err != nil {
			t.Fatal(err)
		}
		if got := paths.ModuleDir(dir, dep); got != filepath.Join(dir, "github_com_hashload_horse") {
			t.Fatalf("ModuleDir() = %q, want %q", got, filepath.Join(dir, "github_com_hashload_horse"))
		}
	})

	t.Run("flat folder wins when both exist", func(t *testing.T) {
		dir := t.TempDir()
		if err := os.Mkdir(filepath.Join(dir, "horse"), 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.Mkdir(filepath.Join(dir, "github_com_hashload_horse"), 0755); err != nil {
			t.Fatal(err)
		}
		if got := paths.ModuleDir(dir, dep); got != filepath.Join(dir, "horse") {
			t.Fatalf("ModuleDir() = %q, want %q", got, filepath.Join(dir, "horse"))
		}
	})
}
