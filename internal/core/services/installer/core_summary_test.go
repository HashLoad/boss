//nolint:testpackage // Testing internal implementation details
package installer

import (
	"os"
	"strings"
	"testing"
	"time"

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
