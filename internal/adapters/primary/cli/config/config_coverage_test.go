//nolint:testpackage // Testing internal functions
package config

import "testing"

func TestBoolToMode(t *testing.T) {
	if got := boolToMode(true); got != "embedded" {
		t.Fatalf("boolToMode(true) = %q, want %q", got, "embedded")
	}
	if got := boolToMode(false); got != "native" {
		t.Fatalf("boolToMode(false) = %q, want %q", got, "native")
	}
}

func TestFormatBytes(t *testing.T) {
	cases := []struct {
		bytes int64
		want  string
	}{
		{0, "0 B"},
		{1, "1 B"},
		{512, "512 B"},
		{1023, "1023 B"},
		{1024, "1.0 KB"},
		{1536, "1.5 KB"},
		{1024 * 1024, "1.0 MB"},
		{5 * 1024 * 1024, "5.0 MB"},
		{1024 * 1024 * 1024, "1.0 GB"},
		{3 * 1024 * 1024 * 1024, "3.0 GB"},
	}
	for _, tc := range cases {
		if got := formatBytes(tc.bytes); got != tc.want {
			t.Errorf("formatBytes(%d) = %q, want %q", tc.bytes, got, tc.want)
		}
	}
}
