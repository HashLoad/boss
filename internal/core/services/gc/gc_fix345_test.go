//nolint:testpackage // Testing internal function removeCache
package gc

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/hashload/boss/internal/adapters/secondary/filesystem"
	"github.com/hashload/boss/internal/core/services/cache"
)

// fix345CacheEntry creates a cache entry under bossHome for the given key,
// plus the cached dependency directory and its worktree, and returns the
// paths removeCache is expected to delete.
func fix345CacheEntry(t *testing.T, bossHome, key string, lastUpdate time.Time) (string, string, string) {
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

// TestRemoveCache_Fix345_RepoNameEndingInCutsetChar covers the fix for
// issue #345: removeCache stripped the ".json" suffix with
// strings.TrimRight, which treats its argument as a cutset and mangles
// repository names ending in '.', 'j', 's', 'o' or 'n' — e.g.
// "owner--repo.json" became the key "owner--rep", so LoadRepositoryData
// failed and nothing was removed. With TrimSuffix the key round-trips.
func TestRemoveCache_Fix345_RepoNameEndingInCutsetChar(t *testing.T) {
	// Keys ending in a ".json" cutset character: 'o' and 's'.
	for _, key := range []string{"owner--repo", "owner--pass"} {
		t.Run(key, func(t *testing.T) {
			bossHome := t.TempDir()
			t.Setenv("BOSS_HOME", bossHome)

			infoFile, cacheDir, wtDir := fix345CacheEntry(t, bossHome, key, time.Now().AddDate(0, 0, -100))

			cacheService := cache.NewCacheService(filesystem.NewOSFileSystem())
			fn := removeCache(false, cacheService)

			info, err := os.Stat(infoFile)
			if err != nil {
				t.Fatalf("Failed to stat the info file: %v", err)
			}
			if err := fn(infoFile, info, nil); err != nil {
				t.Fatalf("removeCache() error = %v", err)
			}

			for _, path := range []string{infoFile, cacheDir, wtDir} {
				if _, err := os.Stat(path); !os.IsNotExist(err) {
					t.Errorf("expected %q to be removed, but it still exists (err=%v)", path, err)
				}
			}
		})
	}
}
