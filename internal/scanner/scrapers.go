package scanner

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/mmyysnd/CineSail/internal/plaindir"
	"github.com/mmyysnd/CineSail/internal/plugin"
)

// 每个电影 / 剧集分类可以单独选用刮削插件（提供文件识别、元数据或海报的插件）并排先后，
// 保存在 libraries.scrapers；这里把它换成扫描与补资料实际要问的插件，
// 并负责刮削的进度、叫停，以及"重新读取全部信息"时清掉插件此前提供的资料。

// scrapers 是一个分类此刻实际使用的刮削插件，三种能力各自按优先顺序。
type scrapers struct {
	analyzers, metadata, artwork []string
}

// fills 表示有插件可以在扫描之后补资料（元数据或海报）。
func (s scrapers) fills() bool { return len(s.metadata)+len(s.artwork) > 0 }

// all 列出其中出现的全部插件，不重复。
func (s scrapers) all() []string {
	ids := []string{}
	for _, list := range [][]string{s.analyzers, s.metadata, s.artwork} {
		for _, id := range list {
			if !slices.Contains(ids, id) {
				ids = append(ids, id)
			}
		}
	}
	return ids
}

// scrapers 读出一个分类选用的刮削插件，只留下此刻正在运行的。
// 没有单独设置过（scrapers 为 NULL）的分类使用全部运行中的刮削插件，按「插件」页的顺序；
// 设置过的只用选中的那些，按分类自己排的顺序。普通视频分类不使用刮削插件。
func (e *Engine) scrapers(ctx context.Context, libraryID int64) (scrapers, error) {
	plugins := e.options.Plugins
	if plugins == nil {
		return scrapers{}, nil
	}
	var kind string
	var raw sql.NullString
	if err := e.database.Read.QueryRowContext(ctx, "SELECT kind,scrapers FROM libraries WHERE id=?", libraryID).Scan(&kind, &raw); err != nil {
		return scrapers{}, err
	}
	if kind == "video" {
		return scrapers{}, nil
	}
	running := scrapers{plugins.Providers(plugin.Analyzer), plugins.Providers(plugin.MetadataX), plugins.Providers(plugin.Artwork)}
	var selected []string
	if !raw.Valid || json.Unmarshal([]byte(raw.String), &selected) != nil || selected == nil {
		return running, nil
	}
	pick := func(available []string) []string {
		ids := []string{}
		for _, id := range selected {
			if slices.Contains(available, id) && !slices.Contains(ids, id) {
				ids = append(ids, id)
			}
		}
		return ids
	}
	return scrapers{pick(running.analyzers), pick(running.metadata), pick(running.artwork)}, nil
}

// enrichRun 是一个正在执行的补资料任务；分类任务登记在 Engine.enrichRuns 里，可以被叫停。
type enrichRun struct {
	library int64
	cancel  context.CancelFunc
	done    chan struct{}
}

// startEnrichLocked 登记一个即将执行的任务，返回它专用的、可以单独取消的 ctx。调用时持有 enrichMu。
// 单个条目的任务不登记：它提交结果前会自己确认条目没有被清空过（见 enrichOne）。
func (e *Engine) startEnrichLocked(ctx context.Context, job enrichJob) (context.Context, *enrichRun) {
	runCtx, cancel := context.WithCancel(ctx)
	run := &enrichRun{library: job.library, cancel: cancel, done: make(chan struct{})}
	if job.library != 0 {
		e.enrichRuns = append(e.enrichRuns, run)
	}
	return runCtx, run
}

// endEnrich 注销一个执行完的任务，并整理这个分类的刮削状态。
func (e *Engine) endEnrich(run *enrichRun) {
	run.cancel()
	e.enrichMu.Lock()
	for i, other := range e.enrichRuns {
		if other == run {
			e.enrichRuns = append(e.enrichRuns[:i], e.enrichRuns[i+1:]...)
			break
		}
	}
	if run.library != 0 {
		e.settleScrapeLocked(run.library)
	}
	e.enrichMu.Unlock()
	close(run.done)
}

// scrapeState 发布一个分类的刮削状态；nil 表示没有在刮削。加锁顺序固定为先 enrichMu、后 mu。
func (e *Engine) scrapeState(library int64, state *ScrapeProgress) {
	e.mu.Lock()
	progress, known := e.progress[library]
	if known || state != nil {
		progress.Scrape = state
		e.progress[library] = progress
	}
	e.mu.Unlock()
}

// settleScrapeLocked 在任务入队、结束或被丢弃之后整理一个分类的刮削状态：有任务正在执行就不动
// （进度由它自己更新），否则还有任务排着队就显示排队，都没有就清空。调用时持有 enrichMu。
func (e *Engine) settleScrapeLocked(library int64) {
	for _, run := range e.enrichRuns {
		if run.library == library {
			return
		}
	}
	var state *ScrapeProgress
	for _, job := range e.enrichJobs {
		if job.library == library {
			state = &ScrapeProgress{State: "queued"}
			break
		}
	}
	e.scrapeState(library, state)
}

