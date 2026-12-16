//nolint:testpackage // Testing internal functions
package compiler

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/hashload/boss/internal/core/domain"
	"github.com/hashload/boss/internal/core/services/compilerselector"
	"github.com/hashload/boss/internal/core/services/tracker"
	"github.com/hashload/boss/pkg/consts"
	"github.com/hashload/boss/pkg/msg"
)

// chunk5HorseDep is the dependency used by the chunk 5 tests: its module
// directory is modules/horse (flat name) and its encoded name is
// github_com_hashload_horse.
func chunk5HorseDep() domain.Dependency {
	return domain.ParseDependency("github.com/hashload/horse", "1.0.0")
}

// chunk5ProjectDir creates a temp project dir with BOSS_HOME pointed at a
// temp home, and chdirs into it so env.GetModulesDir() resolves there.
func chunk5ProjectDir(t *testing.T) string {
	t.Helper()
	projDir := t.TempDir()
	t.Setenv("BOSS_HOME", t.TempDir())
	t.Chdir(projDir)
	return projDir
}

// chunk5WriteModule creates modules/<flat name> under projDir and writes
// boss.json there when content is not empty. It returns the module dir.
func chunk5WriteModule(t *testing.T, projDir string, dep domain.Dependency, content string) string {
	t.Helper()
	depPath := filepath.Join(projDir, "modules", dep.ShortName())
	if err := os.MkdirAll(depPath, 0755); err != nil {
		t.Fatalf("failed to create module dir: %v", err)
	}
	if content != "" {
		if err := os.WriteFile(filepath.Join(depPath, "boss.json"), []byte(content), 0600); err != nil {
			t.Fatalf("failed to write boss.json: %v", err)
		}
	}
	return depPath
}

// chunk5SetQuiet sets the global quiet mode for the test and restores the
// previous value afterwards.
func chunk5SetQuiet(t *testing.T, quiet bool) {
	t.Helper()
	wasQuiet := msg.IsQuietMode()
	msg.SetQuietMode(quiet)
	t.Cleanup(func() { msg.SetQuietMode(wasQuiet) })
}

// chunk5StubLazbuild creates a temp dir with an executable lazbuild stub
// that exits with the given code, and prepends it to PATH.
func chunk5StubLazbuild(t *testing.T, exitCode int) {
	t.Helper()
	stubDir := t.TempDir()
	script := fmt.Sprintf("#!/bin/sh\nexit %d\n", exitCode)
	stubPath := filepath.Join(stubDir, "lazbuild")
	if err := os.WriteFile(stubPath, []byte(script), 0755); err != nil {
		t.Fatalf("failed to write lazbuild stub: %v", err)
	}
	t.Setenv("PATH", stubDir+string(os.PathListSeparator)+os.Getenv("PATH"))
}

// chunk5NullTracker returns a BuildTracker that never renders (IsEnabled
// returns false), so the msg.* branches are exercised.
func chunk5NullTracker() *BuildTracker {
	return &BuildTracker{Tracker: tracker.NewNull[BuildStatus]()}
}

// chunk5WriteFile creates parent dirs as needed and writes content.
func chunk5WriteFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		t.Fatalf("failed to create parent dir: %v", err)
	}
	if err := os.WriteFile(path, []byte(content), 0600); err != nil {
		t.Fatalf("failed to write %s: %v", path, err)
	}
}

func TestChunk5BuildSearchPath_NilDependency(t *testing.T) {
	if got := buildSearchPath(nil, consts.PlatformWin32.String()); got != "" {
		t.Fatalf("buildSearchPath(nil) = %q, want empty", got)
	}
}

func TestChunk5BuildSearchPath_ModuleWithoutManifest(t *testing.T) {
	projDir := chunk5ProjectDir(t)
	dep := chunk5HorseDep()
	chunk5WriteModule(t, projDir, dep, "")
	got := buildSearchPath(&dep, consts.PlatformWin32.String())
	want := filepath.Join(projDir, "modules", "horse")
	if got != want {
		t.Fatalf("buildSearchPath() = %q, want %q", got, want)
	}
}

