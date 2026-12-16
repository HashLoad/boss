// Package compiler provides functionality for building Delphi projects and their dependencies.
// It handles dependency graph resolution, build order determination, and compilation execution.
package compiler

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/hashload/boss/internal/adapters/secondary/filesystem"
	"github.com/hashload/boss/internal/core/services/compilerselector"
	"github.com/hashload/boss/pkg/pkgmanager"

	"github.com/hashload/boss/internal/core/domain"
	"github.com/hashload/boss/internal/core/services/paths"
	"github.com/hashload/boss/internal/core/services/tracker"
	"github.com/hashload/boss/pkg/consts"
	"github.com/hashload/boss/pkg/env"
	"github.com/hashload/boss/pkg/msg"
)

// Build compiles the package and its dependencies.
func Build(pkg *domain.Package, compilerVersion, platform string) {
	ctx := compilerselector.SelectionContext{
		Package:            pkg,
		CliCompilerVersion: compilerVersion,
		CliPlatform:        platform,
	}
	selected, err := compilerselector.SelectCompiler(ctx)
	if err != nil {
		msg.Warn("Compiler selection failed: %s. Falling back to default.", err)
	} else {
		msg.Info("🛠️ Using compiler:")
		msg.Info("   Version: %s", selected.Version)
		msg.Info("   Platform: %s", selected.Arch)
		msg.Info("   Binary: %s", selected.Path)
	}

	// The graph is built once and shared: the compile step and the
	// load-order save used to rebuild it from disk separately, and the
	// walk itself re-read every shared module once per path.
	graph := buildDependencyGraph(pkg)
	buildOrderedPackages(pkg, selected, graph)
	if err := saveLoadOrder(graph.Queue(pkg, true)); err != nil {
		msg.Warn("⚠️ Failed to save build order: %v", err)
	}
}

func saveLoadOrder(queue *domain.NodeQueue) error {
	var projects strings.Builder
	for !queue.IsEmpty() {
		node := queue.Dequeue()
		dependencyPath := filepath.Join(paths.ModuleDir(env.GetModulesDir(), node.Dep), consts.FilePackage)
		if dependencyPackage, err := pkgmanager.LoadPackageOther(dependencyPath); err == nil {
			for _, value := range dependencyPackage.Projects {
				projects.WriteString(strings.TrimSuffix(filepath.Base(value), filepath.Ext(value)))
				projects.WriteString(consts.FileExtensionBpl)
				projects.WriteString("\n")
			}
		}
	}
	outDir := filepath.Join(env.GetModulesDir(), consts.BplFolder, consts.FileBplOrder)

	if err := os.WriteFile(outDir, []byte(projects.String()), 0600); err != nil {
		return fmt.Errorf("failed to save build load order to %s: %w", outDir, err)
	}
	return nil
}

func buildOrderedPackages(
	pkg *domain.Package,
	selectedCompiler *compilerselector.SelectedCompiler,
	graph *domain.GraphItem,
) {
	// No save here: DoInstall saves boss.json/boss.lock.json once, after
	// the build, and nothing during the build reads them back from disk.
	queue := graph.Queue(pkg, false)
	packageNames, withProjects := extractPackageNames(pkg, graph)

	// When quiet mode was already on (e.g. boss install -q), the build must
	// stay quiet: no build tracker and no reset of quiet mode at the end.
	wasQuiet := msg.IsQuietMode()

	// Only announce (and run) the compile when at least one changed package
	// actually declares a Delphi project. A package without projects is only
	// ever reported as skipped, so "Compiling N packages" with nothing to
	// compile is noise.
	if len(packageNames) == 0 || withProjects == 0 {
		msg.Info("📄 No packages to compile.\n")
		// The build still marks every changed package as processed, exactly
		// like processPackageNode does on its skip paths: a package that
		// was checked is no longer "changed", even when nothing compiled.
		for !queue.IsEmpty() {
			node := queue.Dequeue()
			dependency := pkg.Lock.GetInstalled(node.Dep)
			dependency.Changed = false
			pkg.Lock.SetInstalled(node.Dep, dependency)
		}
		return
	}

	trackerPtr := initializeBuildTracker(packageNames)

	processPackageQueue(pkg, queue, trackerPtr, selectedCompiler)

	if !wasQuiet {
		msg.SetQuietMode(false)
	}
	trackerPtr.Stop()
}

// extractPackageNames lists the changed packages in build order, and counts
// how many of them actually declare a Delphi project to compile.
func extractPackageNames(pkg *domain.Package, graph *domain.GraphItem) ([]string, int) {
	var packageNames []string
	withProjects := 0
	tempQueue := graph.Queue(pkg, false)
	for !tempQueue.IsEmpty() {
		node := tempQueue.Dequeue()
		packageNames = append(packageNames, node.Dep.Name())
		if packageHasProjects(node.Dep) {
			withProjects++
		}
	}
	return packageNames, withProjects
}

// packageHasProjects reports whether the module's boss.json declares at
// least one Delphi project. It mirrors processPackageNode's check.
func packageHasProjects(dep domain.Dependency) bool {
	depPath := filepath.Join(paths.ModuleDir(env.GetModulesDir(), dep), consts.FilePackage)
	dependencyPackage, err := pkgmanager.LoadPackageOther(depPath)
	return err == nil && len(dependencyPackage.Projects) > 0
}

