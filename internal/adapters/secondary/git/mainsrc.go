// Package gitadapter implements the mainsrc filter (issue #150): after a
// dependency is downloaded, only the folders declared in its own boss.json
// "mainsrc" (plus boss.json itself) are kept in modules/<pkg>.
package gitadapter

import (
	"encoding/json"
	"os"
	"path"
	"path/filepath"
	"strings"

	goGit "github.com/go-git/go-git/v5"
	"github.com/hashload/boss/internal/core/domain"
	"github.com/hashload/boss/internal/core/services/paths"
	"github.com/hashload/boss/pkg/consts"
	"github.com/hashload/boss/pkg/env"
	"github.com/hashload/boss/pkg/msg"
)

// MainSrcPaths returns the normalized mainsrc paths declared in the
// dependency's own boss.json, or nil when the dependency does not restrict
// its sources: no boss.json, no mainsrc, or a mainsrc that is the module
// root itself (".", "./" or empty).
func MainSrcPaths(dep domain.Dependency) []string {
	moduleDir := paths.ModuleDir(env.GetModulesDir(), dep)
	// Scope the read to the module directory so a crafted dependency name
	// cannot escape it (gosec G304).
	root, err := os.OpenRoot(moduleDir)
	if err != nil {
		return nil
	}
	defer func() { _ = root.Close() }()
	data, err := root.ReadFile(consts.FilePackage)
	if err != nil {
		return nil
	}

	var pkg domain.Package
	if err := json.Unmarshal(data, &pkg); err != nil {
		msg.Warn("⚠️ Could not parse %s of %s: %s", consts.FilePackage, dep.Name(), err)
		return nil
	}

	return normalizeMainSrc(pkg.MainSrc)
}

// normalizeMainSrc splits a mainsrc value ("src;lib") into clean,
// slash-separated relative paths. It returns nil when mainsrc covers the
// whole module (".", "./" or empty), meaning there is nothing to filter.
func normalizeMainSrc(mainSrc string) []string {
	var result []string

	for _, part := range strings.Split(mainSrc, ";") {
		part = strings.TrimSpace(strings.ReplaceAll(part, "\\", "/"))
		part = path.Clean(part)
		switch {
		case part == "" || part == ".":
			// The module root itself is the source: everything is mainsrc.
			return nil
		case path.IsAbs(part) || part == ".." || strings.HasPrefix(part, "../"):
			msg.Warn("⚠️ Ignoring invalid mainsrc path %q", part)
			continue
		}
		if !slicesContains(result, part) {
			result = append(result, part)
		}
	}

	return result
}

func slicesContains(list []string, value string) bool {
	for _, item := range list {
		if item == value {
			return true
		}
	}
	return false
}

// keptPaths returns the relative paths that must survive pruning: the
// mainsrc folders and the dependency manifest itself.
func keptPaths(dep domain.Dependency) []string {
	mainSrcs := MainSrcPaths(dep)
	if len(mainSrcs) == 0 {
		return nil
	}
	return append(mainSrcs, consts.FilePackage)
}

// isKeptPath reports whether rel (slash-separated, relative to the module
// root) must be kept: it is a kept path, lies inside one, or is an ancestor
// of one (e.g. "src" when mainsrc is "src/lib").
func isKeptPath(rel string, keep []string) bool {
	for _, kept := range keep {
		if rel == kept || strings.HasPrefix(rel, kept+"/") || strings.HasPrefix(kept, rel+"/") {
			return true
		}
	}
	return false
}

// PruneToMainSrc removes everything from the installed module directory
// except the dependency's mainsrc folders and its boss.json (issue #150).
// It returns true when it removed anything.
//
// It is a no-op when the dependency has no mainsrc restriction, and it keeps
// the current behavior (downloads everything) when none of the declared
// mainsrc paths exist after the download.
func PruneToMainSrc(dep domain.Dependency) bool {
	mainSrcs := MainSrcPaths(dep)
	if len(mainSrcs) == 0 {
		return false
	}

	moduleDir := paths.ModuleDir(env.GetModulesDir(), dep)

	existing := false
	for _, src := range mainSrcs {
		if _, err := os.Stat(filepath.Join(moduleDir, filepath.FromSlash(src))); err == nil {
			existing = true
		} else {
			msg.Warn("⚠️ mainsrc %q of %s not found, ignoring it", src, dep.Name())
		}
	}
	if !existing {
		msg.Warn("⚠️ mainsrc of %s not found after download, keeping all files", dep.Name())
		return false
	}

	keep := append(append([]string{}, mainSrcs...), consts.FilePackage)
	removed := false
	if err := pruneEntries(moduleDir, "", keep, &removed); err != nil {
		msg.Debug("Failed to prune module %s: %v", dep.Name(), err)
	}
	if removed {
		msg.Debug("Pruned %s to mainsrc only", dep.Name())
	}
	return removed
}

// pruneEntries deletes every entry of dir that is not kept, recursing into
// kept directories so nested mainsrc paths (e.g. "src/lib") are honored.
// relPrefix is the slash-separated path of dir relative to the module root.
func pruneEntries(dir, relPrefix string, keep []string, removed *bool) error {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return err
	}

	for _, entry := range entries {
		rel := entry.Name()
		if relPrefix != "" {
			rel = relPrefix + "/" + entry.Name()
		}
		// The git link/directory must survive while git commands run.
		if rel == ".git" {
			continue
		}

		child := filepath.Join(dir, entry.Name())
		if isKeptPath(rel, keep) {
			if entry.IsDir() {
				if err := pruneEntries(child, rel, keep, removed); err != nil {
					return err
				}
			}
			continue
		}

		if err := os.RemoveAll(child); err != nil {
			msg.Warn("⚠️ Failed to remove %s: %s", child, err)
			continue
		}
		*removed = true
	}
	return nil
}

// IsCleanIgnoringPrunedFiles reports whether the worktree status is clean
// ignoring deletions of files that PruneToMainSrc removes: once a module is
// pruned, git keeps reporting its non-mainsrc files as deleted, and those
// deletions must not trigger a reinstall on every run. Any other change
// (a modified or deleted file inside mainsrc, untracked files, staged
// changes) still counts as dirty.
func IsCleanIgnoringPrunedFiles(status goGit.Status, dep domain.Dependency) bool {
	if status.IsClean() {
		return true
	}

	keep := keptPaths(dep)
	if len(keep) == 0 {
		return false
	}

	for filePath, file := range status {
		if file.Worktree == goGit.Deleted && file.Staging == goGit.Unmodified && !isKeptPath(filePath, keep) {
			continue
		}
		return false
	}
	return true
}
