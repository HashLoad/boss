package scripts_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/hashload/boss/internal/adapters/secondary/filesystem"
	"github.com/hashload/boss/internal/adapters/secondary/repository"
	"github.com/hashload/boss/internal/core/services/packages"
	"github.com/hashload/boss/internal/core/services/scripts"
	"github.com/hashload/boss/pkg/pkgmanager"
)

// The script runner loads boss.json through the global pkgmanager singleton,
// which the application initializes at startup (setup.Initialize). Tests
// initialize it the same way, with the real file repositories.
func TestMain(m *testing.M) {
	fs := filesystem.NewOSFileSystem()
	pkgmanager.SetInstance(packages.NewPackageService(
		repository.NewFilePackageRepository(fs),
		repository.NewFileLockRepository(fs),
	))
	os.Exit(m.Run())
}

func TestRunCmd_Echo(_ *testing.T) {
	// Must not panic and must exercise the stdout scanner path.
	scripts.RunCmd("echo", "hello", "world")
}

func TestRunCmd_SuccessAndFailureExitCodes(_ *testing.T) {
	// "true" exits 0, "false" exits 1: both must be handled without panicking.
	scripts.RunCmd("true")
	scripts.RunCmd("false")
}

func TestRunCmd_NonexistentBinary(_ *testing.T) {
	// Starting an unknown binary reports the error instead of panicking.
	scripts.RunCmd("boss-test-nonexistent-binary-xyz")
}

func TestRun_KnownScript(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	bossJSON := `{"name":"testapp","version":"1.0.0","scripts":{"hello":"echo"}}`
	if err := os.WriteFile(filepath.Join(dir, "boss.json"), []byte(bossJSON), 0600); err != nil {
		t.Fatal(err)
	}
	// "echo" is a single-word command, so RunCmd runs it with no arguments.
	if err := scripts.Run([]string{"hello"}); err != nil {
		t.Fatalf("Run(known script) error = %v, want nil", err)
	}
}

func TestRun_UnknownScript(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	bossJSON := `{"name":"testapp","version":"1.0.0","scripts":{"hello":"echo"}}`
	if err := os.WriteFile(filepath.Join(dir, "boss.json"), []byte(bossJSON), 0600); err != nil {
		t.Fatal(err)
	}
	// Unknown script name: reported as an error, no panic.
	if err := scripts.Run([]string{"missing"}); err == nil {
		t.Fatal("Run(unknown script) error = nil, want \"script not exists\"")
	}
}

func TestRun_NoBossJSONReturnsError(t *testing.T) {
	// Regression test for #338: with no boss.json, Run used to call
	// msg.Die (os.Exit) instead of returning an error, killing the
	// process — including the test process itself.
	dir := t.TempDir()
	t.Chdir(dir)
	if err := scripts.Run([]string{"hello"}); err == nil {
		t.Fatal("Run() with no boss.json error = nil, want an error")
	}
}

func TestRun_NoScriptsReturnsError(t *testing.T) {
	// A boss.json without a "scripts" section must also return an
	// error instead of exiting the process.
	dir := t.TempDir()
	t.Chdir(dir)
	bossJSON := `{"name":"testapp","version":"1.0.0"}`
	if err := os.WriteFile(filepath.Join(dir, "boss.json"), []byte(bossJSON), 0600); err != nil {
		t.Fatal(err)
	}
	if err := scripts.Run([]string{"hello"}); err == nil {
		t.Fatal("Run() with no scripts error = nil, want an error")
	}
}

func TestRun_NoArgsReturnsError(t *testing.T) {
	// `boss run` with no script name must return an error instead of
	// panicking on args[0].
	if err := scripts.Run(nil); err == nil {
		t.Fatal("Run(nil) error = nil, want an error")
	}
}
