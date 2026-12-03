package scanner

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/mmyysnd/CineSail/internal/plugin"
)

// 插件接入扫描的三处：
//   - 媒体识别：识别时逐个文件询问，结果按"分类 + 路径 + 大小 + 修改时间"记在内存里；
//   - 元数据与海报：扫描结束后在后台进行，只填补空缺，取回的图片只写数据目录；
//   - 事件：扫描结束后通知订阅了事件的插件。
// 插件出错只影响它自己那一步，扫描照常完成。
// 每个电影 / 剧集分类可以单独选用其中的刮削插件并排先后（见 scrapers.go）。

const (
	maxPluginImage  = 15 << 20
	lookupRetention = 7 * 24 * time.Hour
)

type analysisKey struct {
	library int64
	path    string
}

type analysis struct {
	size, mtime int64
	// via 是当时询问的插件及其先后：分类换了选用的识别插件，记住的结果就不再作数。
	via   string
	guess *plugin.Guess
}

// analyzer 返回识别时使用的插件改写函数。ids 是这个分类选用的、运行中的媒体识别插件，
// 按优先顺序；一个都没有时返回 nil。
func (e *Engine) analyzer(ctx context.Context, libraryID int64, ids []string) Override {
	plugins := e.options.Plugins
	if plugins == nil || len(ids) == 0 {
		return nil
	}
	via := strings.Join(ids, "\n")
	return func(kind string, file File, guess plugin.Guess) *plugin.Guess {
		key := analysisKey{libraryID, file.Path}
		e.analysisMu.Lock()
		cached, ok := e.analysis[key]
		e.analysisMu.Unlock()
		if ok && cached.size == file.Size && cached.mtime == file.Mtime && cached.via == via {
			return cached.guess
		}
		if ctx.Err() != nil {
			return nil
		}
		dir := filepath.Dir(file.Path)
		result := plugins.AnalyzeWith(ctx, ids, plugin.AnalyzeRequest{LibraryKind: kind, FileName: filepath.Base(file.Path), FolderName: filepath.Base(dir), ParentFolderName: filepath.Base(filepath.Dir(dir)), Guess: guess})
		if ctx.Err() != nil {
			return nil
		}
		e.analysisMu.Lock()
		if e.analysis == nil {
			e.analysis = map[analysisKey]analysis{}
		}
		e.analysis[key] = analysis{file.Size, file.Mtime, via, result}
		e.analysisMu.Unlock()
		return result
	}
}

// forgetAnalysis 忘掉一个分类记住的媒体识别结果，下次扫描时逐个文件重新询问。
func (e *Engine) forgetAnalysis(libraryID int64) {
	e.analysisMu.Lock()
	for key := range e.analysis {
		if key.library == libraryID {
			delete(e.analysis, key)
		}
	}
	e.analysisMu.Unlock()
}

// SetPlugins 在启动扫描之前接上插件宿主。
func (e *Engine) SetPlugins(plugins *plugin.Manager) { e.options.Plugins = plugins }

// PluginsChanged 在插件的启用状态、配置或顺序变化后调用：
// 媒体识别插件变了要重新识别；元数据与海报插件变了只需要再走一遍补资料。
func (e *Engine) PluginsChanged(ctx context.Context, points []string) {
	rescan, refill := false, false
	for _, point := range points {
		rescan = rescan || point == plugin.Analyzer
		refill = refill || point == plugin.MetadataX || point == plugin.Artwork
	}
	if rescan {
		e.analysisMu.Lock()
		e.analysis = nil
		e.analysisMu.Unlock()
		if err := e.QueueAll(ctx); err != nil {
			slog.Warn("queue scans after plugin change", "err", err)
		}
		return
	}
	if !refill {
		return
	}
	ids, err := e.libraryIDs(ctx, "WHERE kind<>'video'")
	if err != nil {
		return
	}
	for _, id := range ids {
		e.queueEnrich(ctx, enrichJob{library: id})
	}
}

// RefreshItem 对一个条目重新执行"元数据 + 海报"流程（cs.library.refresh）。排队执行。
func (e *Engine) RefreshItem(itemID int64) {
	e.queueEnrich(context.Background(), enrichJob{item: itemID, all: true})
}

// enrichJob 是一次补资料：library 不为 0 时是整个分类，item 不为 0 时是单个条目。
type enrichJob struct {
	library, item int64
	all           bool
}

