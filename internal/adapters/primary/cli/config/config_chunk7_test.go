//nolint:testpackage // Testing internal functions
package config

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/hashload/boss/pkg/consts"
	"github.com/spf13/cobra"
)

// The functions under test here call SaveConfiguration, which writes to the
// config path fixed at package init, or call msg.Die, which exits the
// process. They run in a child copy of this test binary with BOSS_HOME
// pointed at a temp directory (the pattern from the setup chunk-6 tests), so
// every read and write stays inside the temp directory and the real ~/.boss
// is untouched, and a Die only kills the child.

func configChunk7CoverDirFlag() string {
	for _, arg := range os.Args[1:] {
		if strings.HasPrefix(arg, "-test.gocoverdir=") {
			return arg
		}
	}
	return ""
}

// runConfigChunk7Child runs the TestConfigChunk7Child entry point in a child
// copy of this test binary. When wantFail is false the child must exit 0;
// when true it must exit non-zero (a msg.Die). It returns the child's
// combined output.
func runConfigChunk7Child(t *testing.T, dir, scenario string, wantFail bool) string {
	t.Helper()

	args := []string{"-test.run", `^TestConfigChunk7Child$`, "-test.count=1"}
	if flag := configChunk7CoverDirFlag(); flag != "" {
		args = append(args, flag)
	}
	cmd := exec.Command(os.Args[0], args...)
	cmd.Env = append(os.Environ(),
		"BOSS_HOME="+dir,
		"HOME="+dir,
		"BOSS_CONFIG_CHUNK7_CHILD=1",
		"BOSS_CONFIG_CHUNK7_SCENARIO="+scenario,
		"BOSS_CONFIG_CHUNK7_DIR="+dir,
	)
	var out bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &out
	err := cmd.Run()
	if wantFail {
		if err == nil {
			t.Fatalf("config chunk 7 subprocess (%s) should have failed, output:\n%s", scenario, out.String())
		}
	} else if err != nil {
		t.Fatalf("config chunk 7 subprocess (%s) failed: %v\n%s", scenario, err, out.String())
	}
	return out.String()
}

func readConfigChunk7File(t *testing.T, dir string) string {
	t.Helper()

	data, err := os.ReadFile(filepath.Join(dir, consts.BossConfigFile))
	if err != nil {
		t.Fatalf("ReadFile(%s): %v", consts.BossConfigFile, err)
	}
	return string(data)
}

func seedConfigChunk7File(t *testing.T, dir, contents string) {
	t.Helper()

	if err := os.WriteFile(filepath.Join(dir, consts.BossConfigFile), []byte(contents), 0600); err != nil {
		t.Fatalf("WriteFile(%s): %v", consts.BossConfigFile, err)
	}
}

// TestConfigChunk7Child is the subprocess entry point. It only does work
// when BOSS_CONFIG_CHUNK7_CHILD=1; a normal test run skips it.
func TestConfigChunk7Child(t *testing.T) {
	if os.Getenv("BOSS_CONFIG_CHUNK7_CHILD") != "1" {
		t.Skip("only runs as a subprocess with BOSS_CONFIG_CHUNK7_CHILD=1")
	}

	if os.Getenv("BOSS_CONFIG_CHUNK7_DIR") == "" {
		t.Fatal("BOSS_CONFIG_CHUNK7_DIR is not set")
	}

	switch scenario := os.Getenv("BOSS_CONFIG_CHUNK7_SCENARIO"); {
	case strings.HasPrefix(scenario, "alias-"):
		configChunk7ChildAlias(t, scenario)
	case strings.HasPrefix(scenario, "delphi-"):
		configChunk7ChildDelphi(t, scenario)
	case strings.HasPrefix(scenario, "git-"):
		configChunk7ChildGit(t, scenario)
	case strings.HasPrefix(scenario, "cobra-"):
		configChunk7ChildCobra(t, scenario)
	default:
		t.Fatalf("unknown config chunk 7 scenario %q", scenario)
	}
}

