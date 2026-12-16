// Package paths provides utilities for managing file system paths used by Boss.
// It handles cache directory creation, module directory cleaning, and artifact management.
package paths

import (
	"os"
	"path/filepath"

	"github.com/hashload/boss/internal/core/domain"
	"github.com/hashload/boss/pkg/consts"
	"github.com/hashload/boss/pkg/env"
	"github.com/hashload/boss/pkg/msg"
	"github.com/hashload/boss/utils"
)

// ModuleDir returns the on-disk directory of a dependency inside
// modulesDir. Boss <= v3.0.12 used the flat bare name (modules/<lib>);
// since v3.0.13 the folder is the encoded repository path. The flat name
// wins when it exists (or when neither layout exists yet, i.e. a fresh
// install); the encoded name is used only when a legacy encoded folder is
// on disk and no flat folder exists, so projects installed by an older
// boss keep working (issue #315).
func ModuleDir(modulesDir string, dep domain.Dependency) string {
	short := filepath.Join(modulesDir, dep.ShortName())
	if _, err := os.Stat(short); err == nil {
		return short
	}
	encoded := filepath.Join(modulesDir, dep.Name())
	if _, err := os.Stat(encoded); err == nil {
		return encoded
	}
	return short
}

// EnsureCleanModulesDir ensures that the modules directory is clean and contains only the required dependencies.
//
//nolint:gocognit // Refactoring would reduce readability
func EnsureCleanModulesDir(dependencies []domain.Dependency, lock domain.PackageLock, cleanAll bool) {
	cacheDir := env.GetModulesDir()
	cacheDirInfo, err := os.Stat(cacheDir)
	if os.IsNotExist(err) {
		err = os.MkdirAll(cacheDir, 0755) // #nosec G301 -- Standard permissions for cache directory
		if err != nil {
			msg.Die("❌ Failed to create modules directory: %v", err)
		}
	}

	if cacheDirInfo != nil && !cacheDirInfo.IsDir() {
		msg.Die("❌ 'modules' is not a directory")
	}

	fileInfos, err := os.ReadDir(cacheDir)
	if err != nil {
		msg.Die("❌ Failed to read modules directory: %v", err)
	}
	// A dependency is kept under either its flat folder name or its legacy
	// encoded folder name (issue #315): a project mid-migration still has
	// encoded folders on disk, and they must not be deleted before the
	// installer renames them to the flat names.
	allowedNames := make(map[string]bool, len(dependencies)*2)
	for _, dep := range dependencies {
		allowedNames[dep.ShortName()] = true
		allowedNames[dep.Name()] = true
	}
	for _, info := range fileInfos {
		// Only stray regular files are removed here. A symlink (how local
		// folder dependencies are linked under modules/) is not a regular
		// file: removing it is the cleanAll branch's job below, which
		// removes the link itself, never its target.
		if info.Type().IsRegular() {
			err = os.Remove(filepath.Join(cacheDir, info.Name()))
			if err != nil {
				msg.Debug("Failed to remove file %s: %v", info.Name(), err)
			}
		}
		if utils.Contains(consts.DefaultPaths(), info.Name()) {
			cleanArtifacts(filepath.Join(cacheDir, info.Name()), lock)
			continue
		}

		if cleanAll && !allowedNames[info.Name()] {
		remove:
			if err = os.RemoveAll(filepath.Join(cacheDir, info.Name())); err != nil {
				msg.Warn("⚠️ Failed to remove old cache: %s", err.Error())
				goto remove
			}
		}
	}

	for _, path := range consts.DefaultPaths() {
		createPath(filepath.Join(cacheDir, path))
	}
}

// EnsureCacheDir ensures that the cache directory exists for the dependency.
func EnsureCacheDir(config env.ConfigProvider, dep domain.Dependency) {
	if !config.GetGitEmbedded() {
		return
	}
	cacheDir := filepath.Join(env.GetCacheDir(), dep.HashName())

	fi, err := os.Stat(cacheDir)
	if err != nil {
		msg.Debug("Creating %s", cacheDir)
		err = os.MkdirAll(cacheDir, 0755) // #nosec G301 -- Standard permissions for cache directory
		if err != nil {
			msg.Die("❌ Could not create %s: %s", cacheDir, err)
		}
	} else if !fi.IsDir() {
		msg.Die("❌ 'cache' is not a directory")
	}
}

func createPath(path string) {
	if err := os.MkdirAll(path, 0750); err != nil {
		msg.Die("❌ Failed to create path %s: %v", path, err)
	}
}

func cleanArtifacts(dir string, lock domain.PackageLock) {
	fileInfos, err := os.ReadDir(dir)
	if err != nil {
		msg.Warn("⚠️ Failed to read artifacts directory: %v", err)
		return
	}
	artifactList := lock.GetArtifactList()
	for _, infoArtifact := range fileInfos {
		if infoArtifact.IsDir() {
			continue
		}
		if !utils.Contains(artifactList, infoArtifact.Name()) {
			err = os.Remove(filepath.Join(dir, infoArtifact.Name()))
			if err != nil {
				msg.Debug("Failed to remove artifact %s: %v", infoArtifact.Name(), err)
			}
		}
	}
}
