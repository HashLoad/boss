//nolint:testpackage // Testing internal implementation details
package version

import (
	"testing"
)

// TestGetVersion_QuickWins_WithMetadata covers the metadata branch of
// GetVersion: when build metadata is set, it is appended to the version.
func TestGetVersion_QuickWins_WithMetadata(t *testing.T) {
	saved := metadata
	metadata = "test-meta"
	defer func() { metadata = saved }()

	if got := GetVersion(); got != "v0.0.1+test-meta" {
		t.Errorf("GetVersion() = %q, want %q", got, "v0.0.1+test-meta")
	}
}
