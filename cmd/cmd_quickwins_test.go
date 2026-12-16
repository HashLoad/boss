package cmd_test

import (
	"os"
	"testing"

	"github.com/hashload/boss/cmd"
)

// TestExecute_QuickWins_NoArgs covers Execute with no arguments: the root
// command prints help and returns nil. os.Args is faked so the CLI sees a
// bare invocation (help/version path, minimal setup only).
//
//nolint:reassign // the test intentionally fakes os.Args and restores it
func TestExecute_QuickWins_NoArgs(t *testing.T) {
	savedArgs := os.Args
	os.Args = []string{"boss"}
	defer func() { os.Args = savedArgs }()

	if err := cmd.Execute(); err != nil {
		t.Errorf("Execute() error = %v, want nil", err)
	}
}
