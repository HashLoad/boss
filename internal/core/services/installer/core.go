package installer

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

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
	installed        int
	skipped          int
	depManager       *DependencyManager
	requestedDeps    map[string]bool // Track which dependencies were explicitly requested
	layout           *moduleLayout   // Resolves on-disk folder names (issue #315)
	// fastPathVerdict memoizes the locked-install fast-path verdict per
	// dependency for this run: the prefetch filter and the sequential loop
	// would otherwise evaluate the same worktree status twice, and the
	// filter of a later ensureModules call would evaluate it again for
	// every parent module that declares the dependency.
	fastPathVerdict map[string]bool
	// preInstalled records the dependency keys present in the lock before
	// this run, so the summary can tell a fresh install ("installed")
	// apart from a dependency that was already in this project
	// ("updated"). The lock is captured here because it mutates during
	// the run as dependencies are installed.
	preInstalled map[string]bool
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

	preInstalled := make(map[string]bool, len(pkg.Lock.Installed))
	for key := range pkg.Lock.Installed {
		preInstalled[key] = true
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
		layout:           newModuleLayout(env.GetModulesDir(), &pkg.Lock),
		preInstalled:     preInstalled,
		fastPathVerdict:  make(map[string]bool),
	}
}

// DoInstall performs the installation of dependencies.
func DoInstall(config env.ConfigProvider, options InstallOptions, pkg *domain.Package) error {
	quiet := options.Quiet
	start := time.Now()
	if quiet {
		// Quiet mode lasts for the whole run: no progress tracker and no
		// intermediate output, only errors and the final summary.
		msg.SetQuietMode(true)
		defer msg.SetQuietMode(false)
	}
	// Quiet mode may already be on (e.g. set by a -q/--quiet flag before
	// DoInstall, as the update command does): it wins over the progress
	// output, so no tracker and no per-dependency lines are started —
	// only the final summary is printed.
	wasQuiet := msg.IsQuietMode()

	msg.Info("🔍 Analyzing dependencies...\n")

	deps := collectDependenciesToInstall(pkg, options.Args)

	if len(deps) == 0 {
		reportNoDependencies(quiet, options.Silent)
		return nil
	}

	progress := newInstallProgressTracker(deps, wasQuiet)
	installContext := newInstallContext(config, pkg, options, progress)

	msg.Info("✨ Installing dependencies:\n")

	startInstallProgress(progress, installContext, wasQuiet)

	dependencies, err := installContext.ensureDependencies(pkg)
	if err != nil {
		msg.SetQuietMode(wasQuiet)
		msg.SetProgressTracker(nil)
		msg.SetDeferredHandler(nil)
		progress.Stop()
		installContext.printSummary(start)
		return fmt.Errorf("❌ Installation failed: %w", err)
	}

	return finishInstall(installContext, pkg, options, dependencies, progress, wasQuiet, start)
}

// reportNoDependencies reports that there is nothing to install.
// Silent mode prints nothing at all.
func reportNoDependencies(quiet, silent bool) {
	if silent {
		return
	}
	if quiet {
		msg.SetQuietMode(false)
		msg.Success("✅ No dependencies to install")
	} else {
		msg.Info("📄 No dependencies to install")
	}
}

// newInstallProgressTracker selects the progress tracker for the run:
// no tracker in quiet or debug mode, the live tracker otherwise.
func newInstallProgressTracker(deps []domain.Dependency, quiet bool) *ProgressTracker {
	switch {
	case quiet:
		// Quiet wins over the progress output: no tracker, no per-dependency lines.
		return &ProgressTracker{Tracker: tracker.NewNull[DependencyStatus]()}
	case msg.IsDebugMode():
		return &ProgressTracker{Tracker: tracker.NewNull[DependencyStatus]()}
	default:
		return NewProgressTracker(deps)
	}
}

// startInstallProgress starts the live tracker and wires the
// deferred-message handler, unless quiet mode or debug mode is on: in
// quiet mode warnings still accumulate for the summary, and in debug
// mode the tracker is a no-op.
func startInstallProgress(progress *ProgressTracker, ic *installContext, wasQuiet bool) {
	switch {
	case wasQuiet:
		// No tracker in quiet mode, but warnings and non-fatal errors
		// still accumulate so the summary can report them.
		msg.SetDeferredHandler(ic.addDeferredMessagef)
	case !msg.IsDebugMode():
		if err := progress.Start(); err != nil {
			msg.Warn("⚠️ Could not start progress tracker: %s", err)
		} else {
			msg.SetQuietMode(true)
			msg.SetProgressTracker(progress)
			msg.SetDeferredHandler(ic.addDeferredMessagef)
		}
	}
}

