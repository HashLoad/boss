//nolint:testpackage // Testing internal functions
package gitadapter

import (
	"net/http/cgi"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/go-git/go-billy/v5/memfs"
	goGit "github.com/go-git/go-git/v5"
	gitConfig "github.com/go-git/go-git/v5/config"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/object"
	"github.com/go-git/go-git/v5/storage/memory"
	"github.com/hashload/boss/internal/core/domain"
	"github.com/hashload/boss/internal/core/services/paths"
	"github.com/hashload/boss/pkg/env"
)

// remoteFixture is a git repository served over local HTTP (smart protocol)
// for cache tests. The repository has a main branch, a v1.0.0 tag on the
// first commit, and a second commit on top. Its boss.json declares
// mainsrc "src/", so native clones prune everything else.
type remoteFixture struct {
	root    string
	server  *httptest.Server
	dep     domain.Dependency
	commit1 string
	commit2 string
}

func runGit(t *testing.T, dir string, args ...string) string {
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

func writeTestFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0644); err != nil {
		t.Fatal(err)
	}
}

func setupRemote(t *testing.T) *remoteFixture {
	t.Helper()
	root := t.TempDir()
	runGit(t, root, "init", "--bare", "-b", "main", "remote.git")
	work := filepath.Join(root, "work")
	runGit(t, root, "clone", "remote.git", "work")
	writeTestFile(t, filepath.Join(work, "boss.json"), `{"name": "remote", "version": "1.0.0", "mainsrc": "src/"}`+"\n")
	writeTestFile(t, filepath.Join(work, "src", "unit.pas"), "unit Unit;\n")
	writeTestFile(t, filepath.Join(work, "docs", "readme.txt"), "docs\n")
	runGit(t, work, "add", "-A")
	runGit(t, work, "commit", "-m", "initial")
	commit1 := strings.TrimSpace(runGit(t, work, "rev-parse", "HEAD"))
	runGit(t, work, "tag", "v1.0.0")
	writeTestFile(t, filepath.Join(work, "src", "unit2.pas"), "unit Unit2;\n")
	runGit(t, work, "add", "-A")
	runGit(t, work, "commit", "-m", "second")
	commit2 := strings.TrimSpace(runGit(t, work, "rev-parse", "HEAD"))
	runGit(t, work, "push", "origin", "main", "--tags")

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
	return &remoteFixture{root: root, server: server, dep: dep, commit1: commit1, commit2: commit2}
}

// pushCommit adds a new commit to the fixture's work clone and pushes it,
// returning the new commit hash.
func (f *remoteFixture) pushCommit(t *testing.T) string {
	t.Helper()
	work := filepath.Join(f.root, "work")
	writeTestFile(t, filepath.Join(work, "src", "unit3.pas"), "unit Unit3;\n")
	runGit(t, work, "add", "-A")
	runGit(t, work, "commit", "-m", "third")
	hash := strings.TrimSpace(runGit(t, work, "rev-parse", "HEAD"))
	runGit(t, work, "push", "origin", "main")
	return hash
}

// pushTag tags the current HEAD of the fixture's work clone and pushes it.
func (f *remoteFixture) pushTag(t *testing.T, tag string) {
	t.Helper()
	work := filepath.Join(f.root, "work")
	runGit(t, work, "tag", tag)
	runGit(t, work, "push", "origin", tag)
}

