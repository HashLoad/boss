package installer

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/hashload/boss/pkg/pkgmanager"

	"github.com/Masterminds/semver/v3"
	goGit "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/hashload/boss/internal/adapters/secondary/filesystem"
	git "github.com/hashload/boss/internal/adapters/secondary/git"
	"github.com/hashload/boss/internal/adapters/secondary/repository"
	"github.com/hashload/boss/internal/core/domain"
	"github.com/hashload/boss/internal/core/services/compiler"
	lockService "github.com/hashload/boss/internal/core/services/lock"
	"github.com/hashload/boss/internal/core/services/paths"
	"github.com/hashload/boss/internal/core/services/tracker"
	"github.com/hashload/boss/pkg/consts"
	"github.com/hashload/boss/pkg/env"
	"github.com/hashload/boss/pkg/msg"
	"github.com/hashload/boss/utils"
	"github.com/hashload/boss/utils/librarypath"
	"github.com/hashload/boss/utils/normalizer"
)

type installContext struct {
	config           env.ConfigProvider
	rootLocked       *domain.PackageLock
	root             *domain.Package
	processed        []string
	visited          map[string]bool
	useLockedVersion bool
	progress         *ProgressTracker
	lockSvc          *lockService.LockService
	modulesDir       string
	options          InstallOptions
	warnings         []string
	depManager       *DependencyManager
	requestedDeps    map[string]bool // Track which dependencies were explicitly requested
}

//nolint:lll // Function signature readability
func newInstallContext(config env.ConfigProvider, pkg *domain.Package, options InstallOptions, progress *ProgressTracker) *installContext {
	fs := filesystem.NewOSFileSystem()
	lockRepo := repository.NewFileLockRepository(fs)
	lockSvc := lockService.NewLockService(lockRepo, fs)

	requestedDeps := make(map[string]bool)
	if len(options.Args) > 0 {
		for _, arg := range options.Args {
			requestedDeps[strings.ToLower(requestedDependencyName(arg))] = true
		}
	}

	return &installContext{
		config:           config,
		rootLocked:       &pkg.Lock,
		root:             pkg,
		useLockedVersion: options.LockedVersion,
		processed:        consts.DefaultPaths(),
		visited:          make(map[string]bool),
		progress:         progress,
		lockSvc:          lockSvc,
		modulesDir:       env.GetModulesDir(),
		options:          options,
		warnings:         make([]string, 0),
		depManager:       NewDefaultDependencyManager(config),
		requestedDeps:    requestedDeps,
	}
}

// DoInstall performs the installation of dependencies.
func DoInstall(config env.ConfigProvider, options InstallOptions, pkg *domain.Package) error {
	msg.Info("🔍 Analyzing dependencies...\n")

	deps := collectDependenciesToInstall(pkg, options.Args)

	if len(deps) == 0 {
		msg.Info("📄 No dependencies to install")
		return nil
	}

	var progress *ProgressTracker
	if msg.IsDebugMode() {
		progress = &ProgressTracker{
			Tracker: tracker.NewNull[DependencyStatus](),
		}
	} else {
		progress = NewProgressTracker(deps)
	}
	installContext := newInstallContext(config, pkg, options, progress)

	msg.Info("✨ Installing %d dependencies:\n", len(deps))

	if !msg.IsDebugMode() {
		if err := progress.Start(); err != nil {
			msg.Warn("⚠️ Could not start progress tracker: %s", err)
		} else {
			msg.SetQuietMode(true)
			msg.SetProgressTracker(progress)
		}
	}

	dependencies, err := installContext.ensureDependencies(pkg)
	if err != nil {
		msg.SetQuietMode(false)
		msg.SetProgressTracker(nil)
		progress.Stop()
		return fmt.Errorf("❌ Installation failed: %w", err)
	}

	msg.SetQuietMode(false)
	msg.SetProgressTracker(nil)
	progress.Stop()

	paths.EnsureCleanModulesDir(dependencies, pkg.Lock, len(options.Args) == 0)

	if len(options.Args) == 0 {
		pkg.Lock.CleanRemoved(dependencies)
	}
	if err := pkgmanager.SavePackageCurrent(pkg); err != nil {
		msg.Warn("⚠️ Failed to save package: %v", err)
	}
	if err := installContext.lockSvc.Save(&pkg.Lock, env.GetCurrentDir()); err != nil {
		msg.Warn("⚠️ Failed to save lock file: %v", err)
	}

	librarypath.UpdateLibraryPath(pkg)

	compiler.Build(pkg, options.Compiler, options.Platform)
	if err := pkgmanager.SavePackageCurrent(pkg); err != nil {
		msg.Warn("⚠️ Failed to save package: %v", err)
	}
	if err := installContext.lockSvc.Save(&pkg.Lock, env.GetCurrentDir()); err != nil {
		msg.Warn("⚠️ Failed to save lock file: %v", err)
	}

	if len(installContext.warnings) > 0 {
		msg.Warn("⚠️ Installation Warnings:")
		for _, warning := range installContext.warnings {
			msg.Warn("   - %s", warning)
		}
	}

	msg.Success("✅ Installation completed successfully!")
	return nil
}

