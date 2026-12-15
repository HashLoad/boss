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
	scripts.Run([]string{"hello"})
}

func TestRun_UnknownScript(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	bossJSON := `{"name":"testapp","version":"1.0.0","scripts":{"hello":"echo"}}`
	if err := os.WriteFile(filepath.Join(dir, "boss.json"), []byte(bossJSON), 0600); err != nil {
		t.Fatal(err)
	}
	// Unknown script name: reported as an error, no panic.
	scripts.Run([]string{"missing"})
}