// stopEnrich 停下一个分类的补资料：丢掉排着队的，取消正在执行的并等它退出。
// 被取消的那个条目不留下任何记录（见 enrichOne），以后的补资料会重新问它。
func (e *Engine) stopEnrich(ctx context.Context, library int64) error {
	e.enrichMu.Lock()
	kept := make([]enrichJob, 0, len(e.enrichJobs))
	for _, job := range e.enrichJobs {
		if job.library != library {
			kept = append(kept, job)
		}
	}
	e.enrichJobs = kept
	stopping := []*enrichRun{}
	for _, run := range e.enrichRuns {
		if run.library == library {
			run.cancel()
			stopping = append(stopping, run)
		}
	}
	e.settleScrapeLocked(library)
	e.enrichMu.Unlock()
	for _, run := range stopping {
		select {
		case <-run.done:
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	return nil
}

// beginRescrape 在完全重新读取一个分类之前调用：已经排队或正在进行的刮削停下，
// 读取期间也不再接受它的普通补资料任务——读完之后会统一排入一次"全部重新询问"。
func (e *Engine) beginRescrape(ctx context.Context, library int64) error {
	e.enrichMu.Lock()
	e.rescraping[library] = true
	e.enrichMu.Unlock()
	return e.stopEnrich(ctx, library)
}

func (e *Engine) endRescrape(library int64) {
	e.enrichMu.Lock()
	delete(e.rescraping, library)
	e.enrichMu.Unlock()
}

// resetPluginData 清掉插件此前为一个分类里这些条目提供的资料：保存下来的内容、下载到数据目录的
// 图片，以及"问过谁、有没有结果"的记录。完全重新读取时调用：这时条目已经按本地文件重写，
// 清掉之后由随后的刮削按分类选用的插件重新获取。
//
// 只动这次读到的条目：文件夹暂时不可用时，里面的条目连同它们的资料原样保留。
// 网站自己截取的缩略图、媒体文件夹里的任何文件都不动；演职员头像按姓名共用，重新刮削时原地覆盖。
func (e *Engine) resetPluginData(ctx context.Context, libraryID int64, seen map[int64]bool) error {
	rows, err := e.database.Read.QueryContext(ctx, "SELECT id FROM items WHERE library_id=? AND meta_locked=0 ORDER BY id", libraryID)
	if err != nil {
		return err
	}
	ids := []int64{}
	for rows.Next() {
		var id int64
		if err = rows.Scan(&id); err != nil {
			break
		}
		if seen[id] {
			ids = append(ids, id)
		}
	}
	_ = rows.Close()
	if err != nil {
		return err
	}
	if len(ids) == 0 {
		return nil
	}
	artwork, err := e.itemArtwork()
	if err != nil {
		// 条目图片的文件夹不是普通文件夹（比如被换成了链接）：不在里面删任何东西，其余照常清理。
		slog.Warn("plugin artwork directory is not usable; leaving its files in place", "library", libraryID, "err", err)
	}
	if artwork != nil {
		defer artwork.Close()
	}
	removed := []string{}
	for start := 0; start < len(ids); start += 100 {
		chunk := ids[start:min(len(ids), start+100)]
		marks, args := make([]string, len(chunk)), make([]any, len(chunk))
		for i, id := range chunk {
			marks[i], args[i] = "?", id
		}
		list := strings.Join(marks, ",")
		tx, err := e.database.Write.BeginTx(ctx, nil)
		if err != nil {
			return err
		}
		if _, err = tx.ExecContext(ctx, "UPDATE items SET plugin_meta=NULL WHERE plugin_meta IS NOT NULL AND id IN ("+list+")", args...); err == nil {
			_, err = tx.ExecContext(ctx, "DELETE FROM plugin_lookups WHERE item_id IN ("+list+")", args...)
		}
		if err != nil {
			_ = tx.Rollback()
			return err
		}
		// 图片在写事务提交之前删除：补资料提交结果同样要等这个事务，并且提交前会确认自己下载的
		// 图片还在（见 enrichOne），所以不会出现"图片刚被删掉，引用它的记录却写了进去"。
		if artwork != nil {
			for _, id := range chunk {
				removed = append(removed, e.removePluginImages(artwork, id)...)
			}
		}
		if err = tx.Commit(); err != nil {
			return err
		}
	}
	if len(removed) > 0 && e.options.InvalidateImages != nil {
		// 由这些图片生成的缩略图缓存已经没有用处；清不掉只是多占一点空间，不影响结果。
		if err := e.options.InvalidateImages(ctx, removed); err != nil && ctx.Err() == nil {
			slog.Warn("remove derived images of plugin artwork", "library", libraryID, "err", err)
		}
	}
	return nil
}

// itemArtwork 打开数据目录里存放条目图片的文件夹（metadata/items）；还不存在时返回 nil。
// 数据目录本身可以经由链接到达；它里面的这两级必须是普通文件夹，随后的删除被限制在其中。
func (e *Engine) itemArtwork() (*os.Root, error) {
	base, err := filepath.EvalSymlinks(e.database.DataDir)
	if err != nil {
		return nil, err
	}
	root, err := plaindir.Open(base)
	for _, name := range []string{"metadata", "items"} {
		if err != nil {
			break
		}
		var child *os.Root
		child, err = plaindir.Child(root, name)
		_ = root.Close()
		root = child
	}
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return root, nil
}

// removePluginImages 删掉一个条目目录里由插件下载的图片（文件名以 plugin- 开头），
// 返回删掉的文件的路径——与当初保存进数据库的写法一致，用来清理它们的缩略图缓存。
func (e *Engine) removePluginImages(artwork *os.Root, id int64) []string {
	dir, err := plaindir.Child(artwork, strconv.FormatInt(id, 10))
	if err != nil {
		return nil
	}
	defer dir.Close()
	entries, err := fs.ReadDir(dir.FS(), ".")
	if err != nil {
		return nil
	}
	removed := []string{}
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasPrefix(entry.Name(), "plugin-") {
			continue
		}
		if err := dir.Remove(entry.Name()); err == nil {
			removed = append(removed, filepath.Join(e.itemDir(id), entry.Name()))
		}
	}
	return removed
}
