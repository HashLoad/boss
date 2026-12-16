//nolint:testpackage // Testing internal functions
package gitadapter

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/go-git/go-git/v5/plumbing"
	"github.com/hashload/boss/internal/core/domain"
	"github.com/hashload/boss/internal/core/services/paths"
	"github.com/hashload/boss/pkg/env"
)

// installWhereShim puts a `where` command on PATH that delegates to
// `which`. checkHasGitClient runs `where git`, a command that does not
// exist on Linux, so the native tests need the shim or the process would
// die in msg.Die (see issue #348).
func installWhereShim(t *testing.T) {
	t.Helper()
	dir := t.TempDir()
	shim := filepath.Join(dir, "where")
	if err := os.WriteFile(shim, []byte("#!/bin/sh\nexec which \"$@\"\n"), 0755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
}

func TestCloneCacheNative_ClonesOverHTTP(t *testing.T) {
	testEnv(t)
	installWhereShim(t)
	fx := setupRemote(t)
	config := &env.Configuration{GitEmbedded: false}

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
	// mainsrc pruning: src/ and boss.json stay, docs/ goes.
	moduleDir := paths.ModuleDir(env.GetModulesDir(), fx.dep)
	if _, err := os.Stat(filepath.Join(moduleDir, "src", "unit.pas")); err != nil {
		t.Errorf("src/unit.pas missing after clone: %v", err)
	}
	if _, err := os.Stat(filepath.Join(moduleDir, "boss.json")); err != nil {
		t.Errorf("boss.json missing after clone: %v", err)
	}
	if _, err := os.Stat(filepath.Join(moduleDir, "docs", "readme.txt")); err == nil {
		t.Error("docs/readme.txt should have been pruned by mainsrc")
	}
}

func TestCloneCacheNative_UnreachableURL(t *testing.T) {
	testEnv(t)
	installWhereShim(t)
	dep := domain.ParseDependency("http://127.0.0.1:1/dead.git", "1.0.0")
	if _, err := CloneCacheNative(dep); err == nil {
		t.Error("CloneCacheNative() should return error for unreachable remote")
	}
}

func TestUpdateCacheNative_FetchesNewCommits(t *testing.T) {
	testEnv(t)
	installWhereShim(t)
	fx := setupRemote(t)
	config := &env.Configuration{GitEmbedded: false}
	if _, err := CloneCache(config, fx.dep); err != nil {
		t.Fatalf("CloneCache() error = %v", err)
	}
	commit3 := fx.pushCommit(t)

	repo, err := UpdateCache(config, fx.dep)
	if err != nil {
		t.Fatalf("UpdateCache() error = %v", err)
	}
	if repo == nil {
		t.Fatal("UpdateCache() returned nil repository")
	}
	// The fetch updates the remote-tracking ref; the local branch is
	// only moved by an explicit checkout.
	remote, err := repo.Reference(plumbing.NewRemoteReferenceName("origin", "main"), true)
	if err != nil {
		t.Fatalf("origin/main reference error = %v", err)
	}
	if remote.Hash().String() != commit3 {
		t.Errorf("origin/main = %s, want %s", remote.Hash(), commit3)
	}
}

func TestUpdateCacheNative_FetchFailsOnMissingRepo(t *testing.T) {
	testEnv(t)
	installWhereShim(t)
	dep := domain.ParseDependency("http://127.0.0.1:1/dead.git", "1.0.0")
	// No local clone exists, so the reset inside getWrapperFetch fails.
	if _, err := UpdateCacheNative(dep); err == nil {
		t.Error("UpdateCacheNative() should return error when the reset fails")
	}
}

func TestCheckoutNative_ChecksOutTag(t *testing.T) {
	testEnv(t)
	installWhereShim(t)
	fx := setupRemote(t)
	config := &env.Configuration{GitEmbedded: false}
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

func TestPullNative_FastForwards(t *testing.T) {
	testEnv(t)
	installWhereShim(t)
	fx := setupRemote(t)
	config := &env.Configuration{GitEmbedded: false}
	if _, err := CloneCache(config, fx.dep); err != nil {
		t.Fatalf("CloneCache() error = %v", err)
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

func TestRunCommand_StartError(t *testing.T) {
	cmd := exec.CommandContext(context.Background(), "/nonexistent/git-binary-xyz", "status")
	err := runCommand(cmd)
	if err == nil {
		t.Fatal("runCommand() should return error when the command cannot start")
	}
	if !strings.Contains(err.Error(), "failed to start command") {
		t.Errorf("runCommand() error = %v, want it to mention start failure", err)
	}
}

func TestRunCommand_FailingCommand(t *testing.T) {
	dir := t.TempDir()
	runGit(t, dir, "init", "-b", "main")
	cmd := gitCommand("checkout", "-f", "nonexistent-ref-xyz")
	cmd.Dir = dir
	err := runCommand(cmd)
	if err == nil {
		t.Fatal("runCommand() should return error when git exits non-zero")
	}
	if !strings.Contains(err.Error(), "command failed") {
		t.Errorf("runCommand() error = %v, want it to mention command failure", err)
	}
}
