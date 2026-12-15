// Package installer provides utility functions for dependency management.
package installer

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/hashload/boss/internal/core/domain"
	"github.com/hashload/boss/pkg/consts"
	"github.com/hashload/boss/pkg/env"
	"github.com/hashload/boss/pkg/msg"
)

//nolint:lll // This regex is too long and it's better to keep it like this
const urlVersionMatcher = `(?m)^(?:http[s]?:\/\/|git@)?(?P<url>[\w\.\-\/:]+?)(?:[@:](?P<version>[\^~]?(?:\d+\.)?(?:\d+\.)?(?:\*|\d+|[\w\-]+)))?$`

var (
	reURLVersion    = regexp.MustCompile(urlVersionMatcher)
	reHasSlash      = regexp.MustCompile(`(?m)(([?^/]).*)`)
	reHasMultiSlash = regexp.MustCompile(`(?m)([?^/].*)(([?^/]).*)`)
)

// parseURLAndVersion parses the dependency URL and version, handling SSH git@ URLs safely.
func parseURLAndVersion(input string) (string, string) {
	if strings.HasPrefix(input, "git@") {
		// SSH URL format: git@host:owner/repo[.git][:version] or git@host:owner/repo[.git]@version
		firstColon := strings.Index(input, ":")
		if firstColon == -1 {
			return input, ""
		}

		remainder := input[firstColon+1:]

		// Look for last colon or @ in remainder to see if a version is specified
		lastSep := strings.LastIndexAny(remainder, ":@")
		if lastSep != -1 {
			possibleVersion := remainder[lastSep+1:]
			// Version shouldn't contain slashes (which paths do) and shouldn't be empty
			if !strings.Contains(possibleVersion, "/") && possibleVersion != "" {
				url := input[:firstColon+1+lastSep]
				version := possibleVersion
				return url, version
			}
		}
		return input, ""
	}

	// For standard HTTP/HTTPS/standard paths, use the original regex
	match := make(map[string]string)
	split := reURLVersion.FindStringSubmatch(input)
	if len(split) > 0 {
		for i, name := range reURLVersion.SubexpNames() {
			if i != 0 && name != "" && i < len(split) {
				match[name] = split[i]
			}
		}
	}

	url := match["url"]
	version := match["version"]
	return url, version
}

// requestedDependencyName normalizes a user-supplied dependency argument —
// optionally carrying a ":version" or "@version" suffix — to the same
// collision-free name boss.json keys resolve to.
func requestedDependencyName(arg string) string {
	parsed := ParseDependency(arg)
	if domain.IsLocalPath(parsed) {
		// Local folders carry no version suffix; skip the URL parsing,
		// which cannot handle Windows backslash paths.
		return domain.RepositoryName(parsed)
	}
	url, _ := parseURLAndVersion(parsed)
	if url == "" {
		url = parsed
	}
	return domain.RepositoryName(url)
}

// NormalizeInstallArgs resolves local-folder arguments to the canonical path
// stored in boss.json (relative to the project directory). Remote dependency
// arguments are returned unchanged. It fails when a local folder does not
// exist, is not a directory, has no boss.json, or is the project itself.
func NormalizeInstallArgs(args []string) ([]string, error) {
	normalized := make([]string, len(args))
	for i, arg := range args {
		if !domain.IsLocalPath(arg) {
			normalized[i] = arg
			continue
		}
		rel, err := normalizeLocalDependencyArg(arg)
		if err != nil {
			return nil, err
		}
		normalized[i] = rel
	}
	return normalized, nil
}

