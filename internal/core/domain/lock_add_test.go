package domain_test

import (
	"testing"

	"github.com/hashload/boss/internal/core/domain"
)

func TestPackageLock_AddDependency(t *testing.T) {
	lock := &domain.PackageLock{Installed: map[string]domain.LockedDependency{}}
	dep := domain.ParseDependency("github.com/hashload/horse", "1.0.0")

	lock.AddDependency(dep, "1.0.0", "hash1")
	installed := lock.GetInstalled(dep)
	if installed.Version != "1.0.0" || installed.Hash != "hash1" {
		t.Fatalf("AddDependency() = %+v, want version 1.0.0 hash hash1", installed)
	}
	if !installed.Changed {
		t.Fatal("AddDependency() should mark a new dependency as Changed")
	}
	if installed.Name != dep.Name() {
		t.Fatalf("AddDependency() name = %q, want %q", installed.Name, dep.Name())
	}
	artifactLists := [][]string{
		installed.Artifacts.Bin, installed.Artifacts.Bpl,
		installed.Artifacts.Dcp, installed.Artifacts.Dcu,
	}
	for _, artifacts := range artifactLists {
		if artifacts == nil {
			t.Fatal("AddDependency() should initialize empty artifact lists, not nil")
		}
	}

	// Updating an existing entry changes version and hash, keeping the flags.
	lock.AddDependency(dep, "1.0.1", "hash2")
	updated := lock.GetInstalled(dep)
	if updated.Version != "1.0.1" || updated.Hash != "hash2" {
		t.Fatalf("AddDependency() update = %+v, want version 1.0.1 hash hash2", updated)
	}
	if !updated.Changed {
		t.Fatal("AddDependency() update should keep the Changed flag")
	}
}

func TestNeedsVersionUpdate(t *testing.T) {
	cases := []struct {
		current, next string
		want          bool
	}{
		{"1.0.0", "1.0.1", true},
		{"1.0.1", "1.0.0", false},
		{"1.0.0", "1.0.0", false},
		{"1.0.0", "2.0.0", true},
		// Four-part versions normalize to their three-part base for
		// comparison (issue #96), so a build-number-only bump is not an
		// update here; the tie-break lives in the version resolution code.
		{"1.0.0.1", "1.0.0.2", false},
		{"1.0.0.2", "1.0.0.1", false},
		{"not-a-version", "1.0.0", true},
		{"1.0.0", "not-a-version", true},
		{"not-a-version", "not-a-version", false},
	}
	for _, tc := range cases {
		if got := domain.NeedsVersionUpdate(tc.current, tc.next); got != tc.want {
			t.Errorf("NeedsVersionUpdate(%q, %q) = %v, want %v", tc.current, tc.next, got, tc.want)
		}
	}
}