func (ic *installContext) addWarning(warning string) {
	ic.warnings = append(ic.warnings, warning)
}

// collectDependenciesToInstall collects dependencies to install based on args filter.
// If args is empty, returns all dependencies. Otherwise, returns only specified ones.
func collectDependenciesToInstall(pkg *domain.Package, args []string) []domain.Dependency {
	if pkg.Dependencies == nil {
		return []domain.Dependency{}
	}

	allDeps := pkg.GetParsedDependencies()

	if len(args) == 0 {
		return allDeps
	}

	var filtered []domain.Dependency
	for _, arg := range args {
		// Compare by normalized name: boss.json keys may lack the protocol
		// prefix the user typed, and the argument may carry a version suffix
		// (EnsureDependency strips both on save).
		requestedName := requestedDependencyName(arg)
		for _, dep := range allDeps {
			if strings.EqualFold(dep.Name(), requestedName) {
				filtered = append(filtered, dep)
				break
			}
		}
	}

	return filtered
}

// collectAllDependencies makes a dry-run to collect all dependencies without installing.
//
// Deprecated: Use collectDependenciesToInstall instead.
func collectAllDependencies(pkg *domain.Package) []domain.Dependency {
	return collectDependenciesToInstall(pkg, []string{})
}

func (ic *installContext) ensureDependencies(pkg *domain.Package) ([]domain.Dependency, error) {
	if pkg.Dependencies == nil {
		return []domain.Dependency{}, nil
	}

	allDeps := pkg.GetParsedDependencies()

	var deps []domain.Dependency
	if pkg == ic.root && len(ic.requestedDeps) > 0 {
		for _, dep := range allDeps {
			if ic.requestedDeps[strings.ToLower(dep.Name())] {
				deps = append(deps, dep)
			}
		}
	} else {
		deps = allDeps
	}

	if err := ic.ensureModules(pkg, deps); err != nil {
		return nil, err
	}

	var otherDeps []domain.Dependency
	if len(ic.requestedDeps) == 0 {
		var err error
		otherDeps, err = ic.processOthers()
		if err != nil {
			return nil, err
		}
	}

	deps = append(deps, otherDeps...)

	return deps, nil
}

//nolint:gocognit // Complex dependency processing logic
func (ic *installContext) processOthers() ([]domain.Dependency, error) {
	infos, err := os.ReadDir(env.GetModulesDir())
	var lenProcessedInitial = len(ic.processed)
	var result []domain.Dependency
	if err != nil {
		msg.Err("  ❌ Error on try load dir of modules: %s", err)
		return result, err
	}

	for _, info := range infos {
		if !isModuleDir(env.GetModulesDir(), info) {
			continue
		}

		moduleName := info.Name()

		if utils.Contains(ic.processed, moduleName) {
			continue
		}

		ic.processed = append(ic.processed, moduleName)

		if !ic.progress.IsEnabled() {
			msg.Info("  ⚙️ Processing module %s", moduleName)
		}

		fileName := filepath.Join(env.GetModulesDir(), moduleName, consts.FilePackage)

		_, err := os.Stat(fileName)
		if os.IsNotExist(err) {
			continue
		}

		if packageOther, err := pkgmanager.LoadPackageOther(fileName); err != nil {
			if os.IsNotExist(err) {
				continue
			}
			msg.Err("  ❌ Error on try load package %s: %s", fileName, err)
		} else {
			// Dependency keys in a package are relative to that package's
			// own folder; rebase local ones to the project directory so a
			// nested local folder resolves against its parent, not the
			// project. For a symlink this follows the link to the real
			// folder; for a cloned module it is a no-op.
			if realDir, err := filepath.EvalSymlinks(filepath.Join(env.GetModulesDir(), moduleName)); err == nil {
				rebaseLocalDependencies(packageOther, realDir)
			}
			childDeps := packageOther.GetParsedDependencies()
			for _, childDep := range childDeps {
				ic.progress.AddDependency(childDep.Name())
			}
			deps, err := ic.ensureDependencies(packageOther)
			if err != nil {
				return nil, err
			}
			result = append(result, deps...)
		}
	}
	if lenProcessedInitial > len(ic.processed) {
		deps, err := ic.processOthers()
		if err != nil {
			return nil, err
		}
		result = append(result, deps...)
	}

	return result, nil
}

