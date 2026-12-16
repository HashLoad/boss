//nolint:testpackage // Testing internal implementation details
package installer

import (
	"testing"

	"github.com/go-git/go-git/v5/plumbing"
	git "github.com/hashload/boss/internal/adapters/secondary/git"
)

// TestCheckIfUpToDate_DetachedHeadTag is the repro for issue #352: checking
// out a tag leaves HEAD detached (Head().Name() is "HEAD"), so the old
// referenceName == currentRef comparison never matched and a tag-pinned
// dependency was re-installed on every run. The fixture checks out the
// lightweight tag v1.0.0 without pointing HEAD at the tag reference.
func TestCheckIfUpToDate_DetachedHeadTag(t *testing.T) {
	fx := newUpToDateFixture(t)
	ctx := fx.newContext("v1.0.0", true)
	repository := git.TryGetRepository(fx.dep)
	if repository == nil {
		t.Fatal("TryGetRepository() returned nil for the fixture")
	}
	head, err := repository.Head()
	if err != nil {
		t.Fatalf("Head() error = %v", err)
	}
	if head.Name() != plumbing.HEAD {
		t.Fatalf("fixture HEAD = %q, want detached HEAD (%q)", head.Name(), plumbing.HEAD)
	}

	skip, err := ctx.checkIfUpToDate(fx.dep, fx.dep.Name(), repository, plumbing.NewTagReferenceName("v1.0.0"))
	if err != nil {
		t.Fatalf("checkIfUpToDate() error = %v", err)
	}
	if !skip {
		t.Error("checkIfUpToDate() should skip a clean checkout at the tag, even with HEAD detached")
	}
	if ctx.skipped != 1 {
		t.Errorf("skipped = %d, want 1", ctx.skipped)
	}
}

// TestCheckIfUpToDate_DetachedHeadOtherTag guards the fix above against
// over-matching: a detached HEAD at v1.0.0 must not count as being at
// v1.1.0.
func TestCheckIfUpToDate_DetachedHeadOtherTag(t *testing.T) {
	fx := newUpToDateFixture(t)
	ctx := fx.newContext("v1.0.0", true)
	repository := git.TryGetRepository(fx.dep)
	if repository == nil {
		t.Fatal("TryGetRepository() returned nil for the fixture")
	}

	skip, err := ctx.checkIfUpToDate(fx.dep, fx.dep.Name(), repository, plumbing.NewTagReferenceName("v1.1.0"))
	if err != nil {
		t.Fatalf("checkIfUpToDate() error = %v", err)
	}
	if skip {
		t.Error("checkIfUpToDate() should not skip a checkout at v1.0.0 when the target tag is v1.1.0")
	}
}
