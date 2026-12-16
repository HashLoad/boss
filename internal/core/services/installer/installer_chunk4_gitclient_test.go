//nolint:testpackage // Testing internal implementation details
package installer

import (
	"context"
	"net/http/cgi"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/go-git/go-git/v5/plumbing"
	"github.com/hashload/boss/internal/core/domain"
	"github.com/hashload/boss/pkg/env"
)

// chunk4RemoteFixture is a git repository served over local HTTP (smart
// protocol) for DefaultGitClient tests. It mirrors the chunk-2 git fixture:
// a main branch, a v1.0.0 tag on the first commit, and a second commit on
// top. Its boss.json declares mainsrc "src/".
type chunk4RemoteFixture struct {
	root    string
	server  *httptest.Server
	dep     domain.Dependency
	commit1 string
	commit2 string
}

func chunk4RunGit(t *testing.T, dir string, args ...string) string {
	t.Helper()
	// -c flags first: never depend on the machine's gitconfig (a global
	// commit.gpgsign=true or a missing identity would break the setup).
	fullArgs := append([]string{
		"-c", "user.name=test",
		"-c", "user.email=test@example.com",
		"-c", "commit.gpgsign=false",
		"-c", "init.defaultBranch=main",
	}, args...)
	cmd := exec.Command("git", fullArgs...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GIT_CONFIG_NOSYSTEM=1")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v failed: %v\n%s", args, err, out)
	}
	return string(out)
}

func chunk4WriteTestFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0644); err != nil {
		t.Fatal(err)
	}
}

func chunk4SetupRemote(t *testing.T) *chunk4RemoteFixture {
	t.Helper()
	root := t.TempDir()
	chunk4RunGit(t, root, "init", "--bare", "-b", "main", "remote.git")
	work := filepath.Join(root, "work")
	chunk4RunGit(t, root, "clone", "remote.git", "work")
	chunk4WriteTestFile(t, filepath.Join(work, "boss.json"),
		`{"name": "remote", "version": "1.0.0", "mainsrc": "src/"}`+"\n")
	chunk4WriteTestFile(t, filepath.Join(work, "src", "unit.pas"), "unit Unit;\n")
	chunk4WriteTestFile(t, filepath.Join(work, "docs", "readme.txt"), "docs\n")
	chunk4RunGit(t, work, "add", "-A")
	chunk4RunGit(t, work, "commit", "-m", "initial")
	commit1 := strings.TrimSpace(chunk4RunGit(t, work, "rev-parse", "HEAD"))
	chunk4RunGit(t, work, "tag", "v1.0.0")
	chunk4WriteTestFile(t, filepath.Join(work, "src", "unit2.pas"), "unit Unit2;\n")
	chunk4RunGit(t, work, "add", "-A")
	chunk4RunGit(t, work, "commit", "-m", "second")
	commit2 := strings.TrimSpace(chunk4RunGit(t, work, "rev-parse", "HEAD"))
	chunk4RunGit(t, work, "push", "origin", "main", "--tags")

	execPath, err := exec.Command("git", "--exec-path").Output()
	if err != nil {
		t.Fatalf("git --exec-path failed: %v", err)
	}
	backend := filepath.Join(strings.TrimSpace(string(execPath)), "git-http-backend")
	server := httptest.NewServer(&cgi.Handler{
		Path: backend,
		Env:  []string{"GIT_PROJECT_ROOT=" + root, "GIT_HTTP_EXPORT_ALL=1"},
	})
	t.Cleanup(server.Close)
	dep := domain.ParseDependency(server.URL+"/remote.git", "1.0.0")
	return &chunk4RemoteFixture{root: root, server: server, dep: dep, commit1: commit1, commit2: commit2}
}

// pushCommit adds a new commit to the fixture's work clone and pushes it,
// returning the new commit hash.
func (f *chunk4RemoteFixture) pushCommit(t *testing.T) string {
	t.Helper()
	work := filepath.Join(f.root, "work")
	chunk4WriteTestFile(t, filepath.Join(work, "src", "unit3.pas"), "unit Unit3;\n")
	chunk4RunGit(t, work, "add", "-A")
	chunk4RunGit(t, work, "commit", "-m", "third")
	hash := strings.TrimSpace(chunk4RunGit(t, work, "rev-parse", "HEAD"))
	chunk4RunGit(t, work, "push", "origin", "main")
	return hash
}