// queueEnrich 把一次补资料排进后台队列。分类此刻没有可用的元数据或海报插件、正在被修改或删除、
// 或者正在完全重新读取（读完会统一重新询问）时，不排队也不显示"等待刮削"。
func (e *Engine) queueEnrich(ctx context.Context, job enrichJob) {
	if e.options.Plugins == nil {
		return
	}
	if job.library != 0 {
		if chosen, err := e.scrapers(ctx, job.library); err != nil || !chosen.fills() {
			return
		}
	}
	e.enrichMu.Lock()
	defer e.enrichMu.Unlock()
	if job.library != 0 {
		e.mu.Lock()
		suspended := e.suspended[job.library]
		e.mu.Unlock()
		if suspended || e.rescraping[job.library] && !job.all {
			return
		}
	}
	// 同一个分类只排一个任务。
	slot := -1
	for i, pending := range e.enrichJobs {
		if pending == job {
			return
		}
		if job.library != 0 && pending.library == job.library {
			slot = i
		}
	}
	switch {
	case slot >= 0 && e.enrichJobs[slot].all:
		// 已经有"全部重新询问"在排队，它比普通的补资料更完整。
		return
	case slot >= 0:
		// 普通的补资料换成"全部重新询问"，排队的位置不变。
		e.enrichJobs[slot] = job
	case len(e.enrichJobs) < 2000:
		e.enrichJobs = append(e.enrichJobs, job)
	default:
		return
	}
	if job.library != 0 {
		e.settleScrapeLocked(job.library)
	}
	select {
	case e.enrichWake <- struct{}{}:
	default:
	}
}

// enricher 逐个执行排队的补资料任务。取出任务与登记"正在执行"在同一把锁里完成，
// 所以 stopEnrich 不会漏掉一个刚被取走、还没开始的分类任务。
func (e *Engine) enricher(ctx context.Context) {
	for {
		select {
		case <-ctx.Done():
			return
		case <-e.enrichWake:
		}
		for ctx.Err() == nil {
			e.enrichMu.Lock()
			if len(e.enrichJobs) == 0 {
				e.enrichMu.Unlock()
				break
			}
			job := e.enrichJobs[0]
			e.enrichJobs = e.enrichJobs[1:]
			runCtx, run := e.startEnrichLocked(ctx, job)
			e.enrichMu.Unlock()
			err := func() error {
				defer e.endEnrich(run)
				return e.enrich(runCtx, job)
			}()
			if err != nil && ctx.Err() == nil && !errors.Is(err, context.Canceled) {
				slog.Warn("plugin metadata step failed", "library", job.library, "item", job.item, "err", err)
			}
		}
	}
}

// Enrich 同步执行一个分类的"元数据 + 海报"流程。all 为真时对全部条目重新询问。
func (e *Engine) Enrich(ctx context.Context, libraryID int64, all bool) error {
	job := enrichJob{library: libraryID, all: all}
	e.enrichMu.Lock()
	runCtx, run := e.startEnrichLocked(ctx, job)
	e.enrichMu.Unlock()
	defer e.endEnrich(run)
	return e.enrich(runCtx, job)
}

// announce 在一次扫描成功结束后通知插件。后台的补资料已经在扫描收尾时排好队（见 scan）。
func (e *Engine) announce(ctx context.Context, id int64, now int64, report Report, added []int64) {
	plugins := e.options.Plugins
	if plugins == nil {
		return
	}
	for start := 0; start < len(added); start += 400 {
		chunk := added[start:min(len(added), start+400)]
		marks, args := make([]string, len(chunk)), make([]any, len(chunk))
		for i, itemID := range chunk {
			marks[i], args[i] = "?", itemID
		}
		rows, err := e.database.Read.QueryContext(ctx, "SELECT id,type,title,coalesce(year,0) FROM items WHERE type<>'season' AND id IN ("+strings.Join(marks, ",")+") ORDER BY id", args...)
		if err != nil {
			break
		}
		for rows.Next() {
			var itemID int64
			var kind, title string
			var year int
			if rows.Scan(&itemID, &kind, &title, &year) != nil {
				break
			}
			data := map[string]any{"itemId": itemID, "type": kind, "libraryId": id, "title": title}
			if year > 0 {
				data["year"] = year
			}
			plugins.Emit("item.added", data)
		}
		_ = rows.Close()
	}
	if rows, err := e.database.Read.QueryContext(ctx, "SELECT id,type,title FROM items WHERE library_id=? AND type<>'season' AND missing_since>=? ORDER BY id", id, now); err == nil {
		for rows.Next() {
			var itemID int64
			var kind, title string
			if rows.Scan(&itemID, &kind, &title) != nil {
				break
			}
			plugins.Emit("item.removed", map[string]any{"itemId": itemID, "type": kind, "libraryId": id, "title": title})
		}
		_ = rows.Close()
	}
	plugins.Emit("scan.completed", map[string]any{"libraryId": id, "added": report.Added, "updated": report.Updated, "removed": report.Removed, "durationMs": report.DurationMs})
}

