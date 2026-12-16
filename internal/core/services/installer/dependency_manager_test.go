//nolint:testpackage // Testing internal implementation details
package installer

import (
	"errors"
	"io"
	"os"
	"sync"
	"testing"

	goGit "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/hashload/boss/internal/core/domain"
	"github.com/hashload/boss/internal/core/ports"
	"github.com/hashload/boss/internal/core/services/cache"
	"github.com/hashload/boss/internal/infra"
	"github.com/hashload/boss/pkg/env"
)

// fakeGitClient records how often the manager asks git to do work.
type fakeGitClient struct {
	cloneCalls  int
	updateCalls int
	tags        []string
}

func (f *fakeGitClient) CloneCache(_ domain.Dependency) (*goGit.Repository, error) {
	f.cloneCalls++
	return &goGit.Repository{}, nil
}

func (f *fakeGitClient) UpdateCache(_ domain.Dependency) (*goGit.Repository, error) {
	f.updateCalls++
	return &goGit.Repository{}, nil
}

func (f *fakeGitClient) GetRepository(_ domain.Dependency) *goGit.Repository {
	return &goGit.Repository{}
}

func (f *fakeGitClient) GetVersions(_ *goGit.Repository, _ domain.Dependency) []*plumbing.Reference {
	return nil
}

func (f *fakeGitClient) GetByTag(_ *goGit.Repository, _ string) *plumbing.Reference {
	return nil
}

func (f *fakeGitClient) GetMain(_ *goGit.Repository) (ports.Branch, error) {
	return nil, errors.New("no main branch")
}

func (f *fakeGitClient) GetTagsShortName(_ *goGit.Repository) []string {
	return f.tags
}

// countingFileSystem counts WriteFile calls on top of an in-memory store.
// It is safe for concurrent use: the parallel prefetch shares one cache
// service, so reads and writes can overlap.
type countingFileSystem struct {
	mu         sync.Mutex
	files      map[string][]byte
	writeCalls int
}

func newCountingFileSystem() *countingFileSystem {
	return &countingFileSystem{files: make(map[string][]byte)}
}

func (m *countingFileSystem) ReadFile(name string) ([]byte, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if data, ok := m.files[name]; ok {
		return data, nil
	}
	return nil, errors.New("file not found")
}

func (m *countingFileSystem) WriteFile(name string, data []byte, _ os.FileMode) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.files[name] = data
	m.writeCalls++
	return nil
}

func (m *countingFileSystem) MkdirAll(_ string, _ os.FileMode) error { return nil }

func (m *countingFileSystem) Stat(_ string) (os.FileInfo, error) {
	return nil, errors.New("not found")
}

func (m *countingFileSystem) Remove(_ string) error    { return nil }
func (m *countingFileSystem) RemoveAll(_ string) error { return nil }
func (m *countingFileSystem) Rename(_, _ string) error { return nil }

func (m *countingFileSystem) Open(_ string) (io.ReadCloser, error) {
	return nil, errors.New("not implemented")
}

func (m *countingFileSystem) Create(_ string) (io.WriteCloser, error) {
	return nil, errors.New("not implemented")
}

func (m *countingFileSystem) Exists(name string) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	_, ok := m.files[name]
	return ok
}

func (m *countingFileSystem) IsDir(_ string) bool { return false }

func (m *countingFileSystem) ReadDir(_ string) ([]infra.DirEntry, error) {
	return nil, nil
}

var (
	//nolint:staticcheck // The fake must implement the deprecated interface: NewDependencyManager takes it.
	_ ports.GitClient  = (*fakeGitClient)(nil)
	_ infra.FileSystem = (*countingFileSystem)(nil)
)

// TestDependencyManager_SingleManagerReused proves that one manager serving
// several dependencies only fetches each dependency once: the second call
// for the same dependency is a no-op via the shared in-memory cache. Before
// the manager was shared, every call built a new manager (and a new empty
// cache) and fetched again.
func TestDependencyManager_SingleManagerReused(t *testing.T) {
	dep := domain.ParseDependency("example.com/test/dep", "^1.0.0")
	gitClient := &fakeGitClient{tags: []string{"v1.0.0"}}
	manager := NewDependencyManager(
		env.GlobalConfiguration(),
		gitClient,
		NewDependencyCache(),
		cache.NewCacheService(newCountingFileSystem()),
	)

	if manager.WasUpdated(dep) {
		t.Error("WasUpdated() should be false before any fetch")
	}

	// First call fetches (a fresh clone, because the real cache dir has no
	// entry for this dependency) and marks the dependency updated.
	if err := manager.GetDependencyWithProgress(dep, nil); err != nil {
		t.Fatalf("GetDependencyWithProgress() error = %v", err)
	}
	if !manager.WasUpdated(dep) {
		t.Error("WasUpdated() should be true after the first fetch")
	}
	totalCalls := gitClient.cloneCalls + gitClient.updateCalls
	if totalCalls != 1 {
		t.Errorf("expected exactly 1 git call on first fetch, got %d", totalCalls)
	}

	// Second call for the same dependency must not touch git at all.
	if err := manager.GetDependencyWithProgress(dep, nil); err != nil {
		t.Fatalf("GetDependencyWithProgress() second call error = %v", err)
	}
	totalCalls = gitClient.cloneCalls + gitClient.updateCalls
	if totalCalls != 1 {
		t.Errorf("expected still 1 git call after second fetch, got %d", totalCalls)
	}
}

// TestDependencyManager_SaveRepositoryDetailsSkippedWhenUnchanged proves the
// repo-info cache file is only rewritten when the tag list actually changed.
func TestDependencyManager_SaveRepositoryDetailsSkippedWhenUnchanged(t *testing.T) {
	dep := domain.ParseDependency("example.com/test/dep", "^1.0.0")
	fs := newCountingFileSystem()
	manager := NewDependencyManager(
		env.GlobalConfiguration(),
		&fakeGitClient{},
		NewDependencyCache(),
		cache.NewCacheService(fs),
	)

	versions := []string{"v1.0.0", "v1.1.0"}
	if err := manager.saveRepositoryDetailsIfChanged(dep, versions); err != nil {
		t.Fatalf("saveRepositoryDetailsIfChanged() error = %v", err)
	}
	if fs.writeCalls != 1 {
		t.Fatalf("expected 1 write for the first save, got %d", fs.writeCalls)
	}

	// Same versions again: no rewrite.
	if err := manager.saveRepositoryDetailsIfChanged(dep, versions); err != nil {
		t.Fatalf("saveRepositoryDetailsIfChanged() error = %v", err)
	}
	if fs.writeCalls != 1 {
		t.Errorf("expected no rewrite for unchanged versions, got %d writes", fs.writeCalls)
	}

	// New tag published: the cache must be rewritten.
	if err := manager.saveRepositoryDetailsIfChanged(dep, []string{"v1.0.0", "v1.1.0", "v1.2.0"}); err != nil {
		t.Fatalf("saveRepositoryDetailsIfChanged() error = %v", err)
	}
	if fs.writeCalls != 2 {
		t.Errorf("expected a rewrite for changed versions, got %d writes", fs.writeCalls)
	}
}