// finishInstall wraps up a successful install: clean up the modules
// directory, persist the package and lock files, update the library path,
// build, and print the warnings and the final summary. The wasQuiet flag
// is the run's quiet state (from -q/--quiet or set before DoInstall): it
// is restored here so the tracker-induced quiet is turned off in normal
// mode while quiet mode stays on for the summary in -q mode.
func finishInstall(
	ic *installContext,
	pkg *domain.Package,
	options InstallOptions,
	dependencies []domain.Dependency,
	progress *ProgressTracker,
	wasQuiet bool,
	start time.Time,
) error {
	// Restore the run's quiet state: in normal mode this turns off the
	// quiet the tracker switched on, so warnings and the summary print.
	msg.SetQuietMode(wasQuiet)
	msg.SetProgressTracker(nil)
	msg.SetDeferredHandler(nil)
	progress.Stop()

	paths.EnsureCleanModulesDir(dependencies, pkg.Lock, len(options.Args) == 0)

	if len(options.Args) == 0 {
		pkg.Lock.CleanRemoved(dependencies)
	}

	// The package and lock files are saved once, after the build: nothing
	// between here and the end of the install reads them back from disk
	// (the compiler and the library-path update only read the dependencies'
	// own boss.json files), and the build itself mutates the in-memory lock
	// (Changed/Failed flags, recorded artifacts), so an earlier save would
	// be overwritten by this one anyway.
	librarypath.UpdateLibraryPath(pkg)

	compiler.Build(pkg, options.Compiler, options.Platform)
	// A build failure is an install failure for the summary: the
	// dependency was installed but its packages did not compile, so it
	// must not count as installed or updated.
	ic.markBuildFailures(dependencies)
	if err := pkgmanager.SavePackageCurrent(pkg); err != nil {
		ic.warnSave("package", err)
	}
	if err := ic.lockSvc.Save(&pkg.Lock, env.GetCurrentDir()); err != nil {
		ic.warnSave("lock file", err)
	}

	// In quiet mode the warnings are counted in the summary instead of
	// being listed, so the summary stays the only output of the run.
	if len(ic.warnings) > 0 && !wasQuiet {
		msg.Warn("⚠️ Installation Warnings:")
		for _, warning := range ic.warnings {
			msg.Warn("   - %s", warning)
		}
	}

	ic.printSummary(start)
	return nil
}

func (ic *installContext) addWarning(warning string) {
	ic.warnings = append(ic.warnings, warning)
}

// warnSave reports a failure to save the package or lock file: it is printed
// immediately, unless quiet mode is on, in which case it is accumulated and
// shown in the final summary instead of being silently dropped.
func (ic *installContext) warnSave(what string, err error) {
	if ic.options.Quiet {
		ic.addWarning(fmt.Sprintf("Failed to save %s: %v", what, err))
		return
	}
	msg.Warn("⚠️ Failed to save %s: %v", what, err)
}

// addDeferredMessagef accumulates a warning or non-fatal error that arrived
// while the progress tracker owned the terminal, so it is shown in the
// final summary instead of printing over the tracker.
func (ic *installContext) addDeferredMessagef(format string, args ...any) {
	ic.warnings = append(ic.warnings, fmt.Sprintf(format, args...))
}

