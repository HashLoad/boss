package registryadapter_test

import (
	"testing"

	registry "github.com/hashload/boss/internal/adapters/secondary/registry"
)

// TestGetDetectedDelphis_QuickWins_EmptyOnLinux covers GetDetectedDelphis
// and its Unix stub: on Linux there is no registry to query, so detection
// returns an empty list instead of failing.
func TestGetDetectedDelphis_QuickWins_EmptyOnLinux(t *testing.T) {
	if got := registry.GetDetectedDelphis(); len(got) != 0 {
		t.Errorf("GetDetectedDelphis() = %v, want an empty list on Linux", got)
	}
}
