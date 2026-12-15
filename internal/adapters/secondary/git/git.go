// Package gitadapter provides Git operations for cloning and updating dependency repositories.
// It supports both embedded (go-git) and native Git implementations.
package gitadapter

import (
	"github.com/go-git/go-billy/v5/osfs"
	goGit "github.com/go-git/go-git/v5"
	gitConfig "github.com/go-git/go-git/v5/config"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/hashload/boss/internal/core/domain"
	"github.com/hashload/boss/internal/core/services/paths"
	"github.com/hashload/boss/pkg/consts"
	"github.com/hashload/boss/pkg/env"
	"github.com/hashload/boss/pkg/msg"
)

// CloneCache clones the dependency repository to the cache.
func CloneCache(config env.ConfigProvider, dep domain.Dependency) (*goGit.Repository, error) {
	if config.GetGitEmbedded() {
		return CloneCacheEmbedded(config, dep)
	}

	return CloneCacheNative(dep)
}

// UpdateCache updates the dependency repository in the cache.
func UpdateCache(config env.ConfigProvider, dep domain.Dependency) (*goGit.Repository, error) {
	if config.GetGitEmbedded() {
		return UpdateCacheEmbedded(config, dep)
	}

	return UpdateCacheNative(dep)
}

// remoteURL returns the URL the repository actually fetches from.
//
// This is not always dep.GetURL(): a cache cloned before an SSH login was
// configured for the host keeps its original HTTPS remote, and the credential
// has to be picked for the transport in use, not for the one the manifest
// would produce today.
func remoteURL(repository *goGit.Repository, dep domain.Dependency) string {
	if repository != nil {
		if remote, err := repository.Remote(goGit.DefaultRemoteName); err == nil {
			if urls := remote.Config().URLs; len(urls) > 0 {
				return urls[0]
			}
		}
	}
	return dep.GetURL()
}

func initSubmodules(config env.ConfigProvider, dep domain.Dependency, repository *goGit.Repository) error {
	worktree, err := repository.Worktree()
	if err != nil {
		return err
	}
	submodules, err := worktree.Submodules()
	if err != nil {
		return err
	}

	err = submodules.Update(&goGit.SubmoduleUpdateOptions{
		Init:              true,
		RecurseSubmodules: goGit.DefaultSubmoduleRecursionDepth,
		Auth:              config.GetAuthForURL(dep.GetURLPrefix(), remoteURL(repository, dep)),
	})
	if err != nil {
		return err
	}
	return nil
}

// GetMain returns the main branch of the repository.
func GetMain(repository *goGit.Repository) (*gitConfig.Branch, error) {
	branch, err := repository.Branch(consts.GitBranchMain)
	if err != nil {
		branch, err = repository.Branch(consts.GitBranchMaster)
	}
	return branch, err
}

// GetVersions returns all versions (tags and branches) of the repository.
func GetVersions(config env.ConfigProvider, repository *goGit.Repository, dep domain.Dependency) []*plumbing.Reference {
	err := repository.Fetch(&goGit.FetchOptions{
		Force: true,
		Prune: true,
		Auth:  config.GetAuthForURL(dep.GetURLPrefix(), remoteURL(repository, dep)),
		RefSpecs: []gitConfig.RefSpec{
			"refs/*:refs/*",
			"HEAD:refs/heads/HEAD",
		},
	})

	if err != nil {
		msg.Warn("⚠️ Fail to fetch repository %s: %s", dep.Repository, err)
	}

	return listVersions(repository)
}

// GetVersionsLocal returns all versions (tags and branches) known locally,
// without contacting the remote. Use it when the repository was already
// fetched in this run (e.g. by UpdateCache), so the local refs are current
// and a second fetch would only repeat the same network round trip.
func GetVersionsLocal(repository *goGit.Repository) []*plumbing.Reference {
	return listVersions(repository)
}

