//nolint:testpackage // Testing internal functions
package compiler

import "testing"

func TestNewBuildTracker_EmptyUsesNullTracker(t *testing.T) {
	tracker := NewBuildTracker(nil)
	if tracker == nil {
		t.Fatal("NewBuildTracker(nil) returned nil")
	}
	// No-op calls on the null tracker must not panic.
	tracker.SetBuilding("a", "proj")
	tracker.SetSuccess("a")
	tracker.SetFailed("a", "boom")
	tracker.SetSkipped("a", "reason")
	tracker.Stop()
}

func TestBuildTracker_StatusTransitions(t *testing.T) {
	tracker := NewBuildTracker([]string{"a", "b", "a"}) // duplicate "a" is deduped
	if got := tracker.Count(); got != 2 {
		t.Fatalf("Count() = %d, want 2 (duplicates deduped)", got)
	}

	tracker.SetBuilding("a", "myproject")
	if status, ok := tracker.GetStatus("a"); !ok || status != BuildStatusBuilding {
		t.Fatalf("GetStatus(a) = (%v, %v) after SetBuilding, want (Building, true)", status, ok)
	}
	tracker.SetSuccess("b")
	if status, ok := tracker.GetStatus("b"); !ok || status != BuildStatusSuccess {
		t.Fatalf("GetStatus(b) = (%v, %v) after SetSuccess, want (Success, true)", status, ok)
	}
	tracker.SetFailed("a", "compile error")
	if status, ok := tracker.GetStatus("a"); !ok || status != BuildStatusFailed {
		t.Fatalf("GetStatus(a) = (%v, %v) after SetFailed, want (Failed, true)", status, ok)
	}
	tracker.SetSkipped("b", "no projects")
	if status, ok := tracker.GetStatus("b"); !ok || status != BuildStatusSkipped {
		t.Fatalf("GetStatus(b) = (%v, %v) after SetSkipped, want (Skipped, true)", status, ok)
	}
	tracker.Stop()
}