// pluginFill 是保存在 items.plugin_meta 里的内容：插件为这个条目提供的资料。
// 其中的图片已经换成数据目录里的文件路径。扫描重写条目之后用它把空缺再填回去。
type pluginFill struct {
	By   string          `json:"by"`
	Meta plugin.Metadata `json:"meta"`
}

func (f *pluginFill) empty() bool { return f.By == "" }

// absorb 把一个插件的结果并进来：只填补空缺，排在前面的插件优先。
func (f *pluginFill) absorb(by string, m *plugin.Metadata) {
	if f.By == "" {
		f.By = by
	}
	t := &f.Meta
	text := func(dst *string, src string) {
		if *dst == "" {
			*dst = src
		}
	}
	text(&t.Title, m.Title)
	text(&t.OriginalTitle, m.OriginalTitle)
	text(&t.SortTitle, m.SortTitle)
	text(&t.Premiered, m.Premiered)
	text(&t.Overview, m.Overview)
	text(&t.Tagline, m.Tagline)
	text(&t.ContentRating, m.ContentRating)
	text(&t.Collection, m.Collection)
	text(&t.Status, m.Status)
	text(&t.Images.Poster, m.Images.Poster)
	text(&t.Images.Backdrop, m.Images.Backdrop)
	text(&t.Images.Thumb, m.Images.Thumb)
	if t.Year == 0 {
		t.Year = m.Year
	}
	if t.Rating == 0 {
		t.Rating = m.Rating
	}
	if t.RuntimeMinutes == 0 {
		t.RuntimeMinutes = m.RuntimeMinutes
	}
	if len(t.Genres) == 0 {
		t.Genres = m.Genres
	}
	if len(t.Studios) == 0 {
		t.Studios = m.Studios
	}
	if len(t.Countries) == 0 {
		t.Countries = m.Countries
	}
	if len(t.People) == 0 {
		t.People = m.People
	}
	for key, value := range m.ExternalIDs {
		if t.ExternalIDs == nil {
			t.ExternalIDs = map[string]string{}
		}
		if t.ExternalIDs[key] == "" {
			t.ExternalIDs[key] = value
		}
	}
}

type enrichItem struct {
	id, libraryID, seriesID                         int64
	kind, title, original, source, stored, fileName string
	year                                            int
	ids                                             map[string]string
	season, episode                                 sql.NullInt64
	overview, poster, backdrop, thumb               string
}

func (e *Engine) loadEnrichItem(ctx context.Context, id int64) (*enrichItem, error) {
	item := &enrichItem{id: id, ids: map[string]string{}}
	var ids string
	err := e.database.Read.QueryRowContext(ctx, `SELECT i.type,i.library_id,coalesce(i.series_id,0),i.title,coalesce(i.original_title,''),coalesce(i.year,0),coalesce(i.external_ids,''),i.season_number,i.episode_number,coalesce(i.overview,''),coalesce(i.poster,''),coalesce(i.backdrop,''),coalesce(i.thumb,''),i.meta_source,coalesce(i.plugin_meta,''),
		coalesce((SELECT f.path FROM media_files f WHERE f.item_id=i.id AND f.missing_since IS NULL ORDER BY f.is_default DESC,f.id LIMIT 1),'')
		FROM items i WHERE i.id=? AND i.missing_since IS NULL AND i.meta_locked=0`, id).Scan(&item.kind, &item.libraryID, &item.seriesID, &item.title, &item.original, &item.year, &ids, &item.season, &item.episode, &item.overview, &item.poster, &item.backdrop, &item.thumb, &item.source, &item.stored, &item.fileName)
	if err != nil {
		return nil, err
	}
	_ = json.Unmarshal([]byte(ids), &item.ids)
	if item.ids == nil {
		item.ids = map[string]string{}
	}
	if item.fileName != "" {
		item.fileName = filepath.Base(item.fileName)
	}
	return item, nil
}

