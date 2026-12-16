//nolint:testpackage // Testing internal functions
package compiler

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/hashload/boss/internal/adapters/secondary/filesystem"
	"github.com/hashload/boss/internal/adapters/secondary/repository"
	"github.com/hashload/boss/internal/core/domain"
	"github.com/hashload/boss/internal/core/services/packages"
	"github.com/hashload/boss/pkg/pkgmanager"
)

// The dependency graph loads module manifests through the global pkgmanager
// singleton, which the application initializes at startup (setup.Initialize).
// Tests initialize it the same way, with the real file repositories.
func TestMain(m *testing.M) {
	fs := filesystem.NewOSFileSystem()
	pkgmanager.SetInstance(packages.NewPackageService(
		repository.NewFilePackageRepository(fs),
		repository.NewFileLockRepository(fs),
	))
	os.Exit(m.Run())
}

func coverageTestPackage(t *testing.T) *domain.Package {
	t.Helper()
	pkg := domain.NewPackage()
	pkg.Dependencies = map[string]string{
		"github.com/hashload/horse":             "^1.0.0",
		"github.com/hashload/dataset-serialize": "1.0.0",
	}
	pkg.Lock.Installed = map[string]domain.LockedDependency{}
	return pkg
}

func coverageMarkChanged(pkg *domain.Package, repos ...string) {
	for _, repo := range repos {
		dep := domain.ParseDependency(repo, "1.0.0")
		pkg.Lock.SetInstalled(dep, domain.LockedDependency{Changed: true})
	}
}

func coverageQueueNames(t *testing.T, pkg *domain.Package, allDeps bool) []string {
	t.Helper()
	var queue *domain.NodeQueue
	if allDeps {
		queue = LoadOrderGraphAll(pkg)
	} else {
		queue = loadOrderGraph(pkg)
	}
	var names []string
	for !queue.IsEmpty() {
		names = append(names, queue.Dequeue().Dep.Name())
	}
	return names
}

func TestLoadOrderGraphAll_IncludesAllDependencies(t *testing.T) {
	t.Chdir(t.TempDir())
	pkg := coverageTestPackage(t)
	names := coverageQueueNames(t, pkg, true)
	if len(names) != 2 {
		t.Fatalf("LoadOrderGraphAll() returned %d nodes, want 2: %v", len(names), names)
	}
	want := map[string]bool{
		"github_com_hashload_horse":             true,
		"github_com_hashload_dataset-serialize": true,
	}
	for _, name := range names {
		if !want[name] {
			t.Errorf("unexpected node %q", name)
		}
	}
}

func TestLoadOrderGraph_OnlyChangedDependencies(t *testing.T) {
	t.Chdir(t.TempDir())
	pkg := coverageTestPackage(t)

	// Nothing changed: the incremental graph is empty.
	if names := coverageQueueNames(t, pkg, false); len(names) != 0 {
		t.Fatalf("LoadOrderGraph() with no changes returned %v, want empty", names)
	}

	coverageMarkChanged(pkg, "github.com/hashload/horse")
	names := coverageQueueNames(t, pkg, false)
	if len(names) != 1 || names[0] != "github_com_hashload_horse" {
		t.Fatalf("LoadOrderGraph() with horse changed returned %v, want [github_com_hashload_horse]", names)
	}
}

func TestLoadOrderGraph_TransitiveDependency(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	// horse itself depends on another library: its boss.json lives in modules/horse.
	horseDir := filepath.Join(dir, "modules", "horse")
	if err := os.MkdirAll(horseDir, 0755); err != nil {
		t.Fatal(err)
	}
	horseManifest := `{"name":"horse","version":"1.0.0","dependencies":{"github.com/hashload/other":"1.0.0"}}`
	if err := os.WriteFile(filepath.Join(horseDir, "boss.json"), []byte(horseManifest), 0600); err != nil {
		t.Fatal(err)
	}

	pkg := coverageTestPackage(t)
	names := coverageQueueNames(t, pkg, true)
	if len(names) != 3 {
		t.Fatalf("LoadOrderGraphAll() returned %d nodes, want 3: %v", len(names), names)
	}
	// The transitive dependency must come before the package that needs it.
	horseIdx, otherIdx := -1, -1
	for i, name := range names {
		switch name {
		case "github_com_hashload_horse":
			horseIdx = i
		case "github_com_hashload_other":
			otherIdx = i
		}
	}
	if horseIdx == -1 || otherIdx == -1 {
		t.Fatalf("queue %v is missing horse or other", names)
	}
	if otherIdx > horseIdx {
		t.Fatalf("queue %v has horse before its dependency other", names)
	}
}

