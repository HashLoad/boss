//nolint:testpackage // Testing internal implementation details
package domain

import (
	"testing"
)

// TestRemoveNode_QuickWins covers both branches of removeNode: removing the
// last element (key == len) and removing a middle element.
func TestRemoveNode_QuickWins(t *testing.T) {
	newNodes := func() []*Node {
		deps := []*Dependency{
			{Repository: "example.com/owner/alpha"},
			{Repository: "example.com/owner/beta"},
			{Repository: "example.com/owner/gamma"},
		}
		return []*Node{NewNode(deps[0]), NewNode(deps[1]), NewNode(deps[2])}
	}

	// Removing with key == len(nodes) takes the truncation branch.
	trimmed := removeNode(newNodes(), 3)
	if len(trimmed) != 3 {
		t.Fatalf("removeNode(nodes, 3) len = %d, want 3", len(trimmed))
	}

	// Removing the last element by index keeps the first two.
	withoutLast := removeNode(newNodes(), 2)
	if len(withoutLast) != 2 {
		t.Fatalf("removeNode(nodes, 2) len = %d, want 2", len(withoutLast))
	}
	if withoutLast[0].Dep.Repository != "example.com/owner/alpha" ||
		withoutLast[1].Dep.Repository != "example.com/owner/beta" {
		t.Errorf("removeNode(nodes, 2) = %v, want first two nodes", withoutLast)
	}

	// Removing a middle element drops only that node.
	withoutMiddle := removeNode(newNodes(), 1)
	if len(withoutMiddle) != 2 {
		t.Fatalf("removeNode(nodes, 1) len = %d, want 2", len(withoutMiddle))
	}
	if withoutMiddle[0].Dep.Repository != "example.com/owner/alpha" ||
		withoutMiddle[1].Dep.Repository != "example.com/owner/gamma" {
		t.Errorf("removeNode(nodes, 1) = %v, want alpha and gamma", withoutMiddle)
	}
}
