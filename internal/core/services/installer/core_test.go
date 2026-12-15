//nolint:testpackage // Testing internal implementation details
package installer

import (
	"bytes"
	"errors"
	"os"
	"testing"

	"github.com/go-git/go-git/v5/plumbing"
	"github.com/hashload/boss/internal/core/domain"
	"github.com/hashload/boss/internal/core/services/tracker"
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
