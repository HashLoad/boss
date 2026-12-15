// Package librarypath provides utilities for managing Delphi library paths.
// It updates .dproj files with dependency paths and manages global browsing paths.
package librarypath

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/hashload/boss/pkg/pkgmanager"

	"github.com/hashload/boss/internal/core/domain"
	"github.com/hashload/boss/pkg/consts"
	"github.com/hashload/boss/pkg/env"
	"github.com/hashload/boss/pkg/msg"
	"github.com/hashload/boss/utils"
)

// UpdateLibraryPath updates the library path for the project or globally.
func UpdateLibraryPath(pkg *domain.Package) {
	msg.Info("♻️ Updating library path...")
	if env.GetGlobal() {
		updateGlobalLibraryPath()
	} else {
		updateDprojLibraryPath(pkg)
		updateGlobalBrowsingPath(pkg)
	}
}

// cleanPath removes duplicate paths and paths that are already in the modules directory.
func cleanPath(paths []string, fullPath bool) []string {
	prefix := env.GetModulesDir()
	var processedPaths []string
	if !fullPath {
		prefix, _ = filepath.Rel(env.GetCurrentDir(), prefix)
	}

	for key := range paths {
		if strings.HasPrefix(paths[key], prefix) {
			continue
		}
		if !utils.Contains(processedPaths, paths[key]) {
			processedPaths = append(processedPaths, paths[key])
		}
	}
	return processedPaths
}

// GetNewBrowsingPaths returns a list of new browsing paths.
func GetNewBrowsingPaths(paths []string, fullPath bool, rootPath string, setReadOnly bool) []string {
	paths = cleanPath(paths, fullPath)
	var path = env.GetModulesDir()

	matches, _ := os.ReadDir(path)

	for _, value := range matches {
		paths = processBrowsingPath(value, paths, path, fullPath, rootPath, setReadOnly)
	}
	return paths
}

// processBrowsingPath processes a browsing path for a package.
func processBrowsingPath(
	value os.DirEntry,
	paths []string,
	basePath string,
	fullPath bool,
	rootPath string,
	setReadOnly bool,
) []string {
	var packagePath = filepath.Join(basePath, value.Name(), consts.FilePackage)
	other := loadPackageIfPresent(packagePath)
	if other == nil || other.BrowsingPath == "" {
		return paths
	}

	browsingPaths := strings.Split(other.BrowsingPath, ";")
	for _, browsingPath := range browsingPaths {
		browsingPath = strings.TrimSpace(browsingPath)
		if browsingPath == "" {
			continue
		}

		dir := filepath.Join(basePath, value.Name(), browsingPath)
		paths = getNewBrowsingPathsFromDir(dir, paths, fullPath, rootPath)
		if setReadOnly {
			setReadOnlyProperty(dir)
		}
	}
	return paths
}

// setReadOnlyProperty sets the read-only property for a directory.
func setReadOnlyProperty(dir string) {
	readonlybat := filepath.Join(dir, "readonly.bat")
	readFileStr := fmt.Sprintf(`attrib +r "%s" /s /d`, filepath.Join(dir, "*"))
	err := os.WriteFile(readonlybat, []byte(readFileStr), 0600)
	if err != nil {
		msg.Warn("  ⚠️ Error on create build file")
	}

	//nolint:lll // #nosec comment makes line long
	cmd := exec.CommandContext(context.Background(), readonlybat) // #nosec G204 -- Executing controlled batch file with readonly attributes

	_, err = cmd.Output()
	if err != nil {
		msg.Err("  ❌ Failed to set readonly property to folder", dir, " - ", err)
	} else {
		_ = os.Remove(readonlybat)
	}
}

// GetNewPaths returns a list of new paths.
func GetNewPaths(paths []string, fullPath bool, rootPath string) []string {
	paths = cleanPath(paths, fullPath)
	var path = env.GetModulesDir()

	matches, _ := os.ReadDir(path)

	for _, value := range matches {
		packageDir := filepath.Join(path, value.Name())
		packagePath := filepath.Join(packageDir, consts.FilePackage)
		other := loadPackageIfPresent(packagePath)
		if other == nil {
			paths = getNewPathsFromDir(packageDir, paths, fullPath, rootPath)
			continue
		}

		paths = appendMainSrcPaths(paths, other, packageDir, fullPath, rootPath)
	}
	return paths
}

func loadPackageIfPresent(packagePath string) *domain.Package {
	if _, err := os.Stat(packagePath); os.IsNotExist(err) {
		return nil
	}

	other, err := pkgmanager.LoadPackageOther(packagePath)
	if err != nil {
		return nil
	}

	return other
}

func appendMainSrcPaths(
	paths []string,
	pkg *domain.Package,
	packageDir string,
	fullPath bool,
	rootPath string,
) []string {
	mainSrcs := strings.Split(pkg.MainSrc, ";")
	for _, mainSrc := range mainSrcs {
		mainSrc = strings.TrimSpace(mainSrc)
		if mainSrc != "" {
			paths = getNewPathsFromDir(filepath.Join(packageDir, mainSrc), paths, fullPath, rootPath)
			continue
		}

		if len(mainSrcs) == 1 {
			paths = getNewPathsFromDir(packageDir, paths, fullPath, rootPath)
		}
	}

	return excludeSetupDirs(paths, pkg, packageDir, fullPath, rootPath)
}

