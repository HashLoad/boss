//nolint:testpackage // Testing internal functions
package config

import (
	"os"
	"strings"
	"testing"
	"time"
)

// TestRemoveCacheWithConfirmation_NoTTY proves `boss config cache rm` does
// not hang when stdin is not a terminal: it must return a clear error
// promptly instead of waiting for a key press that never comes. Before the
// fix, pterm's keyboard listener spun on empty reads without a TTY and the
// call never returned (verified under setsid with stdin closed). The call
// runs in a goroutine with a timeout so a regression fails the test instead
// of hanging the suite.
func TestRemoveCacheWithConfirmation_NoTTY(t *testing.T) {
	// GetModulesDir is modules/ under the working directory: point it at an
	// empty temp dir so the walk/count reads nothing real.
	t.Chdir(t.TempDir())

	// Replace stdin with a pipe: definitely not a terminal.
	oldStdin := os.Stdin
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatalf("os.Pipe: %v", err)
	}
	defer func() {
		//nolint:reassign // the swap is scoped to the test and restored by defer.
		os.Stdin = oldStdin
		r.Close()
		w.Close()
	}()
	//nolint:reassign // the swap is scoped to the test and restored by defer.
	os.Stdin = r

	done := make(chan error, 1)
	go func() {
		done <- removeCacheWithConfirmation()
	}()

	select {
	case err := <-done:
		if err == nil {
			t.Fatal("removeCacheWithConfirmation() with stdin not a terminal should return an error, got nil")
		}
		if !strings.Contains(strings.ToLower(err.Error()), "terminal") {
			t.Errorf("removeCacheWithConfirmation() error = %q, want it to mention the missing terminal", err.Error())
		}
	case <-time.After(5 * time.Second):
		t.Fatal("removeCacheWithConfirmation() did not return within 5s without a TTY (hang)")
	}
}
