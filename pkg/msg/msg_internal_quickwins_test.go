//nolint:testpackage // Testing internal implementation details
package msg

import (
	"testing"
)

// quickWinsFakeTracker is a Stoppable that records whether Stop was called.
type quickWinsFakeTracker struct {
	stopped bool
}

// Stop implements Stoppable.
func (f *quickWinsFakeTracker) Stop() {
	f.stopped = true
}

// TestMessenger_Warn_QuickWins_LogLevelZero covers the early return of Warn
// when the log level is below WARN. Level zero is only reachable by setting
// the unexported field directly, so this test lives in the internal package.
func TestMessenger_Warn_QuickWins_LogLevelZero(_ *testing.T) {
	m := NewMessenger()
	m.logLevel = 0

	// Must return without printing and without panicking.
	m.Warn("suppressed warning")
}

// TestSetProgressTracker_QuickWins_PackageLevel covers the package-level
// SetProgressTracker function: with a tracker set, Err stops the tracker
// before printing. Global state is fully restored afterwards.
func TestSetProgressTracker_QuickWins_PackageLevel(t *testing.T) {
	savedTracker := defaultMsg.progressTracker
	savedHandler := defaultMsg.deferredHandler
	savedHasError := defaultMsg.hasError
	savedLevel := defaultMsg.logLevel
	savedQuiet := defaultMsg.quietMode
	defer func() {
		defaultMsg.progressTracker = savedTracker
		defaultMsg.deferredHandler = savedHandler
		defaultMsg.hasError = savedHasError
		defaultMsg.logLevel = savedLevel
		defaultMsg.quietMode = savedQuiet
	}()

	tracker := &quickWinsFakeTracker{}
	SetProgressTracker(tracker)
	LogLevel(INFO)

	Err("tracker error %s", "quickwins")

	if !tracker.stopped {
		t.Error("Err() should have stopped the progress tracker")
	}
	if defaultMsg.progressTracker != nil {
		t.Error("Err() should have cleared the progress tracker")
	}
}
