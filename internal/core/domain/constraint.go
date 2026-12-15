package domain

import (
	"regexp"
	"strconv"
	"strings"

	"github.com/Masterminds/semver/v3"
	"github.com/hashload/boss/pkg/msg"
)

// npmRangePattern detects npm-style hyphen ranges (1.0.0 - 2.0.0).
var npmRangePattern = regexp.MustCompile(`^\s*([v\d][^\s]*)\s*-\s*([v\d][^\s]*)\s*$`)

// reFourPartVersion matches a four-part version (Major.Minor.Patch.Build),
// as used by Delphi/Lazarus versioning, e.g. "0.1.0.1". It is used to
// truncate the fourth component before handing the version to Masterminds
// semver, which strictly requires Major.Minor.Patch.
var reFourPartVersion = regexp.MustCompile(`(\d+)\.(\d+)\.(\d+)\.\d+`)

// reFourPartBuildNumber extracts the fourth component (Build) of a four-part
// version, e.g. "v0.1.0.1" → 1. It returns no match for versions with three
// or fewer parts.
var reFourPartBuildNumber = regexp.MustCompile(`^[vV]?\d+\.\d+\.\d+\.(\d+)`)

// NormalizeFourPartVersion truncates four-part versions (Major.Minor.Patch.Build,
// as used by Delphi/Lazarus versioning) to three parts so they can be parsed by
// Masterminds semver, which strictly requires Major.Minor.Patch. The fourth
// component (Build) is dropped for comparison only; callers must keep the
// original tag/ref for checkout. It also normalizes every four-part version
// inside a constraint string, e.g. ">=0.1.0.1 <0.2.0.0" → ">=0.1.0 <0.2.0".
// Versions with three or fewer parts are returned unchanged.
func NormalizeFourPartVersion(version string) string {
	return reFourPartVersion.ReplaceAllString(version, "${1}.${2}.${3}")
}

// FourPartBuildNumber returns the fourth component (Build) of a four-part
// version (Major.Minor.Patch.Build), or 0 when the version has three or fewer
// parts. It is used to order tags that compare equal once truncated to three
// parts, e.g. v0.1.0.1 over v0.1.0.
func FourPartBuildNumber(version string) int {
	matches := reFourPartBuildNumber.FindStringSubmatch(version)
	if matches == nil {
		return 0
	}
	build, err := strconv.Atoi(matches[1])
	if err != nil {
		return 0
	}
	return build
}

// ParseConstraint parses a version constraint, converting npm-style ranges to Go-compatible format.
func ParseConstraint(constraintStr string) (*semver.Constraints, error) {
	constraintStr = NormalizeFourPartVersion(constraintStr)
	constraint, err := semver.NewConstraint(constraintStr)
	if err == nil {
		return constraint, nil
	}

	if matches := npmRangePattern.FindStringSubmatch(constraintStr); matches != nil {
		start := strings.TrimPrefix(matches[1], "v")
		end := strings.TrimPrefix(matches[2], "v")
		converted := ">=" + start + " <=" + end
		msg.Info("♻️ Converting npm-style range '%s' to '%s'", constraintStr, converted)
		return semver.NewConstraint(converted)
	}

	converted := ConvertNpmConstraint(constraintStr)
	if converted != constraintStr {
		msg.Info("♻️ Converting constraint '%s' to '%s'", constraintStr, converted)
		return semver.NewConstraint(converted)
	}

	return nil, err
}

// ConvertNpmConstraint converts common npm constraint patterns to Go-compatible format.
func ConvertNpmConstraint(constraint string) string {
	constraint = strings.ReplaceAll(constraint, ".x", ".*")
	constraint = strings.ReplaceAll(constraint, ".X", ".*")
	constraint = strings.ReplaceAll(constraint, " && ", " ")
	return constraint
}

// StripVersionPrefix removes 'v' or 'V' prefix only if followed by a digit.
// Examples: "v1.0.0" → "1.0.0", "V2.3.4" → "2.3.4", "version-1.0.0" → "version-1.0.0".
func StripVersionPrefix(version string) string {
	if len(version) > 1 && (version[0] == 'v' || version[0] == 'V') {
		if version[1] >= '0' && version[1] <= '9' {
			return version[1:]
		}
	}
	return version
}
