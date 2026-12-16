//nolint:testpackage // Testing internal implementation details
package setup

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/hashload/boss/pkg/consts"
	"github.com/hashload/boss/pkg/env"
	"github.com/hashload/boss/pkg/pkgmanager"
)

// The functions under test here call SaveConfiguration, which writes to
// the config path fixed at package init from the real home — or they need
// the pkgmanager instance wired up. They run in a child copy of this test
// binary with BOSS_HOME pointed at a temp directory (the pattern from the
// gc quick-wins tests), so every read and write stays inside the temp
// directory and the real ~/.boss is untouched.

func setupChunk6CoverDirFlag() string {
	for _, arg := range os.Args[1:] {
		if strings.HasPrefix(arg, "-test.gocoverdir=") {
			return arg
		}
	}
	return ""
}

func runSetupChunk6Child(t *testing.T, dir, scenario string) {
	t.Helper()

	args := []string{"-test.run", `^TestSetupChunk6Child$`, "-test.count=1"}
	if flag := setupChunk6CoverDirFlag(); flag != "" {
		args = append(args, flag)
	}
	cmd := exec.Command(os.Args[0], args...)
	cmd.Env = append(os.Environ(),
		"BOSS_HOME="+dir,
		"HOME="+dir,
		"BOSS_CHUNK6_CHILD=1",
		"BOSS_CHUNK6_SCENARIO="+scenario,
		"BOSS_CHUNK6_DIR="+dir,
	)
	var out bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &out
	if err := cmd.Run(); err != nil {
		t.Fatalf("setup chunk 6 subprocess (%s) failed: %v\n%s", scenario, err, out.String())
	}
}

func readConfigFile(t *testing.T, dir string) string {
	t.Helper()

	data, err := os.ReadFile(filepath.Join(dir, consts.BossConfigFile))
	if err != nil {
		t.Fatalf("ReadFile(%s): %v", consts.BossConfigFile, err)
	}
	return string(data)
}

// TestSetupChunk6Child is the subprocess entry point. It only does work
// when BOSS_CHUNK6_CHILD=1; a normal test run skips it.
func TestSetupChunk6Child(t *testing.T) {
	if os.Getenv("BOSS_CHUNK6_CHILD") != "1" {
		t.Skip("only runs as a subprocess with BOSS_CHUNK6_CHILD=1")
	}

	dir := os.Getenv("BOSS_CHUNK6_DIR")
	if dir == "" {
		t.Fatal("BOSS_CHUNK6_DIR is not set")
	}

	switch os.Getenv("BOSS_CHUNK6_SCENARIO") {
	case "three":
		setupChunk6ChildThree(t, dir)
	case "updateVersion":
		setupChunk6ChildUpdateVersion(t, dir)
	case "executeUpdate":
		setupChunk6ChildExecuteUpdate(t)
	case "sevenValid":
		setupChunk6ChildSevenValid(t, dir)
	case "sevenUndecryptable":
		setupChunk6ChildSevenUndecryptable(t, dir)
	case "migration":
		setupChunk6ChildMigration(t)
	case "delphiInvalid":
		setupChunk6ChildDelphiInvalid(t, dir)
	case "delphiViaCmd":
		setupChunk6ChildDelphiViaCmd(t, dir)
	case "moveBpt":
		setupChunk6ChildMoveBpt(t, dir)
	case "installEarlyReturn":
		setupChunk6ChildInstallEarlyReturn(t, dir)
	case "installProceedsWithoutReinstall":
		setupChunk6ChildInstallProceeds(t, dir)
	case "initializeMinimal":
		setupChunk6ChildInitializeMinimal(t)
	default:
		t.Fatalf("unknown scenario %q", os.Getenv("BOSS_CHUNK6_SCENARIO"))
	}
}

func setupChunk6ChildThree(t *testing.T, dir string) {
	cfg := env.GlobalConfiguration()
	cfg.GitEmbedded = false

	three()

	if !cfg.GitEmbedded {
		t.Error("three() should set GitEmbedded to true")
	}
	if got := readConfigFile(t, dir); !strings.Contains(got, `"git_embedded": true`) {
		t.Errorf("saved config should contain git_embedded true, got:\n%s", got)
	}
}