func initializeBuildTracker(packageNames []string) *BuildTracker {
	var trackerPtr *BuildTracker
	if msg.IsDebugMode() || msg.IsQuietMode() {
		trackerPtr = &BuildTracker{
			Tracker: tracker.NewNull[BuildStatus](),
		}
	} else {
		trackerPtr = NewBuildTracker(packageNames)
	}

	if len(packageNames) > 0 {
		msg.Info("⚙️ Compiling %d packages:\n", len(packageNames))
		if !msg.IsDebugMode() && !msg.IsQuietMode() {
			if err := trackerPtr.Start(); err != nil {
				msg.Warn("⚠️ Could not start build tracker: %s", err)
			} else {
				msg.SetQuietMode(true)
			}
		}
	}
	return trackerPtr
}

func processPackageQueue(
	pkg *domain.Package,
	queue *domain.NodeQueue,
	trackerPtr *BuildTracker,
	selectedCompiler *compilerselector.SelectedCompiler,
) {
	fs := filesystem.NewOSFileSystem()
	artifactMgr := NewDefaultArtifactManager(fs)

	for !queue.IsEmpty() {
		node := queue.Dequeue()
		processPackageNode(pkg, node, trackerPtr, selectedCompiler, artifactMgr)
	}
}

func processPackageNode(
	pkg *domain.Package,
	node *domain.Node,
	trackerPtr *BuildTracker,
	selectedCompiler *compilerselector.SelectedCompiler,
	artifactMgr *DefaultArtifactManager,
) {
	dependencyPath := paths.ModuleDir(env.GetModulesDir(), node.Dep)
	dependency := pkg.Lock.GetInstalled(node.Dep)

	reportBuildStart(trackerPtr, node.Dep.Name())

	dependency.Changed = false
	dependencyPackage, err := pkgmanager.LoadPackageOther(filepath.Join(dependencyPath, consts.FilePackage))

	if err != nil {
		reportNoBossJSON(trackerPtr, node.Dep.Name())
		pkg.Lock.SetInstalled(node.Dep, dependency)
		return
	}

	if len(dependencyPackage.Projects) == 0 {
		reportNoProjects(trackerPtr, node.Dep.Name())
		pkg.Lock.SetInstalled(node.Dep, dependency)
		return
	}

	hasFailed := buildProjectsForDependency(
		&dependency,
		node.Dep,
		dependencyPackage.Projects,
		trackerPtr,
		selectedCompiler,
		pkg.Lock,
	)

	artifactMgr.EnsureArtifacts(&dependency, node.Dep, env.GetModulesDir())
	artifactMgr.MoveArtifacts(node.Dep, env.GetModulesDir())

	reportBuildResult(trackerPtr, node.Dep.Name(), hasFailed)
	pkg.Lock.SetInstalled(node.Dep, dependency)
}

func buildProjectsForDependency(
	dependency *domain.LockedDependency,
	dep domain.Dependency,
	projects []string,
	trackerPtr *BuildTracker,
	selectedCompiler *compilerselector.SelectedCompiler,
	lock domain.PackageLock,
) bool {
	hasFailed := false
	for _, dproj := range projects {
		dprojPath, _ := filepath.Abs(filepath.Join(paths.ModuleDir(env.GetModulesDir(), dep), dproj))

		if trackerPtr.IsEnabled() {
			trackerPtr.SetBuilding(dep.Name(), filepath.Base(dproj))
		} else {
			msg.Info("  🔥 Compiling project: %s", filepath.Base(dproj))
		}

		if !compile(dprojPath, &dep, lock, trackerPtr, selectedCompiler) {
			dependency.Failed = true
			hasFailed = true
		}
	}
	return hasFailed
}

func reportBuildStart(trackerPtr *BuildTracker, depName string) {
	if trackerPtr.IsEnabled() {
		trackerPtr.SetBuilding(depName, "")
	} else {
		msg.Info("🔨 Building %s", depName)
	}
}

func reportBuildResult(trackerPtr *BuildTracker, depName string, hasFailed bool) {
	//nolint:nestif // Complex compiler logic requires nesting
	if trackerPtr.IsEnabled() {
		if hasFailed {
			trackerPtr.SetFailed(depName, consts.StatusMsgBuildError)
		} else {
			trackerPtr.SetSuccess(depName)
		}
	} else {
		if hasFailed {
			msg.Err("  ❌ Build failed for %s", depName)
		} else {
			msg.Info("  ✅ %s built successfully", depName)
		}
	}
}

func reportNoProjects(trackerPtr *BuildTracker, depName string) {
	if trackerPtr.IsEnabled() {
		trackerPtr.SetSkipped(depName, consts.StatusMsgNoProjects)
	} else {
		msg.Info("  ⏭️ %s has no projects to build", depName)
	}
}

func reportNoBossJSON(trackerPtr *BuildTracker, depName string) {
	if trackerPtr.IsEnabled() {
		trackerPtr.SetSkipped(depName, consts.StatusMsgNoBossJSON)
	} else {
		msg.Info("  ⏭️ %s has no boss.json", depName)
	}
}
