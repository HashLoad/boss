package installer_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/hashload/boss/internal/core/domain"
	"github.com/hashload/boss/internal/core/services/installer"
	"github.com/hashload/boss/pkg/env"
)

func TestParseDependency(t *testing.T) {
	tests := []struct {
		name     string
		input    string
		expected string
	}{
		{
			name:     "simple name adds hashload prefix",
			input:    "horse",
			expected: "github.com/hashload/horse",
		},
		{
			name:     "owner/repo adds github.com prefix",
			input:    "hashload/boss",
			expected: "github.com/hashload/boss",
		},
		{
			name:     "full path unchanged",
			input:    "github.com/hashload/horse",
			expected: "github.com/hashload/horse",
		},
		{
			name:     "gitlab path unchanged",
			input:    "gitlab.com/user/repo",
			expected: "gitlab.com/user/repo",
		},
		{
			name:     "with version suffix",
			input:    "github.com/hashload/horse@1.0.0",
			expected: "github.com/hashload/horse@1.0.0",
		},
		{
			name:     "bitbucket path unchanged",
			input:    "bitbucket.org/user/repo",
			expected: "bitbucket.org/user/repo",
		},
		{
			name:     "relative local folder unchanged",
			input:    "../mylib",
			expected: "../mylib",
		},
		{
			name:     "local folder with ./ prefix unchanged",
			input:    "./libs/foo",
			expected: "./libs/foo",
		},
		{
			name:     "parent folder unchanged",
			input:    "../",
			expected: "../",
		},
		{
			name:     "absolute local folder unchanged",
			input:    "/home/user/mylib",
			expected: "/home/user/mylib",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := installer.ParseDependency(tt.input)
			if result != tt.expected {
				t.Errorf("ParseDependency(%q) = %q, want %q", tt.input, result, tt.expected)
			}
		})
	}
}

func TestParseDependency_Alias(t *testing.T) {
	config := env.GlobalConfiguration()
	previous := config.Aliases
	config.Aliases = map[string]string{
		"ormbr": "https://gabrielbaltazar@bitbucket.org/isaquepinheiro/ormbr.git",
		"horse": "github.com/myorg/horse-fork",
	}
	t.Cleanup(func() { config.Aliases = previous })

	tests := []struct {
		name     string
		input    string
		expected string
	}{
		{
			name:     "alias resolves to registered url",
			input:    "ormbr",
			expected: "https://gabrielbaltazar@bitbucket.org/isaquepinheiro/ormbr.git",
		},
		{
			name:     "alias with version suffix keeps the suffix",
			input:    "ormbr@1.2.3",
			expected: "https://gabrielbaltazar@bitbucket.org/isaquepinheiro/ormbr.git@1.2.3",
		},
		{
			name:     "alias wins over the hashload fallback",
			input:    "horse",
			expected: "github.com/myorg/horse-fork",
		},
		{
			name:     "unknown bare name still falls back to hashload",
			input:    "boss-ide",
			expected: "github.com/hashload/boss-ide",
		},
		{
			name:     "full url is not treated as an alias",
			input:    "https://github.com/hashload/horse",
			expected: "https://github.com/hashload/horse",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := installer.ParseDependency(tt.input)
			if result != tt.expected {
				t.Errorf("ParseDependency(%q) = %q, want %q", tt.input, result, tt.expected)
			}
		})
	}
}

func TestParseDependency_Alias(t *testing.T) {
	config := env.GlobalConfiguration()
	previous := config.Aliases
	config.Aliases = map[string]string{
		"ormbr": "https://gabrielbaltazar@bitbucket.org/isaquepinheiro/ormbr.git",
		"horse": "github.com/myorg/horse-fork",
	}
	t.Cleanup(func() { config.Aliases = previous })

	tests := []struct {
		name     string
		input    string
		expected string
	}{
		{
			name:     "alias resolves to registered url",
			input:    "ormbr",
			expected: "https://gabrielbaltazar@bitbucket.org/isaquepinheiro/ormbr.git",
		},
		{
			name:     "alias with version suffix keeps the suffix",
			input:    "ormbr@1.2.3",
			expected: "https://gabrielbaltazar@bitbucket.org/isaquepinheiro/ormbr.git@1.2.3",
		},
		{
			name:     "alias wins over the hashload fallback",
			input:    "horse",
			expected: "github.com/myorg/horse-fork",
		},
		{
			name:     "unknown bare name still falls back to hashload",
			input:    "boss-ide",
			expected: "github.com/hashload/boss-ide",
		},
		{
			name:     "full url is not treated as an alias",
			input:    "https://github.com/hashload/horse",
			expected: "https://github.com/hashload/horse",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := installer.ParseDependency(tt.input)
			if result != tt.expected {
				t.Errorf("ParseDependency(%q) = %q, want %q", tt.input, result, tt.expected)
			}
		})
	}
}