func (ic *installContext) ensureModules(pkg *domain.Package, deps []domain.Dependency) error {
	for _, dep := range deps {
		if err := ic.ensureSingleModule(pkg, dep); err != nil {
			return err
		}
	}
	return nil
}

// isModuleDir reports whether a modules directory entry is a module:
// a real directory, or a symlink pointing at one (how local folder
// dependencies are linked under modules/). os.ReadDir reports symlinks as
// non-directories, so the link has to be followed explicitly.
func isModuleDir(modulesDir string, info os.DirEntry) bool {
	if info.IsDir() {
		return true
	}
	if info.Type()&os.ModeSymlink == 0 {
		return false
	}
	stat, err := os.Stat(filepath.Join(modulesDir, info.Name()))
	return err == nil && stat.IsDir()
}

func (ic *installContext) ensureSingleModule(pkg *domain.Package, dep domain.Dependency) error {
	depName := dep.Name()

	if ic.visited[depName] {
		return nil
	}
	ic.visited[depName] = true
	ic.progress.AddDependency(depName)

	if dep.IsLocal() {
		if err := ic.installLocalModule(dep, depName); err != nil {
			ic.progress.SetFailed(depName, err)
			return err
		}
		return nil
	}

	if ic.shouldSkipDependency(dep) {
		ic.reportSkipped(depName, consts.StatusMsgAlreadyInstalled)
		return nil
	}

	if err := ic.cloneDependency(dep, depName); err != nil {
		return err
	}

	repository := git.GetRepository(dep)
	referenceName := ic.getReferenceName(pkg, dep, repository)

	if skip, err := ic.checkIfUpToDate(dep, depName, repository, referenceName); err != nil {
		return err
	} else if skip {
		return nil
	}

	return ic.installDependency(dep, depName, repository, referenceName)
}

// installLocalModule installs a dependency from a local folder (issue #109).
// The folder's files are never copied: modules/<name> is a symlink to the
// folder, so the compiler reads the sources in place. Only the folder's own
// dependencies are installed, like any other dependency. The lock records
// the local path (the dependency key) and the version from the folder's
// boss.json, since there is no git hash or tag to lock to.
func (ic *installContext) installLocalModule(dep domain.Dependency, depName string) error {
	ic.reportStatus(depName, "installing", "🔗 Linking local")

	localPath := dep.LocalPath()
	info, err := os.Stat(localPath)
	if err != nil || !info.IsDir() {
		return fmt.Errorf("local dependency %q not found: %s", dep.Repository, localPath)
	}
	if samePath(localPath, env.GetCurrentDir()) {
		return fmt.Errorf("local dependency %q is the project itself; a project cannot depend on itself", dep.Repository)
	}

	localPackagePath := filepath.Join(localPath, consts.FilePackage)
	localPkg, err := pkgmanager.LoadPackageOther(localPackagePath)
	if err != nil {
		if os.IsNotExist(err) {
			return fmt.Errorf("local dependency %q has no %s; "+
				"only a folder with a boss.json can be installed", dep.Repository, consts.FilePackage)
		}
		return fmt.Errorf("could not load %s of local dependency %q: %w", consts.FilePackage, dep.Repository, err)
	}

	if linkErr := linkLocalModule(ic.modulesDir, depName, localPath); linkErr != nil {
		return linkErr
	}

	version := localPkg.Version
	if version == "" {
		version = "local"
	}
	ic.lockSvc.AddDependency(ic.rootLocked, dep, version, ic.modulesDir)

	warning, err := ic.verifyDependencyCompatibility(dep)
	if err != nil {
		return err
	}

	// Install the local folder's own dependencies. Their local-folder keys
	// are relative to the folder, so rebase them to the project directory
	// first; remote dependencies are unaffected.
	rebaseLocalDependencies(localPkg, localPath)
	if _, err := ic.ensureDependencies(localPkg); err != nil {
		return err
	}

	ic.reportInstallResult(depName, warning)
	return nil
}