// printSummary prints the one-line npm-style summary with the final counts
// and total time. It replaces the old generic success line, so a successful
// run prints exactly one closing line. The summary is printed even in quiet
// mode: it is the only output quiet mode keeps. Silent mode skips it
// entirely: a housekeeping install prints nothing at all.
func (ic *installContext) printSummary(start time.Time) {
	if ic.options.Silent {
		return
	}
	wasQuiet := msg.IsQuietMode()
	msg.SetQuietMode(false)
	msg.Success("%s", ic.progress.FormatSummary(time.Since(start)))
	msg.SetQuietMode(wasQuiet)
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

// prefetchWorkers bounds how many dependency fetches run at once while
// prefetching. Six concurrent fetches cut a ~90-dependency update from
// ~10 minutes to ~2 without overwhelming the remote or the local git.
const prefetchWorkers = 6

func (ic *installContext) ensureModules(pkg *domain.Package, deps []domain.Dependency) error {
	if err := ic.prefetchDependencies(deps); err != nil {
		return err
	}
	for _, dep := range deps {
		if err := ic.ensureSingleModule(pkg, dep); err != nil {
			return err
		}
	}
	return nil
}

// prefetchDependencies fetches the remote state of every dependency in
// parallel, before the sequential ensure loop runs. The fetch is the slow
// part of an update: one remote round-trip per dependency, seconds each,
// while the checks that follow (worktree status, version comparison) are
// all local. Fetching first and checking after keeps the run fast without
// changing what gets installed: the sequential loop still decides, per
// dependency, whether to skip, update or install, and it reuses the
// just-fetched cache (GetDependencyWithProgress is a no-op for
// already-fetched dependencies, and getVersions reads the local refs).
//
// Only the fetch runs concurrently. The tracker, the in-memory fetch
// cache and the progress summary are all mutex-guarded, and each
// dependency has its own cache directory, so concurrent fetches do not
// share mutable state. The first fetch error aborts the run: the loop
// must not proceed on a partially fetched cache.
func (ic *installContext) prefetchDependencies(deps []domain.Dependency) error {
	var fetch []domain.Dependency
	seen := make(map[string]bool)
	for _, dep := range deps {
		if dep.IsLocal() || seen[dep.Name()] {
			continue
		}
		seen[dep.Name()] = true
		// A dependency already processed in this run needs no second
		// verdict: the sequential loop already decided it once, and
		// re-checking it here would pay the full local check again for
		// every parent module that declares it (processOthers runs
		// ensureDependencies once per installed module, so a shared
		// transitive dependency is re-checked once per parent).
		if ic.visited[dep.Name()] {
			continue
		}
		// A locked install that is already up to date needs no fetch: the
		// sequential loop will skip it via the fast path. Fetching it first
		// would pay the full remote cost on every repeat install.
		if ic.isUpToDateFromLock(dep, dep.Name()) {
			continue
		}
		fetch = append(fetch, dep)
	}
	if len(fetch) == 0 {
		return nil
	}

	// Buffer every job up front so the feeder cannot block: when a fetch
	// fails, workers stop taking new jobs and the run aborts, leaving the
	// remaining jobs undrained in the channel.
	jobs := make(chan domain.Dependency, len(fetch))
	for _, dep := range fetch {
		jobs <- dep
	}
	close(jobs)

	var mu sync.Mutex
	var firstErr error

	var wg sync.WaitGroup
	for range prefetchWorkers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			ic.prefetchWorker(jobs, &mu, &firstErr)
		}()
	}
	wg.Wait()
	return firstErr
}