// excludeSetupDirs removes from paths every entry that lives inside one of
// the package's per-platform setup directories. Setup directories are
// registered only in their platforms' search paths (see
// GetNewPlatformPaths), so keeping them in the shared base path would expose
// them to every platform and defeat the separation. Packages without setup
// are unaffected.
func excludeSetupDirs(paths []string, pkg *domain.Package, packageDir string, fullPath bool, rootPath string) []string {
	setupDirs := pkg.SetupDirs()
	if len(setupDirs) == 0 {
		return paths
	}

	var excluded []string
	for _, dir := range setupDirs {
		abs := filepath.Join(packageDir, dir)
		if !fullPath {
			if rel, err := filepath.Rel(rootPath, abs); err == nil {
				abs = rel
			}
		}
		excluded = append(excluded, filepath.Clean(abs))
	}

	kept := make([]string, 0, len(paths))
	for _, path := range paths {
		cleaned := filepath.Clean(path)
		insideSetup := false
		for _, setupDir := range excluded {
			if cleaned == setupDir || strings.HasPrefix(cleaned, setupDir+string(filepath.Separator)) {
				insideSetup = true
				break
			}
		}
		if !insideSetup {
			kept = append(kept, path)
		}
	}
	return kept
}

// GetNewPlatformPaths returns the current paths plus the setup directories
// declared by installed dependencies for the given platform. Unlike
// GetNewPaths it is purely additive: it never removes existing entries, so a
// platform group keeps whatever it already had (including the mainsrc paths
// inherited from the base group) and only gains its own platform's
// directories.
func GetNewPlatformPaths(paths []string, fullPath bool, rootPath string, platform string) []string {
	var path = env.GetModulesDir()

	matches, _ := os.ReadDir(path)

	for _, value := range matches {
		packageDir := filepath.Join(path, value.Name())
		other := loadPackageIfPresent(filepath.Join(packageDir, consts.FilePackage))
		if other == nil {
			continue
		}
		for _, dir := range other.SetupDirsForPlatform(platform) {
			paths = appendSetupDirPaths(filepath.Join(packageDir, dir), paths, fullPath, rootPath)
		}
	}
	return cleanEmpty(paths)
}

// appendSetupDirPaths adds the directories under dir that contain Delphi
// artifacts to paths. It mirrors the walk in getNewPathsFromDir but does not
// append the shared dcp/dcu default paths: a platform group only gains its
// own platform's directories.
func appendSetupDirPaths(path string, paths []string, fullPath bool, rootPath string) []string {
	paths = appendArtifactDirs(path, paths, fullPath, rootPath)
	return cleanEmpty(paths)
}

// getDefaultPath returns the default library paths.
func getDefaultPath(fullPath bool, rootPath string) []string {
	var paths []string

	if !fullPath {
		fullPath := filepath.Join(env.GetCurrentDir(), consts.FolderDependencies, consts.DcpFolder)

		dir, err := filepath.Rel(rootPath, fullPath)
		if err == nil {
			paths = append(paths, dir)
		}

		fullPath = filepath.Join(env.GetCurrentDir(), consts.FolderDependencies, consts.DcuFolder)
		dir, err = filepath.Rel(rootPath, fullPath)
		if err == nil {
			paths = append(paths, dir)
		}
	} else {
		paths = append(paths, filepath.Join(env.GetCurrentDir(), consts.FolderDependencies, consts.DcpFolder))
		paths = append(paths, filepath.Join(env.GetCurrentDir(), consts.FolderDependencies, consts.DcuFolder))
	}

	if isLazarus() {
		return paths
	}

	return append(paths, "$(DCC_UnitSearchPath)")
}

// cleanEmpty removes empty strings from a slice.
func cleanEmpty(paths []string) []string {
	cleaned := paths[:0]
	for _, value := range paths {
		if value != "" {
			cleaned = append(cleaned, value)
		}
	}
	return cleaned
}

// getNewBrowsingPathsFromDir returns a list of new browsing paths from a directory.
func getNewBrowsingPathsFromDir(path string, paths []string, fullPath bool, rootPath string) []string {
	_, err := os.Stat(path)
	if os.IsNotExist(err) {
		return paths
	}

	_ = filepath.Walk(path, func(path string, info os.FileInfo, _ error) error {
		matched, _ := regexp.MatchString(consts.RegexArtifacts, info.Name())
		if matched {
			dir, _ := filepath.Split(path)

			if !fullPath {
				dir, _ = filepath.Rel(rootPath, dir)
			}
			if !utils.Contains(paths, dir) {
				paths = append(paths, dir)
			}
		}
		return nil
	})
	return cleanEmpty(paths)
}

// appendArtifactDirs adds every directory under path that contains a Delphi
// artifact (see consts.RegexArtifacts) to paths.
func appendArtifactDirs(path string, paths []string, fullPath bool, rootPath string) []string {
	_, err := os.Stat(path)
	if os.IsNotExist(err) {
		return paths
	}

	_ = filepath.Walk(path, func(path string, info os.FileInfo, _ error) error {
		matched, _ := regexp.MatchString(consts.RegexArtifacts, info.Name())
		if matched {
			dir, _ := filepath.Split(path)
			if !fullPath {
				dir, _ = filepath.Rel(rootPath, dir)
			}
			if !utils.Contains(paths, dir) {
				paths = append(paths, dir)
			}
		}
		return nil
	})
	return paths
}

// getNewPathsFromDir returns a list of new paths from a directory.
func getNewPathsFromDir(path string, paths []string, fullPath bool, rootPath string) []string {
	_, err := os.Stat(path)
	if os.IsNotExist(err) {
		return paths
	}

	paths = appendArtifactDirs(path, paths, fullPath, rootPath)

	for _, path := range getDefaultPath(fullPath, rootPath) {
		if !strings.HasPrefix(path, "$") {
			if !utils.Contains(paths, path) {
				paths = append(paths, path)
			}
		}
	}
	return cleanEmpty(paths)
}