func configChunk7Root() *cobra.Command {
	root := &cobra.Command{Use: "boss"}
	RegisterConfigCommand(root)
	return root
}

func configChunk7ChildAlias(t *testing.T, scenario string) {
	t.Helper()

	switch scenario {
	case "alias-add":
		addAlias("ormbr", "https://example.com/ormbr.git")
	case "alias-add-duplicate":
		addAlias("ormbr", "https://example.com/ormbr.git")
		addAlias("ormbr", "https://example.com/other.git")
	case "alias-add-invalid":
		addAlias("bad/name", "https://example.com/ormbr.git")
	case "alias-list-empty":
		listAliases()
	case "alias-list":
		listAliases()
	case "alias-remove":
		removeAlias("ormbr")
	case "alias-remove-missing":
		removeAlias("nope")
	default:
		t.Fatalf("unknown config chunk 7 scenario %q", scenario)
	}
}

// configChunk7ChildDelphi exercises useDelphiVersion with a directory the
// child creates itself (t.TempDir), never with a path derived from the
// environment: an env-derived path would taint the os.Stat call in
// useDelphiVersion and trip gosec G703. The chosen path is printed on a
// marker line so the parent can assert on it.
func configChunk7ChildDelphi(t *testing.T, scenario string) {
	t.Helper()

	switch scenario {
	case "delphi-use-path":
		delphiDir := t.TempDir()
		useDelphiVersion(delphiDir)
		_, _ = os.Stdout.WriteString("DELPHI_PATH=" + delphiDir + "\n")
	case "delphi-use-invalid":
		useDelphiVersion("nonexistent-version-or-path")
	case "delphi-use-index":
		useDelphiVersion("0")
	default:
		t.Fatalf("unknown config chunk 7 scenario %q", scenario)
	}
}

func configChunk7ChildGit(t *testing.T, scenario string) {
	t.Helper()

	root := configChunk7Root()
	switch scenario {
	case "git-mode-native-cobra":
		root.SetArgs([]string{"config", "git", "mode", "native"})
		if err := root.Execute(); err != nil {
			t.Fatalf("Execute(git mode native): %v", err)
		}
	case "git-mode-invalid":
		root.SetArgs([]string{"config", "git", "mode", "bogus"})
		if err := root.Execute(); err == nil {
			t.Fatal("Execute(git mode bogus) should fail on an invalid arg")
		}
	case "git-shallow-true":
		root.SetArgs([]string{"config", "git", "shallow", "true"})
		if err := root.Execute(); err != nil {
			t.Fatalf("Execute(git shallow true): %v", err)
		}
	case "git-shallow-false":
		root.SetArgs([]string{"config", "git", "shallow", "false"})
		if err := root.Execute(); err != nil {
			t.Fatalf("Execute(git shallow false): %v", err)
		}
	default:
		t.Fatalf("unknown config chunk 7 scenario %q", scenario)
	}
}

func configChunk7ChildCobra(t *testing.T, scenario string) {
	t.Helper()

	root := configChunk7Root()
	switch scenario {
	case "cobra-alias-add":
		root.SetArgs([]string{"config", "alias", "add", "ormbr", "https://example.com/ormbr.git"})
		if err := root.Execute(); err != nil {
			t.Fatalf("Execute(alias add): %v", err)
		}
	case "cobra-alias-list":
		root.SetArgs([]string{"config", "alias", "list"})
		if err := root.Execute(); err != nil {
			t.Fatalf("Execute(alias list): %v", err)
		}
	case "cobra-alias-remove":
		root.SetArgs([]string{"config", "alias", "remove", "ormbr"})
		if err := root.Execute(); err != nil {
			t.Fatalf("Execute(alias remove): %v", err)
		}
	case "cobra-delphi-use":
		delphiDir := t.TempDir()
		root.SetArgs([]string{"config", "delphi", "use", delphiDir})
		if err := root.Execute(); err != nil {
			t.Fatalf("Execute(delphi use): %v", err)
		}
		_, _ = os.Stdout.WriteString("DELPHI_PATH=" + delphiDir + "\n")
	case "cobra-delphi-use-noargs":
		root.SetArgs([]string{"config", "delphi", "use"})
		if err := root.Execute(); err == nil {
			t.Fatal("Execute(delphi use) should fail without an argument")
		}
	default:
		t.Fatalf("unknown config chunk 7 scenario %q", scenario)
	}
}