func (ic *installContext) cloneDependency(dep domain.Dependency, depName string) error {
	if !ic.progress.IsEnabled() {
		msg.Info("🧬 Cloning %s", depName)
	} else {
		ic.reportStatus(depName, "cloning", "🧬 Cloning")
	}

	err := GetDependencyWithProgress(dep, ic.progress)
	if err != nil {
		ic.progress.SetFailed(depName, err)
		return err
	}
	return nil
}

func (ic *installContext) checkIfUpToDate(
	dep domain.Dependency,
	depName string,
	repository *goGit.Repository,
	referenceName plumbing.ReferenceName,
) (bool, error) {
	ic.reportStatus(depName, "checking", "🔍 Checking version for")

	wt, err := repository.Worktree()
	if err != nil {
		ic.progress.SetFailed(depName, err)
		return false, err
	}

	status, err := wt.Status()
	if err != nil {
		ic.progress.SetFailed(depName, err)
		return false, err
	}

	head, err := repository.Head()
	if err != nil {
		ic.progress.SetFailed(depName, err)
		return false, err
	}

	currentRef := head.Name()
	needsUpdate := ic.lockSvc.NeedUpdate(ic.rootLocked, dep, referenceName.Short(), ic.modulesDir)

	if !needsUpdate && status.IsClean() && referenceName == currentRef {
		ic.reportSkipped(depName, consts.StatusMsgUpToDate)
		return true, nil
	}

	return false, nil
}

func (ic *installContext) installDependency(
	dep domain.Dependency,
	depName string,
	repository *goGit.Repository,
	referenceName plumbing.ReferenceName,
) error {
	ic.reportStatus(depName, "installing", "🔥 Installing")

	if err := ic.checkoutAndUpdate(dep, repository, referenceName); err != nil {
		ic.progress.SetFailed(depName, err)
		return err
	}

	warning, err := ic.verifyDependencyCompatibility(dep)
	if err != nil {
		ic.progress.SetFailed(depName, err)
		return err
	}

	ic.reportInstallResult(depName, warning)
	return nil
}

func (ic *installContext) reportStatus(depName, progressStatus, infoPrefix string) {
	if ic.progress.IsEnabled() {
		switch progressStatus {
		case "cloning":
			ic.progress.SetCloning(depName)
		case "checking":
			ic.progress.SetChecking(depName, consts.StatusMsgResolvingVer)
		case "installing":
			ic.progress.SetInstalling(depName)
		}
	} else {
		msg.Info("  %s %s...", infoPrefix, depName)
	}
}

func (ic *installContext) reportSkipped(depName, reason string) {
	if ic.progress.IsEnabled() {
		ic.progress.SetSkipped(depName, reason)
	} else {
		msg.Info("  ✅️ %s already installed", depName)
	}
}

func (ic *installContext) reportInstallResult(depName, warning string) {
	//nolint:nestif // Complex warning handling
	if warning != "" {
		if ic.progress.IsEnabled() {
			ic.progress.SetWarning(depName, warning)
		} else {
			msg.Warn("  ⚠️ %s: %s", depName, warning)
		}
		ic.addWarning(fmt.Sprintf("%s: %s", depName, warning))
	} else {
		if ic.progress.IsEnabled() {
			ic.progress.SetCompleted(depName)
		} else {
			msg.Info("  ✅️ %s installed successfully", depName)
		}
	}
}

