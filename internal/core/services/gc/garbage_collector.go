// Package gc provides garbage collection functionality for cleaning up old cached dependencies.
// It removes unused dependency caches based on last update time.
package gc

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/hashload/boss/internal/adapters/secondary/filesystem"
	"github.com/hashload/boss/internal/core/services/cache"
	"github.com/hashload/boss/pkg/env"
	"github.com/hashload/boss/pkg/msg"
)

// RunGC runs the garbage collector to remove old cache entries.
func RunGC(ignoreLastUpdate bool) error {
	defer func() {
		env.GlobalConfiguration().LastPurge = time.Now()
		env.GlobalConfiguration().SaveConfiguration()
	}()

	path := filepath.Join(env.GetCacheDir(), "info")
	cacheService := cache.NewCacheService(filesystem.NewOSFileSystem())
	return filepath.Walk(path, removeCache(ignoreLastUpdate, cacheService))
}

func removeCache(ignoreLastUpdate bool, cacheService *cache.CacheService) filepath.WalkFunc {
	return func(_ string, info os.FileInfo, _ error) error {
		if info == nil || info.IsDir() {
			return nil
		}

		var extension = filepath.Ext(info.Name())
		base := filepath.Base(info.Name())
		var name = strings.TrimSuffix(base, extension)
		repoInfo, err := cacheService.LoadRepositoryData(name)
		if err != nil {
			msg.Warn("⚠️ Fail to parse repo info in GC: ", err)
			return nil
		}

		lastUpdate := repoInfo.LastUpdate.AddDate(0, 0, env.GlobalConfiguration().PurgeTime)

		if lastUpdate.Before(time.Now()) || ignoreLastUpdate {
			_ = os.RemoveAll(filepath.Join(env.GetCacheDir(), repoInfo.Key))
			_ = os.RemoveAll(filepath.Join(env.GetCacheDir(), fmt.Sprintf("%s_wt", repoInfo.Key)))
			_ = os.RemoveAll(filepath.Join(env.GetCacheDir(), "info", info.Name()))
		}

		return nil
	}
}