// prefetchWorker drains fetch jobs until the channel closes or a fetch
// fails. The first error is recorded in firstErr and stops the remaining
// workers: the run must not proceed on a partially fetched cache.
func (ic *installContext) prefetchWorker(jobs <-chan domain.Dependency, mu *sync.Mutex, firstErr *error) {
	for dep := range jobs {
		mu.Lock()
		failed := *firstErr != nil
		mu.Unlock()
		if failed {
			return
		}
		ic.progress.AddDependency(dep.Name())
		if err := ic.cloneDependency(dep, dep.Name()); err != nil {
			mu.Lock()
			if *firstErr == nil {
				*firstErr = err
			}
			mu.Unlock()
			return
		}
	}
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

	// Resolve the on-disk folder name first (issue #315): this registers
	// the dependency in the layout, migrates a legacy encoded folder to
	// the flat name, and claims the encoded folder when a collision flips
	// it — before any skip check, so even up-to-date dependencies migrate.
	// Local folder dependencies resolve to their own flat name (Name()),
	// so the layout never renames or re-encodes them (issue #109).
	ic.layout.resolve(dep)

	if dep.IsLocal() {
		if err := ic.installLocalModule(dep, depName); err != nil {
			ic.progress.SetFailed(depName, err)
			return err
		}
		return nil
	}

	// Fast path: a locked install whose dependency is already checked out at
	// the locked tag with a clean worktree needs no network fetch and no
	// re-install. This is checked before cloneDependency, which would fetch
	// the remote for every dependency on every run.
	//
	// (The old version-only shouldSkipDependency check was removed: it
	// skipped on the version number alone, without verifying the checkout
	// exists, is at the locked ref, or is clean — so it could leave a
	// missing, modified, or wrong-version checkout in place. The fast path
	// below verifies all of that.)
	if ic.isUpToDateFromLock(dep, depName) {
		ic.reportSkipped(depName, consts.StatusMsgUpToDate)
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

	ic.reportInstallResult(dep, depName, warning)
	return nil
}

func (ic *installContext) cloneDependency(dep domain.Dependency, depName string) error {
	if !ic.progress.IsEnabled() {
		msg.Info("🧬 Cloning %s", depName)
	} else {
		ic.reportStatus(depName, "cloning", "🧬 Cloning")
	}

	// Reuse the install context's DependencyManager instead of building a
	// throwaway one per dependency: the shared in-memory cache is what makes
	// IsUpdated/WasUpdated actually hit within a run.
	err := ic.depManager.GetDependencyWithProgress(dep, ic.progress)
	if err != nil {
		ic.progress.SetFailed(depName, err)
		return err
	}
	return nil
}

// isUpToDateFromLock reports the memoized locked-install fast-path verdict
// for dep. The verdict is computed once per run: nothing between the
// prefetch filter and the sequential loop modifies the module worktree (the
// fetch only touches the cache, and an install only touches its own module),
// so a verdict computed by the filter stays valid when the loop consults it.
func (ic *installContext) isUpToDateFromLock(dep domain.Dependency, depName string) bool {
	if verdict, ok := ic.fastPathVerdict[dep.Name()]; ok {
		return verdict
	}
	verdict := ic.checkIfUpToDateFromLock(dep, depName)
	ic.fastPathVerdict[dep.Name()] = verdict
	return verdict
}

// checkIfUpToDateFromLock reports whether a locked install can skip a
// dependency entirely, using only local state: the lock pins a version, the
// tag for that version is already in the local cache, the module directory
// is checked out at that tag's commit with a clean worktree, and the
// artifacts recorded in the lock exist.
//
// A clean worktree at the locked commit contains exactly the tree a fresh
// checkout would produce, so the stored content hash cannot have changed in
// any way that matters here: any tracked modification or untracked file
// would make the status dirty, and a deleted untracked file leaves the tree
// state a fresh checkout produces. That is what lets this check replace the
// full-directory hash (HashDir) for the already-installed case.
//
// This is best-effort: any uncertainty (missing lock entry, missing tag,
// unresolvable state) returns false and the normal flow runs, including its
// network fetch. It never applies to updates (LockedVersion off) or to
// force-updated dependencies, which must consult the remote.
func (ic *installContext) checkIfUpToDateFromLock(dep domain.Dependency, depName string) bool {
	if ic.isForceUpdate(dep) || !ic.useLockedVersion {
		return false
	}

	locked := ic.rootLocked.GetInstalled(dep)
	if locked.Version == "" {
		return false
	}

	// The requested version wins over the lock (issue #82, ported from
	// the removed shouldSkipDependency): an explicitly requested version
	// different from the locked one must not take the fast path, or the
	// request would be silently ignored. A requested version newer than
	// the lock also skips the fast path, so a bumped constraint in
	// boss.json still upgrades on a plain install. Unparseable versions
	// are conservative: the normal flow resolves them.
	requested := strings.NewReplacer("^", "", "~", "").Replace(dep.GetVersion())
	requestedVersion, reqErr := semver.NewVersion(domain.NormalizeFourPartVersion(requested))
	lockedVersion, lockErr := semver.NewVersion(domain.NormalizeFourPartVersion(locked.Version))
	if reqErr != nil || lockErr != nil {
		return false
	}
	if lockedVersion.LessThan(requestedVersion) {
		return false
	}
	if ic.isExplicitlyRequested(dep) && !lockedVersion.Equal(requestedVersion) {
		return false
	}

	// Both the module checkout and the cache must exist; otherwise the
	// repository cannot be opened locally and the normal flow must run.
	// ModuleDir resolves the layout-aware folder name (issue #315): a
	// flat modules/<lib> folder, falling back to the encoded name.
	if _, err := os.Stat(paths.ModuleDir(ic.modulesDir, dep)); err != nil {
		return false
	}
	if _, err := os.Stat(filepath.Join(env.GetCacheDir(), dep.HashName())); err != nil {
		return false
	}

	repository := git.TryGetRepository(dep)
	if repository == nil {
		return false
	}

	tag := git.GetByTag(repository, locked.Version)
	if tag == nil {
		return false
	}
	tagCommit, err := git.TagCommitHash(repository, tag)
	if err != nil {
		return false
	}

	wt, err := repository.Worktree()
	if err != nil {
		return false
	}
	status, err := wt.Status()
	if err != nil {
		return false
	}
	head, err := repository.Head()
	if err != nil {
		return false
	}

	// A pruned module is never strictly clean: git keeps reporting its
	// non-mainsrc files as deleted (issue #150). The slow path already
	// ignores those deletions; the fast path must do the same, or it never
	// applies to pruned dependencies and every install pays a full remote
	// fetch before skipping them.
	if head.Hash() != tagCommit || !git.IsCleanIgnoringPrunedFiles(status, dep) {
		return false
	}
	if domain.NeedsVersionUpdate(locked.Version, tag.Name().Short()) {
		return false
	}
	if !ic.lockSvc.ArtifactsExist(ic.rootLocked, dep, ic.modulesDir) {
		return false
	}

	msg.Debug("  🛢️ %s already at locked version %s, skipping fetch", depName, locked.Version)
	return true
}

// isForceUpdate reports whether the dependency was explicitly listed for a
// forced update (boss update <dep>).
func (ic *installContext) isForceUpdate(dep domain.Dependency) bool {
	return utils.Contains(ic.options.ForceUpdate, dep.Repository) ||
		utils.Contains(ic.options.ForceUpdate, dep.Name()) ||
		utils.Contains(ic.options.ForceUpdate, ParseDependency(dep.Name()))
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
	// A tag checkout leaves HEAD detached, so head.Name() is "HEAD" and can
	// never equal the tag ref (issue #352). When HEAD is detached at the
	// commit the target tag points at, treat the tag as the current ref so
	// the comparisons below work the same as when HEAD points at the tag.
	if currentRef == plumbing.HEAD && referenceName.IsTag() {
		if target, err := repository.Reference(referenceName, true); err == nil {
			if targetHash, err := git.TagCommitHash(repository, target); err == nil && targetHash == head.Hash() {
				currentRef = referenceName
			}
		}
	}
	locked := ic.rootLocked.GetInstalled(dep)

	// Fast path for tag checkouts: when the resolved reference is a tag, the
	// worktree is clean, HEAD is already at that tag and the locked version
	// agrees, the content is exactly the checked-out tree — hashing every
	// file (NeedUpdate) would only re-prove that. Branch references are
	// excluded: the ref name alone cannot prove the branch has no new
	// commits, so branches keep the full check below.
	if referenceName.IsTag() && referenceName == currentRef && status.IsClean() &&
		!domain.NeedsVersionUpdate(locked.Version, referenceName.Short()) &&
		ic.lockSvc.ArtifactsExist(ic.rootLocked, dep, ic.modulesDir) {
		ic.reportSkipped(depName, consts.StatusMsgUpToDate)
		return true, nil
	}

	needsUpdate := ic.lockSvc.NeedUpdate(ic.rootLocked, dep, referenceName.Short(), ic.modulesDir)

	// Files outside mainsrc are pruned after install (issue #150), so git
	// reports them as deleted; those deletions alone must not force a
	// reinstall on every run.
	if !needsUpdate && referenceName == currentRef && git.IsCleanIgnoringPrunedFiles(status, dep) {
		// A module installed before the mainsrc filter (or whose mainsrc
		// changed) may still carry extra folders: prune them now and
		// refresh the lock hash so the next check sees the pruned tree.
		if git.PruneToMainSrc(dep) {
			ic.lockSvc.AddDependency(ic.rootLocked, dep, referenceName.Short(), ic.modulesDir)
		}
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

	ic.reportInstallResult(dep, depName, warning)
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
	ic.skipped++
	// Record the final status even when the tracker is disabled (quiet or
	// debug mode): UpdateStatus is a no-op on the Null tracker, and the
	// summary reads these records — otherwise the -q summary is all zeros.
	ic.progress.SetSkipped(depName, reason)
	if !ic.progress.IsEnabled() {
		msg.Info("  ✅️ %s already installed", depName)
	}
}

func (ic *installContext) reportInstallResult(dep domain.Dependency, depName, warning string) {
	ic.installed++
	// A dependency that was already in this project before the run counts
	// as "updated", not "installed" — whether it came from the global
	// cache is irrelevant to the project.
	if ic.preInstalled[dep.GetKey()] {
		ic.progress.MarkUpdated(depName)
	}
	if warning != "" {
		ic.progress.SetWarning(depName, warning)
		if !ic.progress.IsEnabled() {
			msg.Warn("  ⚠️ %s: %s", depName, warning)
		}
		ic.addWarning(fmt.Sprintf("%s: %s", depName, warning))
	} else {
		ic.progress.SetCompleted(depName)
		if !ic.progress.IsEnabled() {
			msg.Info("  ✅️ %s installed successfully", depName)
		}
	}
}

// markBuildFailures records dependencies whose packages failed to compile
// (flagged on the in-memory lock by the build) as failed in the summary.
// It runs after progress.Stop(), so it only updates the recorded outcome,
// not the display.
func (ic *installContext) markBuildFailures(dependencies []domain.Dependency) {
	for _, dep := range dependencies {
		locked, ok := ic.rootLocked.Installed[dep.GetKey()]
		if !ok || !locked.Failed {
			continue
		}
		ic.progress.SetFailed(dep.Name(), errors.New(consts.StatusMsgBuildError))
	}
}

// isExplicitlyRequested reports whether dep was named on the command line
// (e.g. `boss install <dep>@<version>`) instead of being pulled in as a
// transitive dependency.
func (ic *installContext) isExplicitlyRequested(dep domain.Dependency) bool {
	return ic.requestedDeps[strings.ToLower(dep.Name())]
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
		depDir := paths.ModuleDir(ic.modulesDir, dep)
		if err := normalizer.NormalizeDirectoryLineEndings(depDir); err != nil {
			msg.Debug("Failed to normalize line endings for %s: %v", dep.Name(), err)
		}
	}

	// Keep only mainsrc (plus boss.json) in the module directory (issue #150).
	git.PruneToMainSrc(dep)

	// Record the lock hash over the final tree, after the pull and the
	// prune above, so the next run does not see a hash mismatch.
	ic.lockSvc.AddDependency(ic.rootLocked, dep, referenceName.Short(), ic.modulesDir)

	return nil
}

func (ic *installContext) getVersion(
	dep domain.Dependency,
	repository *goGit.Repository,
) *plumbing.Reference {
	if ic.useLockedVersion {
		lockedDependency := ic.rootLocked.GetInstalled(dep)

		// An explicitly requested version wins over the lock (issue #82):
		// install the requested version, not the locked one. Transitive
		// (non-requested) dependencies still prefer the locked version.
		if tag := git.GetByTag(repository, lockedDependency.Version); tag != nil &&
			lockedDependency.Version != dep.GetVersion() &&
			!ic.isExplicitlyRequested(dep) {
			return tag
		}
	}

	versions := ic.getVersions(dep, repository)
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

// getVersions lists the versions of a dependency. When the dependency was
// already fetched in this run (cloneDependency runs first and updates the
// cache), the local refs are current and the list is read without a second
// network fetch; otherwise it fetches first, as before.
func (ic *installContext) getVersions(
	dep domain.Dependency,
	repository *goGit.Repository,
) []*plumbing.Reference {
	if ic.depManager != nil && ic.depManager.WasUpdated(dep) {
		return git.GetVersionsLocal(repository)
	}
	return git.GetVersions(ic.config, repository, dep)
}

func (ic *installContext) getVersionSemantic(
	versions []*plumbing.Reference,
	contraint *semver.Constraints) *plumbing.Reference {
	var bestVersion *semver.Version
	var bestReference *plumbing.Reference

	for _, versionRef := range versions {
		short := versionRef.Name().Short()
		withoutPrefix := domain.StripVersionPrefix(short)
		// Four-part tags (Major.Minor.Patch.Build, as used by Delphi/Lazarus
		// versioning) are compared as their three-part base; the original
		// reference is kept so the exact tagged commit is checked out.
		newVersion, err := semver.NewVersion(domain.NormalizeFourPartVersion(withoutPrefix))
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
				// Prefer the tag with the higher Build number, e.g. v0.1.0.1 over v0.1.0.
				if domain.FourPartBuildNumber(short) > domain.FourPartBuildNumber(bestReference.Name().Short()) {
					bestReference = versionRef
				} else if strings.HasPrefix(short, "v") && !strings.HasPrefix(bestReference.Name().Short(), "v") {
					bestReference = versionRef
				}
			}
		}
	}
	return bestReference
}

func (ic *installContext) verifyDependencyCompatibility(dep domain.Dependency) (string, error) {
	depPath := paths.ModuleDir(ic.modulesDir, dep)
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
