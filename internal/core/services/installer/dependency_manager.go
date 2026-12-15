// Package installer provides dependency manager implementation.
package installer

import (
	"errors"
	"os"
	"path/filepath"
	"slices"

	goGit "github.com/go-git/go-git/v5"
	"github.com/hashload/boss/internal/adapters/secondary/filesystem"
	"github.com/hashload/boss/internal/core/domain"
	"github.com/hashload/boss/internal/core/ports"
	"github.com/hashload/boss/internal/core/services/cache"
	"github.com/hashload/boss/pkg/env"
	"github.com/hashload/boss/pkg/msg"
)

// ErrRepositoryNil is returned when the repository is nil after cloning or updating.
var ErrRepositoryNil = errors.New("failed to clone or update repository")

// DependencyManager manages dependency fetching with proper dependency injection.
type DependencyManager struct {
	config       env.ConfigProvider
	gitClient    ports.GitClient //nolint:staticcheck // TODO: migrate to GitRepository
	cache        *DependencyCache
	cacheDir     string
	cacheService *cache.CacheService
}

// NewDependencyManager creates a new DependencyManager with the given dependencies.
//
//nolint:lll,staticcheck // TODO: migrate to GitRepository; signature cannot be shortened
func NewDependencyManager(config env.ConfigProvider, gitClient ports.GitClient, depCache *DependencyCache, cacheService *cache.CacheService) *DependencyManager {
	return &DependencyManager{
		config:       config,
		gitClient:    gitClient,
		cache:        depCache,
		cacheDir:     env.GetCacheDir(),
		cacheService: cacheService,
	}
}

// NewDefaultDependencyManager creates a DependencyManager with default implementations.
func NewDefaultDependencyManager(config env.ConfigProvider) *DependencyManager {
	return NewDependencyManager(
		config,
		NewDefaultGitClient(config),
		NewDependencyCache(),
		cache.NewCacheService(filesystem.NewOSFileSystem()),
	)
}

// WasUpdated reports whether the dependency was already fetched (cloned or
// updated) in this session. The install flow uses it to avoid fetching the
// same repository twice: once in the cache update and again when resolving
// versions.
func (dm *DependencyManager) WasUpdated(dep domain.Dependency) bool {
	return dm.cache.IsUpdated(dep.HashName())
}

// GetDependency fetches or updates a dependency in cache.
func (dm *DependencyManager) GetDependency(dep domain.Dependency) error {
	return dm.GetDependencyWithProgress(dep, nil)
}

// GetDependencyWithProgress fetches or updates a dependency with optional progress tracking.
func (dm *DependencyManager) GetDependencyWithProgress(dep domain.Dependency, progress *ProgressTracker) error {
	if dm.cache.IsUpdated(dep.HashName()) {
		msg.Debug("  🛢️ Using cached of %s", dep.Name())
		return nil
	}

	cached := dm.hasCache(dep)

	switch {
	case progress == nil:
		msg.Info("  🔁 Updating cache of dependency %s", dep.Name())
	case cached:
		// The repository is already cached: this is an update of the
		// existing copy. Record it even when the tracker is disabled
		// (quiet mode): the summary counts "updated" from these records.
		progress.SetUpdating(dep.Name(), "")
		if !progress.IsEnabled() {
			msg.Info("  🔁 Updating cache of dependency %s", dep.Name())
		}
	default:
		// No cached copy: this is a fresh download of the repository.
		// The git layer exposes no byte-level progress event, so only
		// the phase is shown.
		progress.SetDownloading(dep.Name(), "")
		if !progress.IsEnabled() {
			msg.Info("  🔁 Updating cache of dependency %s", dep.Name())
		}
	}

	dm.cache.MarkUpdated(dep.HashName())

	var repository *goGit.Repository
	var err error
	if cached {
		if progress == nil || !progress.IsEnabled() {
			msg.Debug("  🔁 Updating existing cache for %s", dep.Name())
		}
		repository, err = dm.gitClient.UpdateCache(dep)
	} else {
		if progress == nil || !progress.IsEnabled() {
			msg.Debug("  🧬 Cloning fresh cache for %s", dep.Name())
		}
		_ = os.RemoveAll(filepath.Join(dm.cacheDir, dep.HashName()))
		repository, err = dm.gitClient.CloneCache(dep)
	}

	if err != nil {
		return err
	}

	if repository == nil {
		return ErrRepositoryNil
	}

	tagsShortNames := dm.gitClient.GetTagsShortName(repository)
	if err := dm.saveRepositoryDetailsIfChanged(dep, tagsShortNames); err != nil {
		msg.Warn("  ⚠️ Failed to cache repository details: %v", err)
	}
	return nil
}

// saveRepositoryDetailsIfChanged persists the repository tag list, but skips
// the write when the cached entry already lists the same versions: the
// install flow calls this for every dependency on every run, and rewriting
// an identical file only churns the cache directory.
func (dm *DependencyManager) saveRepositoryDetailsIfChanged(dep domain.Dependency, versions []string) error {
	if cached, err := dm.cacheService.LoadRepositoryData(dep.HashName()); err == nil {
		if slices.Equal(cached.Versions, versions) {
			return nil
		}
	}
	return dm.cacheService.SaveRepositoryDetails(dep, versions)
}

// hasCache checks if a dependency is already cached.
func (dm *DependencyManager) hasCache(dep domain.Dependency) bool {
	dir := filepath.Join(dm.cacheDir, dep.HashName())
	info, err := os.Stat(dir)
	if err == nil {
		// Path exists, check if it's a directory
		if !info.IsDir() {
			// It's a file, remove it and return false
			_ = os.RemoveAll(dir)
			return false
		}
		return true
	}
	if os.IsNotExist(err) {
		return false
	}
	// Other error, try to clean up and return false
	_ = os.RemoveAll(dir)
	return false
}