// normalizeLocalDependencyArg resolves a local-folder argument to the
// relative path (from the project directory) stored in boss.json. The stored
// path is the true relative path: `boss install ../` in sample/ stores "..",
// which is the parent folder itself — appending the folder's name (as in
// "../mylib") would point at a child of the parent instead.
func normalizeLocalDependencyArg(arg string) (string, error) {
	projectDir := env.GetCurrentDir()
	abs := filepath.FromSlash(arg)
	if !filepath.IsAbs(abs) {
		abs = filepath.Join(projectDir, abs)
	}
	abs = filepath.Clean(abs)

	info, err := os.Stat(abs)
	if err != nil {
		if os.IsNotExist(err) {
			return "", fmt.Errorf("local dependency %q not found: %s", arg, abs)
		}
		return "", fmt.Errorf("local dependency %q cannot be accessed: %w", arg, err)
	}
	if !info.IsDir() {
		return "", fmt.Errorf("local dependency %q is not a directory: %s", arg, abs)
	}
	if samePath(abs, projectDir) {
		return "", fmt.Errorf("local dependency %q is the project itself; a project cannot depend on itself", arg)
	}
	if _, statErr := os.Stat(filepath.Join(abs, consts.FilePackage)); statErr != nil {
		if os.IsNotExist(statErr) {
			return "", fmt.Errorf("local dependency %q has no %s; "+
				"only a folder with a boss.json can be installed", arg, consts.FilePackage)
		}
		return "", fmt.Errorf("local dependency %q: cannot read %s: %w", arg, consts.FilePackage, statErr)
	}

	// Different volume (Windows): keep the absolute path.
	if rel, relErr := filepath.Rel(projectDir, abs); relErr == nil {
		return filepath.ToSlash(rel), nil
	}
	return filepath.ToSlash(abs), nil
}

// samePath reports whether two paths name the same directory, following
// symlinks when both paths exist.
func samePath(a, b string) bool {
	if a == b {
		return true
	}
	if resolved, err := filepath.EvalSymlinks(a); err == nil {
		a = resolved
	}
	if resolved, err := filepath.EvalSymlinks(b); err == nil {
		b = resolved
	}
	return filepath.Clean(a) == filepath.Clean(b)
}

// rebaseLocalDependencies rewrites the local-folder dependency keys of pkg
// so they are relative to the project directory instead of baseDir, the
// folder the package was loaded from. Dependency keys in a boss.json are
// relative to that package's own folder, so without rebasing a nested local
// dependency would resolve against the wrong directory. Absolute keys are
// kept as-is. Only the in-memory package is changed, never the file.
func rebaseLocalDependencies(pkg *domain.Package, baseDir string) {
	if pkg == nil || len(pkg.Dependencies) == 0 {
		return
	}
	projectDir := env.GetCurrentDir()
	keys := make([]string, 0, len(pkg.Dependencies))
	for key := range pkg.Dependencies {
		keys = append(keys, key)
	}
	for _, key := range keys {
		if !domain.IsLocalPath(key) {
			continue
		}
		version := pkg.Dependencies[key]
		abs := filepath.FromSlash(key)
		if !filepath.IsAbs(abs) {
			abs = filepath.Join(baseDir, abs)
		}
		abs = filepath.Clean(abs)
		rel, err := filepath.Rel(projectDir, abs)
		if err != nil {
			rel = filepath.ToSlash(abs)
		} else {
			rel = filepath.ToSlash(rel)
		}
		if rel != key {
			delete(pkg.Dependencies, key)
			pkg.Dependencies[rel] = version
		}
	}
}

// linkLocalModule makes the local folder available as modules/<name> via a
// symlink, without copying its files. An existing entry under that name is
// replaced: a symlink pointing at the same folder is kept, anything else
// (a stale link or a directory left by a previous install) is removed
// first. The link target is relative when possible so the project tree
// stays relocatable; it falls back to absolute when the paths share no
// common root (e.g. different Windows volumes).
func linkLocalModule(modulesDir, name, target string) error {
	linkPath := filepath.Join(modulesDir, name)
	alreadyLinked, err := removeExistingModuleEntry(modulesDir, linkPath, target)
	if err != nil {
		return err
	}
	if alreadyLinked {
		return nil
	}

	if mkdirErr := os.MkdirAll(modulesDir, 0750); mkdirErr != nil {
		return fmt.Errorf("could not create modules directory %s: %w", modulesDir, mkdirErr)
	}

	targetArg := target
	if rel, relErr := filepath.Rel(modulesDir, target); relErr == nil {
		targetArg = rel
	}
	if linkErr := os.Symlink(targetArg, linkPath); linkErr != nil {
		return fmt.Errorf("could not link local dependency %q to %s: %w", target, linkPath, linkErr)
	}
	return nil
}