// pushTag tags the current HEAD of the fixture's work clone and pushes it.
func (f *chunk4RemoteFixture) pushTag(t *testing.T, tag string) {
	t.Helper()
	work := filepath.Join(f.root, "work")
	chunk4RunGit(t, work, "tag", tag)
	chunk4RunGit(t, work, "push", "origin", tag)
}

// The cache directory is created up front: the git clone fails when the
// cache parent does not exist.
func chunk4TestEnv(t *testing.T) string {
	t.Helper()
	home := t.TempDir()
	t.Setenv("BOSS_HOME", home)
	if err := os.MkdirAll(filepath.Join(home, "cache"), 0755); err != nil {
		t.Fatal(err)
	}
	workDir := t.TempDir()
	t.Chdir(workDir)
	return home
}

func TestDefaultGitClient_EmbeddedCloneAndQueries(t *testing.T) {
	home := chunk4TestEnv(t)
	fx := chunk4SetupRemote(t)
	config := &env.Configuration{GitEmbedded: true}
	client := NewDefaultGitClient(config)

	repo, err := client.CloneCache(fx.dep)
	if err != nil {
		t.Fatalf("CloneCache() error = %v", err)
	}
	if repo == nil {
		t.Fatal("CloneCache() returned nil repository")
	}
	head, err := repo.Head()
	if err != nil {
		t.Fatalf("Head() error = %v", err)
	}
	if head.Hash().String() != fx.commit2 {
		t.Errorf("HEAD = %s, want %s", head.Hash(), fx.commit2)
	}
	if _, statErr := os.Stat(filepath.Join(home, "cache", fx.dep.HashName())); statErr != nil {
		t.Errorf("cache dir missing: %v", statErr)
	}

	if got := client.GetRepository(fx.dep); got == nil {
		t.Error("GetRepository() returned nil after clone")
	}

	versions := client.GetVersions(repo, fx.dep)
	found := false
	for _, ref := range versions {
		if ref.Name().Short() == "v1.0.0" {
			found = true
		}
	}
	if !found {
		t.Errorf("GetVersions() = %v, want it to contain v1.0.0", versions)
	}

	if got := client.GetByTag(repo, "v1.0.0"); got == nil {
		t.Error("GetByTag(v1.0.0) = nil, want the tag reference")
	}
	if got := client.GetByTag(repo, "no-such-tag"); got != nil {
		t.Errorf("GetByTag(no-such-tag) = %v, want nil", got.Name())
	}

	main, err := client.GetMain(repo)
	if err != nil {
		t.Fatalf("GetMain() error = %v", err)
	}
	if main.Name() != "main" {
		t.Errorf("GetMain().Name() = %q, want %q", main.Name(), "main")
	}
	if main.Remote() != "origin" {
		t.Errorf("GetMain().Remote() = %q, want %q", main.Remote(), "origin")
	}

	tags := client.GetTagsShortName(repo)
	found = false
	for _, tag := range tags {
		if tag == "v1.0.0" {
			found = true
		}
	}
	if !found {
		t.Errorf("GetTagsShortName() = %v, want it to contain v1.0.0", tags)
	}
}

func TestDefaultGitClient_EmbeddedUpdateCache(t *testing.T) {
	chunk4TestEnv(t)
	fx := chunk4SetupRemote(t)
	config := &env.Configuration{GitEmbedded: true}
	client := NewDefaultGitClient(config)

	if _, err := client.CloneCache(fx.dep); err != nil {
		t.Fatalf("CloneCache() error = %v", err)
	}

	// A new commit on the remote: UpdateCache fetches it. The fetch updates
	// the remote-tracking ref; the local branch only moves on checkout.
	commit3 := fx.pushCommit(t)
	fx.pushTag(t, "v1.1.0")
	updated, err := client.UpdateCache(fx.dep)
	if err != nil {
		t.Fatalf("UpdateCache() error = %v", err)
	}
	if updated == nil {
		t.Fatal("UpdateCache() returned nil repository")
	}
	remote, err := updated.Reference(plumbing.NewRemoteReferenceName("origin", "main"), true)
	if err != nil {
		t.Fatalf("origin/main reference error = %v", err)
	}
	if remote.Hash().String() != commit3 {
		t.Errorf("origin/main = %s, want %s", remote.Hash(), commit3)
	}
	if got := client.GetByTag(updated, "v1.1.0"); got == nil {
		t.Error("tag v1.1.0 not present after UpdateCache")
	}
}