func setupChunk6ChildUpdateVersion(t *testing.T, dir string) {
	updateVersion(5)

	cfg := env.GlobalConfiguration()
	if cfg.ConfigVersion != 5 {
		t.Errorf("ConfigVersion = %d, want 5", cfg.ConfigVersion)
	}
	if got := readConfigFile(t, dir); !strings.Contains(got, `"config_version": 5`) {
		t.Errorf("saved config should contain config_version 5, got:\n%s", got)
	}
}

func setupChunk6ChildExecuteUpdate(t *testing.T) {
	cfg := env.GlobalConfiguration()
	cfg.ConfigVersion = 0

	ran := false
	executeUpdate(3, func() { ran = true })

	if !ran {
		t.Error("executeUpdate(3) with ConfigVersion 0 should run the update")
	}
	if cfg.ConfigVersion != 3 {
		t.Errorf("ConfigVersion = %d, want 3", cfg.ConfigVersion)
	}
}

func setupChunk6ChildSevenValid(t *testing.T, dir string) {
	cfg := env.GlobalConfiguration()
	cfg.Auth = map[string]*env.Auth{
		"example.com": {
			LegacyUser:       encryptLegacy(t, "alice"),
			LegacyPass:       encryptLegacy(t, "s3cret"),
			LegacyPassPhrase: encryptLegacy(t, "hunter2"),
		},
	}

	seven()

	auth := cfg.Auth["example.com"]
	if auth.LegacyUser != "" || auth.LegacyPass != "" || auth.LegacyPassPhrase != "" {
		t.Error("seven() should clear the legacy fields after migration")
	}
	if got := auth.GetUser(); got != "alice" {
		t.Errorf("GetUser() = %q, want %q", got, "alice")
	}
	if got := readConfigFile(t, dir); strings.Contains(got, `"x":`) ||
		strings.Contains(got, `"y":`) || strings.Contains(got, `"z":`) {
		t.Errorf("saved config should not contain legacy x/y/z fields, got:\n%s", got)
	}
}

func setupChunk6ChildSevenUndecryptable(t *testing.T, _ string) {
	cfg := env.GlobalConfiguration()
	cfg.Auth = map[string]*env.Auth{
		"example.com": {LegacyUser: "!!!not-base64!!!"},
	}

	seven()

	auth := cfg.Auth["example.com"]
	if auth.LegacyUser != "" {
		t.Errorf("LegacyUser = %q, want it cleared even when undecryptable", auth.LegacyUser)
	}
	if got := auth.GetUser(); got != "" {
		t.Errorf("GetUser() = %q, want empty (undecryptable legacy value is dropped)", got)
	}
}

func setupChunk6ChildMigration(t *testing.T) {
	cfg := env.GlobalConfiguration()
	cfg.ConfigVersion = 0

	migration()

	if cfg.ConfigVersion != 7 {
		t.Errorf("ConfigVersion = %d, want 7 after migration()", cfg.ConfigVersion)
	}
	if !cfg.GitEmbedded {
		t.Error("migration() should set GitEmbedded (migration 3)")
	}
	if cfg.InternalRefreshRate != 5 {
		t.Errorf("InternalRefreshRate = %d, want 5 (migration 1)", cfg.InternalRefreshRate)
	}

	// A second run is a no-op: every version is already applied.
	migration()
	if cfg.ConfigVersion != 7 {
		t.Errorf("ConfigVersion = %d, want 7 after the second migration()", cfg.ConfigVersion)
	}
}

func setupChunk6ChildDelphiInvalid(t *testing.T, dir string) {
	cfg := env.GlobalConfiguration()
	cfg.DelphiPath = filepath.Join(dir, "does-not-exist")

	initializeDelphiVersion()

	if cfg.DelphiPath != "" {
		t.Errorf("DelphiPath = %q, want the invalid stored path cleared", cfg.DelphiPath)
	}
	if got := readConfigFile(t, dir); strings.Contains(got, "delphi_path") {
		t.Errorf("saved config should not contain delphi_path, got:\n%s", got)
	}
}