func TestChunk5BuildSearchPath_WithMainSrcSetupAndNestedDep(t *testing.T) {
	projDir := chunk5ProjectDir(t)
	dep := chunk5HorseDep()
	manifest := `{"name":"horse","version":"1.0.0","mainsrc":"src",` +
		`"setup":[{"dir":"src/win32","platforms":["Win32"]},` +
		`{"dir":"src/win64","platforms":["Win64"]}],` +
		`"dependencies":{"github.com/hashload/other":"1.0.0"}}`
	chunk5WriteModule(t, projDir, dep, manifest)

	got := buildSearchPath(&dep, consts.PlatformWin32.String())
	modulesDir := filepath.Join(projDir, "modules")
	for _, want := range []string{
		filepath.Join(modulesDir, "horse"),
		filepath.Join(modulesDir, "horse", "src"),
		filepath.Join(modulesDir, "horse", "src", "win32"),
		filepath.Join(modulesDir, "other"),
	} {
		if !strings.Contains(got, want) {
			t.Errorf("buildSearchPath() = %q, want it to contain %q", got, want)
		}
	}
	if strings.Contains(got, filepath.Join(modulesDir, "horse", "src", "win64")) {
		t.Errorf("buildSearchPath() = %q, must not contain the Win64 setup dir", got)
	}
}

func TestChunk5CompileLazarus_Success(t *testing.T) {
	dir := t.TempDir()
	lpiPath := filepath.Join(dir, "Foo.lpi")
	chunk5WriteFile(t, lpiPath, "")
	chunk5StubLazbuild(t, 0)

	if !compileLazarus(lpiPath, nil) {
		t.Fatal("compileLazarus() with a stub exiting 0 returned false, want true")
	}
	// A successful build removes its log file.
	if _, err := os.Stat(filepath.Join(dir, "build_boss_Foo.log")); !os.IsNotExist(err) {
		t.Error("compileLazarus() left the build log behind after success")
	}
}

func TestChunk5CompileLazarus_FailureKeepsLog(t *testing.T) {
	dir := t.TempDir()
	lpiPath := filepath.Join(dir, "Foo.lpi")
	chunk5WriteFile(t, lpiPath, "")
	chunk5StubLazbuild(t, 1)

	if compileLazarus(lpiPath, nil) {
		t.Fatal("compileLazarus() with a stub exiting 1 returned true, want false")
	}
	if _, err := os.Stat(filepath.Join(dir, "build_boss_Foo.log")); err != nil {
		t.Errorf("compileLazarus() removed the build log after failure: %v", err)
	}
}

func TestChunk5CompileLazarus_NotOnPath(t *testing.T) {
	dir := t.TempDir()
	lpiPath := filepath.Join(dir, "Foo.lpi")
	chunk5WriteFile(t, lpiPath, "")
	t.Setenv("PATH", t.TempDir())

	if compileLazarus(lpiPath, nil) {
		t.Fatal("compileLazarus() without lazbuild on PATH returned true, want false")
	}
}

func TestChunk5CompileLazarus_LogCreationFails(t *testing.T) {
	dir := t.TempDir()
	lpiPath := filepath.Join(dir, "Foo.lpi")
	chunk5WriteFile(t, lpiPath, "")
	// A directory where the log file should be makes OpenFile fail.
	if err := os.Mkdir(filepath.Join(dir, "build_boss_Foo.log"), 0755); err != nil {
		t.Fatal(err)
	}
	chunk5StubLazbuild(t, 0)

	if compileLazarus(lpiPath, nil) {
		t.Fatal("compileLazarus() with an unwritable log path returned true, want false")
	}
}

func TestChunk5CompileLazarus_EnabledTracker(t *testing.T) {
	dir := t.TempDir()
	lpiPath := filepath.Join(dir, "Foo.lpi")
	chunk5WriteFile(t, lpiPath, "")
	chunk5StubLazbuild(t, 0)
	buildTracker := NewBuildTracker([]string{"foo"})
	defer buildTracker.Stop()

	if !compileLazarus(lpiPath, buildTracker) {
		t.Fatal("compileLazarus() with an enabled tracker returned false, want true")
	}
}

