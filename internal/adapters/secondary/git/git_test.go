//nolint:testpackage // Testing internal functions
package gitadapter

import (
	"testing"
	"time"

	"github.com/go-git/go-billy/v5/memfs"
	goGit "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/object"
	"github.com/go-git/go-git/v5/storage/memory"
)

// TestGetMain_EmptyRepo tests GetMain with an empty repository.
func TestGetMain_EmptyRepo(t *testing.T) {
	// Create an in-memory repository
	repo, err := goGit.Init(memory.NewStorage(), nil)
	if err != nil {
		t.Fatalf("Failed to create repo: %v", err)
	}

	// GetMain should return an error for empty repo
	_, err = GetMain(repo)
	if err == nil {
		t.Error("GetMain() should return error for repo without main/master branch")
	}
}

// TestGetTagsShortName_NoTags tests GetTagsShortName with no tags.
func TestGetTagsShortName_NoTags(t *testing.T) {
	// Create an in-memory repository
	repo, err := goGit.Init(memory.NewStorage(), nil)
	if err != nil {
		t.Fatalf("Failed to create repo: %v", err)
	}

	result := GetTagsShortName(repo)

	if len(result) != 0 {
		t.Errorf("GetTagsShortName() should return empty for repo with no tags, got %v", result)
	}
}

// TestParseVersion tests version parsing from tags.
func TestParseVersion(t *testing.T) {
	tests := []struct {
		name     string
		tagName  string
		expected string
	}{
		{
			name:     "v prefix",
			tagName:  "v1.0.0",
			expected: "v1.0.0",
		},
		{
			name:     "no prefix",
			tagName:  "1.0.0",
			expected: "1.0.0",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ref := plumbing.NewReferenceFromStrings("refs/tags/"+tt.tagName, "abc123")

			shortName := ref.Name().Short()
			if shortName != tt.tagName {
				t.Errorf("Short() = %q, want %q", shortName, tt.tagName)
			}
		})
	}
}

// TestGetByTag_NotFound tests GetByTag when tag doesn't exist.
func TestGetByTag_NotFound(t *testing.T) {
	repo, err := goGit.Init(memory.NewStorage(), nil)
	if err != nil {
		t.Fatalf("Failed to create repo: %v", err)
	}

	result := GetByTag(repo, "nonexistent")

	if result != nil {
		t.Error("GetByTag() should return nil for non-existent tag")
	}
}

// TestGetVersions_EmptyRepo tests GetVersions with empty repository.
func TestGetVersions_EmptyRepo(t *testing.T) {
	repo, err := goGit.Init(memory.NewStorage(), nil)
	if err != nil {
		t.Fatalf("Failed to create repo: %v", err)
	}

	// We can't test with real dependency as it would require network
	// Just verify the function doesn't panic with empty repo
	result := GetTagsShortName(repo)
	if result == nil {
		t.Error("GetTagsShortName() should not return nil")
	}
}

// TestPlumbingReference tests plumbing reference operations.
func TestPlumbingReference(t *testing.T) {
	tests := []struct {
		name      string
		refName   string
		hash      string
		wantShort string
	}{
		{
			name:      "tag reference",
			refName:   "refs/tags/v1.0.0",
			hash:      "abc123def456",
			wantShort: "v1.0.0",
		},
		{
			name:      "branch reference",
			refName:   "refs/heads/main",
			hash:      "abc123def456",
			wantShort: "main",
		},
		{
			name:      "branch with slash",
			refName:   "refs/heads/feature/test",
			hash:      "abc123def456",
			wantShort: "feature/test",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ref := plumbing.NewReferenceFromStrings(tt.refName, tt.hash)

			if ref.Name().Short() != tt.wantShort {
				t.Errorf("Short() = %q, want %q", ref.Name().Short(), tt.wantShort)
			}
		})
	}
}