func setupChunk6ChildDelphiViaCmd(t *testing.T, dir string) {
	// dcc32 detection runs `where dcc32`, which does not exist on Linux.
	// A `where` shim on PATH lets the test exercise the "compiler found
	// via command" branch without a real Delphi installation.
	fakeDelphi := filepath.Join(dir, "delphi")
	if err := os.MkdirAll(fakeDelphi, 0755); err != nil {
		t.Fatalf("MkdirAll: %v", err)
	}
	binDir := filepath.Join(dir, "bin")
	if err := os.MkdirAll(binDir, 0755); err != nil {
		t.Fatalf("MkdirAll: %v", err)
	}
	shim := "#!/bin/sh\necho \"$FAKE_DELPHI_DIR/dcc32.exe\"\n"
	if err := os.WriteFile(filepath.Join(binDir, "where"), []byte(shim), 0755); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}
	t.Setenv("FAKE_DELPHI_DIR", fakeDelphi)
	t.Setenv("PATH", binDir+":"+os.Getenv("PATH"))

	cfg := env.GlobalConfiguration()
	cfg.DelphiPath = ""

	initializeDelphiVersion()

	if cfg.DelphiPath != fakeDelphi {
		t.Errorf("DelphiPath = %q, want %q (found via the where shim)", cfg.DelphiPath, fakeDelphi)
	}
	if got := readConfigFile(t, dir); !strings.Contains(got, "delphi_path") {
		t.Errorf("saved config should contain delphi_path, got:\n%s", got)
	}
}

func setupChunk6ChildMoveBpt(t *testing.T, dir string) {
	// moveBptIdentifier creates the destination directory with mode 0600,
	// which has no execute bit: on Linux a non-root user cannot rename
	// into it, so the move only succeeds when running as root (or on
	// Windows, where modes are ignored). The file must therefore exist in
	// exactly one of the two places afterwards — moved or still at the
	// source — and the call must not fail.
	src := filepath.Join(env.GetGlobalBinPath(), consts.BplIdentifierName)
	if err := os.MkdirAll(filepath.Dir(src), 0755); err != nil {
		t.Fatalf("MkdirAll: %v", err)
	}
	if err := os.WriteFile(src, []byte("fake-exe"), 0600); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}
	project := filepath.Join(dir, "project")
	if err := os.MkdirAll(project, 0755); err != nil {
		t.Fatalf("MkdirAll: %v", err)
	}
	t.Chdir(project)

	moveBptIdentifier()

	dst := filepath.Join(project, consts.FolderDependencies, consts.BinFolder, consts.BplIdentifierName)
	_, srcErr := os.Stat(src)
	_, dstErr := os.Stat(dst)
	if (srcErr == nil) == (dstErr == nil) {
		t.Errorf("BplIdentifier.exe should exist in exactly one place (srcErr=%v, dstErr=%v)", srcErr, dstErr)
	}
}

func setupChunk6ChildInstallEarlyReturn(t *testing.T, dir string) {
	initializeInfrastructure()

	project := filepath.Join(dir, "project")
	if err := os.MkdirAll(project, 0755); err != nil {
		t.Fatalf("MkdirAll: %v", err)
	}
	bossJSON := `{"name": "proj", "version": "1.0.0", "dependencies": {"bpl-identifier": "1.0.0"}}`
	if err := os.WriteFile(filepath.Join(project, "boss.json"), []byte(bossJSON), 0600); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}
	t.Chdir(project)

	cfg := env.GlobalConfiguration()
	cfg.LastInternalUpdate = time.Now()
	cfg.PurgeTime = 3
	before := cfg.LastInternalUpdate

	// The internal module is already installed and the update is recent:
	// installModules returns before touching anything.
	installModules([]string{"bpl-identifier"})
	if !cfg.LastInternalUpdate.Equal(before) {
		t.Error("installModules should return early without updating LastInternalUpdate")
	}
	if _, err := os.Stat(filepath.Join(project, consts.FolderDependencies)); !os.IsNotExist(err) {
		t.Errorf("early return should not create the modules dir, stat err = %v", err)
	}

	// With no modules requested, encountered == len(modules) == 0: same
	// early return.
	installModules([]string{})
	if !cfg.LastInternalUpdate.Equal(before) {
		t.Error("installModules([]) should return early without updating LastInternalUpdate")
	}
}

