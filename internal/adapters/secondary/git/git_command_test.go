//nolint:testpackage // Testing internal functions
package gitadapter

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	git2 "github.com/go-git/go-git/v5"
	gitConfig "github.com/go-git/go-git/v5/config"
	"github.com/hashload/boss/internal/core/domain"
)

func TestGitCommand(t *testing.T) {
	cmd := gitCommand("status", "--porcelain")
	if cmd == nil {
		t.Fatal("gitCommand() returned nil")
	}
	if !strings.HasSuffix(cmd.Path, "git") {
		t.Fatalf("gitCommand().Path = %q, want it to end with git", cmd.Path)
	}
	// On Linux no Windows-only flags are prepended.
	want := []string{"git", "status", "--porcelain"}
	if len(cmd.Args) != len(want) {
		t.Fatalf("gitCommand().Args = %v, want %v", cmd.Args, want)
	}
	for i, arg := range want {
		if cmd.Args[i] != arg {
			t.Fatalf("gitCommand().Args = %v, want %v", cmd.Args, want)
		}
	}
}

func TestWriteDotGitFile(t *testing.T) {
	home := t.TempDir()
	t.Setenv("BOSS_HOME", home)
	workDir := t.TempDir()
	t.Chdir(workDir)
	dep := domain.ParseDependency("github.com/hashload/horse", "1.0.0")
	moduleDir := filepath.Join(workDir, "modules", "horse")
	if err := os.MkdirAll(moduleDir, 0755); err != nil {
		t.Fatal(err)
	}

	writeDotGitFile(dep)

	data, err := os.ReadFile(filepath.Join(moduleDir, ".git"))
	if err != nil {
		t.Fatalf(".git file not written: %v", err)
	}
	want := "gitdir: " + filepath.Join(home, "cache", dep.HashName()) + "\n"
	if string(data) != want {
		t.Fatalf(".git content = %q, want %q", string(data), want)
	}
}

func TestRemoteURL_FallsBackToDependencyURL(t *testing.T) {
	dep := domain.ParseDependency("github.com/hashload/horse", "1.0.0")
	if got := remoteURL(nil, dep); got != "https://github.com/hashload/horse" {
		t.Fatalf("remoteURL(nil, dep) = %q, want the dependency URL", got)
	}
}

func TestRemoteURL_UsesConfiguredRemote(t *testing.T) {
	dir := t.TempDir()
	repo, err := git2.PlainInit(dir, false)
	if err != nil {
		t.Fatalf("PlainInit() error: %v", err)
	}
	if _, err := repo.CreateRemote(&gitConfig.RemoteConfig{
		Name: git2.DefaultRemoteName,
		URLs: []string{"https://example.com/foo.git"},
	}); err != nil {
		t.Fatalf("CreateRemote() error: %v", err)
	}
	dep := domain.ParseDependency("github.com/hashload/horse", "1.0.0")
	if got := remoteURL(repo, dep); got != "https://example.com/foo.git" {
		t.Fatalf("remoteURL(repo, dep) = %q, want the configured remote URL", got)
	}
}
