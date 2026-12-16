//nolint:testpackage // Testing internal implementation details
package installer

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"
)

// Tests for issue #363: the os.IsNotExist branch in InstallModules was dead
// because pkgmanager.LoadPackage (via LoadCurrent) returns an empty package
// with a nil error when boss.json does not exist, so the call proceeded with
// an empty package instead of dying with "'boss.json' not exists". Same
// pattern as #359 (printDependencies, updateWithSelect, uninstallWithSelect).
//
// The scenario below exercises the msg.Die path, which cannot run
// in-process: it would kill the test binary. It runs in a child copy of the
// test binary (chunk-6/chunk-8 pattern): the parent spawns os.Args[0] with
// -test.run ^TestInstallerFix363Child$ and a BOSS_FIX363_SCENARIO
// environment variable, then asserts the exit code and the message on the
// combined output.

// TestInstallerFix363Child is the child-process dispatcher. It only runs when
// the BOSS_FIX363_SCENARIO environment variable names a scenario.
func TestInstallerFix363Child(t *testing.T) {
	scenario := os.Getenv("BOSS_FIX363_SCENARIO")
	if scenario == "" {
		t.Skip("only runs as a child process with BOSS_FIX363_SCENARIO set")
	}

	// The scenario is expected to die (exit 1). If it returns, it did not
	// die: exit 2 so the parent can tell it apart from exit 1.
	if fn, ok := fix363ChildScenarios[scenario]; ok {
		fn(t)
		os.Exit(2)
	}
	t.Fatalf("unknown fix363 child scenario %q", scenario)
}

// fix363ChildScenarios maps each scenario that must end in msg.Die to its
// function.
//
//nolint:gochecknoglobals // test-only dispatch table, never mutated after init.
var fix363ChildScenarios = map[string]func(t *testing.T){
	"installmodules-no-boss-json": func(t *testing.T) {
		fix363ChildNoBossJSON(t)
		InstallModules(InstallOptions{})
	},
}

// fix363ChildNoBossJSON moves the child into an empty directory (no
// boss.json) with a real package service instance, so LoadPackage succeeds
// with an empty package — the exact repro of issue #363.
func fix363ChildNoBossJSON(t *testing.T) {
	t.Helper()

	dir := t.TempDir()
	t.Chdir(dir)
	installPackageManager(t)
}

// TestFix363InstallModulesNoBossJSONDies runs the scenario in a child process
// and asserts it dies with the "'boss.json' not exists" message.
func TestFix363InstallModulesNoBossJSONDies(t *testing.T) {
	home := t.TempDir()
	cwd := t.TempDir()

	ctx, cancel := context.WithTimeout(t.Context(), 60*time.Second)
	defer cancel()

	cmd := exec.CommandContext(ctx, os.Args[0],
		"-test.run", "^TestInstallerFix363Child$", "-test.v")
	cmd.Dir = cwd
	cmd.Env = append(os.Environ(),
		"BOSS_HOME="+home,
		"HOME="+home,
		"BOSS_FIX363_SCENARIO=installmodules-no-boss-json",
	)

	out, err := cmd.CombinedOutput()
	exitCode := 0
	if err != nil {
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) {
			exitCode = exitErr.ExitCode()
		} else {
			t.Fatalf("child failed to run: %v", err)
		}
	}
	if exitCode != 1 {
		t.Errorf("child exited %d, want 1; output:\n%s", exitCode, out)
		return
	}
	if !strings.Contains(string(out), "boss.json' not exists in") {
		t.Errorf("child output should contain %q, got:\n%s", "boss.json' not exists in", out)
	}
}