func (ic *installContext) shouldSkipDependency(dep domain.Dependency) bool {
	if utils.Contains(ic.options.ForceUpdate, dep.Repository) ||
		utils.Contains(ic.options.ForceUpdate, dep.Name()) ||
		utils.Contains(ic.options.ForceUpdate, ParseDependency(dep.Name())) {
		return false
	}

	if !ic.useLockedVersion {
		return false
	}

	installed, exists := ic.rootLocked.Installed[strings.ToLower(dep.GetURL())]
	if !exists {
		return false
	}

	depv := strings.NewReplacer("^", "", "~", "").Replace(dep.GetVersion())
	requiredVersion, err := semver.NewVersion(depv)
	if err != nil {
		warnMsg := fmt.Sprintf("Error '%s' on get required version. Updating...", err)
		if !ic.progress.IsEnabled() {
			msg.Warn("  ⚠️ " + warnMsg)
		}
		ic.addWarning(fmt.Sprintf("%s: %s", dep.Name(), warnMsg))
		return false
	}

	installedVersion, err := semver.NewVersion(installed.Version)
	if err != nil {
		warnMsg := fmt.Sprintf("Error '%s' on get installed version. Updating...", err)
		if !ic.progress.IsEnabled() {
			msg.Warn("  " + warnMsg)
		}
		ic.addWarning(fmt.Sprintf("%s: %s", dep.Name(), warnMsg))
		return false
	}

	return !installedVersion.LessThan(requiredVersion)
}

func (ic *installContext) getReferenceName(
	pkg *domain.Package,
	dep domain.Dependency,
	repository *goGit.Repository) plumbing.ReferenceName {
	bestMatch := ic.getVersion(dep, repository)
	var referenceName plumbing.ReferenceName

	if bestMatch == nil {
		warnMsg := fmt.Sprintf("No matching version found for '%s' with constraint '%s'", dep.Repository, dep.GetVersion())
		if !ic.progress.IsEnabled() {
			msg.Warn("  ⚠️ " + warnMsg)
		}
		ic.addWarning(fmt.Sprintf("%s: %s", dep.Name(), warnMsg))

		if mainBranchReference, err := git.GetMain(repository); err == nil {
			warnMsg := fmt.Sprintf("Falling back to main branch: %s", mainBranchReference.Name)
			if !ic.progress.IsEnabled() {
				msg.Warn("  ⚠️ %s: %s", dep.Name(), warnMsg)
			}
			ic.addWarning(fmt.Sprintf("%s: %s", dep.Name(), warnMsg))
			return plumbing.NewBranchReferenceName(mainBranchReference.Name)
		}
		msg.Die("❌ Could not find any suitable version or branch for dependency '%s'", dep.Repository)
	}

	referenceName = bestMatch.Name()
	if dep.GetVersion() == consts.MinimalDependencyVersion {
		pkg.Dependencies[dep.Repository] = "^" + referenceName.Short()
	}

	return referenceName
}

func (ic *installContext) checkoutAndUpdate(
	dep domain.Dependency,
	_ *goGit.Repository,
	referenceName plumbing.ReferenceName) error {
	if !ic.progress.IsEnabled() {
		msg.Debug("  🔍 Checking out %s to %s", dep.Name(), referenceName.Short())
	}
	err := git.Checkout(ic.config, dep, referenceName)

	ic.lockSvc.AddDependency(ic.rootLocked, dep, referenceName.Short(), ic.modulesDir)

	if err != nil {
		return err
	}

	// Pulling only makes sense on a branch; a tag checkout leaves the
	// worktree in detached HEAD state, where git pull fails with
	// "You are not currently on a branch."
	if referenceName.IsBranch() {
		if !ic.progress.IsEnabled() {
			msg.Debug("  📥 Pulling latest changes for %s", dep.Name())
		}
		err = git.Pull(ic.config, dep)

		if err != nil && !errors.Is(err, goGit.NoErrAlreadyUpToDate) {
			warnMsg := fmt.Sprintf("Error on pull from dependency %s\n%s", dep.Repository, err)
			if !ic.progress.IsEnabled() {
				msg.Warn("  " + warnMsg)
			}
			ic.addWarning(fmt.Sprintf("%s: %s", dep.Name(), warnMsg))
		}
	}

	// Normalize line endings to CRLF on Windows (Issue #197)
	if runtime.GOOS == "windows" {
		depDir := filepath.Join(ic.modulesDir, dep.Name())
		if err := normalizer.NormalizeDirectoryLineEndings(depDir); err != nil {
			msg.Debug("Failed to normalize line endings for %s: %v", dep.Name(), err)
		}
	}

	return nil
}

