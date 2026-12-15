//nolint:testpackage // Testing internal functions
package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

func TestNormalizeDepKey(t *testing.T) {
	cases := []struct {
		in   string
		want string
	}{
		{"horse", "horse"},
		{"hashload/horse", "hashload/horse"},
		{"https://github.com/HashLoad/horse", "github.com/hashload/horse"},
		{"http://github.com/hashload/horse/", "github.com/hashload/horse"},
		{"git@github.com:hashload/horse.git", "github.com/hashload/horse"},
		{"https://github.com/hashload/horse.git", "github.com/hashload/horse"},
		{"  GitHub.com/HashLoad/Horse/  ", "github.com/hashload/horse"},
		{"gitlab.com/acme/lib", "gitlab.com/acme/lib"},
	}
	for _, tc := range cases {
		if got := normalizeDepKey(tc.in); got != tc.want {
			t.Errorf("normalizeDepKey(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestSplitRepoRef(t *testing.T) {
	cases := []struct {
		in                string
		host, owner, repo string
	}{
		{"horse", "github.com", "", "horse"},
		{"hashload/horse", "github.com", "hashload", "horse"},
		{"github.com/hashload/horse", "github.com", "hashload", "horse"},
		{"https://github.com/hashload/horse", "github.com", "hashload", "horse"},
		{"gitlab.com/acme/lib", "gitlab.com", "acme", "lib"},
		{"git@github.com:hashload/horse.git", "github.com", "hashload", "horse"},
	}
	for _, tc := range cases {
		host, owner, repo := splitRepoRef(tc.in)
		if host != tc.host || owner != tc.owner || repo != tc.repo {
			t.Errorf("splitRepoRef(%q) = (%q, %q, %q), want (%q, %q, %q)",
				tc.in, host, owner, repo, tc.host, tc.owner, tc.repo)
		}
	}
}

func TestBuildPurl(t *testing.T) {
	if got := buildPurl("hashload/horse", "1.2.3"); got != "pkg:github/hashload/horse@1.2.3" {
		t.Fatalf("buildPurl(github, exact version) = %q, want %q", got, "pkg:github/hashload/horse@1.2.3")
	}
	if got := buildPurl("hashload/horse", ""); got != "pkg:github/hashload/horse" {
		t.Fatalf("buildPurl(github, no version) = %q, want %q", got, "pkg:github/hashload/horse")
	}
	if got := buildPurl("horse", "1.0.0"); got != "pkg:generic/horse@1.0.0"+
		"?vcs_url=git%2Bhttps%3A%2F%2Fgithub.com%2Fhorse" {
		t.Fatalf("buildPurl(bare name) = %q, want generic purl with vcs_url", got)
	}
	got := buildPurl("gitlab.com/acme/lib", "2.0.0")
	if !strings.HasPrefix(got, "pkg:generic/lib@2.0.0?vcs_url=") {
		t.Fatalf("buildPurl(non-github host) = %q, want pkg:generic with vcs_url", got)
	}
	if !strings.Contains(got, "gitlab.com") || !strings.Contains(got, "acme") {
		t.Fatalf("buildPurl(non-github host) = %q, vcs_url should carry the host and owner", got)
	}
	if got := buildPurl("", "1.0.0"); got != "" {
		t.Fatalf("buildPurl(empty name) = %q, want empty", got)
	}
}

func TestGenerateUUID_Format(t *testing.T) {
	re := regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$`)
	first := generateUUID()
	if !re.MatchString(first) {
		t.Fatalf("generateUUID() = %q, not a v4 UUID", first)
	}
	if second := generateUUID(); second == first {
		t.Fatal("generateUUID() returned the same value twice")
	}
}

func TestGenerateCycloneDxSbom(t *testing.T) {
	outDir := t.TempDir()
	manifest := bossManifest{Name: "myapp", Version: "1.0.0", Description: "test app"}
	components := []sbomComponent{
		{Name: "horse", Version: "1.2.3", Constraint: "^1.0.0", Purl: "pkg:github/hashload/horse@1.2.3", Resolved: true},
		{Name: "unresolved-lib", Version: "", Constraint: "^2.0.0",
			Purl: "pkg:github/hashload/unresolved-lib", Resolved: false},
	}
	generateCycloneDxSbom("myapp", manifest, components, outDir)

	data, err := os.ReadFile(filepath.Join(outDir, "myapp.cdx.json"))
	if err != nil {
		t.Fatalf("SBOM file not written: %v", err)
	}
	var doc map[string]any
	if err := json.Unmarshal(data, &doc); err != nil {
		t.Fatalf("SBOM is not valid JSON: %v", err)
	}
	if doc["bomFormat"] != "CycloneDX" || doc["specVersion"] != "1.5" {
		t.Fatalf("SBOM header = %v/%v, want CycloneDX/1.5", doc["bomFormat"], doc["specVersion"])
	}
	serial, _ := doc["serialNumber"].(string)
	if !strings.HasPrefix(serial, "urn:uuid:") {
		t.Fatalf("serialNumber = %q, want urn:uuid: prefix", serial)
	}
	meta, _ := doc["metadata"].(map[string]any)
	root, _ := meta["component"].(map[string]any)
	if root["name"] != "myapp" || root["version"] != "1.0.0" {
		t.Fatalf("metadata component = %v, want myapp 1.0.0", root)
	}
	comps, _ := doc["components"].([]any)
	if len(comps) != 2 {
		t.Fatalf("len(components) = %d, want 2", len(comps))
	}
	first, _ := comps[0].(map[string]any)
	if first["name"] != "horse" || first["version"] != "1.2.3" || first["purl"] != "pkg:github/hashload/horse@1.2.3" {
		t.Fatalf("first component = %v, want horse 1.2.3 with its purl", first)
	}
	props, _ := first["properties"].([]any)
	foundResolved, foundConstraint := false, false
	for _, p := range props {
		prop, _ := p.(map[string]any)
		if prop["name"] == "boss:resolved" && prop["value"] == "true" {
			foundResolved = true
		}
		if prop["name"] == "boss:constraint" && prop["value"] == "^1.0.0" {
			foundConstraint = true
		}
	}
	if !foundResolved || !foundConstraint {
		t.Fatalf("first component properties = %v, want boss:resolved=true and boss:constraint=^1.0.0", props)
	}
}

func TestGenerateCycloneDxSbom_Defaults(t *testing.T) {
	outDir := t.TempDir()
	generateCycloneDxSbom("proj", bossManifest{}, nil, outDir)
	data, err := os.ReadFile(filepath.Join(outDir, "proj.cdx.json"))
	if err != nil {
		t.Fatalf("SBOM file not written: %v", err)
	}
	var doc map[string]any
	if err := json.Unmarshal(data, &doc); err != nil {
		t.Fatalf("SBOM is not valid JSON: %v", err)
	}
	meta, _ := doc["metadata"].(map[string]any)
	root, _ := meta["component"].(map[string]any)
	if root["name"] != "my-delphi-app" || root["version"] != "1.0.0" {
		t.Fatalf("metadata component = %v, want defaults my-delphi-app 1.0.0", root)
	}
	if comps, _ := doc["components"].([]any); len(comps) != 0 {
		t.Fatalf("len(components) = %d, want 0", len(comps))
	}
}

func TestGenerateSpdxSbom(t *testing.T) {
	outDir := t.TempDir()
	manifest := bossManifest{Name: "myapp", Version: "1.0.0"}
	components := []sbomComponent{
		{Name: "horse", Version: "1.2.3", Purl: "pkg:github/hashload/horse@1.2.3"},
	}
	generateSpdxSbom("myapp", manifest, components, outDir)

	data, err := os.ReadFile(filepath.Join(outDir, "myapp.spdx"))
	if err != nil {
		t.Fatalf("SBOM file not written: %v", err)
	}
	content := string(data)
	for _, want := range []string{
		"SPDXVersion: SPDX-2.3",
		"DocumentName: myapp-SBOM",
		"PackageName: myapp",
		"PackageVersion: 1.0.0",
		"PackageName: horse",
		"PackageVersion: 1.2.3",
		"ExternalRef: PACKAGE-MANAGER purl pkg:github/hashload/horse@1.2.3",
		"Relationship: SPDXRef-Package-Root DEPENDS_ON SPDXRef-Package-Dep-1",
	} {
		if !strings.Contains(content, want) {
			t.Errorf("SPDX SBOM missing %q\ncontent:\n%s", want, content)
		}
	}
}