func TestDefaultGitClient_CloneCache_Unreachable(t *testing.T) {
	chunk4TestEnv(t)
	client := NewDefaultGitClient(&env.Configuration{GitEmbedded: true})
	dep := domain.ParseDependency("http://127.0.0.1:1/dead.git", "1.0.0")

	repo, err := client.CloneCache(dep)
	if err == nil {
		t.Error("CloneCache() with unreachable URL should return error")
	}
	if repo != nil {
		t.Error("CloneCache() should return nil repository on error")
	}
}

func TestDefaultGitClient_CloneCacheWithContext_Cancelled(t *testing.T) {
	chunk4TestEnv(t)
	fx := chunk4SetupRemote(t)
	client := NewDefaultGitClient(&env.Configuration{GitEmbedded: true})

	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	repo, err := client.CloneCacheWithContext(ctx, fx.dep)
	if err == nil {
		t.Error("CloneCacheWithContext() with cancelled context should return error")
	}
	if repo != nil {
		t.Error("CloneCacheWithContext() should return nil repository on cancellation")
	}
}

func TestDefaultGitClient_CloneCacheWithContext_OK(t *testing.T) {
	chunk4TestEnv(t)
	fx := chunk4SetupRemote(t)
	client := NewDefaultGitClient(&env.Configuration{GitEmbedded: true})

	repo, err := client.CloneCacheWithContext(context.Background(), fx.dep)
	if err != nil {
		t.Fatalf("CloneCacheWithContext() error = %v", err)
	}
	if repo == nil {
		t.Fatal("CloneCacheWithContext() returned nil repository")
	}
}

func TestDefaultGitClient_UpdateCacheWithContext_Cancelled(t *testing.T) {
	chunk4TestEnv(t)
	fx := chunk4SetupRemote(t)
	client := NewDefaultGitClient(&env.Configuration{GitEmbedded: true})

	if _, err := client.CloneCache(fx.dep); err != nil {
		t.Fatalf("CloneCache() error = %v", err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	repo, err := client.UpdateCacheWithContext(ctx, fx.dep)
	if err == nil {
		t.Error("UpdateCacheWithContext() with cancelled context should return error")
	}
	if repo != nil {
		t.Error("UpdateCacheWithContext() should return nil repository on cancellation")
	}
}

func TestDefaultGitClient_UpdateCacheWithContext_OK(t *testing.T) {
	chunk4TestEnv(t)
	fx := chunk4SetupRemote(t)
	client := NewDefaultGitClient(&env.Configuration{GitEmbedded: true})

	if _, err := client.CloneCache(fx.dep); err != nil {
		t.Fatalf("CloneCache() error = %v", err)
	}
	commit3 := fx.pushCommit(t)
	fx.pushTag(t, "v1.1.0")

	updated, err := client.UpdateCacheWithContext(context.Background(), fx.dep)
	if err != nil {
		t.Fatalf("UpdateCacheWithContext() error = %v", err)
	}
	if updated == nil {
		t.Fatal("UpdateCacheWithContext() returned nil repository")
	}
	remote, err := updated.Reference(plumbing.NewRemoteReferenceName("origin", "main"), true)
	if err != nil {
		t.Fatalf("origin/main reference error = %v", err)
	}
	if remote.Hash().String() != commit3 {
		t.Errorf("origin/main = %s, want %s", remote.Hash(), commit3)
	}
	if got := client.GetByTag(updated, "v1.1.0"); got == nil {
		t.Error("tag v1.1.0 not present after UpdateCacheWithContext")
	}
}

// TestDefaultGitClient_GetVersions_EmptyRepo verifies GetVersions on a
// repository without tags still returns the local branches.
func TestDefaultGitClient_GetVersions_EmptyRepo(t *testing.T) {
	chunk4TestEnv(t)
	repo := newTestRepoWithTags(t)
	client := NewDefaultGitClient(&env.Configuration{GitEmbedded: true})

	versions := client.GetVersions(repo, domain.ParseDependency("example.com/empty/dep", "^1.0.0"))
	if len(versions) == 0 {
		t.Error("GetVersions() on a tagless repo should still list its branches")
	}
}
