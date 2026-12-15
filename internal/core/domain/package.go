// Package domain contains the core business entities for Boss dependency manager.
// It defines Package, Dependency, Lock file structures and their associated operations.
package domain

import (
	"strings"
)

// Package represents the boss.json file structure.
// This is a pure domain entity containing only business data and logic.
// Use PackageRepository (ports.PackageRepository) for persistence operations.
type Package struct {
	Name         string   `json:"name"`
	Description  string   `json:"description"`
	Version      string   `json:"version"`
	Homepage     string   `json:"homepage"`
	MainSrc      string   `json:"mainsrc"`
	BrowsingPath string   `json:"browsingpath"`
	Projects     []string `json:"projects"`
	// Setup maps source directories to the platforms they apply to. A package
	// whose .dcu files differ per platform (same file names, different
	// platforms) declares one entry per directory, e.g.
	// "setup": [{"dir": "src/win32", "platforms": ["Win32"]},
	//           {"dir": "src/win64", "platforms": ["Win64"]}].
	// Each directory is added to the search path only for its platforms;
	// packages without setup behave exactly as before.
	Setup        []PackageSetup    `json:"setup,omitempty"`
	Scripts      map[string]string `json:"scripts,omitempty"`
	Dependencies map[string]string `json:"dependencies"`
	Engines      *PackageEngines   `json:"engines,omitempty"`
	Toolchain    *PackageToolchain `json:"toolchain,omitempty"`
	Lock         PackageLock       `json:"-"`
}

// PackageSetup maps a source directory to the platforms it applies to.
type PackageSetup struct {
	Dir       string   `json:"dir"`
	Platforms []string `json:"platforms"`
}

// SetupDirsForPlatform returns the setup directories that apply to the given
// platform. An entry with no platforms applies to every platform.
func (p *Package) SetupDirsForPlatform(platform string) []string {
	if p == nil {
		return nil
	}
	var dirs []string
	for _, entry := range p.Setup {
		dir := strings.TrimSpace(entry.Dir)
		if dir == "" {
			continue
		}
		if len(entry.Platforms) == 0 {
			dirs = append(dirs, dir)
			continue
		}
		for _, entryPlatform := range entry.Platforms {
			if strings.EqualFold(strings.TrimSpace(entryPlatform), platform) {
				dirs = append(dirs, dir)
				break
			}
		}
	}
	return dirs
}

// SetupDirs returns every setup directory declared by the package,
// regardless of platform.
func (p *Package) SetupDirs() []string {
	if p == nil {
		return nil
	}
	var dirs []string
	for _, entry := range p.Setup {
		dir := strings.TrimSpace(entry.Dir)
		if dir != "" {
			dirs = append(dirs, dir)
		}
	}
	return dirs
}

// PackageEngines represents the engines configuration in boss.json.
type PackageEngines struct {
	Compiler  string   `json:"compiler,omitempty"`
	Platforms []string `json:"platforms,omitempty"`
}

// PackageToolchain represents the toolchain configuration in boss.json.
type PackageToolchain struct {
	Compiler string `json:"compiler,omitempty"`
	Platform string `json:"platform,omitempty"`
	Path     string `json:"path,omitempty"`
	Strict   bool   `json:"strict,omitempty"`
}

// NewPackage creates a new Package with initialized collections.
func NewPackage() *Package {
	return &Package{
		Dependencies: make(map[string]string),
		Projects:     []string{},
	}
}

// AddDependency adds or updates a dependency in the package.
func (p *Package) AddDependency(dep string, ver string) {
	depName := RepositoryName(dep)
	for key := range p.Dependencies {
		if strings.EqualFold(key, dep) || strings.EqualFold(RepositoryName(key), depName) {
			p.Dependencies[key] = ver
			return
		}
	}

	p.Dependencies[dep] = ver
}

// AddProject adds a project to the package.
func (p *Package) AddProject(project string) {
	p.Projects = append(p.Projects, project)
}

// GetParsedDependencies returns the dependencies parsed as Dependency objects.
func (p *Package) GetParsedDependencies() []Dependency {
	if p == nil || len(p.Dependencies) == 0 {
		return []Dependency{}
	}
	return GetDependencies(p.Dependencies)
}

// UninstallDependency removes a dependency from the package.
func (p *Package) UninstallDependency(dep string) {
	if p.Dependencies != nil {
		depName := RepositoryName(dep)
		for key := range p.Dependencies {
			if strings.EqualFold(key, dep) || strings.EqualFold(RepositoryName(key), depName) {
				delete(p.Dependencies, key)
				return
			}
		}
	}
}
