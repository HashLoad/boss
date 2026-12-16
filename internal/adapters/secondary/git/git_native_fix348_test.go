//nolint:testpackage // Testing internal functions
package gitadapter

import (
	"strings"
	"testing"
)

// TestCheckHasGitClient_GitOnPath verifies the check passes on Linux when
// git is installed and on PATH. Before #348 the check ran `where git`, a
// Windows-only command, so it always failed on Linux even with git present.
func TestCheckHasGitClient_GitOnPath(t *testing.T) {
	if err := checkHasGitClient(); err != nil {
		t.Fatalf("checkHasGitClient() with git on PATH returned error: %v", err)
	}
}

// TestCheckHasGitClient_GitAbsentFromPath verifies the check returns a
// descriptive error instead of terminating the process when git is not on
// PATH. Before #348 the check called msg.Die (os.Exit), killing the whole
// process — if this test runs against the unfixed code, the test binary
// exits instead of reporting a failure.
func TestCheckHasGitClient_GitAbsentFromPath(t *testing.T) {
	t.Setenv("PATH", t.TempDir())

	err := checkHasGitClient()
	if err == nil {
		t.Fatal("checkHasGitClient() with git absent from PATH returned nil, want an error")
	}
	if !strings.Contains(err.Error(), "git") {
		t.Fatalf("checkHasGitClient() error = %q, want it to mention git", err.Error())
	}
}