func (e *Engine) request(ctx context.Context, item *enrichItem, language string) plugin.MetadataRequest {
	req := plugin.MetadataRequest{Type: item.kind, Title: item.title, OriginalTitle: item.original, Year: item.year, ExternalIDs: item.ids, Language: language}
	if item.kind == "movie" || item.kind == "episode" {
		req.FileName = item.fileName
	}
	if item.kind == "season" || item.kind == "episode" {
		if item.season.Valid {
			n := int(item.season.Int64)
			req.SeasonNumber = &n
		}
		if item.kind == "episode" && item.episode.Valid {
			n := int(item.episode.Int64)
			req.EpisodeNumber = &n
		}
		if item.seriesID != 0 {
			ref := &plugin.SeriesRef{ExternalIDs: map[string]string{}}
			var ids string
			if e.database.Read.QueryRowContext(ctx, "SELECT title,coalesce(year,0),coalesce(external_ids,'') FROM items WHERE id=?", item.seriesID).Scan(&ref.Title, &ref.Year, &ids) == nil {
				_ = json.Unmarshal([]byte(ids), &ref.ExternalIDs)
				if ref.ExternalIDs == nil {
					ref.ExternalIDs = map[string]string{}
				}
				req.Series = ref
			}
		}
	}
	return req
}

// shouldAsk 判断要不要为这个条目询问这个插件：问到过就不再问；没找到的 7 天内不再问。
func (e *Engine) shouldAsk(ctx context.Context, itemID int64, pluginID, kind string) bool {
	var asked int64
	var found bool
	if err := e.database.Read.QueryRowContext(ctx, "SELECT asked_at,found FROM plugin_lookups WHERE item_id=? AND plugin_id=? AND kind=?", itemID, pluginID, kind).Scan(&asked, &found); err != nil {
		return true
	}
	return !found && time.Since(time.Unix(asked, 0)) > lookupRetention
}

// lookupResult 是一次询问的结论：问了哪个插件的哪一步、有没有结果。
type lookupResult struct {
	plugin, kind string
	found        bool
}

func recordLookups(ctx context.Context, tx scanTx, itemID int64, asked []lookupResult) error {
	now := time.Now().Unix()
	for _, result := range asked {
		if _, err := tx.ExecContext(ctx, "INSERT INTO plugin_lookups(item_id,plugin_id,kind,asked_at,found) VALUES(?,?,?,?,?) ON CONFLICT(item_id,plugin_id,kind) DO UPDATE SET asked_at=excluded.asked_at,found=excluded.found", itemID, result.plugin, result.kind, now, result.found); err != nil {
			return err
		}
	}
	return nil
}

var imageExtensionsByType = map[string]string{"image/jpeg": ".jpg", "image/png": ".png", "image/webp": ".webp", "image/gif": ".gif"}

// fetchImage 由宿主代插件下载一张图片，保存到数据目录。地址必须在该插件的联网许可之内。
func (e *Engine) fetchImage(ctx context.Context, pluginID, address, dir, name string) string {
	if address == "" {
		return ""
	}
	data, err := e.options.Plugins.Download(ctx, pluginID, address, maxPluginImage)
	if err != nil || len(data) == 0 {
		return ""
	}
	extension := imageExtensionsByType[http.DetectContentType(data)]
	if extension == "" {
		return ""
	}
	if err = os.MkdirAll(dir, 0o700); err != nil {
		return ""
	}
	for _, other := range imageExtensionsByType {
		if other != extension {
			_ = os.Remove(filepath.Join(dir, name+other))
		}
	}
	path := filepath.Join(dir, name+extension)
	temp := path + ".tmp"
	if err = os.WriteFile(temp, data, 0o600); err != nil {
		return ""
	}
	if err = os.Rename(temp, path); err != nil {
		_ = os.Remove(temp)
		return ""
	}
	return path
}

func (e *Engine) itemDir(id int64) string {
	return filepath.Join(e.database.DataDir, "metadata", "items", strconv.FormatInt(id, 10))
}

// autoThumb 表示这张缩略图是网站自己截取的（可以被插件提供的分集图片替换）。
func (e *Engine) autoThumb(path string) bool {
	return path != "" && inside(filepath.Join(e.database.DataDir, "metadata"), path) && !strings.HasPrefix(filepath.Base(path), "plugin-")
}