// configChunk7Marker extracts the value printed on a "KEY=value" marker line
// in the child's output.
func configChunk7Marker(t *testing.T, out, key string) string {
	t.Helper()

	prefix := key + "="
	for _, line := range strings.Split(out, "\n") {
		if value, ok := strings.CutPrefix(strings.TrimSpace(line), prefix); ok {
			return value
		}
	}
	t.Fatalf("marker %q not found in child output:\n%s", prefix, out)
	return ""
}

// TestChunk7AliasAdd covers addAlias on the happy path: the alias is
// persisted to the global configuration file.
func TestChunk7AliasAdd(t *testing.T) {
	dir := t.TempDir()
	runConfigChunk7Child(t, dir, "alias-add", false)

	config := readConfigChunk7File(t, dir)
	if !strings.Contains(config, `"ormbr"`) || !strings.Contains(config, `https://example.com/ormbr.git`) {
		t.Errorf("config file should contain the new alias, got:\n%s", config)
	}
}

// TestChunk7AliasAddDuplicate covers the msg.Die path of addAlias: adding an
// alias that already exists exits the process.
func TestChunk7AliasAddDuplicate(t *testing.T) {
	dir := t.TempDir()
	out := runConfigChunk7Child(t, dir, "alias-add-duplicate", true)
	if !strings.Contains(out, "already exists") {
		t.Errorf("output should report the duplicate alias, got:\n%s", out)
	}
}

// TestChunk7AliasAddInvalid covers the msg.Die path of addAlias for an
// invalid alias name.
func TestChunk7AliasAddInvalid(t *testing.T) {
	dir := t.TempDir()
	out := runConfigChunk7Child(t, dir, "alias-add-invalid", true)
	if !strings.Contains(out, "Invalid alias name") {
		t.Errorf("output should report the invalid alias name, got:\n%s", out)
	}
}

// TestChunk7AliasListEmpty covers listAliases with no aliases registered.
func TestChunk7AliasListEmpty(t *testing.T) {
	dir := t.TempDir()
	out := runConfigChunk7Child(t, dir, "alias-list-empty", false)
	if !strings.Contains(out, "No project aliases registered") {
		t.Errorf("output should report no aliases, got:\n%s", out)
	}
}

// TestChunk7AliasList covers listAliases with a registered alias: the URL is
// printed with its credentials masked.
func TestChunk7AliasList(t *testing.T) {
	dir := t.TempDir()
	seedConfigChunk7File(t, dir, `{"aliases": {"ormbr": "https://user:secret@example.com/ormbr.git"}}`)
	out := runConfigChunk7Child(t, dir, "alias-list", false)
	if !strings.Contains(out, "ormbr") || !strings.Contains(out, "https://***@example.com/ormbr.git") {
		t.Errorf("output should list the alias with masked credentials, got:\n%s", out)
	}
	if strings.Contains(out, "secret") {
		t.Errorf("output must not leak the credential, got:\n%s", out)
	}
}

// TestChunk7AliasRemove covers removeAlias on the happy path.
func TestChunk7AliasRemove(t *testing.T) {
	dir := t.TempDir()
	seedConfigChunk7File(t, dir, `{"aliases": {"ormbr": "https://example.com/ormbr.git"}}`)
	runConfigChunk7Child(t, dir, "alias-remove", false)

	config := readConfigChunk7File(t, dir)
	if strings.Contains(config, "ormbr") {
		t.Errorf("config file should no longer contain the alias, got:\n%s", config)
	}
}

