package installer

import (
	"os"
	"path/filepath"

	"github.com/hashload/boss/internal/core/domain"
	"github.com/hashload/boss/pkg/msg"
)

// moduleLayout resolves the on-disk folder name for each dependency of a
// project (issue #315): the flat bare name (modules/<lib>, as in boss
// <= v3.0.12) by default, the encoded repository name only when two or
// more dependencies share a bare name. All colliding dependencies use the
// encoded name, so the result is deterministic and independent of install
// order. The encoded name (Dependency.Name) stays the identity and display
// name; only the folder name is resolved here.
type moduleLayout struct {
	modulesDir string
	byShort    map[string]string // bare name -> repository key of first registrant
	collided   map[string]bool   // bare name -> two or more repositories share it
	folder     map[string]string // repository key -> resolved folder name
}

func newModuleLayout(modulesDir string, lock *domain.PackageLock) *moduleLayout {
	l := &moduleLayout{
		modulesDir: modulesDir,
		byShort:    make(map[string]string),
		collided:   make(map[string]bool),
		folder:     make(map[string]string),
	}
	// Seed with the installed lock so a single-dependency install of a
	// colliding dependency cannot overwrite the folder of an installed
	// dependency that is not part of this run.
	if lock != nil {
		for key := range lock.Installed {
			dep := domain.Dependency{Repository: key}
			short := dep.ShortName()
			if _, ok := l.byShort[short]; !ok {
				l.byShort[short] = key
			}
		}
	}
	return l
}

// resolve returns the folder name for dep, registering it in the layout.
// It also migrates the folder on disk when needed: a legacy encoded folder
// is renamed to the flat name, and when a collision is detected the
// already-installed flat folder is renamed to its encoded name.
func (l *moduleLayout) resolve(dep domain.Dependency) string {
	// A nil layout (e.g. an installContext built by hand in tests, which
	// predates this field) leaves the dependency under its own folder
	// name — the pre-#315 behaviour — instead of panicking.
	if l == nil {
		return dep.Name()
	}
	key := dep.GetKey()
	if folder, ok := l.folder[key]; ok {
		return folder
	}

	short := dep.ShortName()
	encoded := dep.Name()

	resolved := short
	switch {
	case l.collided[short]:
		resolved = encoded
	case l.byShort[short] != "" && l.byShort[short] != key:
		// A second repository shares this bare name: both use the encoded
		// name (issue #114/#80), so the layout does not depend on install
		// order.
		l.collided[short] = true
		other := domain.Dependency{Repository: l.byShort[short]}
		l.folder[other.GetKey()] = other.Name()
		l.renameFolder(other.ShortName(), other.Name())
		resolved = encoded
	default:
		l.byShort[short] = key
	}
	l.folder[key] = resolved

	l.migrateFolder(dep, resolved)
	return resolved
}

// migrateFolder moves the folder of dep on disk to its resolved name when
// it currently lives under the other layout. When the resolved folder does
// not exist yet and the name is encoded, it is claimed (created) so later
// lookups find the encoded folder instead of defaulting to the flat one.
func (l *moduleLayout) migrateFolder(dep domain.Dependency, resolved string) {
	short := dep.ShortName()
	encoded := dep.Name()
	if resolved == short {
		l.renameFolder(encoded, short)
		return
	}
	l.renameFolder(short, encoded)
	if _, err := os.Stat(filepath.Join(l.modulesDir, encoded)); os.IsNotExist(err) {
		if err := os.MkdirAll(filepath.Join(l.modulesDir, encoded), 0750); err != nil {
			msg.Debug("Failed to claim module folder %s: %v", encoded, err)
		}
	}
}

// renameFolder renames a module folder from one layout name to the other
// when it exists under the old name and not yet under the new one.
func (l *moduleLayout) renameFolder(from, to string) {
	if from == to {
		return
	}
	oldPath := filepath.Join(l.modulesDir, from)
	newPath := filepath.Join(l.modulesDir, to)
	if _, err := os.Stat(oldPath); err != nil {
		return
	}
	if _, err := os.Stat(newPath); err == nil {
		return
	}
	if err := os.Rename(oldPath, newPath); err != nil {
		msg.Warn("⚠️ Failed to rename module folder %s to %s: %v", from, to, err)
		return
	}
	msg.Debug("Renamed module folder %s to %s", from, to)
}
