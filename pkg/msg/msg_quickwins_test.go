package msg_test

import (
	"testing"

	"github.com/hashload/boss/pkg/msg"
)

// TestSuccess_QuickWins_PackageLevel covers the package-level Success
// function, which delegates to the global messenger.
func TestSuccess_QuickWins_PackageLevel(_ *testing.T) {
	msg.LogLevel(msg.INFO)
	defer msg.LogLevel(msg.INFO)
	msg.Success("quick wins success")
}

// TestIsDebugMode_QuickWins_PackageLevel covers the package-level
// IsDebugMode function in both states.
func TestIsDebugMode_QuickWins_PackageLevel(t *testing.T) {
	msg.LogLevel(msg.DEBUG)
	defer msg.LogLevel(msg.INFO)
	if !msg.IsDebugMode() {
		t.Error("IsDebugMode() should be true at DEBUG level")
	}

	msg.LogLevel(msg.INFO)
	if msg.IsDebugMode() {
		t.Error("IsDebugMode() should be false at INFO level")
	}
}

// TestMessenger_IsDebugMode_QuickWins covers the Messenger.IsDebugMode
// method in both states.
func TestMessenger_IsDebugMode_QuickWins(t *testing.T) {
	m := msg.NewMessenger()

	m.LogLevel(msg.DEBUG)
	if !m.IsDebugMode() {
		t.Error("IsDebugMode() should be true at DEBUG level")
	}

	m.LogLevel(msg.INFO)
	if m.IsDebugMode() {
		t.Error("IsDebugMode() should be false at INFO level")
	}
}

// TestSetQuietMode_QuickWins_PackageLevel covers the package-level
// SetQuietMode / IsQuietMode functions.
func TestSetQuietMode_QuickWins_PackageLevel(t *testing.T) {
	msg.SetQuietMode(true)
	defer msg.SetQuietMode(false)
	if !msg.IsQuietMode() {
		t.Error("IsQuietMode() should be true after SetQuietMode(true)")
	}

	msg.SetQuietMode(false)
	if msg.IsQuietMode() {
		t.Error("IsQuietMode() should be false after SetQuietMode(false)")
	}
}

// TestMessenger_IsQuietMode_QuickWins covers the Messenger.IsQuietMode
// method.
func TestMessenger_IsQuietMode_QuickWins(t *testing.T) {
	m := msg.NewMessenger()

	m.SetQuietMode(true)
	if !m.IsQuietMode() {
		t.Error("IsQuietMode() should be true after SetQuietMode(true)")
	}

	m.SetQuietMode(false)
	if m.IsQuietMode() {
		t.Error("IsQuietMode() should be false after SetQuietMode(false)")
	}
}

// TestSetDeferredHandler_QuickWins_PackageLevel covers the package-level
// SetDeferredHandler function: with a handler set, Warn messages are
// delivered to the handler instead of printed.
func TestSetDeferredHandler_QuickWins_PackageLevel(t *testing.T) {
	var captured []string
	msg.SetDeferredHandler(func(format string, _ ...any) {
		captured = append(captured, format)
	})
	defer msg.SetDeferredHandler(nil)

	msg.LogLevel(msg.DEBUG)
	defer msg.LogLevel(msg.INFO)

	msg.Warn("deferred warning %s", "quickwins")
	if len(captured) != 1 || captured[0] != "deferred warning %s" {
		t.Errorf("deferred handler got %v, want one warning", captured)
	}

	// Clearing the handler restores normal printing.
	msg.SetDeferredHandler(nil)
	msg.Warn("printed warning")
	if len(captured) != 1 {
		t.Errorf("deferred handler got %d calls after being cleared, want 1", len(captured))
	}
}

// TestMessenger_Success_QuickWins covers the remaining Success branches:
// the early return below INFO level and the actual print at INFO level.
func TestMessenger_Success_QuickWins(_ *testing.T) {
	m := msg.NewMessenger()

	// Below INFO: Success returns without printing.
	m.LogLevel(msg.WARN)
	m.Success("suppressed success")

	// At INFO: Success prints.
	m.LogLevel(msg.INFO)
	m.Success("visible success %s", "quickwins")
}

// TestMessenger_Warn_QuickWins_QuietMode covers the quiet-mode early return
// of Warn when no deferred handler is set.
func TestMessenger_Warn_QuickWins_QuietMode(_ *testing.T) {
	m := msg.NewMessenger()
	m.LogLevel(msg.DEBUG)
	m.SetQuietMode(true)
	defer m.SetQuietMode(false)

	// Must not print and must not panic in quiet mode.
	m.Warn("suppressed warning")
}