func TestEnsureDependency(t *testing.T) {
	tests := []struct {
		name         string
		args         []string
		expectedDeps map[string]string
	}{
		{
			name: "simple dependency",
			args: []string{"horse"},
			expectedDeps: map[string]string{
				"github.com/hashload/horse": ">0.0.0",
			},
		},
		{
			name: "dependency with version",
			args: []string{"github.com/hashload/horse@2.0.0"},
			expectedDeps: map[string]string{
				"github.com/hashload/horse": "2.0.0",
			},
		},
		{
			name: "dependency with caret version",
			args: []string{"github.com/hashload/horse@^1.5.0"},
			expectedDeps: map[string]string{
				"github.com/hashload/horse": "^1.5.0",
			},
		},
		{
			name: "multiple dependencies",
			args: []string{"horse", "boss-ide"},
			expectedDeps: map[string]string{
				"github.com/hashload/horse":    ">0.0.0",
				"github.com/hashload/boss-ide": ">0.0.0",
			},
		},
		{
			name: "dependency with .git suffix",
			args: []string{"github.com/hashload/horse.git"},
			expectedDeps: map[string]string{
				"github.com/hashload/horse": ">0.0.0",
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			pkg := &domain.Package{
				Dependencies: make(map[string]string),
			}

			installer.EnsureDependency(pkg, tt.args)

			if len(pkg.Dependencies) != len(tt.expectedDeps) {
				t.Errorf("Dependencies count = %d, want %d", len(pkg.Dependencies), len(tt.expectedDeps))
			}

			for dep, ver := range tt.expectedDeps {
				if pkg.Dependencies[dep] != ver {
					t.Errorf("Dependencies[%q] = %q, want %q", dep, pkg.Dependencies[dep], ver)
				}
			}
		})
	}
}

func TestEnsureDependency_OwnerRepo(t *testing.T) {
	pkg := &domain.Package{
		Dependencies: make(map[string]string),
	}

	installer.EnsureDependency(pkg, []string{"hashload/boss"})

	expected := "github.com/hashload/boss"
	if _, ok := pkg.Dependencies[expected]; !ok {
		t.Errorf("Should add dependency for %q", expected)
	}
}

func TestEnsureDependency_TildeVersion(t *testing.T) {
	pkg := &domain.Package{
		Dependencies: make(map[string]string),
	}

	installer.EnsureDependency(pkg, []string{"github.com/hashload/horse@~1.0.0"})

	if ver := pkg.Dependencies["github.com/hashload/horse"]; ver != "~1.0.0" {
		t.Errorf("Version = %q, want ~1.0.0", ver)
	}
}

func TestEnsureDependency_HTTPSUrl(t *testing.T) {
	pkg := &domain.Package{
		Dependencies: make(map[string]string),
	}

	installer.EnsureDependency(pkg, []string{"https://github.com/hashload/horse"})

	// Should strip https:// and add to dependencies
	if len(pkg.Dependencies) == 0 {
		t.Error("Should add dependency for HTTPS URL")
	}
}

func TestEnsureDependency_SSHUrl(t *testing.T) {
	tests := []struct {
		name        string
		input       string
		expectedDep string
		expectedVer string
	}{
		{
			name:        "SSH URL with version tag",
			input:       "git@github.com:hashload/boss.git:v1.0.0",
			expectedDep: "git@github.com:hashload/boss",
			expectedVer: "v1.0.0",
		},
		{
			name:        "SSH URL without version tag",
			input:       "git@github.com:hashload/boss.git",
			expectedDep: "git@github.com:hashload/boss",
			expectedVer: ">0.0.0",
		},
		{
			name:        "Self-hosted gitlab SSH URL without version",
			input:       "git@mygitlab.domain.de:delphi/libraries/mylib.git",
			expectedDep: "git@mygitlab.domain.de:delphi/libraries/mylib",
			expectedVer: ">0.0.0",
		},
		{
			name:        "Self-hosted gitlab SSH URL with version",
			input:       "git@mygitlab.domain.de:delphi/libraries/mylib.git:1.2.3",
			expectedDep: "git@mygitlab.domain.de:delphi/libraries/mylib",
			expectedVer: "1.2.3",
		},
		{
			name:        "SSH URL with @ version tag",
			input:       "git@github.com:hashload/boss.git@v2.5.0",
			expectedDep: "git@github.com:hashload/boss",
			expectedVer: "v2.5.0",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			pkg := &domain.Package{
				Dependencies: make(map[string]string),
			}

			installer.EnsureDependency(pkg, []string{tt.input})

			if len(pkg.Dependencies) != 1 {
				t.Fatalf("EnsureDependency() did not add exactly 1 dependency for %s, got %d", tt.input, len(pkg.Dependencies))
			}

			actualVer, exists := pkg.Dependencies[tt.expectedDep]
			if !exists {
				// Print keys for debugging
				var keys []string
				for k := range pkg.Dependencies {
					keys = append(keys, k)
				}
				t.Fatalf("Expected dependency %q not found, got keys: %v", tt.expectedDep, keys)
			}

			if actualVer != tt.expectedVer {
				t.Errorf("pkg.Dependencies[%q] = %q, want %q", tt.expectedDep, actualVer, tt.expectedVer)
			}
		})
	}
}