func TestChunk5CompileLazarus_NullTracker(t *testing.T) {
	dir := t.TempDir()
	lpiPath := filepath.Join(dir, "Foo.lpi")
	chunk5WriteFile(t, lpiPath, "")
	chunk5StubLazbuild(t, 0)

	if !compileLazarus(lpiPath, chunk5NullTracker()) {
		t.Fatal("compileLazarus() with a null tracker returned false, want true")
	}
}

func TestChunk5Compile_DprojFailsOnLinux(t *testing.T) {
	projDir := chunk5ProjectDir(t)
	dep := chunk5HorseDep()
	moduleDir := chunk5WriteModule(t, projDir, dep, "")
	dprojPath := filepath.Join(moduleDir, "Horse.dproj")
	chunk5WriteFile(t, dprojPath, "")

	// On Linux the generated .bat cannot execute, so compile fails — but it
	// must clean up the boss.cfg it created.
	if compile(dprojPath, &dep, domain.PackageLock{}, nil, nil) {
		t.Fatal("compile() of a .dproj on Linux returned true, want false")
	}
	if _, err := os.Stat(filepath.Join(moduleDir, "boss.cfg")); !os.IsNotExist(err) {
		t.Error("compile() did not remove boss.cfg after the failed build")
	}
}

func TestChunk5Compile_DprojWithManifestAndSelectedCompiler(t *testing.T) {
	projDir := chunk5ProjectDir(t)
	dep := chunk5HorseDep()
	moduleDir := chunk5WriteModule(t, projDir, dep,
		`{"name":"horse","version":"1.0.0","projects":["Horse.dproj"]}`)
	dprojPath := filepath.Join(moduleDir, "Horse.dproj")
	chunk5WriteFile(t, dprojPath, "")
	selected := &compilerselector.SelectedCompiler{
		Version: "37.0",
		Arch:    consts.PlatformWin64.String(),
		BinDir:  filepath.Join(projDir, "bin"),
	}

	if compile(dprojPath, &dep, domain.PackageLock{}, chunk5NullTracker(), selected) {
		t.Fatal("compile() of a .dproj on Linux returned true, want false")
	}
}

func TestChunk5Compile_DprojCompilerBinaryPerArch(t *testing.T) {
	archs := []string{
		consts.PlatformWin64.String(),
		consts.PlatformOSX64.String(),
		consts.PlatformLinux64.String(),
	}
	for _, arch := range archs {
		t.Run(arch, func(t *testing.T) {
			projDir := chunk5ProjectDir(t)
			dep := chunk5HorseDep()
			moduleDir := chunk5WriteModule(t, projDir, dep, "")
			dprojPath := filepath.Join(moduleDir, "Horse.dproj")
			chunk5WriteFile(t, dprojPath, "")
			selected := &compilerselector.SelectedCompiler{Arch: arch, BinDir: projDir}

			if compile(dprojPath, &dep, domain.PackageLock{}, nil, selected) {
				t.Fatalf("compile() with arch %s returned true, want false", arch)
			}
		})
	}
}

func TestChunk5Compile_CfgWriteFails(t *testing.T) {
	projDir := chunk5ProjectDir(t)
	dep := chunk5HorseDep()
	moduleDir := chunk5WriteModule(t, projDir, dep, "")
	dprojPath := filepath.Join(moduleDir, "Horse.dproj")
	chunk5WriteFile(t, dprojPath, "")
	// A directory where boss.cfg should be makes the config write fail.
	if err := os.Mkdir(filepath.Join(moduleDir, "boss.cfg"), 0755); err != nil {
		t.Fatal(err)
	}

	if compile(dprojPath, &dep, domain.PackageLock{}, nil, nil) {
		t.Fatal("compile() with an unwritable boss.cfg returned true, want false")
	}
}

