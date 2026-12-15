//nolint:testpackage // Testing internal implementation details
package installer

import (
	"bytes"
	"errors"
	"os"
	"strings"
	"testing"
	"time"

	goGit "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/object"
	"github.com/hashload/boss/internal/core/domain"
	"github.com/hashload/boss/internal/core/services/tracker"
	"github.com/hashload/boss/pkg/env"
	"github.com/hashload/boss/pkg/msg"
	"github.com/pterm/pterm"
)

func TestCollectAllDependencies(t *testing.T) {
	tests := []struct {
		name     string
		pkg      *domain.Package
		expected int
	}{
		{
			name: "empty dependencies",
			pkg: &domain.Package{
				Dependencies: nil,
			},
			expected: 0,
		},
		{
			name: "single dependency",
			pkg: &domain.Package{
				Dependencies: map[string]string{
					"dep1": "github.com/example/dep1",
				},
			},
			expected: 1,
		},
		{
			name: "multiple dependencies",
			pkg: &domain.Package{
				Dependencies: map[string]string{
					"dep1": "github.com/example/dep1",
					"dep2": "github.com/example/dep2",
					"dep3": "github.com/example/dep3",
				},
			},
			expected: 3,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := collectAllDependencies(tt.pkg)
			if len(result) != tt.expected {
				t.Errorf("Expected %d dependencies, got %d", tt.expected, len(result))
			}
		})
	}
}

func TestAddWarning(t *testing.T) {
	ctx := &installContext{
		warnings: make([]string, 0),
	}

	initialLen := len(ctx.warnings)
	ctx.addWarning("Test warning")

	if len(ctx.warnings) != initialLen+1 {
		t.Errorf("Expected %d warnings, got %d", initialLen+1, len(ctx.warnings))
	}

	if ctx.warnings[0] != "Test warning" {
		t.Errorf("Expected warning 'Test warning', got %q", ctx.warnings[0])
	}
}

func TestCollectDependenciesToInstall_WithFilter(t *testing.T) {
	pkg := &domain.Package{
		Dependencies: map[string]string{
			"github.com/hashload/horse": "^1.0.0",
			"github.com/hashload/boss":  "^2.0.0",
		},
	}

	// Test empty filter (should return all)
	all := collectDependenciesToInstall(pkg, []string{})
	if len(all) != 2 {
		t.Errorf("Expected 2 dependencies, got %d", len(all))
	}

	// Test with filter (should return only matching)
	filtered := collectDependenciesToInstall(pkg, []string{"horse"})
	if len(filtered) != 1 {
		t.Errorf("Expected 1 dependency, got %d", len(filtered))
	}
	if filtered[0].Repository != "github.com/hashload/horse" {
		t.Errorf("Expected horse dependency, got %q", filtered[0].Repository)
	}
}

func tagRef(tag, hash string) *plumbing.Reference {
	return plumbing.NewHashReference(plumbing.NewTagReferenceName(tag), plumbing.NewHash(hash))
}

func TestGetVersionSemantic_FourPartTags(t *testing.T) {
	ctx := &installContext{}

	tests := []struct {
		name       string
		tags       []*plumbing.Reference
		constraint string
		wantTag    string
	}{
		{
			name:       "four-part tag matches wildcard",
			tags:       []*plumbing.Reference{tagRef("v0.1.0.1", "1111111111111111111111111111111111111111")},
			constraint: "*",
			wantTag:    "v0.1.0.1",
		},
		{
			name:       "four-part tag matches exact four-part pin",
			tags:       []*plumbing.Reference{tagRef("v0.1.0.1", "1111111111111111111111111111111111111111")},
			constraint: "0.1.0.1",
			wantTag:    "v0.1.0.1",
		},
		{
			name: "higher build wins over three-part base",
			tags: []*plumbing.Reference{
				tagRef("v0.1.0", "1111111111111111111111111111111111111111"),
				tagRef("v0.1.0.1", "2222222222222222222222222222222222222222"),
			},
			constraint: ">=0.1.0",
			wantTag:    "v0.1.0.1",
		},
		{
			name: "higher three-part version still wins over four-part tag",
			tags: []*plumbing.Reference{
				tagRef("v0.1.0.1", "1111111111111111111111111111111111111111"),
				tagRef("v0.2.0", "2222222222222222222222222222222222222222"),
			},
			constraint: "*",
			wantTag:    "v0.2.0",
		},
		{
			name:       "four-part tag does not match unrelated constraint",
			tags:       []*plumbing.Reference{tagRef("v0.1.0.1", "1111111111111111111111111111111111111111")},
			constraint: "^0.2.0",
			wantTag:    "",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			constraints, err := domain.ParseConstraint(tt.constraint)
			if err != nil {
				t.Fatalf("ParseConstraint() failed: %v", err)
			}

			got := ctx.getVersionSemantic(tt.tags, constraints)
			if tt.wantTag == "" {
				if got != nil {
					t.Errorf("getVersionSemantic() = %q, want nil", got.Name().Short())
				}
				return
			}
			if got == nil {
				t.Fatalf("getVersionSemantic() = nil, want %q", tt.wantTag)
			}
			if got.Name().Short() != tt.wantTag {
				t.Errorf("getVersionSemantic() = %q, want %q", got.Name().Short(), tt.wantTag)
			}
		})
	}
}