// TestChunk7AliasRemoveMissing covers the msg.Die path of removeAlias for an
// alias that does not exist.
func TestChunk7AliasRemoveMissing(t *testing.T) {
	dir := t.TempDir()
	out := runConfigChunk7Child(t, dir, "alias-remove-missing", true)
	if !strings.Contains(out, "does not exist") {
		t.Errorf("output should report the missing alias, got:\n%s", out)
	}
}

// TestChunk7DelphiUsePath covers the path branch of useDelphiVersion: an
// existing directory is stored as the Delphi path.
func TestChunk7DelphiUsePath(t *testing.T) {
	dir := t.TempDir()
	out := runConfigChunk7Child(t, dir, "delphi-use-path", false)
	delphiDir := configChunk7Marker(t, out, "DELPHI_PATH")

	config := readConfigChunk7File(t, dir)
	if !strings.Contains(config, `"delphi_path"`) || !strings.Contains(config, delphiDir) {
		t.Errorf("config file should contain the Delphi path %q, got:\n%s", delphiDir, config)
	}
}

// TestChunk7DelphiUseInvalid covers the msg.Die path of useDelphiVersion for
// a value that is neither a known version nor an existing path.
func TestChunk7DelphiUseInvalid(t *testing.T) {
	dir := t.TempDir()
	out := runConfigChunk7Child(t, dir, "delphi-use-invalid", true)
	if !strings.Contains(out, "Invalid version or path") {
		t.Errorf("output should report the invalid version or path, got:\n%s", out)
	}
}

// TestChunk7DelphiUseIndexOutOfRange covers the index branch of
// useDelphiVersion when no Delphi installation matches the index.
func TestChunk7DelphiUseIndexOutOfRange(t *testing.T) {
	dir := t.TempDir()
	out := runConfigChunk7Child(t, dir, "delphi-use-index", true)
	if !strings.Contains(out, "Invalid index or version") {
		t.Errorf("output should report the invalid index, got:\n%s", out)
	}
}

// TestChunk7GitModeNative covers the git mode command: selecting native mode
// persists GitEmbedded=false.
func TestChunk7GitModeNative(t *testing.T) {
	dir := t.TempDir()
	runConfigChunk7Child(t, dir, "git-mode-native-cobra", false)

	config := readConfigChunk7File(t, dir)
	if !strings.Contains(config, `"git_embedded": false`) {
		t.Errorf("config file should record native git mode, got:\n%s", config)
	}
}

// TestChunk7GitModeInvalid covers the Args validation of the git mode
// command: an invalid mode is rejected.
func TestChunk7GitModeInvalid(t *testing.T) {
	dir := t.TempDir()
	out := runConfigChunk7Child(t, dir, "git-mode-invalid", false)
	if !strings.Contains(out, "Current:") {
		t.Errorf("output should print the current mode on invalid args, got:\n%s", out)
	}
}

// TestChunk7GitShallow covers the git shallow command in both directions.
// Note: git_shallow has `json:"git_shallow,omitempty"`, so false is stored
// as the absent key rather than an explicit false.
func TestChunk7GitShallow(t *testing.T) {
	for _, tc := range []struct {
		scenario string
		want     string
		absent   string
	}{
		{"git-shallow-true", `"git_shallow": true`, ""},
		{"git-shallow-false", "", `"git_shallow": true`},
	} {
		t.Run(tc.scenario, func(t *testing.T) {
			dir := t.TempDir()
			runConfigChunk7Child(t, dir, tc.scenario, false)

			config := readConfigChunk7File(t, dir)
			if tc.want != "" && !strings.Contains(config, tc.want) {
				t.Errorf("config file should contain %s, got:\n%s", tc.want, config)
			}
			if tc.absent != "" && strings.Contains(config, tc.absent) {
				t.Errorf("config file should not contain %s, got:\n%s", tc.absent, config)
			}
		})
	}
}

