//nolint:testpackage // Testing internal functions
package dcp

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/hashload/boss/internal/core/domain"
)

const coverageDpkContent = `package Foo;

requires
  rtl;

contains
  Unit1 in 'Unit1.pas';

end.
`

func coverageTestPackage(t *testing.T) (*domain.Package, domain.PackageLock) {
	t.Helper()
	dep := domain.ParseDependency("github.com/hashload/horse", "1.0.0")
	pkg := domain.NewPackage()
	pkg.Dependencies = map[string]string{"github.com/hashload/horse": "1.0.0"}
	lock := domain.PackageLock{
		Installed: map[string]domain.LockedDependency{
			dep.GetKey(): {
				Name:    dep.Name(),
				Version: "1.0.0",
				Artifacts: domain.DependencyArtifacts{
					Dcp: []string{"Foo.dcp", "Bar.txt", "Baz.DCP"},
				},
			},
		},
	}
	return pkg, lock
}

func TestGetDcpListFromDep(t *testing.T) {
	pkg, lock := coverageTestPackage(t)
	dep := pkg.GetParsedDependencies()[0]
	got := getDcpListFromDep(dep, lock)
	if len(got) != 2 || got[0] != "Foo.dcp" || got[1] != "Baz.DCP" {
		t.Fatalf("getDcpListFromDep() = %v, want [Foo.dcp Baz.DCP]", got)
	}
}

func TestGetRequiresList_StripsExtension(t *testing.T) {
	pkg, lock := coverageTestPackage(t)
	got := getRequiresList(pkg, lock)
	if len(got) != 2 || got[0] != "Foo" || got[1] != "Baz" {
		t.Fatalf("getRequiresList() = %v, want [Foo Baz]", got)
	}
}

func TestProcessFile_WithRequiresSection(t *testing.T) {
	out, changed := processFile(coverageDpkContent, []string{"Foo"})
	if !changed {
		t.Fatal("processFile() reported no change, want a change")
	}
	if !strings.Contains(out, "Foo{BOSS}") {
		t.Fatalf("processFile() output missing Foo{BOSS}:\n%s", out)
	}
	if !strings.Contains(out, "rtl,") {
		t.Fatalf("processFile() output lost the existing rtl entry:\n%s", out)
	}
	if !strings.Contains(out, "contains") {
		t.Fatalf("processFile() output lost the contains section:\n%s", out)
	}
}

func TestProcessFile_NoRequiresSectionAddsRequires(t *testing.T) {
	content := `library Foo;

contains
  Unit1 in 'Unit1.pas';

end.
`
	out, changed := processFile(content, []string{"Bar"})
	if !changed {
		t.Fatal("processFile() reported no change, want a change")
	}
	if !strings.Contains(out, "requires") || !strings.Contains(out, "Bar{BOSS}") {
		t.Fatalf("processFile() output missing requires/Bar{BOSS}:\n%s", out)
	}
}

func TestInjectDcps_RemovesStaleBossDep(t *testing.T) {
	content := "package Foo;\n\nrequires\n  Old{BOSS},\n  rtl;\n\ncontains\n  Unit1 in 'Unit1.pas';\n\nend.\n"
	out, changed := injectDcps(content, []string{"New"})
	if !changed {
		t.Fatal("injectDcps() reported no change, want a change")
	}
	if strings.Contains(out, "Old{BOSS}") {
		t.Fatalf("injectDcps() kept the stale Old{BOSS} entry:\n%s", out)
	}
	if !strings.Contains(out, "New{BOSS}") {
		t.Fatalf("injectDcps() output missing New{BOSS}:\n%s", out)
	}
	if !strings.Contains(out, "rtl") {
		t.Fatalf("injectDcps() output lost the existing rtl entry:\n%s", out)
	}
}

func TestInjectDcps_KeepsExistingBossDep(t *testing.T) {
	content := "package Foo;\n\nrequires\n  Foo{BOSS},\n  rtl;\n\ncontains\n  Unit1 in 'Unit1.pas';\n\nend.\n"
	out, changed := injectDcps(content, []string{"Foo"})
	if !changed {
		t.Fatal("injectDcps() reported no change, want a change")
	}
	if count := strings.Count(out, "Foo{BOSS}"); count != 1 {
		t.Fatalf("injectDcps() output has %d Foo{BOSS} entries, want exactly 1:\n%s", count, out)
	}
}

func TestInjectDcps_NoRequiresSection_ReturnsUnchanged(t *testing.T) {
	out, changed := injectDcps("package Foo;\n\ncontains\n  Unit1 in 'Unit1.pas';\n\nend.\n", []string{"Foo"})
	if changed {
		t.Fatal("injectDcps() reported a change without a requires section")
	}
	if strings.Contains(out, "Foo{BOSS}") {
		t.Fatal("injectDcps() injected without a requires section")
	}
}

func TestInjectDpcsFile(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	if err := os.WriteFile(filepath.Join(dir, "foo.dpk"), []byte(coverageDpkContent), 0600); err != nil {
		t.Fatalf("writing test .dpk: %v", err)
	}
	pkg, lock := coverageTestPackage(t)
	InjectDpcsFile("foo.dpk", pkg, lock)

	updated, err := os.ReadFile(filepath.Join(dir, "foo.dpk"))
	if err != nil {
		t.Fatalf("reading updated .dpk: %v", err)
	}
	if !strings.Contains(string(updated), "Foo{BOSS}") {
		t.Fatalf("InjectDpcsFile() did not inject Foo{BOSS}:\n%s", updated)
	}
	if !strings.Contains(string(updated), "Baz{BOSS}") {
		t.Fatalf("InjectDpcsFile() did not inject Baz{BOSS}:\n%s", updated)
	}
}

func TestInjectDpcsFile_MissingFileIsNoop(t *testing.T) {
	t.Chdir(t.TempDir())
	pkg, lock := coverageTestPackage(t)
	// Must not panic or exit: a missing .dpk is simply skipped.
	InjectDpcsFile("missing.dpk", pkg, lock)
}

func TestInjectDpcs(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	if err := os.WriteFile(filepath.Join(dir, "foo.dpk"), []byte(coverageDpkContent), 0600); err != nil {
		t.Fatalf("writing test .dpk: %v", err)
	}
	pkg, lock := coverageTestPackage(t)
	pkg.Projects = []string{"foo.dproj"}
	InjectDpcs(pkg, lock)

	updated, err := os.ReadFile(filepath.Join(dir, "foo.dpk"))
	if err != nil {
		t.Fatalf("reading updated .dpk: %v", err)
	}
	if !strings.Contains(string(updated), "Foo{BOSS}") {
		t.Fatalf("InjectDpcs() did not inject Foo{BOSS}:\n%s", updated)
	}
}