func TestChunk5Compile_BatWriteFails(t *testing.T) {
	projDir := chunk5ProjectDir(t)
	dep := chunk5HorseDep()
	moduleDir := chunk5WriteModule(t, projDir, dep, "")
	dprojPath := filepath.Join(moduleDir, "Horse.dproj")
	chunk5WriteFile(t, dprojPath, "")
	// A directory where the build script should be makes its write fail.
	if err := os.Mkdir(filepath.Join(moduleDir, "build_boss_Horse.bat"), 0755); err != nil {
		t.Fatal(err)
	}

	if compile(dprojPath, &dep, domain.PackageLock{}, nil, nil) {
		t.Fatal("compile() with an unwritable build script returned true, want false")
	}
	if _, err := os.Stat(filepath.Join(moduleDir, "boss.cfg")); !os.IsNotExist(err) {
		t.Error("compile() did not remove boss.cfg after the failed script write")
	}
}

func TestChunk5Compile_LpiDelegatesToLazarus(t *testing.T) {
	projDir := chunk5ProjectDir(t)
	dep := chunk5HorseDep()
	moduleDir := chunk5WriteModule(t, projDir, dep, "")
	lpiPath := filepath.Join(moduleDir, "Horse.lpi")
	chunk5WriteFile(t, lpiPath, "")
	chunk5StubLazbuild(t, 0)

	if !compile(lpiPath, &dep, domain.PackageLock{}, nil, nil) {
		t.Fatal("compile() of a .lpi with a working lazbuild stub returned false, want true")
	}
}

func TestChunk5DefaultProjectCompiler_Compile(t *testing.T) {
	projDir := chunk5ProjectDir(t)
	dep := chunk5HorseDep()
	moduleDir := chunk5WriteModule(t, projDir, dep, "")
	compiler := &DefaultProjectCompiler{}

	lpiPath := filepath.Join(moduleDir, "Horse.lpi")
	chunk5WriteFile(t, lpiPath, "")
	chunk5StubLazbuild(t, 0)
	if !compiler.Compile(lpiPath, &dep, domain.PackageLock{}) {
		t.Fatal("DefaultProjectCompiler.Compile() of a .lpi returned false, want true")
	}

	dprojPath := filepath.Join(moduleDir, "Horse.dproj")
	chunk5WriteFile(t, dprojPath, "")
	if compiler.Compile(dprojPath, &dep, domain.PackageLock{}) {
		t.Fatal("DefaultProjectCompiler.Compile() of a .dproj on Linux returned true, want false")
	}
}

func TestChunk5DefaultGraphBuilder(t *testing.T) {
	t.Chdir(t.TempDir())
	pkg := coverageTestPackage(t)
	builder := &DefaultGraphBuilder{}

	// Nothing changed: the incremental graph is empty.
	if queue := builder.LoadOrderGraph(pkg); !queue.IsEmpty() {
		t.Fatal("LoadOrderGraph() with no changes returned a non-empty queue")
	}

	coverageMarkChanged(pkg, "github.com/hashload/horse")
	if queue := builder.LoadOrderGraph(pkg); queue.IsEmpty() {
		t.Fatal("LoadOrderGraph() with horse changed returned an empty queue")
	}
	allQueue := builder.LoadOrderGraphAll(pkg)
	allCount := 0
	for !allQueue.IsEmpty() {
		allQueue.Dequeue()
		allCount++
	}
	if allCount != 2 {
		t.Fatalf("LoadOrderGraphAll() returned %d nodes, want 2", allCount)
	}
}

func TestChunk5InitializeBuildTracker_EmptyNamesUsesNull(t *testing.T) {
	buildTracker := initializeBuildTracker(nil)
	if buildTracker.IsEnabled() {
		t.Fatal("initializeBuildTracker(nil) returned an enabled tracker, want null")
	}
	buildTracker.Stop()
}

func TestChunk5InitializeBuildTracker_QuietUsesNull(t *testing.T) {
	chunk5SetQuiet(t, true)
	buildTracker := initializeBuildTracker([]string{"horse"})
	if buildTracker.IsEnabled() {
		t.Fatal("initializeBuildTracker() in quiet mode returned an enabled tracker, want null")
	}
	buildTracker.Stop()
}

func TestChunk5InitializeBuildTracker_RealTracker(t *testing.T) {
	chunk5SetQuiet(t, false)
	buildTracker := initializeBuildTracker([]string{"horse"})
	defer buildTracker.Stop()
	if !buildTracker.IsEnabled() {
		t.Fatal("initializeBuildTracker() outside quiet mode returned a null tracker")
	}
}

