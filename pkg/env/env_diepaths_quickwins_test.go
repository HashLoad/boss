package env_test

import (
	"bytes"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/hashload/boss/pkg/consts"
	"github.com/hashload/boss/pkg/env"
)

// The error branches of the credential and configuration code call
// msg.Die, which exits the process, so they cannot be covered by an
// in-process test. Each case below runs in a child copy of this test
// binary (BOSS_QW_ENV_CASE selects the case) and the parent asserts the
// child exits with status 1. Nothing touches the real home directory:
// every case works on temp dirs only.

// TestQuickWinsEnvDieChild is the subprocess entry point. It only does
// work when BOSS_QW_ENV_CASE is set; a normal test run skips it.
func TestQuickWinsEnvDieChild(t *testing.T) {
	tc := os.Getenv("BOSS_QW_ENV_CASE")
	if tc == "" {
		t.Skip("only runs as a subprocess with BOSS_QW_ENV_CASE set")
	}

	switch tc {
	case "get-password-decrypt-fail":
		// Stored password that is not valid ciphertext: GetPassword calls
		// msg.Die after the decrypt error.
		_ = (&env.Auth{Pass: "!!!not-base64!!!"}).GetPassword()
	case "get-passphrase-decrypt-fail":
		_ = (&env.Auth{PassPhrase: "!!!not-base64!!!"}).GetPassPhrase()
	case "getauth-ssh-missing-key":
		// SSH credential whose key file does not exist: GetAuth calls
		// msg.Die after the read error.
		config := newConfigWithAuth(t, &env.Auth{
			UseSSH: true,
			Path:   filepath.Join(t.TempDir(), "no-such-key"),
		})
		_ = config.GetAuth("github.com")
	case "getauth-ssh-bad-key":
		// Key file that is not a private key: GetAuth calls msg.Die
		// after the parse error (no passphrase stored).
		keyPath := filepath.Join(t.TempDir(), "id_ed25519")
		if err := os.WriteFile(keyPath, []byte("not a private key"), 0600); err != nil {
			t.Fatalf("Failed to write the bad key file: %v", err)
		}
		config := newConfigWithAuth(t, &env.Auth{UseSSH: true, Path: keyPath})
		_ = config.GetAuth("github.com")
	case "getauth-ssh-bad-key-passphrase":
		// Same bad key, but with a passphrase stored: GetAuth calls
		// msg.Die after ParsePrivateKeyWithPassphrase fails.
		keyPath := filepath.Join(t.TempDir(), "id_ed25519")
		if err := os.WriteFile(keyPath, []byte("not a private key"), 0600); err != nil {
			t.Fatalf("Failed to write the bad key file: %v", err)
		}
		auth := &env.Auth{UseSSH: true, Path: keyPath}
		auth.SetPassPhrase(testKeyPassphrase)
		config := newConfigWithAuth(t, auth)
		_ = config.GetAuth("github.com")
	case "save-mkdir-fail":
		// Configuration path below a regular file: MkdirAll fails and
		// SaveConfiguration calls msg.Die.
		dir := t.TempDir()
		blocker := filepath.Join(dir, "blocker")
		if err := os.WriteFile(blocker, []byte("x"), 0644); err != nil {
			t.Fatalf("Failed to write the blocker file: %v", err)
		}
		config, _ := env.LoadConfiguration(filepath.Join(blocker, "sub"))
		config.SaveConfiguration()
	case "save-create-fail":
		// The config file name already exists as a directory: os.Create
		// fails and SaveConfiguration calls msg.Die.
		dir := t.TempDir()
		config, _ := env.LoadConfiguration(dir)
		if err := os.MkdirAll(filepath.Join(dir, consts.BossConfigFile), 0755); err != nil {
			t.Fatalf("Failed to create the blocking directory: %v", err)
		}
		config.SaveConfiguration()
	default:
		t.Fatalf("unknown BOSS_QW_ENV_CASE %q", tc)
	}

	t.Fatalf("case %q: expected msg.Die to exit the process, but the call returned", tc)
}

// quickWinsCoverDirFlag returns the -test.gocoverdir flag `go test`
// passed to this test binary, if any, so a child copy of the binary
// writes its coverage counters into the same directory and `go test`
// merges them into the run's profile.
func quickWinsCoverDirFlag() string {
	for _, arg := range os.Args[1:] {
		if strings.HasPrefix(arg, "-test.gocoverdir=") {
			return arg
		}
	}
	return ""
}

// TestQuickWinsEnvDiePaths runs every msg.Die case in its own child
// process and asserts the child exits with status 1.
func TestQuickWinsEnvDiePaths(t *testing.T) {
	cases := []string{
		"get-password-decrypt-fail",
		"get-passphrase-decrypt-fail",
		"getauth-ssh-missing-key",
		"getauth-ssh-bad-key",
		"getauth-ssh-bad-key-passphrase",
		"save-mkdir-fail",
		"save-create-fail",
	}

	for _, tc := range cases {
		t.Run(tc, func(t *testing.T) {
			args := []string{"-test.run", `^TestQuickWinsEnvDieChild$`, "-test.count=1"}
			if flag := quickWinsCoverDirFlag(); flag != "" {
				args = append(args, flag)
			}
			cmd := exec.Command(os.Args[0], args...)
			cmd.Env = append(os.Environ(), "BOSS_QW_ENV_CASE="+tc)
			var out bytes.Buffer
			cmd.Stdout = &out
			cmd.Stderr = &out
			err := cmd.Run()
			if err == nil {
				t.Fatalf("expected the child to exit non-zero, output:\n%s", out.String())
			}
			var exitErr *exec.ExitError
			if !errors.As(err, &exitErr) || exitErr.ExitCode() != 1 {
				t.Fatalf("child exit = %v, want exit code 1, output:\n%s", err, out.String())
			}
		})
	}
}
