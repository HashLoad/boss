//nolint:testpackage // Testing internal implementation details
package installer

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/hashload/boss/internal/core/domain"
)

func TestModuleLayout_SingleDependencyIsFlat(t *testing.T) {
	modulesDir := t.TempDir()
	layout := newModuleLayout(modulesDir, nil)

	dep := domain.ParseDependency("github.com/hashload/horse", "^1.0.0")
	if got := layout.resolve(dep); got != "horse" {
		t.Errorf("resolve() = %q, want %q", got, "horse")
	}
	// A flat folder is the default: nothing is created for a fresh dep.
	if _, err := os.Stat(filepath.Join(modulesDir, "horse")); !os.IsNotExist(err) {
		t.Error("resolve() should not create the flat folder for a fresh dependency")
	}
}

func TestModuleLayout_CollisionUsesEncodedForBoth(t *testing.T) {
	orders := [][]domain.Dependency{
		{
			domain.ParseDependency("github.com/a/foo", "^1.0.0"),
			domain.ParseDependency("gitlab.com/b/foo", "^1.0.0"),
		},
		{
			domain.ParseDependency("gitlab.com/b/foo", "^1.0.0"),
			domain.ParseDependency("github.com/a/foo", "^1.0.0"),
		},
	}

	for i, deps := range orders {
		modulesDir := t.TempDir()
		layout := newModuleLayout(modulesDir, nil)

		// The first dependency resolves flat before the collision is
		// known; once the second one arrives, both flip to encoded.
		// Re-resolving reads the final, deterministic layout.
		layout.resolve(deps[0])
		layout.resolve(deps[1])
		for _, dep := range deps {
			if got := layout.resolve(dep); got != dep.Name() {
				t.Errorf("order %d: resolve(%s) = %q, want %q", i, dep.Repository, got, dep.Name())
			}
		}
	}
}

func TestModuleLayout_CollisionRenamesFlatFolder(t *testing.T) {
	modulesDir := t.TempDir()

	// Dep A was installed flat by a previous run.
	flatDir := filepath.Join(modulesDir, "foo")
	if err := os.MkdirAll(flatDir, 0755); err != nil {
		t.Fatal(err)
	}
	marker := filepath.Join(flatDir, "marker.txt")
	if err := os.WriteFile(marker, []byte("a"), 0600); err != nil {
		t.Fatal(err)
	}

	layout := newModuleLayout(modulesDir, nil)
	depA := domain.ParseDependency("github.com/a/foo", "^1.0.0")
	depB := domain.ParseDependency("gitlab.com/b/foo", "^1.0.0")

	if got := layout.resolve(depA); got != "foo" {
		t.Fatalf("resolve(A) = %q, want %q", got, "foo")
	}
	if got := layout.resolve(depB); got != "gitlab_com_b_foo" {
		t.Fatalf("resolve(B) = %q, want %q", got, "gitlab_com_b_foo")
	}

	// A's folder was renamed to its encoded name, carrying its files.
	if _, err := os.Stat(filepath.Join(modulesDir, "github_com_a_foo", "marker.txt")); err != nil {
		t.Error("collision should rename the flat folder to the encoded name")
	}
	if _, err := os.Stat(flatDir); !os.IsNotExist(err) {
		t.Error("collision should remove the flat folder")
	}
	// B's encoded folder is claimed so the clone lands there.
	if _, err := os.Stat(filepath.Join(modulesDir, "gitlab_com_b_foo")); err != nil {
		t.Error("collision should claim the encoded folder for the new dependency")
	}
}

func TestModuleLayout_MigratesLegacyEncodedFolder(t *testing.T) {
	modulesDir := t.TempDir()

	// Dep was installed by boss >= v3.0.13 under its encoded folder.
	encodedDir := filepath.Join(modulesDir, "github_com_hashload_horse")
	if err := os.MkdirAll(encodedDir, 0755); err != nil {
		t.Fatal(err)
	}
	marker := filepath.Join(encodedDir, "marker.txt")
	if err := os.WriteFile(marker, []byte("x"), 0600); err != nil {
		t.Fatal(err)
	}

	layout := newModuleLayout(modulesDir, nil)
	dep := domain.ParseDependency("github.com/hashload/horse", "^1.0.0")

	if got := layout.resolve(dep); got != "horse" {
		t.Fatalf("resolve() = %q, want %q", got, "horse")
	}
	if _, err := os.Stat(filepath.Join(modulesDir, "horse", "marker.txt")); err != nil {
		t.Error("resolve() should rename the legacy encoded folder to the flat name")
	}
	if _, err := os.Stat(encodedDir); !os.IsNotExist(err) {
		t.Error("resolve() should remove the legacy encoded folder after renaming")
	}
}

func TestModuleLayout_LockSeedPreventsOverwrite(t *testing.T) {
	modulesDir := t.TempDir()

	// Dep A is installed (flat folder on disk, recorded in the lock) but
	// is not part of this run; a single-dependency install of colliding
	// dep B must not overwrite A's folder.
	flatDir := filepath.Join(modulesDir, "foo")
	if err := os.MkdirAll(flatDir, 0755); err != nil {
		t.Fatal(err)
	}
	depA := domain.ParseDependency("github.com/a/foo", "^1.0.0")
	lock := &domain.PackageLock{
		Installed: map[string]domain.LockedDependency{
			depA.GetKey(): {Name: depA.Name(), Version: "1.0.0"},
		},
	}

	layout := newModuleLayout(modulesDir, lock)
	depB := domain.ParseDependency("gitlab.com/b/foo", "^1.0.0")

	if got := layout.resolve(depB); got != "gitlab_com_b_foo" {
		t.Fatalf("resolve(B) = %q, want %q", got, "gitlab_com_b_foo")
	}
	if _, err := os.Stat(filepath.Join(modulesDir, "github_com_a_foo")); err != nil {
		t.Error("collision should rename the installed flat folder to the encoded name")
	}
	if _, err := os.Stat(flatDir); !os.IsNotExist(err) {
		t.Error("collision should remove the flat folder")
	}
}
