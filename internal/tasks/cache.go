package tasks

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// staleTemp：写到一半的临时文件正常情况下几秒钟就会改名或删掉，留了这么久的是意外中断剩下的。
const staleTemp = time.Hour

type cacheEntry struct {
	name string
	size int64
	used time.Time
}

// trimCache 在缓存目录超过 limit 时，从最久没用过的删起，删到上限的九成为止
// （留一点余量，免得每个小时都要删上一点）。返回删掉的项数与腾出的字节数。
//
// 目录下的每个文件或子文件夹算一项。删除通过 os.Root 进行，出不了这个目录。
func trimCache(ctx context.Context, dir string, limit int64, now time.Time) (int, int64, error) {
	info, err := os.Lstat(dir)
	if errors.Is(err, fs.ErrNotExist) {
		return 0, 0, nil
	}
	if err != nil {
		return 0, 0, err
	}
	if !info.IsDir() {
		return 0, 0, errors.New("cache path is not a real directory")
	}
	listing, err := os.ReadDir(dir)
	if err != nil {
		return 0, 0, err
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return 0, 0, err
	}
	defer root.Close()

	removed, freed := 0, int64(0)
	var entries []cacheEntry
	var total int64
	for _, item := range listing {
		if err = ctx.Err(); err != nil {
			return removed, freed, err
		}
		entry, ok := measure(ctx, filepath.Join(dir, item.Name()), item)
		if !ok {
			continue
		}
		entry.name = item.Name()
		if strings.HasPrefix(entry.name, ".") {
			if now.Sub(entry.used) > staleTemp && root.RemoveAll(entry.name) == nil {
				removed++
				freed += entry.size
			}
			continue
		}
		entries = append(entries, entry)
		total += entry.size
	}
	if err = ctx.Err(); err != nil {
		return removed, freed, err
	}
	if total <= limit {
		return removed, freed, nil
	}
	sort.Slice(entries, func(i, j int) bool {
		if !entries[i].used.Equal(entries[j].used) {
			return entries[i].used.Before(entries[j].used)
		}
		return entries[i].name < entries[j].name
	})
	target := limit - limit/10
	var failure error
	trimmed := 0
	for _, entry := range entries {
		if total <= target {
			break
		}
		if err = ctx.Err(); err != nil {
			return removed, freed, err
		}
		// 一时删不掉的（正被读取的文件）先跳过，下一次再删。
		if err = root.RemoveAll(entry.name); err != nil {
			failure = err
			continue
		}
		total -= entry.size
		freed += entry.size
		removed++
		trimmed++
	}
	if total > limit && trimmed == 0 {
		return removed, freed, failure
	}
	return removed, freed, nil
}

// measure 量出一项的大小和最后一次用到的时间。不是普通文件也不是文件夹的东西不归缓存管。
func measure(ctx context.Context, path string, item fs.DirEntry) (cacheEntry, bool) {
	var entry cacheEntry
	switch {
	case item.Type().IsRegular():
		info, err := item.Info()
		if err != nil {
			return entry, false
		}
		entry.size, entry.used = info.Size(), lastUsed(info)
		return entry, true
	case item.IsDir():
		err := filepath.WalkDir(path, func(_ string, part fs.DirEntry, err error) error {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			if err != nil {
				return err
			}
			info, err := part.Info()
			if errors.Is(err, fs.ErrNotExist) {
				return nil
			}
			if err != nil {
				return err
			}
			// 文件夹自己的访问时间会被这里的清点刷新，所以文件夹只看修改时间（里面添了或少了东西的时间）。
			used := info.ModTime()
			if part.Type().IsRegular() {
				entry.size += info.Size()
				used = lastUsed(info)
			}
			if used.After(entry.used) {
				entry.used = used
			}
			return nil
		})
		return entry, err == nil
	}
	return entry, false
}

// lastUsed 取访问时间与修改时间里较晚的那个：有的磁盘不记访问时间，这时退回到修改时间。
func lastUsed(info fs.FileInfo) time.Time {
	used := info.ModTime()
	if accessed := accessTime(info); accessed.After(used) {
		used = accessed
	}
	return used
}
