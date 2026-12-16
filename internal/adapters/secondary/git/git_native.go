// Package gitadapter provides native Git command execution.
// This file implements Git clone/update operations using system Git commands.
package gitadapter

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"

	git2 "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/hashload/boss/internal/core/domain"
	"github.com/hashload/boss/internal/core/services/paths"
	"github.com/hashload/boss/pkg/env"
	"github.com/hashload/boss/pkg/msg"
)

// gitCommand builds a system git command. On Windows it forces core.longpaths=true
// so checkouts of repositories with paths beyond MAX_PATH (260 chars) don't fail
// with "Filename too long" when the user's git config lacks that setting.
func gitCommand(args ...string) *exec.Cmd {
	if runtime.GOOS == "windows" {
		args = append([]string{"-c", "core.longpaths=true"}, args...)
	}
	//nolint:gosec,nolintlint // Git command with controlled arguments
	return exec.CommandContext(context.Background(), "git", args...) // #nosec G204 -- Controlled git command
}

func checkHasGitClient() error {
	if _, err := exec.LookPath("git"); err != nil {
		return fmt.Errorf("git executable not found in PATH: %w", err)
	}
	return nil
}

// CloneCacheNative clones the dependency repository to the cache using the native git client.
func CloneCacheNative(dep domain.Dependency) (*git2.Repository, error) {
	msg.Info("📥 Downloading dependency %s", dep.Repository)
	if err := doClone(dep); err != nil {
		return nil, err
	}
	return GetRepository(dep), nil
}

// UpdateCacheNative updates the dependency repository in the cache using the native git client.
func UpdateCacheNative(dep domain.Dependency) (*git2.Repository, error) {
	if err := getWrapperFetch(dep); err != nil {
		return nil, err
	}
	return GetRepository(dep), nil
}

func doClone(dep domain.Dependency) error {
	if err := checkHasGitClient(); err != nil {
		return err
	}

	dirModule := paths.ModuleDir(env.GetModulesDir(), dep)
	dir := "--separate-git-dir=" + filepath.Join(env.GetCacheDir(), dep.HashName())

	err := os.RemoveAll(dirModule)
	if err != nil && !os.IsNotExist(err) {
		msg.Debug("Failed to remove module directory: %v", err)
	}
	err = os.Remove(dirModule)
	if err != nil && !os.IsNotExist(err) {
		msg.Debug("Failed to remove module file: %v", err)
	}

	args := []string{"clone", dir}

	if env.GetGitShallow() {
		msg.Debug("Using shallow clone for %s", dep.Repository)
		args = append(args, "--depth", "1", "--single-branch")
	}

	args = append(args, dep.GetURL(), dirModule)

	cmd := gitCommand(args...)

	if err = runCommand(cmd); err != nil {
		return err
	}
	if err := initSubmodulesNative(dep); err != nil {
		return err
	}

	// Keep only mainsrc (plus boss.json) in the module directory (issue #150).
	PruneToMainSrc(dep)

	_ = os.Remove(filepath.Join(dirModule, ".git"))
	return nil
}

func writeDotGitFile(dep domain.Dependency) {
	mask := fmt.Sprintf("gitdir: %s\n", filepath.Join(env.GetCacheDir(), dep.HashName()))
	path := filepath.Join(paths.ModuleDir(env.GetModulesDir(), dep), ".git")
	_ = os.WriteFile(path, []byte(mask), 0600)
}

func getWrapperFetch(dep domain.Dependency) error {
	if err := checkHasGitClient(); err != nil {
		return err
	}

	dirModule := paths.ModuleDir(env.GetModulesDir(), dep)

	if _, err := os.Stat(dirModule); os.IsNotExist(err) {
		err = os.MkdirAll(dirModule, 0600)
		if err != nil {
			return fmt.Errorf("failed to create module directory: %w", err)
		}
	}

	writeDotGitFile(dep)
	cmdReset := gitCommand("reset", "--hard")
	cmdReset.Dir = dirModule
	if err := runCommand(cmdReset); err != nil {
		return err
	}

	cmd := gitCommand("fetch", "--all")
	cmd.Dir = dirModule

	if err := runCommand(cmd); err != nil {
		return err
	}

	if err := initSubmodulesNative(dep); err != nil {
		return err
	}

	// A reset --hard restores files a previous prune removed; prune again
	// so only mainsrc (plus boss.json) stays in the module (issue #150).
	PruneToMainSrc(dep)

	_ = os.Remove(filepath.Join(dirModule, ".git"))
	return nil
}

func initSubmodulesNative(dep domain.Dependency) error {
	dirModule := paths.ModuleDir(env.GetModulesDir(), dep)
	cmd := gitCommand("submodule", "update", "--init", "--recursive")
	cmd.Dir = dirModule

	if err := runCommand(cmd); err != nil {
		return err
	}
	return nil
}

// CheckoutNative switches the dependency repository to the given reference using system git.
func CheckoutNative(dep domain.Dependency, referenceName plumbing.ReferenceName) error {
	dirModule := paths.ModuleDir(env.GetModulesDir(), dep)
	writeDotGitFile(dep)
	defer func() { _ = os.Remove(filepath.Join(dirModule, ".git")) }()
	cmd := gitCommand("checkout", "-f", referenceName.Short())
	cmd.Dir = dirModule
	return runCommand(cmd)
}

// PullNative fetches and merges updates using system git.
func PullNative(dep domain.Dependency) error {
	dirModule := paths.ModuleDir(env.GetModulesDir(), dep)
	writeDotGitFile(dep)
	defer func() { _ = os.Remove(filepath.Join(dirModule, ".git")) }()
	cmd := gitCommand("pull", "--force")
	cmd.Dir = dirModule
	return runCommand(cmd)
}

func runCommand(cmd *exec.Cmd) error {
	var stdoutBuf bytes.Buffer
	var stderrBuf bytes.Buffer

	cmd.Stdout = &stdoutBuf
	cmd.Stderr = &stderrBuf
	// Stop git from discovering an enclosing repository (e.g. the user's own
	// project) when a module's .git link file is missing: a bare
	// "git checkout"/"git pull" in modules/<dep> would otherwise run against
	// the parent work tree and silently switch the user's project branch.
	cmd.Env = append(os.Environ(), "GIT_CEILING_DIRECTORIES="+env.GetModulesDir())

	if err := cmd.Start(); err != nil {
		return fmt.Errorf("failed to start command: %w", err)
	}

	if err := cmd.Wait(); err != nil {
		return fmt.Errorf("command failed: %w\nStderr: %s", err, stderrBuf.String())
	}

	if stdoutBuf.Len() > 0 {
		msg.Debug("Command stdout: %s", stdoutBuf.String())
	}
	if stderrBuf.Len() > 0 {
		msg.Debug("Command stderr: %s", stderrBuf.String())
	}

	return nil
}