func TestChunk5ReportHelpers_DisabledTracker(_ *testing.T) {
	// With a null tracker every report helper takes the msg.* branch and
	// must not panic.
	nullTracker := chunk5NullTracker()
	reportBuildStart(nullTracker, "horse")
	reportBuildResult(nullTracker, "horse", false)
	reportBuildResult(nullTracker, "horse", true)
	reportNoProjects(nullTracker, "horse")
	reportNoBossJSON(nullTracker, "horse")
}

func TestChunk5ReportHelpers_EnabledTracker(t *testing.T) {
	buildTracker := NewBuildTracker([]string{"horse"})
	defer buildTracker.Stop()

	reportBuildStart(buildTracker, "horse")
	if status, ok := buildTracker.GetStatus("horse"); !ok || status != BuildStatusBuilding {
		t.Fatalf("GetStatus(horse) = (%v, %v) after reportBuildStart, want (Building, true)", status, ok)
	}
	reportBuildResult(buildTracker, "horse", false)
	if status, ok := buildTracker.GetStatus("horse"); !ok || status != BuildStatusSuccess {
		t.Fatalf("GetStatus(horse) = (%v, %v) after successful reportBuildResult, want (Success, true)", status, ok)
	}
	reportBuildResult(buildTracker, "horse", true)
	if status, ok := buildTracker.GetStatus("horse"); !ok || status != BuildStatusFailed {
		t.Fatalf("GetStatus(horse) = (%v, %v) after failed reportBuildResult, want (Failed, true)", status, ok)
	}
	reportNoProjects(buildTracker, "horse")
	if status, ok := buildTracker.GetStatus("horse"); !ok || status != BuildStatusSkipped {
		t.Fatalf("GetStatus(horse) = (%v, %v) after reportNoProjects, want (Skipped, true)", status, ok)
	}
	reportNoBossJSON(buildTracker, "horse")
	if status, ok := buildTracker.GetStatus("horse"); !ok || status != BuildStatusSkipped {
		t.Fatalf("GetStatus(horse) = (%v, %v) after reportNoBossJSON, want (Skipped, true)", status, ok)
	}
}

func TestChunk5BuildProjectsForDependency_EnabledTracker(t *testing.T) {
	projDir := chunk5ProjectDir(t)
	dep := chunk5HorseDep()
	chunk5WriteModule(t, projDir, dep,
		`{"name":"horse","version":"1.0.0","projects":["Horse.dproj"]}`)
	chunk5WriteFile(t, filepath.Join(projDir, "modules", "horse", "Horse.dproj"), "")
	pkg := coverageTestPackage(t)
	locked := domain.LockedDependency{}
	buildTracker := NewBuildTracker([]string{"horse"})
	defer buildTracker.Stop()

	hasFailed := buildProjectsForDependency(&locked, dep, []string{"Horse.dproj"},
		buildTracker, nil, pkg.Lock)
	if !hasFailed {
		t.Fatal("buildProjectsForDependency() returned false for a .dproj on Linux, want true")
	}
	if !locked.Failed {
		t.Error("buildProjectsForDependency() did not mark the dependency as failed")
	}
}

func TestChunk5BuildOrderedPackages_NoBossJSON(t *testing.T) {
	chunk5ProjectDir(t)
	chunk5SetQuiet(t, true)
	pkg := coverageTestPackage(t)
	coverageMarkChanged(pkg, "github.com/hashload/horse")

	buildOrderedPackages(pkg, nil, buildDependencyGraph(pkg))

	locked := pkg.Lock.GetInstalled(chunk5HorseDep())
	if locked.Changed {
		t.Error("buildOrderedPackages() left Changed=true for a dependency without boss.json")
	}
}