func (e *Engine) enrich(ctx context.Context, job enrichJob) error {
	plugins := e.options.Plugins
	if plugins == nil {
		return nil
	}
	// 分类没有可用的元数据或海报插件（一个都没选，或选中的都没在运行）时什么都不用做。
	usable := func(libraryID int64) (bool, error) {
		chosen, err := e.scrapers(ctx, libraryID)
		if errors.Is(err, sql.ErrNoRows) {
			return false, nil
		}
		return chosen.fills(), err
	}
	if job.library != 0 {
		if ok, err := usable(job.library); err != nil || !ok {
			return err
		}
	}
	// 先剧集，再季，再分集：询问分集时所属剧集的外部编号已经可用。
	rows, err := e.database.Read.QueryContext(ctx, `SELECT i.id,i.library_id FROM items i JOIN libraries l ON l.id=i.library_id
		WHERE l.kind<>'video' AND i.type IN ('movie','series','season','episode') AND i.missing_since IS NULL AND i.meta_locked=0 AND (i.library_id=? OR i.id=?)
		ORDER BY CASE i.type WHEN 'season' THEN 1 WHEN 'episode' THEN 2 ELSE 0 END,i.id`, job.library, job.item)
	if err != nil {
		return err
	}
	type target struct{ id, library int64 }
	targets := []target{}
	for rows.Next() {
		var t target
		if err = rows.Scan(&t.id, &t.library); err != nil {
			break
		}
		targets = append(targets, t)
	}
	_ = rows.Close()
	if err != nil {
		return err
	}
	if job.item != 0 {
		if len(targets) == 0 {
			return nil
		}
		if ok, err := usable(targets[0].library); err != nil || !ok {
			return err
		}
		// 单个条目的刷新：忘掉对它的询问记录，全部重新询问。
		_, _ = e.database.Write.ExecContext(ctx, "DELETE FROM plugin_lookups WHERE item_id=?", job.item)
	}
	language := "en"
	if e.settings != nil {
		if value := e.settings.GetString("site.language"); value != "" {
			language = value
		}
	}
	changed := map[int64]bool{}
	defer func() {
		if e.options.Changed != nil {
			for library := range changed {
				e.options.Changed(library)
			}
		}
	}()
	// 分类任务把进度记进扫描状态，管理后台据此显示"正在刮削资料 n / m"。
	report := func(completed int) {
		if job.library != 0 {
			e.scrapeState(job.library, &ScrapeProgress{State: "running", Completed: completed, Total: len(targets)})
		}
	}
	if len(targets) > 0 {
		report(0)
	}
	var chosen scrapers
	var chosenFor int64
	var chosenAt time.Time
	for n, t := range targets {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		// 有人在看需要转码的视频时让路。
		for e.options.Transcoding != nil && e.options.Transcoding() {
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(time.Second):
			}
		}
		// 管理员可能在刮削途中改了这个分类选用的插件：隔一会儿重新读一次。
		if t.library != chosenFor || time.Since(chosenAt) > time.Second {
			if chosen, err = e.scrapers(ctx, t.library); err != nil {
				if errors.Is(err, sql.ErrNoRows) {
					return nil
				}
				return err
			}
			chosenFor, chosenAt = t.library, time.Now()
		}
		if chosen.fills() {
			did, err := e.enrichOne(ctx, t.id, job.all, language, chosen.metadata, chosen.artwork)
			if err != nil && !errors.Is(err, sql.ErrNoRows) {
				if ctx.Err() != nil {
					return ctx.Err()
				}
				slog.Warn("plugin metadata for item failed", "item", t.id, "err", err)
			}
			if did {
				changed[t.library] = true
			}
		}
		report(n + 1)
	}
	return nil
}

