//nolint:testpackage // Testing internal implementation details
package installer

import (
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"

	goGit "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/hashload/boss/internal/core/domain"
	"github.com/hashload/boss/internal/core/ports"
	"github.com/hashload/boss/internal/core/services/cache"
	"github.com/hashload/boss/internal/core/services/tracker"
	"github.com/hashload/boss/pkg/env"
)

// concurrentFakeGitClient records git calls and tracks how many run at
// once, so the prefetch tests can prove the fetches actually overlap.
// Its counters are mutex-guarded because the fetches run concurrently.
type concurrentFakeGitClient struct {
	mu            sync.Mutex
	calls         int
	current       int
	maxConcurrent int
	delay         time.Duration
	failOn        string
	failErr       error
	tags          []string
}

func (f *concurrentFakeGitClient) fetch(dep domain.Dependency) (*goGit.Repository, error) {
	f.mu.Lock()
	f.calls++
	f.current++
	if f.current > f.maxConcurrent {
		f.maxConcurrent = f.current
	}
	f.mu.Unlock()

	if f.delay > 0 {
		time.Sleep(f.delay)
	}

	f.mu.Lock()
	f.current--
	f.mu.Unlock()

	if f.failOn != "" && dep.Repository == f.failOn {
		return nil, f.failErr
	}
	return &goGit.Repository{}, nil
}

func (f *concurrentFakeGitClient) CloneCache(dep domain.Dependency) (*goGit.Repository, error) {
	return f.fetch(dep)
}

func (f *concurrentFakeGitClient) UpdateCache(dep domain.Dependency) (*goGit.Repository, error) {
	return f.fetch(dep)
}

func (f *concurrentFakeGitClient) GetRepository(_ domain.Dependency) *goGit.Repository {
	return &goGit.Repository{}
}

func (f *concurrentFakeGitClient) GetVersions(_ *goGit.Repository, _ domain.Dependency) []*plumbing.Reference {
	return nil
}

func (f *concurrentFakeGitClient) GetByTag(_ *goGit.Repository, _ string) *plumbing.Reference {
	return nil
}

func (f *concurrentFakeGitClient) GetMain(_ *goGit.Repository) (ports.Branch, error) {
	return nil, errors.New("no main branch")
}

func (f *concurrentFakeGitClient) GetTagsShortName(_ *goGit.Repository) []string {
	return f.tags
}

//nolint:staticcheck // The fake must implement the deprecated interface: NewDependencyManager takes it.
var _ ports.GitClient = (*concurrentFakeGitClient)(nil)

// newPrefetchTestContext builds an install context whose dependency
// manager fetches through the given fake git client, with a Null-backed
// progress tracker so the test produces no terminal output.
//
//nolint:staticcheck // NewDependencyManager takes the deprecated GitClient.
func newPrefetchTestContext(t *testing.T, gitClient ports.GitClient) *installContext {
	t.Helper()
	pkg := &domain.Package{
		Lock: domain.PackageLock{Installed: map[string]domain.LockedDependency{}},
	}
	progress := &ProgressTracker{Tracker: tracker.NewNull[DependencyStatus]()}
	ic := newInstallContext(env.GlobalConfiguration(), pkg, InstallOptions{}, progress)
	ic.depManager = NewDependencyManager(
		env.GlobalConfiguration(),
		gitClient,
		NewDependencyCache(),
		cache.NewCacheService(newCountingFileSystem()),
	)
	return ic
}

// TestPrefetchDependencies_FetchesInParallel proves the prefetch fetches
// every dependency and that the fetches actually overlap: with a 50ms
// delay per fetch, 12 dependencies and 6 workers, the maximum number of
// simultaneous fetches must be greater than one.
func TestPrefetchDependencies_FetchesInParallel(t *testing.T) {
	deps := make([]domain.Dependency, 0, 12)
	for i := range 12 {
		deps = append(deps, domain.ParseDependency(fmt.Sprintf("example.com/test/dep-%d", i), "^1.0.0"))
	}
	gitClient := &concurrentFakeGitClient{delay: 50 * time.Millisecond, tags: []string{"v1.0.0"}}
	ic := newPrefetchTestContext(t, gitClient)

	if err := ic.prefetchDependencies(deps); err != nil {
		t.Fatalf("prefetchDependencies() error = %v", err)
	}

	gitClient.mu.Lock()
	calls := gitClient.calls
	maxConcurrent := gitClient.maxConcurrent
	gitClient.mu.Unlock()
	if calls != len(deps) {
		t.Errorf("expected %d fetches, got %d", len(deps), calls)
	}
	if maxConcurrent <= 1 {
		t.Errorf("expected overlapping fetches, max concurrency was %d", maxConcurrent)
	}
}

// TestPrefetchDependencies_ReturnsFirstFetchError proves a failed fetch
// aborts the run instead of letting the sequential loop proceed on a
// partially fetched cache.
func TestPrefetchDependencies_ReturnsFirstFetchError(t *testing.T) {
	deps := []domain.Dependency{
		domain.ParseDependency("example.com/test/dep-ok", "^1.0.0"),
		domain.ParseDependency("example.com/test/dep-fail", "^1.0.0"),
	}
	gitClient := &concurrentFakeGitClient{
		failOn:  "example.com/test/dep-fail",
		failErr: errors.New("fetch failed"),
		tags:    []string{"v1.0.0"},
	}
	ic := newPrefetchTestContext(t, gitClient)

	if err := ic.prefetchDependencies(deps); err == nil {
		t.Error("prefetchDependencies() expected an error, got nil")
	}
}