func TestInstallContext_ReportCounts(t *testing.T) {
	// Quiet mode keeps the per-dependency lines out of the test output.
	msg.SetQuietMode(true)
	defer msg.SetQuietMode(false)

	ctx := &installContext{
		progress: &ProgressTracker{
			Tracker: tracker.NewNull[DependencyStatus](),
		},
		warnings: make([]string, 0),
	}

	ctx.reportSkipped("dep-a", "already installed")
	ctx.reportSkipped("dep-b", "up to date")
	ctx.reportInstallResult("dep-c", "")
	ctx.reportInstallResult("dep-d", "platform not supported")

	if ctx.skipped != 2 {
		t.Errorf("Expected 2 skipped, got %d", ctx.skipped)
	}
	if ctx.installed != 2 {
		t.Errorf("Expected 2 installed, got %d", ctx.installed)
	}
	if len(ctx.warnings) != 1 {
		t.Fatalf("Expected 1 accumulated warning, got %d", len(ctx.warnings))
	}
}

func TestInstallContext_WarnSave_QuietAccumulates(t *testing.T) {
	ctx := &installContext{
		options:  InstallOptions{Quiet: true},
		warnings: make([]string, 0),
	}

	ctx.warnSave("package", errors.New("disk full"))

	if len(ctx.warnings) != 1 {
		t.Fatalf("Expected 1 accumulated warning, got %d", len(ctx.warnings))
	}
	if ctx.warnings[0] != "Failed to save package: disk full" {
		t.Errorf("Unexpected warning: %q", ctx.warnings[0])
	}
}

func TestDoInstall_Quiet_NoDependencies(t *testing.T) {
	// Capture pterm output so the summary line does not leak into test output.
	buf := &bytes.Buffer{}
	pterm.SetDefaultOutput(buf)
	defer pterm.SetDefaultOutput(os.Stdout)

	pkg := &domain.Package{}
	if err := DoInstall(nil, InstallOptions{Quiet: true}, pkg); err != nil {
		t.Fatalf("DoInstall with no dependencies should return nil, got %v", err)
	}
	if msg.IsQuietMode() {
		t.Error("DoInstall should restore quiet mode to off on return")
	}
	if buf.Len() == 0 {
		t.Error("Expected the one-line summary in quiet mode")
	}
	if !bytes.Contains(buf.Bytes(), []byte("No dependencies to install")) {
		t.Errorf("Expected summary to mention no dependencies, got %q", buf.String())
	}
}

// newLockedInstallContext builds an installContext with the given dependency
// locked at lockedVersion, optionally marked as explicitly requested.
func newLockedInstallContext(dep domain.Dependency, lockedVersion string, explicit bool) *installContext {
	requestedDeps := make(map[string]bool)
	if explicit {
		requestedDeps[strings.ToLower(dep.Name())] = true
	}
	return &installContext{
		config:           env.GlobalConfiguration(),
		useLockedVersion: true,
		rootLocked: &domain.PackageLock{
			Installed: map[string]domain.LockedDependency{
				dep.GetKey(): {Name: dep.Name(), Version: lockedVersion},
			},
		},
		requestedDeps: requestedDeps,
	}
}