func (e *Engine) enrichOne(ctx context.Context, id int64, all bool, language string, metaProviders, artProviders []string) (bool, error) {
	plugins := e.options.Plugins
	item, err := e.loadEnrichItem(ctx, id)
	if err != nil {
		return false, err
	}
	previous := pluginFill{}
	if item.stored != "" {
		_ = json.Unmarshal([]byte(item.stored), &previous)
	}
	if all {
		// "全部重新询问"只对还没有问到过结果的条目从头来过。完全重新读取时，读到的条目此前的
		// 资料与询问记录已经清空；没被读到的条目（文件夹暂时不可用）留着原来的资料，只补空缺。
		var found int
		if err = e.database.Read.QueryRowContext(ctx, "SELECT count(*) FROM plugin_lookups WHERE item_id=? AND found=1", id).Scan(&found); err != nil {
			return false, err
		}
		all = found == 0
	}
	fill := previous
	if all {
		fill = pluginFill{}
	}
	// 问了谁、有没有结果，等到最后与取回的资料一起入库：中途被叫停时不留下"问到过"的记录，
	// 下一轮照样会问。fetched 是这一次下载到条目目录里的图片。
	asked := []lookupResult{}
	fetched := []string{}
	image := func(pluginID, address, name string) string {
		path := e.fetchImage(ctx, pluginID, address, e.itemDir(id), name)
		if path != "" {
			fetched = append(fetched, path)
		}
		return path
	}
	touched := false
	if all || item.overview == "" {
		req := e.request(ctx, item, language)
		for _, pluginID := range metaProviders {
			if !e.shouldAsk(ctx, id, pluginID, "metadata") {
				continue
			}
			meta, err := plugins.Lookup(ctx, pluginID, req)
			if ctx.Err() != nil {
				return false, ctx.Err()
			}
			if err != nil {
				continue
			}
			asked = append(asked, lookupResult{pluginID, "metadata", meta != nil})
			if meta == nil {
				continue
			}
			// 图片由宿主下载；本地已有的图片永远优先，所以已有时不必下载。
			images := &meta.Images
			images.Logo = ""
			if item.poster == "" && fill.Meta.Images.Poster == "" {
				images.Poster = image(pluginID, images.Poster, "plugin-poster")
			} else {
				images.Poster = ""
			}
			if item.backdrop == "" && fill.Meta.Images.Backdrop == "" {
				images.Backdrop = image(pluginID, images.Backdrop, "plugin-backdrop")
			} else {
				images.Backdrop = ""
			}
			if (item.thumb == "" || e.autoThumb(item.thumb)) && fill.Meta.Images.Thumb == "" && item.kind == "episode" {
				images.Thumb = image(pluginID, images.Thumb, "plugin-thumb")
			} else {
				images.Thumb = ""
			}
			for i := range meta.People {
				person := &meta.People[i]
				if person.Image != "" && i < 30 {
					sum := sha256.Sum256([]byte(strings.ToLower(person.Name)))
					person.Image = e.fetchImage(ctx, pluginID, person.Image, filepath.Join(e.database.DataDir, "metadata", "people"), hex.EncodeToString(sum[:10]))
				} else {
					person.Image = ""
				}
			}
			fill.absorb(pluginID, meta)
			touched = true
			for key, value := range meta.ExternalIDs {
				if req.ExternalIDs[key] == "" {
					req.ExternalIDs[key] = value
				}
			}
		}
	}
	if all && !touched {
		fill = previous
	}

	// 海报：元数据步骤之后，对仍然缺少图片的条目询问。
	need := []string{}
	lacks := func(current, filled string) bool { return current == "" && filled == "" }
	switch item.kind {
	case "movie", "series":
		if lacks(item.poster, fill.Meta.Images.Poster) {
			need = append(need, "poster")
		}
		if lacks(item.backdrop, fill.Meta.Images.Backdrop) {
			need = append(need, "backdrop")
		}
	case "season":
		if lacks(item.poster, fill.Meta.Images.Poster) {
			need = append(need, "poster")
		}
	case "episode":
		if (item.thumb == "" || e.autoThumb(item.thumb)) && fill.Meta.Images.Thumb == "" {
			need = append(need, "thumb")
		}
	}
	if len(need) > 0 && len(artProviders) > 0 {
		req := e.request(ctx, item, language)
		for key, value := range fill.Meta.ExternalIDs {
			if req.ExternalIDs[key] == "" {
				req.ExternalIDs[key] = value
			}
		}
		if req.Title == "" || item.source == "filename" && fill.Meta.Title != "" {
			req.Title = fill.Meta.Title
		}
		for _, pluginID := range artProviders {
			if len(need) == 0 {
				break
			}
			if !e.shouldAsk(ctx, id, pluginID, "artwork") {
				continue
			}
			req.Need = need
			result, err := plugins.LookupArtwork(ctx, pluginID, req)
			if ctx.Err() != nil {
				return false, ctx.Err()
			}
			if err != nil {
				continue
			}
			got := false
			if result != nil {
				left := []string{}
				for _, kind := range need {
					candidates, target := result.Poster, &fill.Meta.Images.Poster
					switch kind {
					case "backdrop":
						candidates, target = result.Backdrop, &fill.Meta.Images.Backdrop
					case "thumb":
						candidates, target = result.Thumb, &fill.Meta.Images.Thumb
					}
					for n, candidate := range candidates {
						if n >= 5 {
							break
						}
						if path := image(pluginID, candidate.URL, "plugin-"+kind); path != "" {
							*target = path
							break
						}
					}
					if *target == "" {
						left = append(left, kind)
					} else {
						got = true
					}
				}
				need = left
			}
			asked = append(asked, lookupResult{pluginID, "artwork", got})
			if got {
				if fill.By == "" {
					fill.By = pluginID
				}
				touched = true
			}
		}
	}
	if ctx.Err() != nil {
		return false, ctx.Err()
	}
	if len(asked) == 0 {
		return false, nil
	}
	filled := touched && !fill.empty()
	tx, err := e.database.Write.BeginTx(ctx, nil)
	if err != nil {
		return false, err
	}
	defer tx.Rollback()
	// 询问期间，完全重新读取可能已经把这个条目的插件资料清空、把刚下载的图片删掉：
	// 这次的结果建立在旧内容之上，整个作废，什么都不记，由随后的重新刮削从头来过。
	// 清空同样在写事务里进行（resetPluginData），两边不会交错。
	var current string
	if err = tx.QueryRowContext(ctx, "SELECT coalesce(plugin_meta,'') FROM items WHERE id=?", id).Scan(&current); err != nil {
		return false, err
	}
	if current != item.stored {
		return false, nil
	}
	for _, path := range fetched {
		if !exists(path) {
			return false, nil
		}
	}
	if err = recordLookups(ctx, tx, id, asked); err != nil {
		return false, err
	}
	if filled {
		if _, err = tx.ExecContext(ctx, "UPDATE items SET plugin_meta=? WHERE id=?", jsonText(fill), id); err != nil {
			return false, err
		}
		if err = e.applyFill(ctx, tx, id, fill); err != nil {
			return false, err
		}
	}
	if err = tx.Commit(); err != nil {
		return false, err
	}
	return filled, nil
}

