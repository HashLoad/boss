//nolint:testpackage // Testing internal implementation details
package tracker

import (
	"bytes"
	"strings"
	"testing"
	"time"
)

// TestNullTracker_QuickWins_SnapshotIsPlainRenderCount covers the three
// NullTracker accessors that actually contain statements. Stop,
// UpdateStatus and AddItem have empty bodies, so calling them adds no
// coverage; they are already exercised by the DoesNotPanic tests.
func TestNullTracker_QuickWins_SnapshotIsPlainRenderCount(t *testing.T) {
	nt := NewNull[TestStatus]()

	if got := nt.Snapshot(); got != nil {
		t.Errorf("Snapshot() = %v, want nil", got)
	}
	if got := nt.IsPlain(); got {
		t.Errorf("IsPlain() = %v, want false", got)
	}
	if got := nt.RenderCount(); got != 0 {
		t.Errorf("RenderCount() = %d, want 0", got)
	}
}

// TestBaseTracker_QuickWins_Disabled_StartAndStopAreNoops covers the
// early returns in Start and Stop for a disabled tracker (created with
// no items).
func TestBaseTracker_QuickWins_Disabled_StartAndStopAreNoops(t *testing.T) {
	tr := New([]string{}, Config[TestStatus]{
		DefaultStatus: StatusPending,
		StatusConfig:  testStatusConfig,
	})

	if err := tr.Start(); err != nil {
		t.Errorf("Start() on a disabled tracker = %v, want nil", err)
	}
	// Must not panic and must not change state.
	tr.Stop()
	if got := tr.RenderCount(); got != 0 {
		t.Errorf("RenderCount() = %d, want 0", got)
	}
}

// TestBaseTracker_QuickWins_StartTwice_SecondIsNoop covers the
// already-started guard in Start: the second call returns nil without
// rendering again.
func TestBaseTracker_QuickWins_StartTwice_SecondIsNoop(t *testing.T) {
	var out bytes.Buffer
	tr := New([]string{"alpha"}, Config[TestStatus]{
		DefaultStatus: StatusPending,
		StatusConfig:  testStatusConfig,
		Output:        &out,
	})

	if err := tr.Start(); err != nil {
		t.Fatalf("first Start() failed: %v", err)
	}
	if got := tr.RenderCount(); got != 1 {
		t.Fatalf("RenderCount() after first Start() = %d, want 1", got)
	}

	if err := tr.Start(); err != nil {
		t.Errorf("second Start() = %v, want nil", err)
	}
	if got := tr.RenderCount(); got != 1 {
		t.Errorf("RenderCount() after second Start() = %d, want still 1", got)
	}

	tr.Stop()
}

// TestBaseTracker_QuickWins_TerminalMode_RenderLoopAndStopFlush drives
// the non-plain (terminal) path end to end without a real TTY: the
// plain flag is forced off on the test tracker, so Start takes the
// pterm area branch, the ticker-backed renderLoop flushes a throttled
// update, and Stop flushes a still-pending render before stopping the
// area. The area printer only writes ANSI escapes to stdout, which the
// test runner captures.
func TestBaseTracker_QuickWins_TerminalMode_RenderLoopAndStopFlush(t *testing.T) {
	var out bytes.Buffer
	tr := New([]string{"alpha"}, Config[TestStatus]{
		DefaultStatus:     StatusPending,
		StatusConfig:      testStatusConfig,
		Output:            &out,
		MinRenderInterval: 200 * time.Millisecond,
	})
	// Force terminal mode: a bytes.Buffer is never a TTY, so New would
	// otherwise select plain mode.
	tr.plain = false
	defer tr.Stop()

	if err := tr.Start(); err != nil {
		t.Fatalf("Start() failed: %v", err)
	}
	if tr.IsPlain() {
		t.Fatal("expected non-plain mode after forcing plain=false")
	}
	rendersAfterStart := tr.RenderCount()
	if rendersAfterStart != 1 {
		t.Fatalf("RenderCount() after Start() = %d, want 1", rendersAfterStart)
	}

	// This update arrives inside the render interval, so it is
	// throttled: no immediate render, pendingRender is set instead.
	tr.UpdateStatus("alpha", StatusRunning, "")
	if got := tr.RenderCount(); got != rendersAfterStart {
		t.Fatalf("RenderCount() after throttled update = %d, want still %d", got, rendersAfterStart)
	}

	// Wait past one ticker interval so renderLoop flushes the pending
	// render. The next tick is ~150ms away, leaving a wide margin.
	time.Sleep(300 * time.Millisecond)
	if got := tr.RenderCount(); got <= rendersAfterStart {
		t.Fatalf("expected renderLoop to flush the throttled update, RenderCount() = %d, want > %d",
			got, rendersAfterStart)
	}

	// A second throttled update, stopped before the next tick, so Stop
	// itself must flush it through the area branch.
	tr.UpdateStatus("alpha", StatusDone, "finished")
	tr.Stop()

	if !tr.IsStopped() {
		t.Error("expected tracker to be stopped after Stop()")
	}
	// Plain final lines are only printed in plain mode.
	if out.Len() != 0 {
		t.Errorf("expected no plain output in terminal mode, got %q", out.String())
	}
}