func TestChunk5BuildOrderedPackages_NoProjects(t *testing.T) {
	projDir := chunk5ProjectDir(t)
	chunk5SetQuiet(t, true)
	pkg := coverageTestPackage(t)
	coverageMarkChanged(pkg, "github.com/hashload/horse")
	chunk5WriteModule(t, projDir, chunk5HorseDep(),
		`{"name":"horse","version":"1.0.0","projects":[]}`)

	buildOrderedPackages(pkg, nil, buildDependencyGraph(pkg))

	locked := pkg.Lock.GetInstalled(chunk5HorseDep())
	if locked.Changed {
		t.Error("buildOrderedPackages() left Changed=true for a dependency without projects")
	}
}

func TestChunk5Build_NoDependencies(t *testing.T) {
	projDir := chunk5ProjectDir(t)
	chunk5SetQuiet(t, true)
	pkg := domain.NewPackage()
	pkg.Lock.Installed = map[string]domain.LockedDependency{}
	if err := os.MkdirAll(filepath.Join(projDir, "modules", consts.BplFolder), 0755); err != nil {
		t.Fatal(err)
	}

	Build(pkg, "", "")

	order, err := os.ReadFile(filepath.Join(projDir, "modules", consts.BplFolder, consts.FileBplOrder))
	if err != nil {
		t.Fatalf("Build() did not write the load order file: %v", err)
	}
	if len(order) != 0 {
		t.Fatalf("Build() wrote load order %q for a package without dependencies, want empty", order)
	}
}

func TestChunk5Build_QuietMode(t *testing.T) {
	projDir := chunk5ProjectDir(t)
	chunk5SetQuiet(t, true)
	pkg := coverageTestPackage(t)
	coverageMarkChanged(pkg, "github.com/hashload/horse")
	dep := chunk5HorseDep()
	chunk5WriteModule(t, projDir, dep,
		`{"name":"horse","version":"1.0.0","projects":["Horse.dproj"]}`)
	chunk5WriteFile(t, filepath.Join(projDir, "modules", "horse", "Horse.dproj"), "")
	if err := os.MkdirAll(filepath.Join(projDir, "modules", consts.BplFolder), 0755); err != nil {
		t.Fatal(err)
	}

	Build(pkg, "", "")

	if locked := pkg.Lock.GetInstalled(dep); !locked.Failed {
		t.Error("Build() did not mark the dependency as failed after the Linux compile failure")
	}
	order, err := os.ReadFile(filepath.Join(projDir, "modules", consts.BplFolder, consts.FileBplOrder))
	if err != nil {
		t.Fatalf("Build() did not write the load order file: %v", err)
	}
	if string(order) != "Horse.bpl\n" {
		t.Fatalf("Build() wrote load order %q, want %q", order, "Horse.bpl\n")
	}
}

func TestChunk5Build_NonQuietMode(t *testing.T) {
	projDir := chunk5ProjectDir(t)
	chunk5SetQuiet(t, false)
	pkg := coverageTestPackage(t)
	coverageMarkChanged(pkg, "github.com/hashload/horse")
	dep := chunk5HorseDep()
	chunk5WriteModule(t, projDir, dep,
		`{"name":"horse","version":"1.0.0","projects":["Horse.dproj"]}`)
	chunk5WriteFile(t, filepath.Join(projDir, "modules", "horse", "Horse.dproj"), "")
	if err := os.MkdirAll(filepath.Join(projDir, "modules", consts.BplFolder), 0755); err != nil {
		t.Fatal(err)
	}

	Build(pkg, "", "")

	if locked := pkg.Lock.GetInstalled(dep); !locked.Failed {
		t.Error("Build() did not mark the dependency as failed after the Linux compile failure")
	}
	if msg.IsQuietMode() {
		t.Error("Build() left quiet mode on after a non-quiet build")
	}
}

func TestChunk5SaveLoadOrder_MissingBplDir(t *testing.T) {
	t.Chdir(t.TempDir())
	pkg := coverageTestPackage(t)
	queue := LoadOrderGraphAll(pkg)

	if err := saveLoadOrder(queue); err == nil {
		t.Fatal("saveLoadOrder() without a .bpl dir returned nil error, want an error")
	}
}

