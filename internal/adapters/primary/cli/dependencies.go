// Package cli provides command-line interface implementation for Boss.
package cli

import (
	"os"
	"path/filepath"

	"github.com/hashload/boss/pkg/pkgmanager"

	"github.com/Masterminds/semver/v3"
	"github.com/hashload/boss/internal/adapters/secondary/filesystem"
	"github.com/hashload/boss/internal/core/domain"
	"github.com/hashload/boss/internal/core/services/cache"
	"github.com/hashload/boss/internal/core/services/installer"
	"github.com/hashload/boss/internal/core/services/paths"
	"github.com/hashload/boss/pkg/consts"
	"github.com/hashload/boss/pkg/env"
	"github.com/hashload/boss/pkg/msg"
	"github.com/spf13/cobra"
	"github.com/xlab/treeprint"
)

type dependencyStatus int

const (
	updated dependencyStatus = iota
	outdated
	usingBranch
	branchOutdated
)

// dependenciesCmdRegister registers the dependencies command.
func dependenciesCmdRegister(root *cobra.Command) {
	var showVersion bool

	var dependenciesCmd = &cobra.Command{
		Use:     "dependencies",
		Short:   "Print all project dependencies",
		Long:    "Print all project dependencies with or without version control",
		Aliases: []string{"dep", "ls", "list", "ll", "la", "dependency"},
		Example: `  Listing all dependencies:
  boss dependencies

  Listing all dependencies with version control:
  boss dependencies --version

  List package dependencies:
  boss dependencies <pkg>

  List package dependencies with version control:
  boss dependencies <pkg> --version`,
		Run: func(_ *cobra.Command, _ []string) {
			printDependencies(showVersion)
		},
	}

	root.AddCommand(dependenciesCmd)
	dependenciesCmd.Flags().BoolVarP(&showVersion, flagNameVersion, "v", false, "show dependency version")
}

// printDependencies prints the dependencies.
func printDependencies(showVersion bool) {
	var tree = treeprint.New()
	pkg, err := pkgmanager.LoadPackage()
	if err != nil {
		msg.Die("Fail on open dependencies file: %s", err)
	}

	// LoadCurrent returns an empty package with a nil error when boss.json
	// does not exist, so the missing file must be checked explicitly.
	if _, statErr := os.Stat(env.GetBossFile()); os.IsNotExist(statErr) {
		msg.Die(consts.FilePackage + " not exists in " + env.GetCurrentDir())
	}

	main := tree.AddBranch(pkg.Name + ":")
	deps := pkg.GetParsedDependencies()
	visited := make(map[string]bool)
	visited[pkg.Name] = true
	printDeps(nil, deps, pkg.Lock, main, showVersion, visited)
	msg.Info(tree.String())
}

// printDeps prints the dependencies recursively.
func printDeps(dep *domain.Dependency,
	deps []domain.Dependency,
	lock domain.PackageLock,
	tree treeprint.Tree,
	showVersion bool,
	visited map[string]bool) {
	var localTree treeprint.Tree

	if dep != nil {
		localTree = printSingleDependency(dep, lock, tree, showVersion)
	} else {
		localTree = tree
	}

	for _, dep := range deps {
		name := dep.Name()
		if visited[name] {
			localTree.AddBranch(name + " <- circular dependency")
			continue
		}

		// Copy visited map to avoid side effects across sibling branches
		newVisited := make(map[string]bool)
		for k, v := range visited {
			newVisited[k] = v
		}
		newVisited[name] = true

		moduleDir := paths.ModuleDir(env.GetModulesDir(), dep)
		pkgModule, err := pkgmanager.LoadPackageOther(filepath.Join(moduleDir, consts.FilePackage))
		if err != nil {
			printSingleDependency(&dep, lock, localTree, showVersion)
		} else {
			subDeps := pkgModule.GetParsedDependencies()
			printDeps(&dep, subDeps, lock, localTree, showVersion, newVisited)
		}
	}
}

// printSingleDependency prints a single dependency.
func printSingleDependency(
	dep *domain.Dependency,
	lock domain.PackageLock,
	tree treeprint.Tree,
	showVersion bool) treeprint.Tree {
	var output = dep.Name()

	if showVersion {
		output += "@"
		output += lock.GetInstalled(*dep).Version
	}

	status, version := isOutdated(*dep, lock.GetInstalled(*dep).Version)

	switch status {
	case outdated:
		output += " <- outdated (" + version + ")"
	case usingBranch:
		output += " <- branch based"
	case branchOutdated:
		output += " <- branch outdated"
	case updated:
		// Already up to date, no suffix needed
	}

	return tree.AddBranch(output)
}

// isOutdated checks if the dependency is outdated.
func isOutdated(dependency domain.Dependency, version string) (dependencyStatus, string) {
	if err := installer.GetDependency(dependency); err != nil { //nolint:staticcheck // TODO: migrate to DependencyManager
		return updated, ""
	}
	cacheService := cache.NewCacheService(filesystem.NewOSFileSystem())
	info, err := cacheService.LoadRepositoryData(dependency.HashName())
	if err != nil {
		return updated, ""
	}
	//TODO: Check if the branch is outdated by comparing the hash
	// The locked version is the tag short name (e.g. "v0.1.0.1"); four-part
	// versions (Major.Minor.Patch.Build) are compared as their three-part base.
	locked, err := semver.NewVersion(domain.NormalizeFourPartVersion(version))
	if err != nil {
		return usingBranch, ""
	}
	constraint, _ := semver.NewConstraint(domain.NormalizeFourPartVersion(dependency.GetVersion()))
	for _, value := range info.Versions {
		version, err := semver.NewVersion(domain.NormalizeFourPartVersion(value))
		if err == nil && version.GreaterThan(locked) && constraint.Check(version) {
			return outdated, version.String()
		}
	}
	return updated, ""
}
