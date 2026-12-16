//nolint:testpackage // Testing internal implementation details
package gc

import (
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/hashload/boss/internal/adapters/secondary/filesystem"
	"github.com/hashload/boss/internal/core/services/cache"
	"github.com/hashload/boss/pkg/consts"
)

// quickWinsCacheEntry creates a cache entry under bossHome with the given
// last update, plus the cached dependency directory and its worktree, and
// returns the paths removeCache is expected to delete. The key is fixed to
// "example--dep": it must not end in one of ".json" (see the TrimRight note
// in removeCache) — "example--dep" survives the filename-to-key conversion.
func quickWinsCacheEntry(t *testing.T, bossHome string, lastUpdate time.Time) (string, string, string) {
	t.Helper()

	const key = "example--dep"
	t.Helper()

	infoDir := filepath.Join(bossHome, "cache", "info")
	if err := os.MkdirAll(infoDir, 0755); err != nil {
		t.Fatalf("Failed to create the cache info dir: %v", err)
	}

	info := cacheInfo{Key: key, LastUpdate: lastUpdate}
	data, err := json.Marshal(info)
	if err != nil {
		t.Fatalf("Failed to marshal the cache info: %v", err)
	}

	infoFile := filepath.Join(infoDir, key+".json")
	if err := os.WriteFile(infoFile, data, 0644); err != nil {
		t.Fatalf("Failed to write the cache info file: %v", err)
	}

	cacheDir := filepath.Join(bossHome, "cache", key)
	wtDir := filepath.Join(bossHome, "cache", key+"_wt")
	for _, dir := range []string{cacheDir, wtDir} {
		if err := os.MkdirAll(dir, 0755); err != nil {
			t.Fatalf("Failed to create %q: %v", dir, err)
		}
		if err := os.WriteFile(filepath.Join(dir, "keep.txt"), []byte("cached"), 0644); err != nil {
			t.Fatalf("Failed to write a file in %q: %v", dir, err)
		}
	}

	return infoFile, cacheDir, wtDir
}

func quickWinsAssertGone(t *testing.T, paths ...string) {
	t.Helper()
	for _, path := range paths {
		if _, err := os.Stat(path); !os.IsNotExist(err) {
			t.Errorf("expected %q to be removed, but it still exists (err=%v)", path, err)
		}
	}
}

func quickWinsAssertPresent(t *testing.T, paths ...string) {
	t.Helper()
	for _, path := range paths {
		if _, err := os.Stat(path); err != nil {
			t.Errorf("expected %q to still exist: %v", path, err)
		}
	}
}

// TestRemoveCache_QuickWins_ExpiredRemovesEntries covers the removal
// branch of removeCache: an expired entry loses its cache directory, its
// worktree and its info file.
func TestRemoveCache_QuickWins_ExpiredRemovesEntries(t *testing.T) {
	bossHome := t.TempDir()
	t.Setenv("BOSS_HOME", bossHome)

	infoFile, cacheDir, wtDir := quickWinsCacheEntry(t, bossHome, time.Now().AddDate(0, 0, -100))

	cacheService := cache.NewCacheService(filesystem.NewOSFileSystem())
	fn := removeCache(false, cacheService)

	info, err := os.Stat(infoFile)
	if err != nil {
		t.Fatalf("Failed to stat the info file: %v", err)
	}
	if err := fn(infoFile, info, nil); err != nil {
		t.Fatalf("removeCache() error = %v", err)
	}

	quickWinsAssertGone(t, infoFile, cacheDir, wtDir)
}

// TestRemoveCache_QuickWins_RecentKept covers the keep branch of
// removeCache: a recently updated entry is left alone.
func TestRemoveCache_QuickWins_RecentKept(t *testing.T) {
	bossHome := t.TempDir()
	t.Setenv("BOSS_HOME", bossHome)

	infoFile, cacheDir, wtDir := quickWinsCacheEntry(t, bossHome, time.Now())

	cacheService := cache.NewCacheService(filesystem.NewOSFileSystem())
	fn := removeCache(false, cacheService)

	info, err := os.Stat(infoFile)
	if err != nil {
		t.Fatalf("Failed to stat the info file: %v", err)
	}
	if err := fn(infoFile, info, nil); err != nil {
		t.Fatalf("removeCache() error = %v", err)
	}

	quickWinsAssertPresent(t, infoFile, cacheDir, wtDir)
}

