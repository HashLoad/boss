package msg_test

import (
	"fmt"
	"testing"

	"github.com/hashload/boss/pkg/msg"
)

type recordingStopper struct {
	stops int
}

func (s *recordingStopper) Stop() {
	s.stops++
}

func TestMessenger_Warn_DeferredHandler_AccumulatesInsteadOfPrinting(t *testing.T) {
	m := msg.NewMessenger()

	var received []string
	m.SetDeferredHandler(func(format string, args ...any) {
		received = append(received, fmt.Sprintf(format, args...))
	})

	m.Warn("something %s", "happened")

	if len(received) != 1 {
		t.Fatalf("expected 1 deferred warning, got %d", len(received))
	}
	if received[0] != "something happened" {
		t.Errorf("expected formatted warning, got %q", received[0])
	}
}

func TestMessenger_Warn_DeferredHandler_PreservesQuietMode(t *testing.T) {
	m := msg.NewMessenger()
	m.SetQuietMode(true)
	m.SetDeferredHandler(func(string, ...any) {})

	m.Warn("suppressed warning")

	if !m.IsQuietMode() {
		t.Error("expected quiet mode to stay on after a deferred warning")
	}
}

func TestMessenger_Err_DeferredHandler_DoesNotStopTracker(t *testing.T) {
	m := msg.NewMessenger()
	stopper := &recordingStopper{}
	m.SetProgressTracker(stopper)

	var received []string
	m.SetDeferredHandler(func(format string, args ...any) {
		received = append(received, fmt.Sprintf(format, args...))
	})

	m.Err("non-fatal error %d", 1)

	if stopper.stops != 0 {
		t.Errorf("expected the tracker to keep running, Stop called %d times", stopper.stops)
	}
	if !m.HasErrored() {
		t.Error("expected HasErrored() to be true after a deferred error")
	}
	if len(received) != 1 || received[0] != "non-fatal error 1" {
		t.Errorf("expected the error to be deferred, got %v", received)
	}

	// Clearing the handler restores the old behavior: the next error
	// stops the tracker and is printed.
	m.SetDeferredHandler(nil)
	m.Err("fatal error")
	if stopper.stops != 1 {
		t.Errorf("expected the tracker to be stopped once, got %d stops", stopper.stops)
	}
}

func TestMessenger_Warn_NoHandler_PrintsAndRestoresQuietMode(t *testing.T) {
	m := msg.NewMessenger()
	m.SetQuietMode(true)

	// Prints one warning line to stdout; the assertion is that quiet mode
	// is restored afterwards, as before.
	m.Warn("visible warning")

	if !m.IsQuietMode() {
		t.Error("expected quiet mode to be restored after Warn")
	}
}
