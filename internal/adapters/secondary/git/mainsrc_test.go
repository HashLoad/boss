//nolint:testpackage // Testing internal functions
package gitadapter

import (
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"testing"

	goGit "github.com/go-git/go-git/v5"
	"github.com/hashload/boss/internal/core/domain"
)

func testDep() domain.Dependency {
	return domain.Dependency{Repository: "github.com/hashload/mypkg"}
}

func setupModule(t *testing.T, bossJSON string, files []string) string {
	t.Helper()
	t.Chdir(t.TempDir())

	dep := testDep()
	moduleDir := filepath.Join("modules", dep.Name())
	if err := os.MkdirAll(moduleDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if bossJSON != "" {
		if err := os.WriteFile(filepath.Join(moduleDir, "boss.json"), []byte(bossJSON), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	for _, file := range files {
		full := filepath.Join(moduleDir, file)
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return moduleDir
}

func listTopLevel(t *testing.T, dir string) []string {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, entry := range entries {
		names = append(names, entry.Name())
	}
	sort.Strings(names)
	return names
}

func TestPruneToMainSrc(t *testing.T) {
	tests := []struct {
		name     string
		bossJSON string
		files    []string
		want     []string
		wantPrun bool
	}{
		{
			name:     "keeps only mainsrc and boss.json",
			bossJSON: `{"name":"mypkg","mainsrc":"src"}`,
			files:    []string{"src/a.pas", "TestApp/b.pas", "README.md", "docs/guide.md"},
			want:     []string{"boss.json", "src"},
			wantPrun: true,
		},
		{
			name:     "multiple mainsrc paths",
			bossJSON: `{"name":"mypkg","mainsrc":"src;lib"}`,
			files:    []string{"src/a.pas", "lib/b.pas", "TestApp/c.pas"},
			want:     []string{"boss.json", "lib", "src"},
			wantPrun: true,
		},
		{
			name:     "nested mainsrc keeps only the nested folder",
			bossJSON: `{"name":"mypkg","mainsrc":"src/lib"}`,
			files:    []string{"src/lib/a.pas", "src/other/b.pas", "TestApp/c.pas"},
			want:     []string{"boss.json", "src"},
			wantPrun: true,
		},
		{
			name:     "normalizes ./ and trailing slash",
			bossJSON: `{"name":"mypkg","mainsrc":"./src/"}`,
			files:    []string{"src/a.pas", "TestApp/b.pas"},
			want:     []string{"boss.json", "src"},
			wantPrun: true,
		},
		{
			name:     "no mainsrc keeps everything",
			bossJSON: `{"name":"mypkg"}`,
			files:    []string{"src/a.pas", "TestApp/b.pas"},
			want:     []string{"TestApp", "boss.json", "src"},
			wantPrun: false,
		},
		{
			name:     "no boss.json keeps everything",
			bossJSON: "",
			files:    []string{"src/a.pas", "TestApp/b.pas"},
			want:     []string{"TestApp", "src"},
			wantPrun: false,
		},
		{
			name:     "mainsrc is the module root keeps everything",
			bossJSON: `{"name":"mypkg","mainsrc":"."}`,
			files:    []string{"src/a.pas", "TestApp/b.pas"},
			want:     []string{"TestApp", "boss.json", "src"},
			wantPrun: false,
		},
		{
			name:     "missing mainsrc keeps everything",
			bossJSON: `{"name":"mypkg","mainsrc":"nodir"}`,
			files:    []string{"src/a.pas", "TestApp/b.pas"},
			want:     []string{"TestApp", "boss.json", "src"},
			wantPrun: false,
		},
		{
			name:     "keeps .git link file",
			bossJSON: `{"name":"mypkg","mainsrc":"src"}`,
			files:    []string{"src/a.pas", "TestApp/b.pas", ".git"},
			want:     []string{".git", "boss.json", "src"},
			wantPrun: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			moduleDir := setupModule(t, tt.bossJSON, tt.files)

			if got := PruneToMainSrc(testDep()); got != tt.wantPrun {
				t.Errorf("PruneToMainSrc() = %v, want %v", got, tt.wantPrun)
			}
			if got := listTopLevel(t, moduleDir); !reflect.DeepEqual(got, tt.want) {
				t.Errorf("module contents = %v, want %v", got, tt.want)
			}
			// Nested mainsrc: src/other must be gone, src/lib must stay.
			if tt.name == "nested mainsrc keeps only the nested folder" {
				if _, err := os.Stat(filepath.Join(moduleDir, "src", "other")); !os.IsNotExist(err) {
					t.Errorf("src/other should have been pruned")
				}
				if _, err := os.Stat(filepath.Join(moduleDir, "src", "lib", "a.pas")); err != nil {
					t.Errorf("src/lib/a.pas should have been kept: %v", err)
				}
			}
		})
	}
}

func TestPruneToMainSrc_FlatFolderLayout(t *testing.T) {
	// Flat folder names (issue #315): pruning must find the module under
	// its bare name, not only under the encoded name.
	t.Chdir(t.TempDir())

	dep := testDep()
	moduleDir := filepath.Join("modules", dep.ShortName())
	if err := os.MkdirAll(moduleDir, 0o755); err != nil {
		t.Fatal(err)
	}
	bossJSON := []byte(`{"name":"mypkg","mainsrc":"src"}`)
	if err := os.WriteFile(filepath.Join(moduleDir, "boss.json"), bossJSON, 0o644); err != nil {
		t.Fatal(err)
	}
	for _, file := range []string{"src/a.pas", "TestApp/b.pas"} {
		full := filepath.Join(moduleDir, file)
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	if got := PruneToMainSrc(testDep()); !got {
		t.Error("PruneToMainSrc() = false, want true for a flat-layout module")
	}
	if got := listTopLevel(t, moduleDir); !reflect.DeepEqual(got, []string{"boss.json", "src"}) {
		t.Errorf("module contents = %v, want [boss.json src]", got)
	}
}

func TestIsCleanIgnoringPrunedFiles(t *testing.T) {
	setupModule(t, `{"name":"mypkg","mainsrc":"src"}`, nil)

	clean := goGit.Status{}
	deletedOutside := goGit.Status{
		"TestApp/b.pas": {Worktree: goGit.Deleted, Staging: goGit.Unmodified},
		"README.md":     {Worktree: goGit.Deleted, Staging: goGit.Unmodified},
	}
	deletedInside := goGit.Status{
		"src/a.pas": {Worktree: goGit.Deleted, Staging: goGit.Unmodified},
	}
	modifiedInside := goGit.Status{
		"src/a.pas": {Worktree: goGit.Modified, Staging: goGit.Unmodified},
	}
	untrackedOutside := goGit.Status{
		"TestApp/b.pas": {Worktree: goGit.Untracked, Staging: goGit.Unmodified},
	}

	tests := []struct {
		name   string
		status goGit.Status
		want   bool
	}{
		{"clean", clean, true},
		{"deleted outside mainsrc", deletedOutside, true},
		{"deleted inside mainsrc", deletedInside, false},
		{"modified inside mainsrc", modifiedInside, false},
		{"untracked outside mainsrc", untrackedOutside, false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := IsCleanIgnoringPrunedFiles(tt.status, testDep()); got != tt.want {
				t.Errorf("IsCleanIgnoringPrunedFiles() = %v, want %v", got, tt.want)
			}
		})
	}
}
