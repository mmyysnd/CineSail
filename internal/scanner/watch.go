package scanner

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/mmyysnd/CineSail/internal/activity"
)

func (e *Engine) removeWatchesLocked(id int64) {
	for path, ids := range e.watched {
		delete(ids, id)
		if len(ids) == 0 {
			if e.watcher != nil {
				_ = e.watcher.Remove(path)
			}
			delete(e.watched, path)
		}
	}
}

// Reconfigure rebuilds watches when folders change or a copied directory appears.
func (e *Engine) Reconfigure(ctx context.Context, id int64) error {
	return e.reconfigure(ctx, id, true)
}

func (e *Engine) watchStatus(ctx context.Context, id int64, unavailable bool) {
	e.mu.Lock()
	status := e.progress[id]
	changed := status.WatchUnavailable != unavailable
	status.WatchUnavailable = unavailable
	e.progress[id] = status
	if unavailable {
		e.removeWatchesLocked(id)
	}
	e.mu.Unlock()
	if changed && unavailable {
		_ = activity.New(e.database).Record(ctx, "warn", "scan.watch_unavailable", map[string]any{"libraryId": id}, 0)
	}
}

func (e *Engine) reconfigure(ctx context.Context, id int64, resume bool) error {
	e.triggerMu.Lock()
	defer e.triggerMu.Unlock()
	e.mu.Lock()
	if e.suspended[id] && !resume {
		e.mu.Unlock()
		return nil
	}
	e.mu.Unlock()
	var watch bool
	if err := e.database.Read.QueryRowContext(ctx, "SELECT watch FROM libraries WHERE id=?", id).Scan(&watch); err != nil {
		return err
	}
	e.mu.Lock()
	if resume {
		delete(e.suspended, id)
	}
	e.removeWatchesLocked(id)
	e.mu.Unlock()
	if !watch {
		e.watchStatus(ctx, id, false)
		return nil
	}
	if e.watcher == nil {
		e.watchStatus(ctx, id, true)
		return nil
	}
	rows, err := e.database.Read.QueryContext(ctx, "SELECT path FROM library_folders WHERE library_id=?", id)
	if err != nil {
		return err
	}
	roots := []string{}
	for rows.Next() {
		var root string
		if err = rows.Scan(&root); err != nil {
			break
		}
		roots = append(roots, root)
	}
	_ = rows.Close()
	if err != nil {
		return err
	}
	for _, root := range roots {
		protected := append([]string{e.database.DataDir}, e.options.ProtectedDirs...)
		dirs, walkErr := watchDirectories(ctx, root, protected)
		if walkErr != nil {
			e.watchStatus(ctx, id, true)
			return nil
		}
		for _, dir := range dirs {
			e.mu.Lock()
			ids := e.watched[dir]
			if ids == nil {
				err = e.watcher.Add(dir)
				if err == nil {
					ids = map[int64]bool{}
					e.watched[dir] = ids
				}
			}
			if ids != nil {
				ids[id] = true
			}
			e.mu.Unlock()
			if err != nil {
				e.watchStatus(ctx, id, true)
				return nil
			}
		}
	}
	e.watchStatus(ctx, id, false)
	return nil
}

// Watch installation needs only directories; it must not hash videos or read
// NFO/STRM contents again after every incremental scan.
func watchDirectories(ctx context.Context, root string, protected []string) ([]string, error) {
	protected = protectedRoots(protected)
	dirs := []string{}
	branch := map[string]bool{}
	var visit func(string, int) error
	visit = func(dir string, depth int) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		if depth > 12 {
			return nil
		}
		real, err := filepath.EvalSymlinks(dir)
		if err != nil {
			return err
		}
		if branch[real] {
			return nil
		}
		for _, path := range protected {
			if inside(path, real) || inside(path, dir) {
				return nil
			}
		}
		branch[real] = true
		defer delete(branch, real)
		entries, err := os.ReadDir(dir)
		if err != nil {
			return err
		}
		for _, entry := range entries {
			if strings.EqualFold(entry.Name(), ".ignore") || strings.EqualFold(entry.Name(), ".nomedia") {
				return nil
			}
		}
		dirs = append(dirs, dir)
		for _, entry := range entries {
			if IgnoreDirectory(entry.Name()) || strings.EqualFold(entry.Name(), "BDMV") || strings.EqualFold(entry.Name(), "VIDEO_TS") {
				continue
			}
			isDir := entry.IsDir()
			path := filepath.Join(dir, entry.Name())
			if entry.Type()&os.ModeSymlink != 0 {
				info, e := os.Stat(path)
				if e != nil {
					continue
				}
				isDir = info.IsDir()
			}
			if isDir {
				if err = visit(path, depth+1); err != nil {
					return err
				}
			}
		}
		return nil
	}
	err := visit(root, 0)
	return dirs, err
}
func (e *Engine) events(ctx context.Context) {
	if e.watcher == nil {
		<-ctx.Done()
		return
	}
	pending := map[int64]time.Time{}
	directories := map[int64]map[string]bool{}
	timer := time.NewTimer(time.Hour)
	if !timer.Stop() {
		<-timer.C
	}
	defer timer.Stop()
	reset := func() {
		if !timer.Stop() {
			select {
			case <-timer.C:
			default:
			}
		}
		var next time.Time
		for _, at := range pending {
			if next.IsZero() || at.Before(next) {
				next = at
			}
		}
		if !next.IsZero() {
			timer.Reset(max(time.Millisecond, time.Until(next)))
		}
	}
	for {
		select {
		case <-ctx.Done():
			return
		case event, ok := <-e.watcher.Events:
			if !ok {
				return
			}
			e.mu.Lock()
			affected := map[int64]map[string]bool{}
			for _, path := range []string{event.Name, filepath.Dir(event.Name)} {
				for id := range e.watched[path] {
					if affected[id] == nil {
						affected[id] = map[string]bool{}
					}
					affected[id][path] = true
				}
			}
			e.mu.Unlock()
			for id, dirs := range affected {
				pending[id] = time.Now().Add(e.options.Debounce)
				if directories[id] == nil {
					directories[id] = map[string]bool{}
				}
				for dir := range dirs {
					directories[id][dir] = true
				}
			}
			reset()
		case _, ok := <-e.watcher.Errors:
			if !ok {
				return
			}
			e.mu.Lock()
			ids := map[int64]bool{}
			for _, libs := range e.watched {
				for id := range libs {
					ids[id] = true
				}
			}
			e.mu.Unlock()
			for id := range ids {
				e.watchStatus(ctx, id, true)
			}
		case <-timer.C:
			now := time.Now()
			for id, at := range pending {
				if !at.After(now) {
					delete(pending, id)
					dirs := []string{}
					for dir := range directories[id] {
						dirs = append(dirs, dir)
					}
					delete(directories, id)
					_ = e.queueDirectories(ctx, id, dirs)
				}
			}
			reset()
		}
	}
}