func TestExtractPackageNames(t *testing.T) {
	t.Chdir(t.TempDir())
	pkg := coverageTestPackage(t)
	if names, _ := extractPackageNames(pkg, buildDependencyGraph(pkg)); len(names) != 0 {
		t.Fatalf("extractPackageNames() with no changes = %v, want empty", names)
	}
	coverageMarkChanged(pkg, "github.com/hashload/horse", "github.com/hashload/dataset-serialize")
	names, _ := extractPackageNames(pkg, buildDependencyGraph(pkg))
	if len(names) != 2 {
		t.Fatalf("extractPackageNames() = %v, want 2 names", names)
	}
}

func coverageWriteModule(t *testing.T, dir, name, manifest string) {
	t.Helper()
	moduleDir := filepath.Join(dir, "modules", name)
	if err := os.MkdirAll(moduleDir, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(moduleDir, "boss.json"), []byte(manifest), 0600); err != nil {
		t.Fatal(err)
	}
}

func TestBuildDependencyGraph_SharedDependencyTraversedOnce(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	// a and b both depend on c: c must appear exactly once in the graph,
	// before both of its consumers.
	coverageWriteModule(t, dir, "a", `{"name":"a","version":"1.0.0","dependencies":{"example.com/diamond/c":"1.0.0"}}`)
	coverageWriteModule(t, dir, "b", `{"name":"b","version":"1.0.0","dependencies":{"example.com/diamond/c":"1.0.0"}}`)
	coverageWriteModule(t, dir, "c", `{"name":"c","version":"1.0.0"}`)

	pkg := domain.NewPackage()
	pkg.Dependencies = map[string]string{
		"example.com/diamond/a": "1.0.0",
		"example.com/diamond/b": "1.0.0",
	}
	pkg.Lock.Installed = map[string]domain.LockedDependency{}

	names := coverageQueueNames(t, pkg, true)
	if len(names) != 3 {
		t.Fatalf("LoadOrderGraphAll() returned %d nodes, want 3: %v", len(names), names)
	}
	want := map[string]bool{
		"example_com_diamond_a": true,
		"example_com_diamond_b": true,
		"example_com_diamond_c": true,
	}
	for i, name := range names {
		if !want[name] {
			t.Fatalf("unexpected node %q in queue %v", name, names)
		}
		if name == "example_com_diamond_c" && i != 0 {
			t.Fatalf("queue %v has c after its consumers, want c first", names)
		}
	}
}

func TestLoadGraph_SkipsAlreadySeenDependencies(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	// a depends on c, c depends on d. With c already seen, the walk must
	// still record the a -> c edge but must not descend into c's subtree,
	// so d never appears in the graph.
	coverageWriteModule(t, dir, "a", `{"name":"a","version":"1.0.0","dependencies":{"example.com/diamond/c":"1.0.0"}}`)
	coverageWriteModule(t, dir, "c", `{"name":"c","version":"1.0.0","dependencies":{"example.com/diamond/d":"1.0.0"}}`)
	coverageWriteModule(t, dir, "d", `{"name":"d","version":"1.0.0"}`)

	pkg := domain.NewPackage()
	pkg.Dependencies = map[string]string{"example.com/diamond/a": "1.0.0"}
	pkg.Lock.Installed = map[string]domain.LockedDependency{}

	graph := &domain.GraphItem{}
	seen := map[string]bool{"example_com_diamond_c": true}
	loadGraph(graph, nil, pkg.GetParsedDependencies(), nil, seen)
	queue := graph.Queue(pkg, true)
	var names []string
	for !queue.IsEmpty() {
		names = append(names, queue.Dequeue().Dep.Name())
	}
	if len(names) != 2 {
		t.Fatalf("loadGraph() with c seen returned %v, want [a c] without d", names)
	}
	for _, name := range names {
		if name == "example_com_diamond_d" {
			t.Fatalf("loadGraph() traversed into already-seen c and found d: %v", names)
		}
	}
}