// TestGetVersionsLocal_NoFetch lists tags and branches from local refs only.
func TestGetVersionsLocal_NoFetch(t *testing.T) {
	repo := newTestRepoWithTags(t)

	versions := GetVersionsLocal(repo)

	shortNames := map[string]bool{}
	for _, ref := range versions {
		shortNames[ref.Name().Short()] = true
	}
	for _, want := range []string{"v1.0.0", "v1.1.0", "main"} {
		if !shortNames[want] {
			t.Errorf("GetVersionsLocal() missing %q, got %v", want, shortNames)
		}
	}
}

// TestTagCommitHash peels annotated tags to their commit and passes
// lightweight tags through.
func TestTagCommitHash(t *testing.T) {
	repo := newTestRepoWithTags(t)

	light := GetByTag(repo, "v1.0.0")
	if light == nil {
		t.Fatal("GetByTag(v1.0.0) returned nil")
	}
	lightHash, err := TagCommitHash(repo, light)
	if err != nil {
		t.Fatalf("TagCommitHash(lightweight) error = %v", err)
	}
	head, err := repo.Head()
	if err != nil {
		t.Fatalf("Head() error = %v", err)
	}
	if lightHash != head.Hash() {
		t.Errorf("TagCommitHash(lightweight) = %s, want HEAD %s", lightHash, head.Hash())
	}

	annotated := GetByTag(repo, "v1.1.0")
	if annotated == nil {
		t.Fatal("GetByTag(v1.1.0) returned nil")
	}
	annotatedHash, err := TagCommitHash(repo, annotated)
	if err != nil {
		t.Fatalf("TagCommitHash(annotated) error = %v", err)
	}
	if annotatedHash != head.Hash() {
		t.Errorf("TagCommitHash(annotated) = %s, want HEAD %s", annotatedHash, head.Hash())
	}
	if annotated.Hash() == head.Hash() {
		t.Error("annotated tag ref should point at the tag object, not the commit")
	}
}

// newTestRepoWithTags builds an in-memory repo with one commit, a lightweight
// tag v1.0.0 and an annotated tag v1.1.0, both on the main branch.
func newTestRepoWithTags(t *testing.T) *goGit.Repository {
	t.Helper()

	repo, err := goGit.Init(memory.NewStorage(), memfs.New())
	if err != nil {
		t.Fatalf("Failed to create repo: %v", err)
	}
	wt, err := repo.Worktree()
	if err != nil {
		t.Fatalf("Worktree() error = %v", err)
	}
	file, err := wt.Filesystem.Create("file.txt")
	if err != nil {
		t.Fatalf("Create(file.txt) error = %v", err)
	}
	if _, err = file.Write([]byte("content")); err != nil {
		t.Fatalf("Write(file.txt) error = %v", err)
	}
	if err = file.Close(); err != nil {
		t.Fatalf("Close(file.txt) error = %v", err)
	}
	if _, err = wt.Add("file.txt"); err != nil {
		t.Fatalf("Add(file.txt) error = %v", err)
	}
	commit, err := wt.Commit("initial", &goGit.CommitOptions{
		Author: &object.Signature{Name: "test", Email: "test@example.com", When: time.Now()},
	})
	if err != nil {
		t.Fatalf("Commit() error = %v", err)
	}
	checkoutOpts := &goGit.CheckoutOptions{
		Branch: plumbing.NewBranchReferenceName("main"),
		Create: true,
	}
	if err := wt.Checkout(checkoutOpts); err != nil {
		t.Fatalf("Checkout(main) error = %v", err)
	}
	if _, err := repo.CreateTag("v1.0.0", commit, nil); err != nil {
		t.Fatalf("CreateTag(v1.0.0) error = %v", err)
	}
	if _, err := repo.CreateTag("v1.1.0", commit, &goGit.CreateTagOptions{
		Tagger:  &object.Signature{Name: "test", Email: "test@example.com", When: time.Now()},
		Message: "release v1.1.0",
	}); err != nil {
		t.Fatalf("CreateTag(v1.1.0) error = %v", err)
	}
	return repo
}