// reapplyPluginMeta 在扫描重写了条目之后，把插件此前提供的资料填回空缺。
func (e *Engine) reapplyPluginMeta(ctx context.Context, libraryID, since int64) error {
	rows, err := e.database.Read.QueryContext(ctx, "SELECT id,plugin_meta FROM items WHERE library_id=? AND updated_at>=? AND plugin_meta IS NOT NULL AND plugin_meta<>'' AND meta_locked=0 AND missing_since IS NULL", libraryID, since)
	if err != nil {
		return err
	}
	type stored struct {
		id  int64
		raw string
	}
	list := []stored{}
	for rows.Next() {
		var s stored
		if err = rows.Scan(&s.id, &s.raw); err != nil {
			break
		}
		list = append(list, s)
	}
	_ = rows.Close()
	if err != nil {
		return err
	}
	for start := 0; start < len(list); start += 200 {
		tx, err := e.database.Write.BeginTx(ctx, nil)
		if err != nil {
			return err
		}
		for _, s := range list[start:min(len(list), start+200)] {
			fill := pluginFill{}
			if json.Unmarshal([]byte(s.raw), &fill) != nil || fill.empty() {
				continue
			}
			if err = e.applyFill(ctx, tx, s.id, fill); err != nil {
				_ = tx.Rollback()
				return err
			}
		}
		if err = tx.Commit(); err != nil {
			return err
		}
	}
	return nil
}

func emptyList(text string) bool { return text == "" || text == "[]" || text == "null" }

func exists(path string) bool {
	if path == "" {
		return false
	}
	info, err := os.Stat(path)
	return err == nil && !info.IsDir()
}

type fillTx interface {
	scanTx
	QueryRowContext(context.Context, string, ...any) *sql.Row
}