func TestShouldSkipDependency_ExplicitlyRequestedVersionWins(t *testing.T) {
	tests := []struct {
		name         string
		requestedVer string
		installedVer string
		explicit     bool
		wantSkip     bool
	}{
		// Issue #82: asking for an older version than the installed one must
		// reinstall instead of silently keeping the installed (latest) one.
		{
			name:         "explicit downgrade is not skipped",
			requestedVer: "1.0.0",
			installedVer: "2.0.0",
			explicit:     true,
			wantSkip:     false,
		},
		{
			name:         "non-requested newer installed is skipped",
			requestedVer: "1.0.0",
			installedVer: "2.0.0",
			explicit:     false,
			wantSkip:     true,
		},
		{
			name:         "explicit same version is skipped",
			requestedVer: "2.0.0",
			installedVer: "2.0.0",
			explicit:     true,
			wantSkip:     true,
		},
		{
			name:         "explicit upgrade is not skipped",
			requestedVer: "2.0.0",
			installedVer: "1.0.0",
			explicit:     true,
			wantSkip:     false,
		},
		{
			name:         "non-requested upgrade is not skipped",
			requestedVer: "2.0.0",
			installedVer: "1.0.0",
			explicit:     false,
			wantSkip:     false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dep := domain.ParseDependency("github.com/hashload/horse", tt.requestedVer)
			ctx := newLockedInstallContext(dep, tt.installedVer, tt.explicit)
			// shouldSkipDependency looks the installed entry up by URL.
			ctx.rootLocked.Installed[strings.ToLower(dep.GetURL())] = domain.LockedDependency{
				Name:    dep.Name(),
				Version: tt.installedVer,
			}

			if got := ctx.shouldSkipDependency(dep); got != tt.wantSkip {
				t.Errorf("shouldSkipDependency() = %v, want %v", got, tt.wantSkip)
			}
		})
	}
}

// newTestRepoWithTags creates a throwaway on-disk git repository with a
// single commit tagged with each of the given tag names.
func newTestRepoWithTags(t *testing.T, tags ...string) *goGit.Repository {
	t.Helper()

	repo, err := goGit.PlainInit(t.TempDir(), false)
	if err != nil {
		t.Fatalf("Failed to create repo: %v", err)
	}

	wt, err := repo.Worktree()
	if err != nil {
		t.Fatalf("Failed to get worktree: %v", err)
	}

	file, err := wt.Filesystem.Create("README.md")
	if err != nil {
		t.Fatalf("Failed to create file: %v", err)
	}
	if _, writeErr := file.Write([]byte("test")); writeErr != nil {
		t.Fatalf("Failed to write file: %v", writeErr)
	}
	if closeErr := file.Close(); closeErr != nil {
		t.Fatalf("Failed to close file: %v", closeErr)
	}
	if _, addErr := wt.Add("README.md"); addErr != nil {
		t.Fatalf("Failed to add file: %v", addErr)
	}

	commit, err := wt.Commit("initial commit", &goGit.CommitOptions{
		Author: &object.Signature{Name: "test", Email: "test@example.com", When: time.Now()},
	})
	if err != nil {
		t.Fatalf("Failed to commit: %v", err)
	}

	for _, tag := range tags {
		if _, err := repo.CreateTag(tag, commit, nil); err != nil {
			t.Fatalf("Failed to create tag %q: %v", tag, err)
		}
	}

	return repo
}

func TestGetVersion_ExplicitlyRequestedVersionWins(t *testing.T) {
	repo := newTestRepoWithTags(t, "1.0.0", "2.0.0")
	dep := domain.ParseDependency("github.com/hashload/horse", "1.0.0")

	// Explicitly requested 1.0.0 with 2.0.0 locked: must resolve 1.0.0,
	// not the locked (latest) version (issue #82).
	ctx := newLockedInstallContext(dep, "2.0.0", true)
	ref := ctx.getVersion(dep, repo)
	if ref == nil {
		t.Fatal("getVersion() = nil, want tag 1.0.0")
	}
	if got := ref.Name().Short(); got != "1.0.0" {
		t.Errorf("getVersion() = %q, want %q", got, "1.0.0")
	}

	// Same lock, but the dependency was NOT explicitly requested (transitive):
	// the locked version still wins.
	ctx = newLockedInstallContext(dep, "2.0.0", false)
	ref = ctx.getVersion(dep, repo)
	if ref == nil {
		t.Fatal("getVersion() = nil, want tag 2.0.0")
	}
	if got := ref.Name().Short(); got != "2.0.0" {
		t.Errorf("getVersion() = %q, want %q", got, "2.0.0")
	}
}
