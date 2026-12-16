//nolint:testpackage // Testing internal implementation details
package tracker

import (
	"bytes"
	"strings"
	"testing"
	"time"
)

// TestShouldUsePlain_ForcesPlainModeOnWindows verifies the Windows
// workaround: pterm's area printer corrupts the output on Windows
// consoles (wrapped lines are never cleared, so stale copies of the
// list accumulate), so the tracker always uses plain mode there, even
// on a terminal. On other systems plain mode still depends on TTY
// detection.
func TestShouldUsePlain_ForcesPlainModeOnWindows(t *testing.T) {
	cases := []struct {
		goos     string
		terminal bool
		want     bool
	}{
		{"windows", true, true},
		{"windows", false, true},
		{"linux", true, false},
		{"linux", false, true},
		{"darwin", true, false},
		{"darwin", false, true},
	}
	for _, tc := range cases {
		if got := shouldUsePlain(tc.goos, tc.terminal); got != tc.want {
			t.Errorf("shouldUsePlain(%q, %v) = %v, want %v",
				tc.goos, tc.terminal, got, tc.want)
		}
	}
}

// TestBaseTracker_NonTTY_PrintsOneFinalLinePerItem verifies the plain
// fallback: with no TTY, live rewrites are suppressed and Stop prints
// exactly one plain line per item with its final status.
func TestBaseTracker_NonTTY_PrintsOneFinalLinePerItem(t *testing.T) {
	var out bytes.Buffer
	tr := New([]string{"alpha", "beta", "gamma"}, Config[TestStatus]{
		DefaultStatus: StatusPending,
		StatusConfig:  testStatusConfig,
		Output:        &out,
	})

	if !tr.IsPlain() {
		t.Fatal("expected plain mode for a non-terminal output")
	}

	if err := tr.Start(); err != nil {
		t.Fatalf("Start() failed: %v", err)
	}

	// Several status changes per item: without a TTY these must not
	// produce any output while running.
	tr.UpdateStatus("alpha", StatusRunning, "")
	tr.UpdateStatus("alpha", StatusDone, "")
	tr.UpdateStatus("beta", StatusRunning, "")
	tr.UpdateStatus("beta", StatusError, "boom")
	tr.UpdateStatus("gamma", StatusDone, "")

	if out.Len() != 0 {
		t.Fatalf("expected no output before Stop in plain mode, got %q", out.String())
	}

	tr.Stop()

	lines := strings.Split(strings.TrimSuffix(out.String(), "\n"), "\n")
	if len(lines) != 3 {
		t.Fatalf("expected exactly 3 final lines, got %d: %q", len(lines), out.String())
	}

	for _, want := range []string{"alpha", "beta", "gamma"} {
		found := false
		for _, line := range lines {
			if strings.Contains(line, want) {
				found = true
				break
			}
		}
		if !found {
			t.Errorf("expected a final line for %q, got %q", want, out.String())
		}
	}

	if !strings.Contains(out.String(), "Done") {
		t.Errorf("expected final lines to carry the final status, got %q", out.String())
	}
	if strings.Contains(out.String(), "\x1b") {
		t.Errorf("expected no ANSI escape sequences in plain output, got %q", out.String())
	}

	// A second Stop must not print the lines again.
	tr.Stop()
	lines = strings.Split(strings.TrimSuffix(out.String(), "\n"), "\n")
	if len(lines) != 3 {
		t.Errorf("expected still 3 lines after a second Stop, got %d", len(lines))
	}
}

// TestBaseTracker_RenderThrottling_CoalescesFastUpdates verifies that status
// changes arriving faster than the render interval do not each redraw.
func TestBaseTracker_RenderThrottling_CoalescesFastUpdates(t *testing.T) {
	var out bytes.Buffer
	tr := New([]string{"alpha"}, Config[TestStatus]{
		DefaultStatus:     StatusPending,
		StatusConfig:      testStatusConfig,
		Output:            &out,
		MinRenderInterval: time.Hour,
	})

	if err := tr.Start(); err != nil {
		t.Fatalf("Start() failed: %v", err)
	}
	rendersAfterStart := tr.RenderCount()

	tr.UpdateStatus("alpha", StatusRunning, "")
	tr.UpdateStatus("alpha", StatusDone, "")
	tr.UpdateStatus("alpha", StatusRunning, "")
	tr.UpdateStatus("alpha", StatusDone, "")
	tr.UpdateStatus("alpha", StatusError, "boom")

	if got := tr.RenderCount(); got != rendersAfterStart {
		t.Errorf("expected no extra renders within the interval, got %d renders after %d",
			got, rendersAfterStart)
	}

	tr.Stop()

	// The final state must still be visible despite throttling.
	if !strings.Contains(out.String(), "Error") {
		t.Errorf("expected Stop to flush the newest state, got %q", out.String())
	}
}

