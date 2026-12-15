package env_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/hashload/boss/pkg/env"
)

// TestGetUser_QuickWins_DecryptFailure covers the error branch of GetUser:
// a stored value that is not valid ciphertext is reported as unset instead
// of crashing. GetPassword/GetPassPhrase take the same branch through
// msg.Die, so those are covered by the subprocess tests in
// env_diepaths_quickwins_test.go.
func TestGetUser_QuickWins_DecryptFailure(t *testing.T) {
	auth := &env.Auth{User: "!!!not-base64!!!"}
	if got := auth.GetUser(); got != "" {
		t.Errorf("GetUser() with undecryptable stored value = %q, want %q", got, "")
	}
}

// TestResolveAlias_QuickWins_NilReceiver covers the nil guard of
// ResolveAlias: a nil configuration and a configuration without an alias
// map both report the alias as missing.
func TestResolveAlias_QuickWins_NilReceiver(t *testing.T) {
	var nilConfig *env.Configuration
	if url, ok := nilConfig.ResolveAlias("example"); ok || url != "" {
		t.Errorf("ResolveAlias() on nil configuration = (%q, %v), want (%q, false)", url, ok, "")
	}

	emptyConfig := &env.Configuration{}
	if url, ok := emptyConfig.ResolveAlias("example"); ok || url != "" {
		t.Errorf("ResolveAlias() without an alias map = (%q, %v), want (%q, false)", url, ok, "")
	}
}

// TestGetGitShallow_QuickWins_EnvValues covers the BOSS_GIT_SHALLOW
// handling of GetGitShallow: "true" and "1" enable shallow clones, any
// other value falls back to the global configuration.
func TestGetGitShallow_QuickWins_EnvValues(t *testing.T) {
	global := env.GlobalConfiguration().GitShallow

	for _, tc := range []struct {
		value string
		want  bool
	}{
		{"true", true},
		{"1", true},
		{"false", global},
		{"0", global},
		{"yes", global},
	} {
		t.Run("BOSS_GIT_SHALLOW="+tc.value, func(t *testing.T) {
			t.Setenv("BOSS_GIT_SHALLOW", tc.value)
			if got := env.GetGitShallow(); got != tc.want {
				t.Errorf("GetGitShallow() = %v, want %v", got, tc.want)
			}
		})
	}

	t.Run("BOSS_GIT_SHALLOW unset", func(t *testing.T) {
		t.Setenv("BOSS_GIT_SHALLOW", "")
		if got := env.GetGitShallow(); got != global {
			t.Errorf("GetGitShallow() = %v, want the global configuration value %v", got, global)
		}
	})
}

// TestGetDcc32Dir_QuickWins_ConfiguredDelphiPath covers the branch of
// GetDcc32Dir that returns the configured Delphi path without probing the
// system. The configured path is restored afterwards; only in-memory
// global state is touched, nothing is written to disk.
func TestGetDcc32Dir_QuickWins_ConfiguredDelphiPath(t *testing.T) {
	config := env.GlobalConfiguration()
	original := config.DelphiPath
	defer func() { config.DelphiPath = original }()

	configured := filepath.Join(t.TempDir(), "delphi", "bin")
	config.DelphiPath = configured

	if got := env.GetDcc32Dir(); got != configured {
		t.Errorf("GetDcc32Dir() = %q, want the configured Delphi path %q", got, configured)
	}
}

// TestGetCurrentDir_QuickWins_DeletedWorkingDirectory covers the error
// branch of getwd: when the current directory has been deleted, os.Getwd
// fails and GetCurrentDir returns an empty string instead of crashing.
func TestGetCurrentDir_QuickWins_DeletedWorkingDirectory(t *testing.T) {
	originalGlobal := env.GetGlobal()
	defer env.SetGlobal(originalGlobal)
	env.SetGlobal(false)

	dir := t.TempDir()
	t.Chdir(dir)

	if err := os.RemoveAll(dir); err != nil {
		t.Fatalf("os.RemoveAll(%q) error = %v", dir, err)
	}

	if got := env.GetCurrentDir(); got != "" {
		t.Errorf("GetCurrentDir() with a deleted working directory = %q, want %q", got, "")
	}
}
