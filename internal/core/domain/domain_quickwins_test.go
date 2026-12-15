package domain_test

import (
	"testing"

	"github.com/Masterminds/semver/v3"
	"github.com/hashload/boss/internal/core/domain"
	"github.com/hashload/boss/pkg/env"
)

// TestParseConstraint_QuickWins_NpmHyphenRangeFallback covers the npm-style
// hyphen-range conversion branch of ParseConstraint.
//
// Masterminds parses plain hyphen ranges natively ("1.0.0 - 2.0.0"), so the
// conversion only runs for ranges it rejects. The reachable cases are
// ranges whose end has more than four parts: after four-part normalization
// the end is still invalid ("2.0.0.0"), so the converted ">= / <=" form is
// invalid too and the conversion returns an error — but the branch itself
// (rewrite + log + re-parse attempt) is exercised.
func TestParseConstraint_QuickWins_NpmHyphenRangeFallback(t *testing.T) {
	for _, constraint := range []string{"1.0.0 - 2.0.0.0.0", "1.0.0 - 2.0.0.1.2"} {
		if _, err := domain.ParseConstraint(constraint); err == nil {
			t.Errorf("ParseConstraint(%q) expected error, got nil", constraint)
		}
	}
}

// TestParseConstraint_QuickWins_NpmAndConversion covers the
// ConvertNpmConstraint fallback: "&&" is not valid Masterminds syntax, so
// the constraint is rewritten with a space separator.
func TestParseConstraint_QuickWins_NpmAndConversion(t *testing.T) {
	constraint, err := domain.ParseConstraint(">=1.0.0 && <2.0.0")
	if err != nil {
		t.Fatalf("ParseConstraint() error = %v", err)
	}
	if constraint == nil {
		t.Fatal("ParseConstraint() returned nil constraint")
	}

	// The rewritten constraint must accept 1.5.0 and reject 2.0.0.
	v150 := semver.MustParse("1.5.0")
	if !constraint.Check(v150) {
		t.Error("rewritten constraint should accept 1.5.0")
	}
	v200 := semver.MustParse("2.0.0")
	if constraint.Check(v200) {
		t.Error("rewritten constraint should reject 2.0.0")
	}
}

// TestParseConstraint_QuickWins_Invalid covers the final error return: a
// constraint that parses nowhere and converts to nothing is rejected.
func TestParseConstraint_QuickWins_Invalid(t *testing.T) {
	for _, bad := range []string{"!!!bogus!!!", "not a version", ">=<1.0.0"} {
		if _, err := domain.ParseConstraint(bad); err == nil {
			t.Errorf("ParseConstraint(%q) expected error, got nil", bad)
		}
	}
}

// TestDependency_GetURL_QuickWins_GitAtPrefix covers the git@ prefix branch
// of GetURL: a repository already in SSH form is returned unchanged.
func TestDependency_GetURL_QuickWins_GitAtPrefix(t *testing.T) {
	dep := domain.Dependency{Repository: "git@example.com:owner/repo"}
	if got := dep.GetURL(); got != "git@example.com:owner/repo" {
		t.Errorf("GetURL() = %q, want the repository unchanged", got)
	}
}

// TestDependency_GetURL_QuickWins_AuthSSH covers the configured-auth branch
// of GetURL: when the global configuration has an SSH auth entry for the
// repository host, the SSH URL is returned.
func TestDependency_GetURL_QuickWins_AuthSSH(t *testing.T) {
	cfg := env.GlobalConfiguration()
	if cfg == nil {
		t.Skip("no global configuration available")
	}
	savedAuth := cfg.Auth
	defer func() { cfg.Auth = savedAuth }()

	cfg.Auth = map[string]*env.Auth{
		"example.com": {UseSSH: true},
	}

	dep := domain.Dependency{Repository: "example.com/owner/repo"}
	if got := dep.GetURL(); got != "git@example.com:owner/repo" {
		t.Errorf("GetURL() = %q, want %q", got, "git@example.com:owner/repo")
	}
}

// TestDependency_GetURL_QuickWins_AuthNoSSH covers the configured-auth
// branch when the auth entry does not request SSH: the plain HTTPS URL is
// returned.
func TestDependency_GetURL_QuickWins_AuthNoSSH(t *testing.T) {
	cfg := env.GlobalConfiguration()
	if cfg == nil {
		t.Skip("no global configuration available")
	}
	savedAuth := cfg.Auth
	defer func() { cfg.Auth = savedAuth }()

	cfg.Auth = map[string]*env.Auth{
		"example.com": {UseSSH: false},
	}

	dep := domain.Dependency{Repository: "example.com/owner/repo"}
	if got := dep.GetURL(); got != "https://example.com/owner/repo" {
		t.Errorf("GetURL() = %q, want %q", got, "https://example.com/owner/repo")
	}
}

// TestDependency_Name_QuickWins_LocalRoot covers the "local" fallback of
// Name: a local dependency whose resolved folder has no name (the filesystem
// root) is named "local".
func TestDependency_Name_QuickWins_LocalRoot(t *testing.T) {
	t.Chdir("/")

	dep := domain.Dependency{Repository: ".."}
	if got := dep.Name(); got != "local" {
		t.Errorf("Name() = %q, want %q", got, "local")
	}
}

// TestDependency_ShortName_QuickWins_Local covers the local branch of
// ShortName: a local dependency short name is its folder name.
func TestDependency_ShortName_QuickWins_Local(t *testing.T) {
	dep := domain.Dependency{Repository: "./libs/foo"}
	if got := dep.ShortName(); got != "foo" {
		t.Errorf("ShortName() = %q, want %q", got, "foo")
	}
}
