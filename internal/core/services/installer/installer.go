// Package installer provides dependency installation and uninstallation functionality.
// It manages both global and local dependency installations, handling version locking and updates.
package installer

import (
	"os"

	"github.com/hashload/boss/internal/adapters/secondary/filesystem"
	"github.com/hashload/boss/internal/adapters/secondary/repository"
	lockService "github.com/hashload/boss/internal/core/services/lock"
	"github.com/hashload/boss/pkg/env"
	"github.com/hashload/boss/pkg/msg"
	"github.com/hashload/boss/pkg/pkgmanager"
)

// InstallOptions holds the options for the installation process.
type InstallOptions struct {
	Args          []string
	LockedVersion bool
	NoSave        bool
	Compiler      string
	Platform      string
	Strict        bool
	ForceUpdate   []string
	// Quiet suppresses intermediate output: no progress tracker and no
	// per-dependency lines, only errors and a single final summary.
	Quiet bool
	// Silent suppresses all output, including the final summary. It is
	// for housekeeping installs the user did not ask for, such as the
	// startup install of internal modules.
	Silent bool
}

// createLockService creates a new lock service instance.
func createLockService() *lockService.LockService {
	fs := filesystem.NewOSFileSystem()
	lockRepo := repository.NewFileLockRepository(fs)
	return lockService.NewLockService(lockRepo, fs)
}

// InstallModules installs the modules based on the provided options.
func InstallModules(options InstallOptions) {
	pkg, err := pkgmanager.LoadPackage()
	if err != nil {
		msg.Die("❌ Fail on open dependencies file: %s", err)
	}

	// LoadCurrent returns an empty package with a nil error when boss.json
	// does not exist, so the missing file must be checked explicitly.
	if _, statErr := os.Stat(env.GetBossFile()); os.IsNotExist(statErr) {
		msg.Die("❌ 'boss.json' not exists in " + env.GetCurrentDir())
	}

	if env.GetGlobal() {
		GlobalInstall(env.GlobalConfiguration(), options, pkg)
	} else {
		LocalInstall(env.GlobalConfiguration(), options, pkg)
	}
}

// UninstallModules uninstalls the specified modules.
func UninstallModules(args []string, noSave bool) {
	pkg, err := pkgmanager.LoadPackage()
	if err != nil && !os.IsNotExist(err) {
		msg.Die("❌ Fail on open dependencies file: %s", err)
	}

	if pkg == nil {
		return
	}

	for _, arg := range args {
		dependencyRepository := ParseDependency(arg)
		// Drop any ":version"/"@version" suffix so the argument matches the
		// stored key regardless of how the dependency was installed.
		if url, _ := parseURLAndVersion(dependencyRepository); url != "" {
			dependencyRepository = url
		}
		pkg.UninstallDependency(dependencyRepository)
	}

	if err := pkgmanager.SavePackageCurrent(pkg); err != nil {
		msg.Warn("⚠️ Failed to save package: %v", err)
	}
	lockSvc := createLockService()
	_ = lockSvc.Save(&pkg.Lock, env.GetCurrentDir())

	InstallModules(InstallOptions{
		Args:          []string{},
		LockedVersion: false,
		NoSave:        noSave,
	})
}
