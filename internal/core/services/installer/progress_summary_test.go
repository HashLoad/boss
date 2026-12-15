//nolint:testpackage // Testing internal implementation details
package installer

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/hashload/boss/internal/core/domain"
	"github.com/hashload/boss/internal/core/services/tracker"
)

func TestProgressTracker_SummaryCounts(t *testing.T) {
	deps := []domain.Dependency{
		{Repository: "github.com/example/alpha"},
		{Repository: "github.com/example/beta"},
		{Repository: "github.com/example/gamma"},
		{Repository: "github.com/example/delta"},
		{Repository: "github.com/example/epsilon"},
		{Repository: "github.com/example/zeta"},
	}
	pt := NewProgressTracker(deps)

	// alpha: already in the project before the run, then completed.
	pt.MarkUpdated("alpha")
	pt.SetCompleted("alpha")
	// beta: fresh download, then completed.
	pt.SetDownloading("beta", "")
	pt.SetCompleted("beta")
	// zeta: went through a cache update, then completed — a cache fetch
	// says nothing about the project, so it counts as installed.
	pt.SetUpdating("zeta", "")
	pt.SetCompleted("zeta")
	// gamma: already installed at the required version.
	pt.SetSkipped("gamma", "already up to date")
	// delta: failed.
	pt.SetFailed("delta", errors.New("clone failed"))
	// epsilon: installed with a warning.
	pt.SetWarning("epsilon", "fallback to main branch")

	summary := pt.Summary()
	want := InstallSummary{Installed: 2, Updated: 1, UpToDate: 1, Failed: 1, Warnings: 1}
	if summary != want {
		t.Fatalf("expected summary %+v, got %+v", want, summary)
	}

	formatted := pt.FormatSummary(1500 * time.Millisecond)
	for _, segment := range []string{
		"installed 2", "updated 1", "up to date 1", "failed 1", "warnings 1", "in 1.5s",
	} {
		if !strings.Contains(formatted, segment) {
			t.Errorf("expected summary %q to contain %q", formatted, segment)
		}
	}
	if !strings.HasPrefix(formatted, "❌") {
		t.Errorf("expected a failed run to be marked with ❌, got %q", formatted)
	}
}

// TestProgressTracker_SummaryCounts_NullTracker verifies the summary also
// works when the wrapped tracker records nothing (quiet and debug mode),
// because the counts live on the ProgressTracker itself.
func TestProgressTracker_SummaryCounts_NullTracker(t *testing.T) {
	pt := &ProgressTracker{Tracker: tracker.NewNull[DependencyStatus]()}

	// MarkUpdated (not SetUpdating) is what classifies a completion as an
	// update: SetUpdating only changes the displayed phase for a cache
	// fetch and says nothing about the project.
	pt.MarkUpdated("alpha")
	pt.SetCompleted("alpha")
	pt.SetCompleted("beta")
	pt.SetSkipped("gamma", "already up to date")

	summary := pt.Summary()
	want := InstallSummary{Installed: 1, Updated: 1, UpToDate: 1}
	if summary != want {
		t.Fatalf("expected summary %+v, got %+v", want, summary)
	}
}

func TestInstallSummary_Format_SuccessOmitsWarningsSegment(t *testing.T) {
	summary := InstallSummary{Installed: 2, Updated: 0, UpToDate: 1}

	formatted := summary.Format(2500 * time.Millisecond)
	want := "✅ installed 2 · updated 0 · up to date 1 · failed 0 in 2.5s"
	if formatted != want {
		t.Errorf("expected summary %q, got %q", want, formatted)
	}
}

func TestInstallSummary_Format_WithWarnings(t *testing.T) {
	summary := InstallSummary{Installed: 1, Warnings: 2}

	formatted := summary.Format(340 * time.Millisecond)
	want := "✅ installed 1 · updated 0 · up to date 0 · failed 0 · warnings 2 in 300ms"
	if formatted != want {
		t.Errorf("expected summary %q, got %q", want, formatted)
	}
}