// TestBaseTracker_QuickWins_AddItem_OrderAlreadyContains_ReturnsEarly
// covers the defensive guard in AddItem: the name is already in the
// display order (set up directly here, since the public API keeps items
// and order in sync), so the item is recorded but not appended twice
// and no render happens.
func TestBaseTracker_QuickWins_AddItem_OrderAlreadyContains_ReturnsEarly(t *testing.T) {
	tr := New([]string{"alpha"}, Config[TestStatus]{
		DefaultStatus: StatusPending,
		StatusConfig:  testStatusConfig,
	})
	tr.order = append(tr.order, "beta")

	tr.AddItem("beta")

	if got := tr.Count(); got != 2 {
		t.Errorf("Count() = %d, want 2", got)
	}
	betaCount := 0
	for _, name := range tr.order {
		if name == "beta" {
			betaCount++
		}
	}
	if betaCount != 1 {
		t.Errorf("order contains %q %d times, want exactly once: %v", "beta", betaCount, tr.order)
	}
	if got := tr.RenderCount(); got != 0 {
		t.Errorf("RenderCount() = %d, want 0 (early return must skip render)", got)
	}
}

// TestBaseTracker_QuickWins_Render_WhenStopped_ReturnsEarly covers the
// stopped guard at the top of render.
func TestBaseTracker_QuickWins_Render_WhenStopped_ReturnsEarly(t *testing.T) {
	var out bytes.Buffer
	tr := New([]string{"alpha"}, Config[TestStatus]{
		DefaultStatus: StatusPending,
		StatusConfig:  testStatusConfig,
		Output:        &out,
	})

	if err := tr.Start(); err != nil {
		t.Fatalf("Start() failed: %v", err)
	}
	rendersAfterStart := tr.RenderCount()
	tr.Stop()

	tr.render()

	if got := tr.RenderCount(); got != rendersAfterStart {
		t.Errorf("RenderCount() after render() on a stopped tracker = %d, want %d",
			got, rendersAfterStart)
	}
}

// TestBaseTracker_QuickWins_Render_NonTerminalWithoutArea_ReturnsEarly
// covers the guard in render for a non-plain tracker whose area printer
// was never started.
func TestBaseTracker_QuickWins_Render_NonTerminalWithoutArea_ReturnsEarly(t *testing.T) {
	tr := New([]string{"alpha"}, Config[TestStatus]{
		DefaultStatus: StatusPending,
		StatusConfig:  testStatusConfig,
	})
	tr.plain = false

	tr.render()

	if got := tr.RenderCount(); got != 0 {
		t.Errorf("RenderCount() = %d, want 0", got)
	}
}