// TestRemoveCache_QuickWins_IgnoreFlagRemovesRecent covers the
// ignoreLastUpdate branch of removeCache: a recent entry is still
// removed when the caller forces it.
func TestRemoveCache_QuickWins_IgnoreFlagRemovesRecent(t *testing.T) {
	bossHome := t.TempDir()
	t.Setenv("BOSS_HOME", bossHome)

	infoFile, cacheDir, wtDir := quickWinsCacheEntry(t, bossHome, time.Now())

	cacheService := cache.NewCacheService(filesystem.NewOSFileSystem())
	fn := removeCache(true, cacheService)

	info, err := os.Stat(infoFile)
	if err != nil {
		t.Fatalf("Failed to stat the info file: %v", err)
	}
	if err := fn(infoFile, info, nil); err != nil {
		t.Fatalf("removeCache() error = %v", err)
	}

	quickWinsAssertGone(t, infoFile, cacheDir, wtDir)
}

// quickWinsCoverDirFlag returns the -test.gocoverdir flag `go test`
// passed to this test binary, if any, so a child copy of the binary
// writes its coverage counters into the same directory and `go test`
// merges them into the run's profile. Without it, a child that exits
// normally contributes no coverage to the parent run.
func quickWinsCoverDirFlag() string {
	for _, arg := range os.Args[1:] {
		if strings.HasPrefix(arg, "-test.gocoverdir=") {
			return arg
		}
	}
	return ""
}

// TestRunGC_QuickWins_RemovesExpiredCache runs RunGC in a child copy of
// this test binary with BOSS_HOME and HOME pointed at a temp directory.
// RunGC's deferred SaveConfiguration writes the global configuration,
// whose path was fixed at package init from the real home, so an
// in-process run would touch the real ~/.boss. The child keeps every
// read and write inside the temp directory.
func TestRunGC_QuickWins_RemovesExpiredCache(t *testing.T) {
	dir := t.TempDir()

	args := []string{"-test.run", `^TestRunGC_QuickWins_Child$`, "-test.count=1"}
	if flag := quickWinsCoverDirFlag(); flag != "" {
		args = append(args, flag)
	}
	cmd := exec.Command(os.Args[0], args...)
	cmd.Env = append(os.Environ(),
		"BOSS_HOME="+dir,
		"HOME="+dir,
		"BOSS_QW_GC_CHILD=1",
		"BOSS_QW_GC_DIR="+dir,
	)
	var out bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &out
	if err := cmd.Run(); err != nil {
		t.Fatalf("RunGC subprocess failed: %v\n%s", err, out.String())
	}

	// Parent-side confirmation of what the child did.
	quickWinsAssertGone(t,
		filepath.Join(dir, "cache", "example--dep"),
		filepath.Join(dir, "cache", "example--dep_wt"),
		filepath.Join(dir, "cache", "info", "example--dep.json"),
	)
	quickWinsAssertPresent(t, filepath.Join(dir, consts.BossConfigFile))
}

// TestRunGC_QuickWins_Child is the subprocess entry point for
// TestRunGC_QuickWins_RemovesExpiredCache. It only does work when
// BOSS_QW_GC_CHILD=1; a normal test run skips it.
func TestRunGC_QuickWins_Child(t *testing.T) {
	if os.Getenv("BOSS_QW_GC_CHILD") != "1" {
		t.Skip("only runs as a subprocess with BOSS_QW_GC_CHILD=1")
	}

	dir := os.Getenv("BOSS_QW_GC_DIR")
	if dir == "" {
		t.Fatal("BOSS_QW_GC_DIR is not set")
	}

	infoFile, cacheDir, wtDir := quickWinsCacheEntry(t, dir, time.Now().AddDate(0, 0, -100))

	if err := RunGC(false); err != nil {
		t.Fatalf("RunGC() error = %v", err)
	}

	quickWinsAssertGone(t, infoFile, cacheDir, wtDir)
}
