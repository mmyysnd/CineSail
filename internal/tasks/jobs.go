package tasks

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"time"

	"github.com/mmyysnd/CineSail/internal/library"
	"github.com/mmyysnd/CineSail/internal/sysinfo"
)

// 各任务用到的上限，见 docs/08-operations.md 第 5 节与 6.4。
const (
	imageCacheLimit    = 2 << 30   // 图片缓存 2 GB
	subtitleCacheLimit = 500 << 20 // 字幕缓存 500 MB
	// missingGrace：文件消失超过这么久，条目连同进度与收藏被清除。
	missingGrace = 30 * 24 * time.Hour
	// activityKeep 是活动日志保留的条数。
	activityKeep = 1000
)

// cacheCleanup 清理转码缓存：删除没有对应播放会话的转码目录；
// 图片缓存与字幕缓存超过上限时，从最久没用过的删起。
func (s *Scheduler) cacheCleanup(ctx context.Context) (map[string]any, bool, error) {
	detail := map[string]any{"transcodeDirs": 0, "images": 0, "subtitles": 0}
	var freed int64
	var failures []error
	if s.opts.Playback != nil {
		removed, bytes, err := s.opts.Playback.SweepCache()
		detail["transcodeDirs"] = removed
		freed += bytes
		failures = append(failures, err)
	}
	if s.opts.CacheDir != "" {
		now := s.opts.Now()
		for _, cache := range []struct {
			key   string
			dir   string
			limit int64
		}{
			{"images", "images", imageCacheLimit},
			{"subtitles", "subtitles", subtitleCacheLimit},
		} {
			removed, bytes, err := trimCache(ctx, filepath.Join(s.opts.CacheDir, cache.dir), cache.limit, now)
			detail[cache.key] = removed
			freed += bytes
			failures = append(failures, err)
		}
	}
	detail["freedBytes"] = freed
	return detail, false, errors.Join(failures...)
}

// backup 做一份数据库自动备份，并只保留最近的若干份。
func (s *Scheduler) backup(ctx context.Context) (map[string]any, bool, error) {
	if s.dataDiskLow() {
		t := s.find(DBBackup)
		s.mu.Lock()
		alreadyPaused := skippedLowDisk(t)
		s.mu.Unlock()
		if !alreadyPaused && s.opts.Activity != nil {
			_ = s.opts.Activity.Record(ctx, "error", "disk.low", map[string]any{"target": "data"}, 0)
		}
		return map[string]any{"reason": "disk_low"}, true, nil
	}
	path, err := s.opts.Database.Backup(ctx, "", "auto")
	if err != nil {
		return nil, false, err
	}
	detail := map[string]any{"file": filepath.Base(path)}
	if info, statErr := os.Stat(path); statErr == nil {
		detail["sizeBytes"] = info.Size()
	}
	removed, err := s.opts.Database.PruneAutoBackups(s.backupKeep())
	detail["removed"] = removed
	return detail, false, err
}

func (s *Scheduler) dataDiskLow() bool {
	free, err := s.opts.DiskFree(s.opts.Database.DataDir)
	return err == nil && free < sysinfo.MinDataFree
}