// TestPrefetchDependencies_SkipsLocalDependencies proves local folder
// dependencies never reach the fetcher: there is no remote to fetch.
func TestPrefetchDependencies_SkipsLocalDependencies(t *testing.T) {
	deps := []domain.Dependency{
		domain.ParseDependency("./local-lib", "^1.0.0"),
		domain.ParseDependency("example.com/test/dep", "^1.0.0"),
	}
	gitClient := &concurrentFakeGitClient{tags: []string{"v1.0.0"}}
	ic := newPrefetchTestContext(t, gitClient)

	if err := ic.prefetchDependencies(deps); err != nil {
		t.Fatalf("prefetchDependencies() error = %v", err)
	}

	gitClient.mu.Lock()
	calls := gitClient.calls
	gitClient.mu.Unlock()
	if calls != 1 {
		t.Errorf("expected 1 fetch (local dependency skipped), got %d", calls)
	}
}

// TestPrefetchDependencies_SkipsVisitedDependencies proves the prefetch does
// not re-check a dependency already processed in this run: a shared transitive
// dependency is declared by several parent modules, and the filter of each
// later ensureModules call must not pay the fast-path check again for it.
func TestPrefetchDependencies_SkipsVisitedDependencies(t *testing.T) {
	visited := domain.ParseDependency("example.com/test/dep-visited", "^1.0.0")
	remote := domain.ParseDependency("example.com/test/dep-remote", "^1.0.0")
	gitClient := &concurrentFakeGitClient{
		failOn:  visited.Repository,
		failErr: errors.New("must not fetch an already-processed dependency"),
		tags:    []string{"v1.0.0"},
	}
	ic := newPrefetchTestContext(t, gitClient)
	ic.visited[visited.Name()] = true

	if err := ic.prefetchDependencies([]domain.Dependency{visited, remote}); err != nil {
		t.Fatalf("prefetchDependencies() error = %v", err)
	}

	gitClient.mu.Lock()
	calls := gitClient.calls
	gitClient.mu.Unlock()
	if calls != 1 {
		t.Errorf("expected 1 fetch (the remote dependency only), got %d", calls)
	}
}

// TestEnsureSingleModule_ReusesPrefetchVerdict proves the sequential loop
// reuses the verdict the prefetch filter computed instead of evaluating the
// fast path a second time: the worktree is dirtied after the prefetch, so a
// fresh check would fail and fetch — reaching the fetcher here proves the
// loop re-evaluated. Within a real run the worktree cannot change between
// the filter and the loop for the same dependency (the fetch only touches
// the cache, and an install only touches its own module), so the dirtied
// file below only exists to prove the memoized verdict is consulted.
func TestEnsureSingleModule_ReusesPrefetchVerdict(t *testing.T) {
	f := newUpToDateFixture(t)
	ctx := f.newContext("v1.0.0", true)
	gitClient := &concurrentFakeGitClient{
		failOn:  f.dep.Repository,
		failErr: errors.New("must not fetch: the prefetch verdict is cached"),
		tags:    []string{"v1.0.0"},
	}
	ctx.depManager = NewDependencyManager(
		env.GlobalConfiguration(),
		gitClient,
		NewDependencyCache(),
		cache.NewCacheService(newCountingFileSystem()),
	)
	if err := ctx.prefetchDependencies([]domain.Dependency{f.dep}); err != nil {
		t.Fatalf("prefetchDependencies() error = %v", err)
	}
	writeWorktreeFile(t, f.wt, "unit.pas", "unit one;\n// tampered\n")
	pkg := &domain.Package{Dependencies: map[string]string{}}
	if err := ctx.ensureSingleModule(pkg, f.dep); err != nil {
		t.Fatalf("ensureSingleModule() error = %v", err)
	}
	if ctx.skipped != 1 {
		t.Errorf("expected 1 skipped dependency, got %d", ctx.skipped)
	}
}

// TestPrefetchDependencies_SkipsUpToDateDependencies proves the prefetch
// does not fetch dependencies the locked-install fast path would skip: a
// repeat install must not pay any remote fetch for modules already checked
// out at the locked tag.
func TestPrefetchDependencies_SkipsUpToDateDependencies(t *testing.T) {
	f := newUpToDateFixture(t)
	ctx := f.newContext("v1.0.0", true)
	gitClient := &concurrentFakeGitClient{
		failOn:  f.dep.Repository,
		failErr: errors.New("must not fetch an up-to-date dependency"),
		tags:    []string{"v1.0.0"},
	}
	ctx.depManager = NewDependencyManager(
		env.GlobalConfiguration(),
		gitClient,
		NewDependencyCache(),
		cache.NewCacheService(newCountingFileSystem()),
	)
	remote := domain.ParseDependency("example.com/test/dep-remote", "^1.0.0")
	if err := ctx.prefetchDependencies([]domain.Dependency{f.dep, remote}); err != nil {
		t.Fatalf("prefetchDependencies() error = %v", err)
	}
	gitClient.mu.Lock()
	calls := gitClient.calls
	gitClient.mu.Unlock()
	if calls != 1 {
		t.Errorf("expected 1 fetch (the remote dependency only), got %d", calls)
	}
}