// TestBaseTracker_RenderThrottling_RendersWhenIntervalElapsed verifies that
// with a tiny interval every change redraws.
func TestBaseTracker_RenderThrottling_RendersWhenIntervalElapsed(t *testing.T) {
	var out bytes.Buffer
	tr := New([]string{"alpha"}, Config[TestStatus]{
		DefaultStatus:     StatusPending,
		StatusConfig:      testStatusConfig,
		Output:            &out,
		MinRenderInterval: time.Nanosecond,
	})

	if err := tr.Start(); err != nil {
		t.Fatalf("Start() failed: %v", err)
	}

	tr.UpdateStatus("alpha", StatusRunning, "")
	tr.UpdateStatus("alpha", StatusDone, "")
	tr.UpdateStatus("alpha", StatusRunning, "")
	tr.UpdateStatus("alpha", StatusDone, "")
	tr.UpdateStatus("alpha", StatusError, "boom")

	// Start renders once; each of the 5 changes should render as well.
	if got := tr.RenderCount(); got < 5 {
		t.Errorf("expected at least 5 renders with a tiny interval, got %d", got)
	}

	tr.Stop()
}

// TestBaseTracker_Snapshot_ReturnsCurrentStateInOrder verifies Snapshot
// reflects the latest status of every item, in display order.
func TestBaseTracker_Snapshot_ReturnsCurrentStateInOrder(t *testing.T) {
	tr := New([]string{"alpha", "beta"}, Config[TestStatus]{
		DefaultStatus: StatusPending,
		StatusConfig:  testStatusConfig,
	})

	tr.UpdateStatus("beta", StatusDone, "")
	tr.UpdateStatus("alpha", StatusRunning, "working")

	snapshot := tr.Snapshot()
	if len(snapshot) != 2 {
		t.Fatalf("expected 2 items in snapshot, got %d", len(snapshot))
	}
	if snapshot[0].Name != "alpha" || snapshot[0].Status != StatusRunning {
		t.Errorf("unexpected first snapshot item: %+v", snapshot[0])
	}
	if snapshot[1].Name != "beta" || snapshot[1].Status != StatusDone {
		t.Errorf("unexpected second snapshot item: %+v", snapshot[1])
	}
}

// TestFormatStatus_LongNameKeepsSpaceBeforeStatus verifies that names
// longer than NamePadding (30) still get at least one space before the
// status text. Go's %-30s pads short names but never truncates long ones
// and adds no separator, so without an explicit space the status glued
// to the name ("github_com_hashload_bpl-identifierInstalled").
func TestFormatStatus_LongNameKeepsSpaceBeforeStatus(t *testing.T) {
	longName := "github_com_hashload_bpl-identifier" // 34 chars > NamePadding (30)
	progress := &ItemProgress[TestStatus]{Name: longName, Status: StatusDone}

	mkTracker := func() *BaseTracker[TestStatus] {
		return New([]string{longName}, Config[TestStatus]{
			DefaultStatus: StatusPending,
			StatusConfig:  testStatusConfig,
		})
	}

	plain := mkTracker().formatStatusPlain(progress)
	if !strings.Contains(plain, longName+" Done") {
		t.Errorf("formatStatusPlain() = %q, want a space between the name and the status", plain)
	}

	tty := stripANSI(mkTracker().formatStatus(progress))
	if !strings.Contains(tty, longName+" Done") {
		t.Errorf("formatStatus() = %q, want a space between the name and the status", tty)
	}

	// With a message the status must be separated too ("Skipped no projects").
	progress.Message = "no projects"
	plain = mkTracker().formatStatusPlain(progress)
	if !strings.Contains(plain, longName+" Done no projects") {
		t.Errorf("formatStatusPlain() with message = %q, want a space between the name and the status", plain)
	}
}

// TestBaseTracker_NonTTY_StreamsFinalLines verifies the plain-mode
// streaming: when IsFinal is provided, an item's final line is printed
// as soon as it reaches a final status, instead of waiting for Stop.
// Stop then prints only the items that never reached a final status,
// so every item still appears exactly once.
func TestBaseTracker_NonTTY_StreamsFinalLines(t *testing.T) {
	var out bytes.Buffer
	tr := New([]string{"alpha", "beta", "gamma"}, Config[TestStatus]{
		DefaultStatus: StatusPending,
		StatusConfig:  testStatusConfig,
		Output:        &out,
		IsFinal: func(s TestStatus) bool {
			return s == StatusDone || s == StatusError
		},
	})

    if !tr.IsPlain() {
		t.Fatal("expected plain mode for a non-terminal output")
	}

    if err := tr.Start(); err != nil {
            t.Fatalf("Start() failed: %v", err)   
    }

    tr.UpdateStatus("alpha", StatusRunning, "")
    if out.Len() != 0 {
		t.Fatalf("expected no output for a non-final status, got %q", out.String())
	}

	tr.UpdateStatus("alpha", StatusDone, "")
	if !strings.Contains(out.String(), "alpha") {
		t.Fatalf("expected alpha's final line right after it completed, got %q", out.String())
	}
	
	tr.UpdateStatus("beta", StatusError, "boom")
	tr.UpdateStatus("gamma", StatusRunning, "")
	
	tr.Stop()
	
	lines := strings.Split(strings.TrimSuffix(out.String(), "\n"), "\n")
	if len(lines) != 3 {
		t.Fatalf("expected exactly 3 final lines, got %d: %q", len(lines), out.String())
	}
	for _, want := range []string{"alpha", "beta", "gamma"} {
		count := 0
		for _, line := range lines {
			if strings.Contains(line, want) {
				count++
			}
		}
		if count != 1 {
			t.Errorf("expected exactly one final line for %q, got %d in %q", want, count, out.String())
		}
	}
}