// testEnv prepares an isolated BOSS_HOME and working directory.
// The cache directory is created up front: native git clone with
// --separate-git-dir fails when the cache parent does not exist.
func testEnv(t *testing.T) string {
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

func refShortNames(refs []*plumbing.Reference) map[string]bool {
	shortNames := map[string]bool{}
	for _, ref := range refs {
		shortNames[ref.Name().Short()] = true
	}
	return shortNames
}

func TestCloneCacheEmbedded_ClonesOverHTTP(t *testing.T) {
	home := testEnv(t)
	fx := setupRemote(t)
	config := &env.Configuration{GitEmbedded: true}

	repo, err := CloneCache(config, fx.dep)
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
	if GetByTag(repo, "v1.0.0") == nil {
		t.Error("tag v1.0.0 not found after clone")
	}
	if _, err := os.Stat(filepath.Join(home, "cache", fx.dep.HashName())); err != nil {
		t.Errorf("cache dir missing: %v", err)
	}
	if got := GetRepository(fx.dep); got == nil {
		t.Error("GetRepository() returned nil after clone")
	}
	if got := TryGetRepository(fx.dep); got == nil {
		t.Error("TryGetRepository() returned nil after clone")
	}
}

func TestCloneCacheEmbedded_UnreachableURL(t *testing.T) {
	testEnv(t)
	config := &env.Configuration{GitEmbedded: true}
	dep := domain.ParseDependency("http://127.0.0.1:1/dead.git", "1.0.0")

	repo, err := CloneCache(config, dep)
	if err == nil {
		t.Error("CloneCache() with unreachable URL should return error")
	}
	if repo != nil {
		t.Error("CloneCache() should return nil repository on error")
	}
}

func TestCloneCacheEmbedded_ShallowClone(t *testing.T) {
	home := testEnv(t)
	t.Setenv("BOSS_GIT_SHALLOW", "true")
	fx := setupRemote(t)
	config := &env.Configuration{GitEmbedded: true}

	repo, err := CloneCache(config, fx.dep)
	if err != nil {
		t.Fatalf("CloneCache() shallow error = %v", err)
	}
	// A shallow clone records the boundary in the storage's shallow file.
	if _, statErr := os.Stat(filepath.Join(home, "cache", fx.dep.HashName(), "shallow")); statErr != nil {
		t.Errorf("shallow file missing after shallow clone: %v", statErr)
	}
	head, err := repo.Head()
	if err != nil {
		t.Fatalf("Head() error = %v", err)
	}
	if head.Hash().String() != fx.commit2 {
		t.Errorf("HEAD = %s, want %s", head.Hash(), fx.commit2)
	}
}

func TestUpdateCacheEmbedded_FetchesNewCommits(t *testing.T) {
	testEnv(t)
	fx := setupRemote(t)
	config := &env.Configuration{GitEmbedded: true}
	if _, err := CloneCache(config, fx.dep); err != nil {
		t.Fatalf("CloneCache() error = %v", err)
	}
	commit3 := fx.pushCommit(t)
	fx.pushTag(t, "v1.1.0")

	updated, err := UpdateCache(config, fx.dep)
	if err != nil {
		t.Fatalf("UpdateCache() error = %v", err)
	}
	if updated == nil {
		t.Fatal("UpdateCache() returned nil repository")
	}
	names := refShortNames(GetVersionsLocal(updated))
	if !names["v1.1.0"] {
		t.Errorf("v1.1.0 not present after UpdateCache, got %v", names)
	}
	// The fetch updates the remote-tracking ref; the local branch is
	// only moved by an explicit checkout.
	remote, err := updated.Reference(plumbing.NewRemoteReferenceName("origin", "main"), true)
	if err != nil {
		t.Fatalf("origin/main reference error = %v", err)
	}
	if remote.Hash().String() != commit3 {
		t.Errorf("origin/main = %s, want %s", remote.Hash(), commit3)
	}
}

func TestUpdateCacheEmbedded_RefreshesMissingCache(t *testing.T) {
	home := testEnv(t)
	fx := setupRemote(t)
	config := &env.Configuration{GitEmbedded: true}
	if _, err := CloneCache(config, fx.dep); err != nil {
		t.Fatalf("CloneCache() error = %v", err)
	}
	// The cache storage is gone, so Open fails and refreshCopy re-clones.
	if err := os.RemoveAll(filepath.Join(home, "cache", fx.dep.HashName())); err != nil {
		t.Fatal(err)
	}

	repo, err := UpdateCache(config, fx.dep)
	if err != nil {
		t.Fatalf("UpdateCache() with missing cache error = %v", err)
	}
	if repo == nil {
		t.Fatal("UpdateCache() returned nil repository after refresh")
	}
	if GetByTag(repo, "v1.0.0") == nil {
		t.Error("tag v1.0.0 missing after refresh clone")
	}
}

func TestCheckoutEmbedded_ChecksOutTag(t *testing.T) {
	testEnv(t)
	fx := setupRemote(t)
	config := &env.Configuration{GitEmbedded: true}
	if _, err := CloneCache(config, fx.dep); err != nil {
		t.Fatalf("CloneCache() error = %v", err)
	}
	if err := Checkout(config, fx.dep, plumbing.NewTagReferenceName("v1.0.0")); err != nil {
		t.Fatalf("Checkout(tag) error = %v", err)
	}
	repo := GetRepository(fx.dep)
	if repo == nil {
		t.Fatal("GetRepository() returned nil after checkout")
	}
	head, err := repo.Head()
	if err != nil {
		t.Fatalf("Head() error = %v", err)
	}
	if head.Hash().String() != fx.commit1 {
		t.Errorf("HEAD after checkout = %s, want %s (v1.0.0)", head.Hash(), fx.commit1)
	}
}

func TestPullEmbedded_FastForwards(t *testing.T) {
	testEnv(t)
	fx := setupRemote(t)
	config := &env.Configuration{GitEmbedded: true}
	if _, err := CloneCache(config, fx.dep); err != nil {
		t.Fatalf("CloneCache() error = %v", err)
	}
	if err := Checkout(config, fx.dep, plumbing.NewBranchReferenceName("main")); err != nil {
		t.Fatalf("Checkout(main) error = %v", err)
	}
	fx.pushCommit(t)
	if err := Pull(config, fx.dep); err != nil {
		t.Fatalf("Pull() error = %v", err)
	}
	moduleDir := paths.ModuleDir(env.GetModulesDir(), fx.dep)
	if _, err := os.Stat(filepath.Join(moduleDir, "src", "unit3.pas")); err != nil {
		t.Errorf("unit3.pas missing after Pull: %v", err)
	}
}

func TestGetVersions_ClonedRepoListsRemoteRefs(t *testing.T) {
	testEnv(t)
	fx := setupRemote(t)
	config := &env.Configuration{GitEmbedded: true}
	repo, err := CloneCache(config, fx.dep)
	if err != nil {
		t.Fatalf("CloneCache() error = %v", err)
	}
	names := refShortNames(GetVersions(config, repo, fx.dep))
	for _, want := range []string{"v1.0.0", "main"} {
		if !names[want] {
			t.Errorf("GetVersions() missing %q, got %v", want, names)
		}
	}
}

func TestGetVersions_FetchFailsFallsBackToLocal(t *testing.T) {
	repo := newTestRepoWithTags(t)
	config := &env.Configuration{GitEmbedded: true}
	dep := domain.ParseDependency("github.com/hashload/horse", "1.0.0")
	// The in-memory repo has no remote, so Fetch fails and the local
	// refs are returned instead.
	names := refShortNames(GetVersions(config, repo, dep))
	for _, want := range []string{"v1.0.0", "v1.1.0", "main"} {
		if !names[want] {
			t.Errorf("GetVersions() missing %q, got %v", want, names)
		}
	}
}

func TestGetMain_MasterFallback(t *testing.T) {
	repo, err := goGit.Init(memory.NewStorage(), memfs.New())
	if err != nil {
		t.Fatalf("Init() error = %v", err)
	}
	wt, err := repo.Worktree()
	if err != nil {
		t.Fatalf("Worktree() error = %v", err)
	}
	file, err := wt.Filesystem.Create("file.txt")
	if err != nil {
		t.Fatalf("Create() error = %v", err)
	}
	if _, err = file.Write([]byte("content")); err != nil {
		t.Fatalf("Write() error = %v", err)
	}
	if err = file.Close(); err != nil {
		t.Fatalf("Close() error = %v", err)
	}
	if _, err = wt.Add("file.txt"); err != nil {
		t.Fatalf("Add() error = %v", err)
	}
	if _, err = wt.Commit("initial", &goGit.CommitOptions{
		Author: &object.Signature{Name: "test", Email: "test@example.com", When: time.Now()},
	}); err != nil {
		t.Fatalf("Commit() error = %v", err)
	}
	// The default branch is master, but GetMain reads the branch *config*,
	// not the ref — so register master in the config (main stays absent).
	if err = repo.CreateBranch(&gitConfig.Branch{
		Name:   "master",
		Remote: "origin",
		Merge:  plumbing.NewBranchReferenceName("master"),
	}); err != nil {
		t.Fatalf("CreateBranch(master) error = %v", err)
	}
	branch, err := GetMain(repo)
	if err != nil {
		t.Fatalf("GetMain() error = %v", err)
	}
	if branch.Name != "master" {
		t.Errorf("GetMain() branch = %q, want %q", branch.Name, "master")
	}
}

func TestTryGetRepository_MissingReturnsNil(t *testing.T) {
	testEnv(t)
	dep := domain.ParseDependency("github.com/hashload/nonexistent", "1.0.0")
	if got := TryGetRepository(dep); got != nil {
		t.Error("TryGetRepository() should return nil for a missing repo")
	}
	if got := GetRepository(dep); got != nil {
		t.Error("GetRepository() should return nil for a missing repo")
	}
}