// listVersions enumerates the tags and branches of a repository.
func listVersions(repository *goGit.Repository) []*plumbing.Reference {
	var result = make([]*plumbing.Reference, 0)

	tags, err := repository.Tags()
	if err != nil {
		msg.Err("❌ Fail to retrieve versions: %v", err)
	} else {
		err = tags.ForEach(func(reference *plumbing.Reference) error {
			result = append(result, reference)
			return nil
		})
		if err != nil {
			msg.Err("❌ Fail to retrieve versions: %v", err)
		}
	}

	branches, err := repository.Branches()
	if err != nil {
		msg.Err("❌ Fail to retrieve branches: %v", err)
	} else {
		err = branches.ForEach(func(reference *plumbing.Reference) error {
			result = append(result, reference)
			return nil
		})
		if err != nil {
			msg.Err("❌ Fail to retrieve branches: %v", err)
		}
	}

	return result
}

// GetTagsShortName returns the short names of all tags in the repository.
func GetTagsShortName(repository *goGit.Repository) []string {
	tags, _ := repository.Tags()
	var result = []string{}
	_ = tags.ForEach(func(reference *plumbing.Reference) error {
		result = append(result, reference.Name().Short())
		return nil
	})
	return result
}

// TagCommitHash returns the commit hash a tag reference points at, peeling
// annotated tags to the commit they tag. Lightweight tags already point at
// the commit, so their hash is returned as is.
func TagCommitHash(repository *goGit.Repository, tag *plumbing.Reference) (plumbing.Hash, error) {
	if tagObject, err := repository.TagObject(tag.Hash()); err == nil {
		commit, err := tagObject.Commit()
		if err != nil {
			return plumbing.ZeroHash, err
		}
		return commit.Hash, nil
	}
	return tag.Hash(), nil
}

// GetByTag returns the reference matching the given short tag name.
func GetByTag(repository *goGit.Repository, shortName string) *plumbing.Reference {
	tags, _ := repository.Tags()

	for {
		if reference, err := tags.Next(); err == nil {
			if reference.Name().Short() == shortName {
				return reference
			}
		} else {
			return nil
		}
	}
}

// GetRepository opens an existing dependency repository from the cache.
func GetRepository(dep domain.Dependency) *goGit.Repository {
	// GetRepository is used in places where we already have a cloned repo
	// So we don't need config for EnsureCacheDir check
	cache := makeStorageCacheWithoutEnsure(dep)
	dir := osfs.New(paths.ModuleDir(env.GetModulesDir(), dep))
	repository, err := goGit.Open(cache, dir)
	if err != nil {
		msg.Err("❌ Error on open repository %s: %s", dep.Repository, err)
	}

	return repository
}

// TryGetRepository is GetRepository without the error message: a nil return
// simply means the dependency is not installed (yet), which the caller's
// fast path treats as "not up to date" and falls back to the normal flow.
func TryGetRepository(dep domain.Dependency) *goGit.Repository {
	cache := makeStorageCacheWithoutEnsure(dep)
	// ModuleDir, like GetRepository above, resolves the layout-aware
	// folder name (issue #315): a flat modules/<lib> folder, falling
	// back to the encoded name.
	dir := osfs.New(paths.ModuleDir(env.GetModulesDir(), dep))
	repository, err := goGit.Open(cache, dir)
	if err != nil {
		return nil
	}

	return repository
}

// Checkout switches the dependency repository to the given reference.
func Checkout(config env.ConfigProvider, dep domain.Dependency, referenceName plumbing.ReferenceName) error {
	if config.GetGitEmbedded() {
		return CheckoutEmbedded(config, dep, referenceName)
	}
	return CheckoutNative(dep, referenceName)
}

// Pull fetches and merges updates for the dependency repository.
func Pull(config env.ConfigProvider, dep domain.Dependency) error {
	if config.GetGitEmbedded() {
		return PullEmbedded(config, dep)
	}
	return PullNative(dep)
}