// TestBaseTracker_QuickWins_Render_UnchangedContent_ReturnsEarly covers
// the content-equality guard in render: an update that changes nothing
// must not count as a render.
func TestBaseTracker_QuickWins_Render_UnchangedContent_ReturnsEarly(t *testing.T) {
	var out bytes.Buffer
	tr := New([]string{"alpha"}, Config[TestStatus]{
		DefaultStatus: StatusPending,
		StatusConfig:  testStatusConfig,
		Output:        &out,
	})

	if err := tr.Start(); err != nil {
		t.Fatalf("Start() failed: %v", err)
	}
	rendersAfterStart := tr.RenderCount()

	// Same status and message as the initial state: the rendered
	// content is identical to the last render.
	tr.UpdateStatus("alpha", StatusPending, "")

	if got := tr.RenderCount(); got != rendersAfterStart {
		t.Errorf("RenderCount() after a no-op update = %d, want %d", got, rendersAfterStart)
	}

	tr.Stop()
}

// TestBaseTracker_QuickWins_BuildContent_SkipsDuplicateOrderEntries
// covers the seen-name guard in buildContent.
func TestBaseTracker_QuickWins_BuildContent_SkipsDuplicateOrderEntries(t *testing.T) {
	tr := New([]string{"alpha", "beta"}, Config[TestStatus]{
		DefaultStatus: StatusPending,
		StatusConfig:  testStatusConfig,
	})
	tr.order = append(tr.order, "alpha")

	tr.mu.Lock()
	content := tr.buildContent()
	tr.mu.Unlock()

	lines := strings.Split(strings.TrimSuffix(content, "\n"), "\n")
	if len(lines) != 2 {
		t.Errorf("buildContent() produced %d lines, want 2: %q", len(lines), content)
	}
}

// TestBaseTracker_QuickWins_PrintFinalLines_SkipsMissingAndNilItems
// covers the skip guard in printFinalLines: an order entry with no item
// and an order entry whose item is nil must not produce a line (or a
// panic).
func TestBaseTracker_QuickWins_PrintFinalLines_SkipsMissingAndNilItems(t *testing.T) {
	var out bytes.Buffer
	tr := New([]string{"alpha"}, Config[TestStatus]{
		DefaultStatus: StatusPending,
		StatusConfig:  testStatusConfig,
		Output:        &out,
	})
	tr.order = append(tr.order, "ghost", "nilitem")
	tr.items["nilitem"] = nil

	tr.Stop()

	lines := strings.Split(strings.TrimSuffix(out.String(), "\n"), "\n")
	if len(lines) != 1 {
		t.Fatalf("expected exactly 1 final line, got %d: %q", len(lines), out.String())
	}
	if !strings.Contains(lines[0], "alpha") {
		t.Errorf("expected the final line to be for %q, got %q", "alpha", lines[0])
	}
}

// TestBaseTracker_QuickWins_FormatStatusPlain_UnknownStatus covers the
// fallback formatter in formatStatusPlain for a status missing from the
// config.
func TestBaseTracker_QuickWins_FormatStatusPlain_UnknownStatus(t *testing.T) {
	tr := New([]string{"alpha"}, Config[TestStatus]{
		DefaultStatus: StatusPending,
		StatusConfig:  testStatusConfig,
	})
	unknown := &ItemProgress[TestStatus]{Name: "alpha", Status: TestStatus(99)}

	got := tr.formatStatusPlain(unknown)
	if !strings.Contains(got, "?") || !strings.Contains(got, "Unknown") {
		t.Errorf("formatStatusPlain() with unknown status = %q, want \"?\" and \"Unknown\"", got)
	}

	unknown.Message = "some detail"
	got = tr.formatStatusPlain(unknown)
	if !strings.Contains(got, "Unknown some detail") {
		t.Errorf("formatStatusPlain() with message = %q, want \"Unknown some detail\"", got)
	}
}

// TestBaseTracker_QuickWins_FormatStatus_UnknownStatus covers the
// fallback formatter in formatStatus for a status missing from the
// config.
func TestBaseTracker_QuickWins_FormatStatus_UnknownStatus(t *testing.T) {
	tr := New([]string{"alpha"}, Config[TestStatus]{
		DefaultStatus: StatusPending,
		StatusConfig:  testStatusConfig,
	})
	unknown := &ItemProgress[TestStatus]{Name: "alpha", Status: TestStatus(99)}

	got := stripANSI(tr.formatStatus(unknown))
	if !strings.Contains(got, "?") || !strings.Contains(got, "Unknown") {
		t.Errorf("formatStatus() with unknown status = %q, want \"?\" and \"Unknown\"", got)
	}
}
