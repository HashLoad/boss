//nolint:testpackage // Testing internal functions
package dcp

import (
	"strings"
	"testing"
)

// TestInjectDcps_QuickWins_TrailingCommaBody covers the branch of injectDcps
// that appends a new dependency when the requires body already ends with a
// comma.
func TestInjectDcps_QuickWins_TrailingCommaBody(t *testing.T) {
	content := "package Sample;\n\nrequires\n  rtl,\n;\n\ncontains\n  unit1 in 'unit1.pas';\n\nend."

	result, changed := injectDcps(content, []string{"newlib.dcp"})
	if !changed {
		t.Fatal("injectDcps() changed = false, want true")
	}
	if !strings.Contains(result, "newlib.dcp{BOSS}") {
		t.Errorf("injectDcps() result missing new dependency:\n%s", result)
	}
	if !strings.Contains(result, "rtl,") {
		t.Errorf("injectDcps() result dropped the existing dependency:\n%s", result)
	}
}

// TestInjectDcps_QuickWins_EmptyBody covers the branch of injectDcps that
// appends a new dependency when the requires section body is empty.
func TestInjectDcps_QuickWins_EmptyBody(t *testing.T) {
	content := "package Sample;\n\nrequires\n;\n\ncontains\n  unit1 in 'unit1.pas';\n\nend."

	result, changed := injectDcps(content, []string{"newlib.dcp"})
	if !changed {
		t.Fatal("injectDcps() changed = false, want true")
	}
	if !strings.Contains(result, "newlib.dcp{BOSS}") {
		t.Errorf("injectDcps() result missing new dependency:\n%s", result)
	}
}

// TestInjectDcps_QuickWins_EmptyBodyMultipleDeps covers the empty-body branch
// with more than one new dependency.
func TestInjectDcps_QuickWins_EmptyBodyMultipleDeps(t *testing.T) {
	content := "package Sample;\n\nrequires\n;\n\nend."

	result, changed := injectDcps(content, []string{"first.dcp", "second.dcp"})
	if !changed {
		t.Fatal("injectDcps() changed = false, want true")
	}
	if !strings.Contains(result, "first.dcp{BOSS}") || !strings.Contains(result, "second.dcp{BOSS}") {
		t.Errorf("injectDcps() result missing dependencies:\n%s", result)
	}
}
