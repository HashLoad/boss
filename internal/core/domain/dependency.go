package domain

import (
	//nolint:gosec // MD5 used for dependency hashing, not security
	"crypto/md5"
	"encoding/hex"
	"io"
	"path"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/Masterminds/semver/v3"
	"github.com/hashload/boss/pkg/consts"
	"github.com/hashload/boss/pkg/env"

	"github.com/hashload/boss/pkg/msg"
)

var (
	reSSHUrl            = regexp.MustCompile(`(?m)([\w\d.]*)(?:/)(.*)`)
	reURLPrefix         = regexp.MustCompile(`^[^/^:]+`)
	reHasHTTPS          = regexp.MustCompile(`(?m)^https?:\/\/`)
	reVersionMajorMinor = regexp.MustCompile(`(?m)^(.|)(\d+)\.(\d+)$`)
	reVersionMajor      = regexp.MustCompile(`(?m)^(.|)(\d+)$`)
)

// Dependency represents a package dependency.
type Dependency struct {
	Repository string
	version    string
	UseSSH     bool
}

// IsLocalPath reports whether s looks like a filesystem path to a local
// folder rather than a repository name: it starts with "./", "../", "/" or
// "\", is exactly "." or "..", or is a Windows drive-letter/UNC path.
// A bare name such as "horse" or "owner/repo" is not a local path.
func IsLocalPath(s string) bool {
	switch {
	case s == "." || s == "..":
		return true
	case strings.HasPrefix(s, "./") || strings.HasPrefix(s, "../") ||
		strings.HasPrefix(s, "/") || strings.HasPrefix(s, `\`):
		return true
	case len(s) >= 3 && s[1] == ':' && (s[2] == '/' || s[2] == '\\') &&
		((s[0] >= 'a' && s[0] <= 'z') || (s[0] >= 'A' && s[0] <= 'Z')):
		return true
	default:
		return false
	}
}

// IsLocal reports whether the dependency comes from a local folder
// (see IsLocalPath) instead of a remote repository.
func (p *Dependency) IsLocal() bool {
	return IsLocalPath(p.Repository)
}

// LocalPath resolves a local dependency to the absolute path of its folder.
// Relative paths resolve against the project directory (the current working
// directory); absolute paths are only cleaned. Callers must check IsLocal
// first: for a remote dependency the result is meaningless.
func (p *Dependency) LocalPath() string {
	repo := filepath.FromSlash(p.Repository)
	if filepath.IsAbs(repo) {
		return filepath.Clean(repo)
	}
	return filepath.Join(env.GetCurrentDir(), repo)
}

// HashName returns the MD5 hash of the repository name.
func (p *Dependency) HashName() string {
	//nolint:gosec // We are not using this for security purposes
	hash := md5.New()
	if _, err := io.WriteString(hash, strings.ToLower(p.Repository)); err != nil {
		msg.Warn("⚠️ Failed on write dependency hash")
	}
	return hex.EncodeToString(hash.Sum(nil))
}

// GetVersion returns the version of the dependency.
func (p *Dependency) GetVersion() string {
	return p.version
}

// SSHUrl returns the SSH URL format for the repository.
func (p *Dependency) SSHUrl() string {
	if strings.Contains(p.Repository, "@") {
		return p.Repository
	}
	submatch := reSSHUrl.FindStringSubmatch(p.Repository)
	provider := submatch[1]
	repo := submatch[2]
	return "git@" + provider + ":" + repo
}

// GetURLPrefix returns the provider prefix of the repository URL.
func (p *Dependency) GetURLPrefix() string {
	return reURLPrefix.FindString(p.Repository)
}

// GetURL returns the full URL for the repository, handling SSH and HTTPS.
func (p *Dependency) GetURL() string {
	if strings.HasPrefix(p.Repository, "git@") {
		return p.Repository
	}
	prefix := p.GetURLPrefix()
	auth := env.GlobalConfiguration().Auth[prefix]
	if auth != nil {
		if auth.UseSSH {
			return p.SSHUrl()
		}
	}
	if p.UseSSH {
		return p.SSHUrl()
	}
	if reHasHTTPS.MatchString(p.Repository) {
		return p.Repository
	}

	return "https://" + p.Repository
}

// ParseDependency creates a Dependency object from repository string and version info.
func ParseDependency(repo string, info string) Dependency {
	parsed := strings.Split(info, ":")
	dependency := Dependency{}
	dependency.Repository = repo
	dependency.version = parsed[0]
	if reVersionMajorMinor.MatchString(dependency.version) {
		msg.Debug("Current version for %s is not semantic (x.y.z), for comparison using %s -> %s",
			dependency.Repository, dependency.version, dependency.version+".0")
		dependency.version += ".0"
	}
	if reVersionMajor.MatchString(dependency.version) {
		msg.Debug("Current version for %s is not semantic (x.y.z), for comparison using %s -> %s",
			dependency.Repository, dependency.version, dependency.version+".0.0")
		dependency.version += ".0.0"
	}
	if len(parsed) > 1 {
		dependency.UseSSH = parsed[1] == consts.GitProtocolSSH
	}
	return dependency
}

// GetDependencies converts a map of dependencies to a slice of Dependency objects.
func GetDependencies(deps map[string]string) []Dependency {
	dependencies := make([]Dependency, 0)
	for repo, info := range deps {
		dependencies = append(dependencies, ParseDependency(repo, info))
	}
	return dependencies
}

// GetDependenciesNames returns a slice of dependency names.
func GetDependenciesNames(deps []Dependency) []string {
	var dependencies []string
	for _, info := range deps {
		dependencies = append(dependencies, info.Name())
	}
	return dependencies
}

// splitRepo normalizes a repository string (strip the scheme and any
// credentials, turn the SSH colon into a slash, strip a .git suffix and a
// trailing slash) and splits it into path segments.
func splitRepo(repo string) []string {
	repo = strings.TrimPrefix(repo, "https://")
	repo = strings.TrimPrefix(repo, "http://")
	if idx := strings.Index(repo, "@"); idx != -1 {
		repo = repo[idx+1:]
	}
	// Replace colon with slash (for SSH format like git@github.com:owner/repo)
	repo = strings.ReplaceAll(repo, ":", "/")
	// Trim trailing .git and slashes
	repo = strings.TrimSuffix(repo, ".git")
	repo = strings.TrimSuffix(repo, "/")

	return strings.Split(repo, "/")
}

// Name returns the unique, collision-free name of the dependency based on its repository URL.
// For a local folder dependency it is the folder's own name, so the folder is
// linked under modules/<name> just like a cloned repository. A path that
// carries no folder name itself (".", "..", "../..") resolves against the
// project directory: `boss install ../` in sample/ names the module after
// the parent folder.
func (p *Dependency) Name() string {
	if p.IsLocal() {
		base := path.Base(strings.ReplaceAll(filepath.ToSlash(p.Repository), "\\", "/"))
		if base == "." || base == ".." || base == "/" || base == "" {
			resolved := filepath.Base(p.LocalPath())
			if resolved != "." && resolved != ".." && resolved != "/" && resolved != "" {
				return resolved
			}
			return "local"
		}
		return base
	}

	parts := splitRepo(p.Repository)
	if len(parts) <= 1 {
		return parts[0]
	}

	// Join with underscore and replace dots in host/domain to get a clean, safe folder name
	res := strings.Join(parts, "_")
	res = strings.ReplaceAll(res, ".", "_")
	return res
}

// ShortName returns the bare library name of the dependency: the last
// segment of the repository path (e.g. "horse" for
// "github.com/hashload/horse"). This is the folder name boss <= v3.0.12
// used under modules/; since v3.0.13 the folder is Name() instead (issue
// #315). ShortName is only a folder name: it is not unique across
// repositories, so it must never be used as an identity key.
//
// A local folder dependency is already flat: its folder name is Name()
// itself (issue #109), so it must never be resolved against the
// repository path — for a path like ".." the last segment would be ".."
// and would escape modules/ in the folder probes.
func (p *Dependency) ShortName() string {
	if p.IsLocal() {
		return p.Name()
	}
	parts := splitRepo(p.Repository)
	return parts[len(parts)-1]
}

// GetKey returns the normalized key for the dependency (lowercase repository).
func (p *Dependency) GetKey() string {
	return strings.ToLower(p.Repository)
}

// RepositoryName returns the normalized, collision-free name for a raw
// repository string, ignoring protocol, credentials and a .git suffix.
// Use it to compare user-supplied dependency arguments against boss.json
// keys, which may or may not carry a protocol prefix.
func RepositoryName(repo string) string {
	d := Dependency{Repository: repo}
	return d.Name()
}

// NeedsVersionUpdate checks if a version update is needed based on semver comparison.
func NeedsVersionUpdate(currentVersion, newVersion string) bool {
	parsedNew, err := semver.NewVersion(NormalizeFourPartVersion(newVersion))
	if err != nil {
		return newVersion != currentVersion
	}

	parsedCurrent, err := semver.NewVersion(NormalizeFourPartVersion(currentVersion))
	if err != nil {
		return newVersion != currentVersion
	}

	return parsedNew.GreaterThan(parsedCurrent)
}