// TestChunk7CobraAliasCommands covers the cobra Run wrappers of the alias
// subcommands (add, list, remove) through the registered command tree.
func TestChunk7CobraAliasCommands(t *testing.T) {
	t.Run("add", func(t *testing.T) {
		dir := t.TempDir()
		runConfigChunk7Child(t, dir, "cobra-alias-add", false)

		config := readConfigChunk7File(t, dir)
		if !strings.Contains(config, `"ormbr"`) {
			t.Errorf("config file should contain the alias added via cobra, got:\n%s", config)
		}
	})

	t.Run("list", func(t *testing.T) {
		dir := t.TempDir()
		seedConfigChunk7File(t, dir, `{"aliases": {"ormbr": "https://example.com/ormbr.git"}}`)
		out := runConfigChunk7Child(t, dir, "cobra-alias-list", false)
		if !strings.Contains(out, "ormbr") {
			t.Errorf("output should list the alias, got:\n%s", out)
		}
	})

	t.Run("remove", func(t *testing.T) {
		dir := t.TempDir()
		seedConfigChunk7File(t, dir, `{"aliases": {"ormbr": "https://example.com/ormbr.git"}}`)
		runConfigChunk7Child(t, dir, "cobra-alias-remove", false)

		config := readConfigChunk7File(t, dir)
		if strings.Contains(config, "ormbr") {
			t.Errorf("config file should no longer contain the alias, got:\n%s", config)
		}
	})
}

// TestChunk7CobraDelphiUse covers the delphi use subcommand through the
// registered command tree, including its ExactArgs validation.
func TestChunk7CobraDelphiUse(t *testing.T) {
	t.Run("use path", func(t *testing.T) {
		dir := t.TempDir()
		out := runConfigChunk7Child(t, dir, "cobra-delphi-use", false)
		delphiDir := configChunk7Marker(t, out, "DELPHI_PATH")

		config := readConfigChunk7File(t, dir)
		if !strings.Contains(config, delphiDir) {
			t.Errorf("config file should contain the Delphi path %q, got:\n%s", delphiDir, config)
		}
	})

	t.Run("use without args is rejected", func(t *testing.T) {
		dir := t.TempDir()
		runConfigChunk7Child(t, dir, "cobra-delphi-use-noargs", false)
	})
}

// TestChunk7DelphiListEmpty covers listDelphiVersions on Linux, where the
// registry stub reports no installations. It runs in-process: the empty path
// returns before touching the configuration.
func TestChunk7DelphiListEmpty(_ *testing.T) {
	listDelphiVersions()
}

// TestChunk7DelphiInteractiveEmpty covers selectDelphiInteractive on Linux,
// where the registry stub reports no installations. It runs in-process: the
// empty path returns before touching the configuration.
func TestChunk7DelphiInteractiveEmpty(_ *testing.T) {
	selectDelphiInteractive()
}

// TestChunk7DelphiCmdExecute covers the delphi command tree through cobra:
// running `config delphi` (no subcommand) selects interactively and
// `config delphi list` lists versions. Both take the empty-installations
// path on Linux and run in-process.
func TestChunk7DelphiCmdExecute(t *testing.T) {
	for _, args := range [][]string{
		{"config", "delphi"},
		{"config", "delphi", "list"},
	} {
		root := &cobra.Command{Use: "boss"}
		RegisterConfigCommand(root)
		root.SetArgs(args)
		if err := root.Execute(); err != nil {
			t.Errorf("Execute(%v): %v", args, err)
		}
	}
}

// NOTE: removeCacheWithConfirmation is intentionally NOT covered here.
// It ends in pterm's interactive confirmation, whose keyboard listener
// never returns without a keypress: with no TTY it spins on empty reads
// instead of erroring out, so the call hangs in any non-interactive run
// (verified locally and under setsid with stdin closed). Driving it with
// keyboard.SimulateKeyPress would work, but it pulls an indirect
// dependency into the test and races with the listener's own loop under
// -race. The walk/size/count part of the function is only reachable
// through that prompt, so it stays uncovered on Linux.