// sessionCleanup 清理过期的登录会话、观看历史、搜索计数、插件缓存和多出来的活动日志。
func (s *Scheduler) sessionCleanup(ctx context.Context) (map[string]any, bool, error) {
	now := s.opts.Now().UTC().Unix()
	write := s.opts.Database.Write
	count := func(query string, args ...any) (int64, error) {
		result, err := write.ExecContext(ctx, query, args...)
		if err != nil {
			return 0, err
		}
		return result.RowsAffected()
	}
	detail := map[string]any{"sessions": 0, "history": 0, "activity": 0, "pluginData": 0}
	sessions, err := count("DELETE FROM sessions WHERE expires_at<=?", now)
	if err != nil {
		return detail, false, err
	}
	detail["sessions"] = sessions
	days := 0
	if s.opts.Settings != nil {
		days = s.opts.Settings.GetInt("history.retention_days")
	}
	if days > 0 {
		// 过期的记录移出观看历史；已经看完的条目同时清掉续播位置。
		// 没看完的保留续播位置，"已看"标记与收藏都不动。
		history, err := count(`UPDATE user_data SET last_played_at=NULL,position_ms=CASE WHEN played=1 THEN 0 ELSE position_ms END
			WHERE last_played_at IS NOT NULL AND last_played_at<?`, now-int64(days)*86400)
		if err != nil {
			return detail, false, err
		}
		detail["history"] = history
	}
	activities, err := count("DELETE FROM activity WHERE id NOT IN (SELECT id FROM activity ORDER BY id DESC LIMIT ?)", activityKeep)
	if err != nil {
		return detail, false, err
	}
	detail["activity"] = activities
	pluginData, err := count("DELETE FROM plugin_storage WHERE expires_at IS NOT NULL AND expires_at<=?", now)
	if err != nil {
		return detail, false, err
	}
	detail["pluginData"] = pluginData
	searchHits, err := count("DELETE FROM search_hits WHERE hit_at<?", now-int64(library.SearchHitWindow/time.Second))
	detail["searchHits"] = searchHits
	return detail, false, err
}

// mediaCheck 清除消失超过 30 天的文件与条目、删掉已经没有对应条目的生成物，并检查各分类的文件夹是否还读得到。
func (s *Scheduler) mediaCheck(ctx context.Context) (map[string]any, bool, error) {
	detail := map[string]any{"items": 0, "files": 0, "artifacts": 0, "folders": 0}
	if s.opts.Catalog == nil {
		return detail, false, nil
	}
	purged, err := s.opts.Catalog.PurgeMissing(ctx, s.opts.Now().Add(-missingGrace))
	detail["items"], detail["files"], detail["artifacts"] = purged.Items, purged.Files, purged.Artifacts
	if err != nil {
		return detail, false, err
	}
	folders, err := s.opts.Catalog.UnreadableFolders(ctx)
	if err != nil {
		return detail, false, err
	}
	detail["folders"] = len(folders)
	if s.opts.Activity != nil {
		for _, folder := range folders {
			if err := s.opts.Activity.Record(ctx, "warn", "scan.folder_unavailable", map[string]any{"libraryId": folder.LibraryID, "path": folder.Path}, 0); err != nil {
				return detail, false, err
			}
		}
	}
	return detail, false, nil
}

// optimize 整理数据库：更新查询统计，空闲页超过两成时收回空间，最后把预写日志并回主文件。
func (s *Scheduler) optimize(ctx context.Context) (map[string]any, bool, error) {
	write, err := s.opts.Database.Write.Conn(ctx)
	if err != nil {
		return nil, false, err
	}
	defer write.Close()
	if _, err := write.ExecContext(ctx, "PRAGMA optimize"); err != nil {
		return nil, false, err
	}
	var pages, free int64
	if err := write.QueryRowContext(ctx, "PRAGMA page_count").Scan(&pages); err != nil {
		return nil, false, err
	}
	if err := write.QueryRowContext(ctx, "PRAGMA freelist_count").Scan(&free); err != nil {
		return nil, false, err
	}
	detail := map[string]any{"vacuumed": false, "pages": pages, "freePages": free}
	if pages > 0 && free*5 > pages {
		if _, err := write.ExecContext(ctx, "VACUUM"); err != nil {
			return detail, false, err
		}
		detail["vacuumed"] = true
	}
	// 有读取正在进行时这一步可能并不彻底，那不算失败：下次再并。
	var busy, logged, moved int64
	if err := write.QueryRowContext(ctx, "PRAGMA wal_checkpoint(TRUNCATE)").Scan(&busy, &logged, &moved); err != nil {
		return detail, false, err
	}
	return detail, false, nil
}