func (ic *installContext) getVersion(
	dep domain.Dependency,
	repository *goGit.Repository,
) *plumbing.Reference {
	if ic.useLockedVersion {
		lockedDependency := ic.rootLocked.GetInstalled(dep)

		if tag := git.GetByTag(repository, lockedDependency.Version); tag != nil &&
			lockedDependency.Version != dep.GetVersion() {
			return tag
		}
	}

	versions := git.GetVersions(ic.config, repository, dep)
	constraints, err := domain.ParseConstraint(dep.GetVersion())
	if err != nil {
		warnMsg := fmt.Sprintf("Version constraint '%s' not supported: %s", dep.GetVersion(), err)
		if !ic.progress.IsEnabled() {
			msg.Warn("  ⚠️ " + warnMsg)
		}
		ic.addWarning(fmt.Sprintf("%s: %s", dep.Name(), warnMsg))

		for _, version := range versions {
			if version.Name().Short() == dep.GetVersion() {
				return version
			}
		}
		//nolint:lll // Error message readability
		warnMsg2 := fmt.Sprintf("No exact match found for version '%s'. Available versions: %d", dep.GetVersion(), len(versions))
		if !ic.progress.IsEnabled() {
			msg.Warn("  ⚠️ " + warnMsg2)
		}
		ic.addWarning(fmt.Sprintf("%s: %s", dep.Name(), warnMsg2))
		return nil
	}

	return ic.getVersionSemantic(
		versions,
		constraints)
}

func (ic *installContext) getVersionSemantic(
	versions []*plumbing.Reference,
	contraint *semver.Constraints) *plumbing.Reference {
	var bestVersion *semver.Version
	var bestReference *plumbing.Reference

	for _, versionRef := range versions {
		short := versionRef.Name().Short()
		withoutPrefix := domain.StripVersionPrefix(short)
		newVersion, err := semver.NewVersion(withoutPrefix)
		if err != nil {
			continue
		}
		//nolint:nestif // Version constraint checking
		if contraint.Check(newVersion) {
			if bestVersion != nil && newVersion.GreaterThan(bestVersion) {
				bestVersion = newVersion
				bestReference = versionRef
			}

			if bestVersion == nil {
				bestVersion = newVersion
				bestReference = versionRef
			} else if bestVersion.Equal(newVersion) {
				if strings.HasPrefix(short, "v") && !strings.HasPrefix(bestReference.Name().Short(), "v") {
					bestReference = versionRef
				}
			}
		}
	}
	return bestReference
}

func (ic *installContext) verifyDependencyCompatibility(dep domain.Dependency) (string, error) {
	depPath := filepath.Join(ic.modulesDir, dep.Name())
	depPkg, err := pkgmanager.LoadPackageOther(filepath.Join(depPath, "boss.json"))
	if err != nil {
		// A dependency without a boss.json declares no engine constraints.
		if errors.Is(err, os.ErrNotExist) {
			return "", nil
		}
		return "", err
	}

	if depPkg.Engines == nil || len(depPkg.Engines.Platforms) == 0 {
		return "", nil
	}

	targetPlatform := ic.options.Platform
	if targetPlatform == "" && ic.root.Toolchain != nil {
		targetPlatform = ic.root.Toolchain.Platform
	}

	if targetPlatform == "" {
		return "", nil
	}

	for _, p := range depPkg.Engines.Platforms {
		if strings.EqualFold(p, targetPlatform) {
			return "", nil
		}
	}

	//nolint:lll // Error message readability
	errorMessage := fmt.Sprintf("Dependency '%s' does not support platform '%s'. Supported: %v", dep.Name(), targetPlatform, depPkg.Engines.Platforms)

	isStrict := ic.options.Strict
	if !isStrict && ic.root.Toolchain != nil {
		isStrict = ic.root.Toolchain.Strict
	}

	if isStrict {
		return "", errors.New(errorMessage)
	}
	return errorMessage, nil
}
