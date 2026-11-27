package transcode

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"time"
)

// Stats 是给后台概览看的转码情况。
type Stats struct {
	// Available 为假表示服务器上没有 FFmpeg，重新封装与转码都做不了。
	Available bool `json:"available"`
	// Video 是此刻占着名额的视频转码数，VideoLimit 是同时允许的上限。
	Video      int `json:"video"`
	VideoLimit int `json:"videoLimit"`
	// Hardware 是在用的编码方式：software，或 nvenc / qsv / vaapi / videotoolbox。
	Hardware string `json:"hardware"`
	// CacheBytes 是转码缓存此刻占用的空间，CacheLimitBytes 是上限。
	CacheBytes      int64 `json:"cacheBytes"`
	CacheLimitBytes int64 `json:"cacheLimitBytes"`
}

// cacheSizeTTL 内重复询问缓存占用时直接用上一次量到的结果，不必每次都把目录走一遍。
const cacheSizeTTL = 10 * time.Second

// HardwareInfo 是给后台设置页看的硬件加速检测结果。
type HardwareInfo struct {
	// Available 为假表示服务器上没有 FFmpeg。
	Available bool `json:"available"`
	// Ready 为假表示检测还在进行（程序刚启动，或刚改了硬件加速的设置）。
	Ready bool `json:"ready"`
	// Detected 是检测到可用的硬件编码方式：nvenc / qsv / vaapi / videotoolbox。
	Detected []string `json:"detected"`
	// Active 是按当前设置实际会用的编码方式：software 或上面之一。
	Active string `json:"active"`
	// AutoVideoLimit 是"同时转码上限"设为自动时的实际数值。
	AutoVideoLimit int `json:"autoVideoLimit"`
}

// HardwareInfo 返回硬件加速的检测结果与按当前设置实际使用的编码方式。
func (engine *Engine) HardwareInfo() HardwareInfo {
	kinds, done := engine.pipeline.Detected()
	active := engine.hardware()
	limit := max(1, runtime.GOMAXPROCS(0)/4)
	if active != "software" {
		limit = 3
	}
	return HardwareInfo{Available: engine.ffmpeg != "", Ready: done || engine.ffmpeg == "", Detected: kinds, Active: active, AutoVideoLimit: limit}
}

// videoLimit 是同时允许的视频转码数：设置里是 0 时按机器自动决定。
func (engine *Engine) videoLimit() int {
	limit := 0
	if engine.store != nil {
		limit = engine.store.GetInt("transcode.max_video")
	}
	if limit == 0 {
		limit = max(1, runtime.GOMAXPROCS(0)/4)
		if engine.hardware() != "software" {
			limit = 3
		}
	}
	return limit
}

func (engine *Engine) cacheLimit() int64 {
	limit := int64(20) << 30
	if engine.store != nil {
		limit = int64(engine.store.GetInt("transcode.cache_limit_gb")) << 30
	}
	return limit
}

// Stats 返回转码任务数、上限、编码方式与缓存占用。
func (engine *Engine) Stats() Stats {
	engine.mu.Lock()
	stats := Stats{Available: engine.ffmpeg != "", VideoLimit: engine.videoLimit(), Hardware: engine.hardware(), CacheLimitBytes: engine.cacheLimit()}
	for _, job := range engine.jobs {
		if job.spec.Mode == "video" && job.reserved.Load() {
			stats.Video++
		}
	}
	now := engine.now()
	refresh := !engine.sizing && (engine.sizedAt.IsZero() || now.Sub(engine.sizedAt) >= cacheSizeTTL || now.Before(engine.sizedAt))
	if refresh {
		engine.sizing = true
	}
	stats.CacheBytes = engine.sized
	engine.mu.Unlock()
	if refresh {
		stats.CacheBytes = treeSize(engine.root)
		engine.mu.Lock()
		engine.sized, engine.sizedAt, engine.sizing = stats.CacheBytes, now, false
		engine.mu.Unlock()
	}
	return stats
}

// treeSize 数出一个目录里全部普通文件的大小；正在被删掉的文件不算，读不到的部分略过。
func treeSize(root string) int64 {
	var size int64
	_ = filepath.WalkDir(root, func(_ string, entry fs.DirEntry, err error) error {
		if err != nil {
			if entry != nil && entry.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		if entry.Type().IsRegular() {
			if info, infoErr := entry.Info(); infoErr == nil {
				size += info.Size()
			}
		}
		return nil
	})
	return size
}

// Sweep 删除没有对应转码任务的工作目录——任务结束时没能删干净的残留——返回删掉的目录数与腾出的字节数。
//
// 工作目录的建立与任务的登记在同一把锁里完成，所以拿着锁看到"目录在、任务不在"的就一定是残留。
// 个别目录一时删不掉（Windows 上文件还被占用）不算失败，下一次再删。
func (engine *Engine) Sweep() (int, int64, error) {
	engine.mu.Lock()
	defer engine.mu.Unlock()
	if engine.closed {
		return 0, 0, nil
	}
	if err := plainDirectory(engine.root); err != nil {
		return 0, 0, err
	}
	dir, err := os.OpenRoot(engine.root)
	if err != nil {
		return 0, 0, err
	}
	defer dir.Close()
	entries, err := fs.ReadDir(dir.FS(), ".")
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return 0, 0, err
	}
	removed, freed := 0, int64(0)
	for _, entry := range entries {
		if _, live := engine.jobs[entry.Name()]; live {
			continue
		}
		size := treeSize(filepath.Join(engine.root, entry.Name()))
		if dir.RemoveAll(entry.Name()) == nil {
			removed++
			freed += size
		}
	}
	if removed > 0 {
		engine.sizedAt = time.Time{}
	}
	return removed, freed, nil
}