func TestChunk5CollectArtifacts_AllFolders(t *testing.T) {
	projDir := chunk5ProjectDir(t)
	dep := chunk5HorseDep()
	moduleDir := chunk5WriteModule(t, projDir, dep, "")
	fs := &OSFileSystemWrapper{}
	artifactMgr := NewDefaultArtifactManager(fs)
	lockedDep := &domain.LockedDependency{Artifacts: domain.DependencyArtifacts{}}

	for folder, name := range map[string]string{
		consts.BplFolder: "Horse.bpl",
		consts.DcuFolder: "Horse.dcu",
		consts.BinFolder: "Horse.exe",
		consts.DcpFolder: "Horse.dcp",
	} {
		chunk5WriteFile(t, filepath.Join(moduleDir, folder, name), "artifact")
	}

	// The artifact manager takes the modules dir (not the project dir) as
	// its root: ModuleDir joins the flat module name onto it.
	artifactMgr.EnsureArtifacts(lockedDep, dep, filepath.Join(projDir, "modules"))

	if got := lockedDep.Artifacts.Bpl; len(got) != 1 || got[0] != "Horse.bpl" {
		t.Errorf("Artifacts.Bpl = %v, want [Horse.bpl]", got)
	}
	if got := lockedDep.Artifacts.Dcu; len(got) != 1 || got[0] != "Horse.dcu" {
		t.Errorf("Artifacts.Dcu = %v, want [Horse.dcu]", got)
	}
	if got := lockedDep.Artifacts.Bin; len(got) != 1 || got[0] != "Horse.exe" {
		t.Errorf("Artifacts.Bin = %v, want [Horse.exe]", got)
	}
	if got := lockedDep.Artifacts.Dcp; len(got) != 1 || got[0] != "Horse.dcp" {
		t.Errorf("Artifacts.Dcp = %v, want [Horse.dcp]", got)
	}
}

func TestChunk5MoveArtifacts_RenameFailureKeepsSource(t *testing.T) {
	projDir := chunk5ProjectDir(t)
	dep := chunk5HorseDep()
	moduleDir := chunk5WriteModule(t, projDir, dep, "")
	chunk5WriteFile(t, filepath.Join(moduleDir, consts.BplFolder, "Horse.bpl"), "artifact")
	fs := &OSFileSystemWrapper{}
	artifactMgr := NewDefaultArtifactManager(fs)

	// No .bpl dir under the modules dir: the rename fails and the source
	// file must survive.
	artifactMgr.MoveArtifacts(dep, filepath.Join(projDir, "modules"))

	if _, err := os.Stat(filepath.Join(moduleDir, consts.BplFolder, "Horse.bpl")); err != nil {
		t.Errorf("MoveArtifacts() removed the source file after a failed rename: %v", err)
	}
}

func TestChunk5MoveArtifacts_SkipsSubdirectories(t *testing.T) {
	projDir := chunk5ProjectDir(t)
	dep := chunk5HorseDep()
	moduleDir := chunk5WriteModule(t, projDir, dep, "")
	chunk5WriteFile(t, filepath.Join(moduleDir, consts.BplFolder, "Horse.bpl"), "artifact")
	if err := os.MkdirAll(filepath.Join(moduleDir, consts.BplFolder, "sub"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(projDir, "modules", consts.BplFolder), 0755); err != nil {
		t.Fatal(err)
	}
	fs := &OSFileSystemWrapper{}
	artifactMgr := NewDefaultArtifactManager(fs)

	artifactMgr.MoveArtifacts(dep, filepath.Join(projDir, "modules"))

	dest := filepath.Join(projDir, "modules", consts.BplFolder, "Horse.bpl")
	if _, err := os.Stat(dest); err != nil {
		t.Errorf("MoveArtifacts() did not move the artifact file: %v", err)
	}
}

func TestChunk5MoveArtifacts_MissingModuleDir(t *testing.T) {
	projDir := chunk5ProjectDir(t)
	dep := chunk5HorseDep()
	fs := &OSFileSystemWrapper{}
	artifactMgr := NewDefaultArtifactManager(fs)

	// No modules dir at all: every ReadDir fails and the call must be a no-op.
	artifactMgr.MoveArtifacts(dep, filepath.Join(projDir, "modules"))
}
