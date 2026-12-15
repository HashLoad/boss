//nolint:testpackage // Testing internal functions
package cli

import (
	"regexp"
	"strings"
	"testing"
)

func TestDepPrefix(t *testing.T) {
	cases := []struct {
		in   string
		want string
	}{
		{"github.com/hashload/horse", "github.com"},
		{"gitlab.com/acme/lib", "gitlab.com"},
		{"git@github.com:hashload/horse", "git@github.com"},
		{"horse", "horse"},
	}
	for _, tc := range cases {
		if got := depPrefix(tc.in); got != tc.want {
			t.Errorf("depPrefix(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestGenerateBranchName(t *testing.T) {
	re := regexp.MustCompile(`^pubpascal/patch-[0-9a-f]{16}$`)
	first := generateBranchName()
	if !re.MatchString(first) {
		t.Fatalf("generateBranchName() = %q, want pubpascal/patch-<16 hex chars>", first)
	}
	second := generateBranchName()
	if second == first {
		t.Fatal("generateBranchName() returned the same value twice")
	}
	if !strings.HasPrefix(second, "pubpascal/patch-") {
		t.Fatalf("generateBranchName() = %q, missing pubpascal/patch- prefix", second)
	}
}
