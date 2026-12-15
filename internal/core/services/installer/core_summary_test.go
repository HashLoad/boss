//nolint:testpackage // Testing internal implementation details
package installer

import (
	"os"
	"strings"
	"testing"
	"time"

	"github.com/hashload/boss/internal/core/domain"
	"github.com/hashload/boss/internal/core/services/tracker"
	"github.com/hashload/boss/pkg/msg"
	"github.com/pterm/pterm"
)

// TestInstallContext_PrintSummary_PrintsEvenWhenQuiet verifies the final
// summary is the one line quiet mode keeps: it is printed even when quiet
// mode is on, and quiet mode is restored afterwards.
func TestInstallContext_PrintSummary_PrintsEvenWhenQuiet(t *testing.T) {
	progress := &ProgressTracker{Tracker: tracker.NewNull[DependencyStatus]()}
	progress.SetCompleted("alpha")
	progress.SetSkipped("beta", "already up to date")
	ctx := &installContext{progress: progress}

	// Capture pterm output, which goes through pterm's default output
	// (the summary is printed with msg.Success, i.e. pterm.Printf).
	reader, writer, err := os.Pipe()
	if err != nil {
		t.Fatalf("failed to create pipe: %v", err)
	}
	pterm.SetDefaultOutput(writer)
	t.Cleanup(func() {
		pterm.SetDefaultOutput(os.Stdout)
	})

	msg.SetQuietMode(true)
	t.Cleanup(func() { msg.SetQuietMode(false) })

	ctx.printSummary(time.Now().Add(-1500 * time.Millisecond))

	if !msg.IsQuietMode() {
		t.Error("expected quiet mode to be restored after printSummary")
	}

	if err := writer.Close(); err != nil {
		t.Fatalf("failed to close pipe writer: %v", err)
	}
	captured := make([]byte, 4096)
	n, _ := reader.Read(captured)
	output := string(captured[:n])

	if !strings.Contains(output, "installed 1 · updated 0 · up to date 1 · failed 0") {
		t.Errorf("expected the summary in the output, got %q", output)
	}
}

// TestInstallContext_ReportMethodsRecordFinalStatusWhenTrackerDisabled
// verifies the quiet-mode summary is not all zeros: reportInstallResult
// and reportSkipped record the final status even when the tracker is a
// Null tracker (IsEnabled false, as in `boss install -q` / `update -q`),
// and only the per-dependency display is skipped.
func TestInstallContext_ReportMethodsRecordFinalStatusWhenTrackerDisabled(t *testing.T) {
	progress := &ProgressTracker{Tracker: tracker.NewNull[DependencyStatus]()}
	if progress.IsEnabled() {
		t.Fatal("expected the Null tracker to be disabled")
	}
	alpha := domain.Dependency{Repository: "github.com/example/alpha"}
	beta := domain.Dependency{Repository: "github.com/example/beta"}
	ctx := &installContext{
		progress: progress,
		// beta was already in this project before the run, so it counts
		// as "updated" at report time (see MarkUpdated); alpha is fresh.
		preInstalled: map[string]bool{beta.GetKey(): true},
	}

	msg.SetQuietMode(true)
	t.Cleanup(func() { msg.SetQuietMode(false) })

	// One fresh install, one dependency already in the project (updated),
	// one up-to-date dep — the same mix the non-quiet run reports.
	progress.SetUpdating("beta", "")
	ctx.reportInstallResult(alpha, "alpha", "")
	ctx.reportInstallResult(beta, "beta", "")
	ctx.reportSkipped("gamma", "already up to date")

	summary := progress.Summary()
	want := InstallSummary{Installed: 1, Updated: 1, UpToDate: 1}
	if summary != want {
		t.Fatalf("expected summary %+v, got %+v", want, summary)
	}
}