// applyFill 用插件提供的资料填补一个条目的空缺。已经有内容的字段不动；
// 只有标题和年份例外：它们来自文件名时，由插件的结果替换。
func (e *Engine) applyFill(ctx context.Context, tx fillTx, id int64, fill pluginFill) error {
	var kind, title, source, original, premiered, overview, tagline, content, status, studios, countries, collection, ids, poster, backdrop, thumb string
	var year int
	var rating sql.NullFloat64
	var runtime sql.NullInt64
	err := tx.QueryRowContext(ctx, `SELECT type,title,meta_source,coalesce(original_title,''),coalesce(year,0),coalesce(premiered,''),coalesce(overview,''),coalesce(tagline,''),rating,coalesce(content_rating,''),runtime_ms,coalesce(status,''),coalesce(studios,''),coalesce(countries,''),coalesce(collection,''),coalesce(external_ids,''),coalesce(poster,''),coalesce(backdrop,''),coalesce(thumb,'') FROM items WHERE id=?`, id).
		Scan(&kind, &title, &source, &original, &year, &premiered, &overview, &tagline, &rating, &content, &runtime, &status, &studios, &countries, &collection, &ids, &poster, &backdrop, &thumb)
	if err != nil {
		return err
	}
	m := fill.Meta
	sets, args := []string{}, []any{}
	set := func(column string, value any) { sets, args = append(sets, column+"=?"), append(args, value) }
	if source == "filename" {
		if m.Title != "" && m.Title != title {
			sortTitle := m.SortTitle
			if sortTitle == "" {
				sortTitle = strings.ToLower(m.Title)
				for _, article := range []string{"the ", "an ", "a "} {
					if strings.HasPrefix(sortTitle, article) {
						sortTitle = strings.TrimPrefix(sortTitle, article)
						break
					}
				}
			}
			set("title", m.Title)
			set("sort_title", sortTitle)
		}
		if m.Year != 0 && m.Year != year {
			set("year", m.Year)
			year = m.Year
		}
		set("meta_source", "plugin:"+fill.By)
	}
	text := func(column, current, value string) {
		if current == "" && value != "" {
			set(column, value)
		}
	}
	text("original_title", original, m.OriginalTitle)
	text("premiered", premiered, m.Premiered)
	text("overview", overview, m.Overview)
	text("tagline", tagline, m.Tagline)
	text("content_rating", content, m.ContentRating)
	text("status", status, m.Status)
	text("collection", collection, m.Collection)
	if year == 0 && m.Year != 0 {
		set("year", m.Year)
	}
	if !rating.Valid && m.Rating > 0 {
		set("rating", m.Rating)
	}
	if !runtime.Valid && m.RuntimeMinutes > 0 {
		set("runtime_ms", int64(m.RuntimeMinutes*60000))
	}
	if emptyList(studios) && len(m.Studios) > 0 {
		set("studios", jsonText(m.Studios))
	}
	if emptyList(countries) && len(m.Countries) > 0 {
		set("countries", jsonText(m.Countries))
	}
	if len(m.ExternalIDs) > 0 {
		merged := map[string]string{}
		_ = json.Unmarshal([]byte(ids), &merged)
		if merged == nil {
			merged = map[string]string{}
		}
		added := false
		for key, value := range m.ExternalIDs {
			if merged[key] == "" {
				merged[key], added = value, true
			}
		}
		if added {
			set("external_ids", jsonText(merged))
		}
	}
	art := false
	if poster == "" && exists(m.Images.Poster) {
		set("poster", m.Images.Poster)
		art = true
	}
	if backdrop == "" && exists(m.Images.Backdrop) {
		set("backdrop", m.Images.Backdrop)
		art = true
	}
	if (thumb == "" || e.autoThumb(thumb)) && exists(m.Images.Thumb) {
		set("thumb", m.Images.Thumb)
		art = true
	}
	if len(sets) > 0 {
		query := "UPDATE items SET " + strings.Join(sets, ",")
		if art {
			query += ",art_version=art_version+1"
		}
		if _, err = tx.ExecContext(ctx, query+" WHERE id=?", append(args, id)...); err != nil {
			return err
		}
	}
	count := func(table string) (n int, err error) {
		err = tx.QueryRowContext(ctx, fmt.Sprintf("SELECT count(*) FROM %s WHERE item_id=?", table), id).Scan(&n)
		return
	}
	if (kind == "movie" || kind == "series") && len(m.Genres) > 0 {
		n, err := count("item_genres")
		if err != nil {
			return err
		}
		if n == 0 {
			for position, genre := range m.Genres {
				if _, err = tx.ExecContext(ctx, "INSERT OR IGNORE INTO genres(name) VALUES(?)", genre); err != nil {
					return err
				}
				if _, err = tx.ExecContext(ctx, "INSERT OR IGNORE INTO item_genres(item_id,genre_id,position) SELECT ?,id,? FROM genres WHERE name=?", id, position, genre); err != nil {
					return err
				}
			}
		}
	}
	if (kind == "movie" || kind == "series") && len(m.People) > 0 {
		n, err := count("credits")
		if err != nil {
			return err
		}
		if n == 0 {
			for position, person := range m.People {
				image := any(nil)
				if exists(person.Image) {
					image = person.Image
				}
				// 本地已有的头像优先。
				if _, err = tx.ExecContext(ctx, "INSERT INTO people(name,image) VALUES(?,?) ON CONFLICT(name) DO UPDATE SET image=coalesce(people.image,excluded.image)", person.Name, image); err != nil {
					return err
				}
				if person.Order > 0 {
					position = person.Order
				}
				if _, err = tx.ExecContext(ctx, "INSERT OR IGNORE INTO credits(item_id,person_id,kind,role,position) SELECT ?,id,?,?,? FROM people WHERE name=?", id, person.Kind, optionalString(person.Role), position, person.Name); err != nil {
					return err
				}
			}
		}
	}
	return nil
}