// removeExistingModuleEntry removes whatever is currently at linkPath so a
// fresh link can be created. It reports whether linkPath already links to
// target, in which case there is nothing to do.
func removeExistingModuleEntry(modulesDir, linkPath, target string) (bool, error) {
	info, err := os.Lstat(linkPath)
	if err != nil {
		if os.IsNotExist(err) {
			return false, nil
		}
		return false, fmt.Errorf("could not inspect module path %s: %w", linkPath, err)
	}

	if info.Mode()&os.ModeSymlink == 0 {
		if removeErr := os.RemoveAll(linkPath); removeErr != nil {
			return false, fmt.Errorf("could not remove previous module directory %s: %w", linkPath, removeErr)
		}
		return false, nil
	}

	if existing, readErr := os.Readlink(linkPath); readErr == nil {
		existingAbs := existing
		if !filepath.IsAbs(existingAbs) {
			existingAbs = filepath.Join(modulesDir, existing)
		}
		if samePath(existingAbs, target) {
			return true, nil
		}
	}
	if removeErr := os.Remove(linkPath); removeErr != nil {
		return false, fmt.Errorf("could not replace link %s: %w", linkPath, removeErr)
	}
	return false, nil
}

// EnsureDependency ensures that the dependencies are added to the package.
func EnsureDependency(pkg *domain.Package, args []string) {
	for _, dependency := range args {
		if domain.IsLocalPath(dependency) {
			// A local folder is stored by its (normalized) path, not as a
			// repository URL, and it carries no meaningful version.
			normalized, err := normalizeLocalDependencyArg(dependency)
			if err != nil {
				msg.Die("❌ %s", err)
			}
			pkg.AddDependency(normalized, consts.MinimalDependencyVersion)
			continue
		}

		dependency = ParseDependency(dependency)

		dep, ver := parseURLAndVersion(dependency)
		if ver == "" {
			ver = consts.MinimalDependencyVersion
		}

		if strings.HasSuffix(strings.ToLower(dep), ".git") {
			dep = dep[:len(dep)-4]
		}

		pkg.AddDependency(dep, ver)
	}
}

// ParseDependency parses the dependency name and returns the full URL if needed.
//
// A bare name is first looked up in the project aliases registered with
// `boss config alias add` (see pkg/env.Configuration.Aliases). An alias wins
// over the built-in github.com/hashload/ fallback, so an alias may also
// shadow a real hashload repository. A version suffix (@version or :version)
// on an aliased name is preserved and appended to the alias URL.
func ParseDependency(dependencyName string) string {
	if strings.HasPrefix(dependencyName, "git@") ||
		strings.HasPrefix(dependencyName, "http://") ||
		strings.HasPrefix(dependencyName, "https://") {
		return dependencyName
	}
	if domain.IsLocalPath(dependencyName) {
		// A local folder is not a repository: return it unchanged instead
		// of prefixing it into a bogus "github.com/..." URL.
		return dependencyName
	}
	if !reHasSlash.MatchString(dependencyName) {
		if url, ok := resolveAlias(dependencyName); ok {
			return url
		}
		return "github.com/hashload/" + dependencyName
	}
	if !reHasMultiSlash.MatchString(dependencyName) {
		return "github.com/" + dependencyName
	}
	return dependencyName
}

// resolveAlias resolves a bare dependency name (optionally with a version
// suffix) against the registered project aliases.
func resolveAlias(dependencyName string) (string, bool) {
	url, version := parseURLAndVersion(dependencyName)
	if url == "" {
		return "", false
	}
	target, ok := env.GlobalConfiguration().ResolveAlias(url)
	if !ok {
		return "", false
	}
	if version != "" {
		// Keep the original separator (@ or :) and version suffix as given.
		return target + dependencyName[len(url):], true
	}
	return target, true
}
