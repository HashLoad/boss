//nolint:testpackage // Testing internal functions
package upgrade

import "testing"

// TestGoReleaserOS tests the GOOS to GoReleaser OS name mapping.
func TestGoReleaserOS(t *testing.T) {
	tests := []struct {
		goos string
		want string
	}{
		{"windows", "Windows"},
		{"darwin", "Darwin"},
		{"linux", "Linux"},
		{"freebsd", "freebsd"},
	}

	for _, tt := range tests {
		if got := goReleaserOS(tt.goos); got != tt.want {
			t.Errorf("goReleaserOS(%q) = %q, want %q", tt.goos, got, tt.want)
		}
	}
}

// TestGoReleaserArch tests the GOARCH to GoReleaser arch name mapping.
func TestGoReleaserArch(t *testing.T) {
	tests := []struct {
		goarch string
		want   string
	}{
		{"amd64", "x86_64"},
		{"386", "i386"},
		{"arm64", "arm64"},
	}

	for _, tt := range tests {
		if got := goReleaserArch(tt.goarch); got != tt.want {
			t.Errorf("goReleaserArch(%q) = %q, want %q", tt.goarch, got, tt.want)
		}
	}
}