func writeLocalLibrary(t *testing.T, dir, version string) {
	t.Helper()

	if err := os.MkdirAll(dir, 0755); err != nil {
		t.Fatalf("failed to create local library dir: %v", err)
	}
	content := `{"name": "lib", "version": "` + version + `", "dependencies": {}}`
	if err := os.WriteFile(filepath.Join(dir, "boss.json"), []byte(content), 0600); err != nil {
		t.Fatalf("failed to write boss.json: %v", err)
	}
}

func TestEnsureDependency_LocalFolder(t *testing.T) {
	root := t.TempDir()
	projectDir := filepath.Join(root, "sample")
	if err := os.MkdirAll(projectDir, 0755); err != nil {
		t.Fatalf("failed to create project dir: %v", err)
	}
	writeLocalLibrary(t, filepath.Join(root, "mylib"), "1.2.3")
	t.Chdir(projectDir)

	pkg := &domain.Package{Dependencies: make(map[string]string)}
	installer.EnsureDependency(pkg, []string{"../mylib"})

	if ver, ok := pkg.Dependencies["../mylib"]; !ok {
		t.Fatalf("expected local dependency %q to be added, got keys: %v", "../mylib", pkg.Dependencies)
	} else if ver != ">0.0.0" {
		t.Errorf("Dependencies[%q] = %q, want %q", "../mylib", ver, ">0.0.0")
	}
}

func TestNormalizeInstallArgs(t *testing.T) {
	root := t.TempDir()
	projectDir := filepath.Join(root, "sample")
	if err := os.MkdirAll(projectDir, 0755); err != nil {
		t.Fatalf("failed to create project dir: %v", err)
	}
	writeLocalLibrary(t, filepath.Join(root, "mylib"), "1.2.3")
	// The temp root itself plays the parent library for the bare "../" case.
	writeLocalLibrary(t, root, "0.1.0")
	t.Chdir(projectDir)

	tests := []struct {
		name     string
		args     []string
		expected []string
	}{
		{
			name:     "remote dependency unchanged",
			args:     []string{"horse"},
			expected: []string{"horse"},
		},
		{
			name:     "relative local folder unchanged",
			args:     []string{"../mylib"},
			expected: []string{"../mylib"},
		},
		{
			name:     "bare parent stays the parent path",
			args:     []string{"../"},
			expected: []string{".."},
		},
		{
			name:     "absolute local folder becomes project-relative",
			args:     []string{filepath.Join(root, "mylib")},
			expected: []string{"../mylib"},
		},
		{
			name:     "mixed args",
			args:     []string{"horse", "../mylib"},
			expected: []string{"horse", "../mylib"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := installer.NormalizeInstallArgs(tt.args)
			if err != nil {
				t.Fatalf("NormalizeInstallArgs(%v) returned error: %v", tt.args, err)
			}
			if len(got) != len(tt.expected) {
				t.Fatalf("NormalizeInstallArgs(%v) = %v, want %v", tt.args, got, tt.expected)
			}
			for i := range got {
				if got[i] != tt.expected[i] {
					t.Errorf("NormalizeInstallArgs(%v)[%d] = %q, want %q", tt.args, i, got[i], tt.expected[i])
				}
			}
		})
	}
}

func TestNormalizeInstallArgs_Errors(t *testing.T) {
	root := t.TempDir()
	projectDir := filepath.Join(root, "sample")
	if err := os.MkdirAll(projectDir, 0755); err != nil {
		t.Fatalf("failed to create project dir: %v", err)
	}
	// Folder without a boss.json.
	if err := os.MkdirAll(filepath.Join(root, "noboss"), 0755); err != nil {
		t.Fatalf("failed to create folder without boss.json: %v", err)
	}
	t.Chdir(projectDir)

	tests := []struct {
		name string
		args []string
	}{
		{name: "missing folder", args: []string{"../does-not-exist"}},
		{name: "folder without boss.json", args: []string{"../noboss"}},
		{name: "project itself", args: []string{"./"}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if _, err := installer.NormalizeInstallArgs(tt.args); err == nil {
				t.Errorf("NormalizeInstallArgs(%v) expected an error, got nil", tt.args)
			}
		})
	}
}
