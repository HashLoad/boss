//nolint:testpackage // exercises unexported command plumbing
package cli

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"
)

// Tests for issue #359: the os.IsNotExist branches in printDependencies,
// updateWithSelect and uninstallWithSelect were dead because
// pkgmanager.LoadPackage (via LoadCurrent) returns an empty package with a
// nil error when boss.json does not exist, so the commands returned normally
// instead of dying with "boss.json not exists".
//
// The scenarios below exercise the msg.Die paths, which cannot run
// in-process: they would kill the test binary. Each scenario runs in a child
// copy of the test binary (chunk-6/chunk-8 pattern): the parent spawns
// os.Args[0] with -test.run ^TestCliFix359Child$ and a BOSS_FIX359_SCENARIO
// environment variable, then asserts the exit code and the message on the
// combined output.

// TestCliFix359Child is the child-process dispatcher. It only runs when the
// BOSS_FIX359_SCENARIO environment variable names a scenario.
func TestCliFix359Child(t *testing.T) {
	scenario := os.Getenv("BOSS_FIX359_SCENARIO")
	if scenario == "" {
		t.Skip("only runs as a child process with BOSS_FIX359_SCENARIO set")
	}

	// Every scenario is expected to die (exit 1). If it returns, it did
	// not die: exit 2 so the parent can tell it apart from exit 1.
	if fn, ok := fix359ChildScenarios[scenario]; ok {
		fn(t)
		os.Exit(2)
	}
	t.Fatalf("unknown fix359 child scenario %q", scenario)
}

// fix359ChildScenarios maps each scenario that must end in msg.Die to its
// function.
//
//nolint:gochecknoglobals // test-only dispatch table, never mutated after init.
var fix359ChildScenarios = map[string]func(t *testing.T){
	"printdeps-no-boss-json": func(t *testing.T) {
		fix359ChildNoBossJSON(t)
		printDependencies(false)
	},
	"update-no-boss-json": func(t *testing.T) {
		fix359ChildNoBossJSON(t)
		updateWithSelect(false)
	},
	"uninstall-no-boss-json": func(t *testing.T) {
		fix359ChildNoBossJSON(t)
		uninstallWithSelect(false)
	},
}

// fix359ChildNoBossJSON moves the child into an empty directory (no
// boss.json) with a real package service instance, so LoadPackage succeeds
// with an empty package — the exact repro of issue #359.
func fix359ChildNoBossJSON(t *testing.T) {
	t.Helper()

	dir := t.TempDir()
	t.Chdir(dir)
	setChunk8Pkgmanager(t)
}

// TestFix359NoBossJSONDies runs every scenario in a child process and
// asserts it dies with the "boss.json not exists" message.
func TestFix359NoBossJSONDies(t *testing.T) {
	cases := []struct {
		scenario string
	}{
		{scenario: "printdeps-no-boss-json"},
		{scenario: "update-no-boss-json"},
		{scenario: "uninstall-no-boss-json"},
	}

	for _, c := range cases {
		t.Run(c.scenario, func(t *testing.T) {
			home := t.TempDir()
			cwd := t.TempDir()

			ctx, cancel := context.WithTimeout(t.Context(), 60*time.Second)
			defer cancel()

			cmd := exec.CommandContext(ctx, os.Args[0],
				"-test.run", "^TestCliFix359Child$", "-test.v")
			cmd.Dir = cwd
			cmd.Env = append(os.Environ(),
				"BOSS_HOME="+home,
				"HOME="+home,
				"BOSS_FIX359_SCENARIO="+c.scenario,
			)

			out, err := cmd.CombinedOutput()
			exitCode := 0
			if err != nil {
				var exitErr *exec.ExitError
				if errors.As(err, &exitErr) {
					exitCode = exitErr.ExitCode()
				} else {
					t.Fatalf("child %s failed to run: %v", c.scenario, err)
				}
			}
			if exitCode != 1 {
				t.Errorf("child %s exited %d, want 1; output:\n%s", c.scenario, exitCode, out)
				return
			}
			if !strings.Contains(string(out), "boss.json not exists in") {
				t.Errorf("child %s output should contain %q, got:\n%s", c.scenario, "boss.json not exists in", out)
			}
		})
	}
}