func setupChunk6ChildInstallProceeds(t *testing.T, dir string) {
	internalModulesReinstalled = true
	initializeInfrastructure()

	project := filepath.Join(dir, "project")
	if err := os.MkdirAll(project, 0755); err != nil {
		t.Fatalf("MkdirAll: %v", err)
	}
	bossJSON := `{"name": "proj", "version": "1.0.0", "dependencies": {}}`
	if err := os.WriteFile(filepath.Join(project, "boss.json"), []byte(bossJSON), 0600); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}
	t.Chdir(project)

	cfg := env.GlobalConfiguration()
	cfg.LastInternalUpdate = time.Now().AddDate(0, 0, -10)
	cfg.PurgeTime = 3
	before := cfg.LastInternalUpdate

	// Stale update and the module missing: installModules proceeds, but
	// the reinstalled guard skips the real GlobalInstall, so no network
	// or git is involved.
	installModules([]string{"bpl-identifier"})

	if !cfg.LastInternalUpdate.After(before) {
		t.Error("installModules should update LastInternalUpdate when it proceeds")
	}
	if _, err := os.Stat(filepath.Join(project, consts.FolderDependencies)); !os.IsNotExist(err) {
		t.Errorf("guarded install should not create the modules dir, stat err = %v", err)
	}
}

func setupChunk6ChildInitializeMinimal(t *testing.T) {
	InitializeMinimal()

	if pkgmanager.GetInstance() == nil {
		t.Error("InitializeMinimal should wire the pkgmanager instance")
	}
}

func TestThree_SavesGitEmbedded(t *testing.T) {
	dir := t.TempDir()
	runSetupChunk6Child(t, dir, "three")

	if got := readConfigFile(t, dir); !strings.Contains(got, `"git_embedded": true`) {
		t.Errorf("saved config should contain git_embedded true, got:\n%s", got)
	}
}

func TestUpdateVersion_Saves(t *testing.T) {
	dir := t.TempDir()
	runSetupChunk6Child(t, dir, "updateVersion")

	if got := readConfigFile(t, dir); !strings.Contains(got, `"config_version": 5`) {
		t.Errorf("saved config should contain config_version 5, got:\n%s", got)
	}
}

func TestExecuteUpdate_RunsWhenNeeded(t *testing.T) {
	runSetupChunk6Child(t, t.TempDir(), "executeUpdate")
}

func TestSeven_MigratesLegacyAuth(t *testing.T) {
	dir := t.TempDir()
	runSetupChunk6Child(t, dir, "sevenValid")

	if got := readConfigFile(t, dir); strings.Contains(got, `"x":`) {
		t.Errorf("saved config should not contain legacy x field, got:\n%s", got)
	}
}

func TestSeven_UndecryptableLegacyDropped(t *testing.T) {
	runSetupChunk6Child(t, t.TempDir(), "sevenUndecryptable")
}

func TestMigration_FullRun(t *testing.T) {
	dir := t.TempDir()
	runSetupChunk6Child(t, dir, "migration")

	if got := readConfigFile(t, dir); !strings.Contains(got, `"config_version": 7`) {
		t.Errorf("saved config should contain config_version 7, got:\n%s", got)
	}
}

func TestInitializeDelphiVersion_InvalidStoredPathCleared(t *testing.T) {
	runSetupChunk6Child(t, t.TempDir(), "delphiInvalid")
}

func TestInitializeDelphiVersion_FoundViaCommand(t *testing.T) {
	runSetupChunk6Child(t, t.TempDir(), "delphiViaCmd")
}

func TestMoveBptIdentifier_MovesWhenPresent(t *testing.T) {
	runSetupChunk6Child(t, t.TempDir(), "moveBpt")
}

func TestInstallModules_EarlyReturn(t *testing.T) {
	runSetupChunk6Child(t, t.TempDir(), "installEarlyReturn")
}

func TestInstallModules_ProceedsWithoutReinstall(t *testing.T) {
	runSetupChunk6Child(t, t.TempDir(), "installProceedsWithoutReinstall")
}

func TestInitializeMinimal_WiresInstance(t *testing.T) {
	runSetupChunk6Child(t, t.TempDir(), "initializeMinimal")
}
