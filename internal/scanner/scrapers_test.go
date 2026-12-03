package scanner

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/mmyysnd/CineSail/internal/db"
	"github.com/mmyysnd/CineSail/internal/plugin"
)

// choose 把一个分类选用的刮削插件写进数据库，写法与后台保存的相同；一个都不给表示"都不用"。
func choose(t *testing.T, d *db.DB, library int64, ids ...string) {
	t.Helper()
	raw, _ := json.Marshal(append([]string{}, ids...))
	if _, err := d.Write.Exec("UPDATE libraries SET scrapers=? WHERE id=?", string(raw), library); err != nil {
		t.Fatal(err)
	}
}

// answering 装上一个元数据插件：对每个条目都给出同一份资料，并数着自己被问了几次。
func answering(t *testing.T, m *plugin.Manager, id, answer string) {
	t.Helper()
	installPlugin(t, m, map[string]string{
		"plugin.json": `{"id":"` + id + `","name":"` + id + `","version":"1.0.0","apiVersion":1,"provides":["metadata"]}`,
		"main.js": `let calls = 0
		module.exports = { metadata: { lookup(req) { calls++; return ` + answer + ` } }, rpc: { calls() { return calls } } }`,
	}, nil)
}

// asked 是一个插件到目前为止被问了几次。
func asked(t *testing.T, m *plugin.Manager, id string) int {
	t.Helper()
	raw, err := m.RPC(context.Background(), id, "calls", nil, plugin.Caller{})
	if err != nil {
		t.Fatal(err)
	}
	var n int
	if err = json.Unmarshal(raw, &n); err != nil {
		t.Fatalf("calls of %s = %s", id, raw)
	}
	return n
}

// scraping 是一个分类此刻的刮削状态；没有在刮削时为 nil。
func scraping(e *Engine, library int64) *ScrapeProgress {
	progress, _ := e.Status(library).(Progress)
	return progress.Scrape
}

// eventually 等一个后台动作完成；刮削给转码让路时每秒才看一次，所以比 waitUntil 等得久。
func eventually(t *testing.T, condition func() bool) {
	t.Helper()
	deadline := time.Now().Add(15 * time.Second)
	for time.Now().Before(deadline) {
		if condition() {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatal("condition did not complete")
}

func lookups(t *testing.T, d *db.DB) int {
	t.Helper()
	var n int
	if err := d.Read.QueryRow("SELECT count(*) FROM plugin_lookups").Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

// 没有单独设置过的分类照旧使用全部刮削插件；设置过的只问选中的那些，按分类自己排的先后；
// 一个都不选就不刮削。
func TestLibraryAsksOnlyItsChosenScrapersInItsOwnOrder(t *testing.T) {
	e, d, root, id := scanTest(t, "movie")
	ctx := context.Background()
	m := withPlugins(t, e, d)
	put(t, filepath.Join(root, "Bare.Film.2001.mkv"), "bare")
	answering(t, m, "t.alpha", `{ overview: 'Alpha overview', tagline: 'Alpha tagline' }`)
	answering(t, m, "t.beta", `{ overview: 'Beta overview', rating: 6.5 }`)
	answering(t, m, "t.gamma", `{ overview: 'Gamma overview', contentRating: 'PG' }`)
	type row struct {
		overview, tagline, content, source string
		rating                             float64
	}
	check := func(stage string, want row, calls [3]int) {
		t.Helper()
		var got row
		if err := d.Read.QueryRow("SELECT coalesce(overview,''),coalesce(tagline,''),coalesce(content_rating,''),meta_source,coalesce(rating,0) FROM items WHERE type='movie'").Scan(&got.overview, &got.tagline, &got.content, &got.source, &got.rating); err != nil {
			t.Fatal(err)
		}
		if got != want {
			t.Fatalf("%s: item = %+v, want %+v", stage, got, want)
		}
		if got := [3]int{asked(t, m, "t.alpha"), asked(t, m, "t.beta"), asked(t, m, "t.gamma")}; got != calls {
			t.Fatalf("%s: plugins were asked %v times, want %v", stage, got, calls)
		}
	}
	run := func(full bool) {
		t.Helper()
		if _, err := e.Scan(ctx, id, full); err != nil {
			t.Fatal(err)
		}
		if err := e.Enrich(ctx, id, full); err != nil {
			t.Fatal(err)
		}
	}

	// 升级前就有的分类没有单独设置过：全部刮削插件，按「插件」页的顺序。
	run(false)
	check("unconfigured", row{"Alpha overview", "Alpha tagline", "PG", "plugin:t.alpha", 6.5}, [3]int{1, 1, 1})

	// 单独设置之后：只用选中的两个，后选的排在前面的优先；没选的那个不再被询问。
	choose(t, d, id, "t.beta", "t.alpha")
	run(true)
	check("chosen and reordered", row{"Beta overview", "Alpha tagline", "", "plugin:t.beta", 6.5}, [3]int{2, 2, 1})
	if state := scraping(e, id); state == nil || state.State != "queued" {
		t.Fatalf("a finished scan must leave its scrape queued: %+v", state)
	}

	// 普通扫描不重复询问已经问到过的条目。
	run(false)
	check("incremental", row{"Beta overview", "Alpha tagline", "", "plugin:t.beta", 6.5}, [3]int{2, 2, 1})

	// 一个都不选：重新读取之后只剩本地内容，不再询问任何插件，也不显示刮削状态。
	choose(t, d, id)
	if _, err := e.Scan(ctx, id, true); err != nil {
		t.Fatal(err)
	}
	if state := scraping(e, id); state != nil {
		t.Fatalf("a library without scrapers shows a scrape: %+v", state)
	}
	if err := e.Enrich(ctx, id, true); err != nil {
		t.Fatal(err)
	}
	check("nothing chosen", row{"", "", "", "filename", 0}, [3]int{2, 2, 1})
	if n := lookups(t, d); n != 0 {
		t.Fatalf("lookups recorded for a library without scrapers: %d", n)
	}
}

// 媒体识别插件同样按分类选用：换了选择，没有变化的文件也要按新的选择重新识别。
func TestAnalyzersFollowTheLibrarySelection(t *testing.T) {
	e, d, root, id := scanTest(t, "movie")
	ctx := context.Background()
	m := withPlugins(t, e, d)
	put(t, filepath.Join(root, "Odd.Name.2001.mkv"), "odd")
	for _, analyzer := range [][2]string{{"t.one", "From One"}, {"t.two", "From Two"}} {
		installPlugin(t, m, map[string]string{
			"plugin.json": `{"id":"` + analyzer[0] + `","name":"` + analyzer[0] + `","version":"1.0.0","apiVersion":1,"provides":["analyzer"]}`,
			"main.js": `let calls = 0
			module.exports = { analyzer: { identify(req) { calls++; return { title: '` + analyzer[1] + `' } } }, rpc: { calls() { return calls } } }`,
		}, nil)
	}
	check := func(stage string, full bool, title string, calls [2]int) {
		t.Helper()
		if _, err := e.Scan(ctx, id, full); err != nil {
			t.Fatal(err)
		}
		var got string
		if err := d.Read.QueryRow("SELECT title FROM items WHERE type='movie'").Scan(&got); err != nil || got != title {
			t.Fatalf("%s: title = %q %v, want %q", stage, got, err, title)
		}
		if got := [2]int{asked(t, m, "t.one"), asked(t, m, "t.two")}; got != calls {
			t.Fatalf("%s: analyzers were asked %v times, want %v", stage, got, calls)
		}
	}
	// 没有单独设置过：按「插件」页的顺序，第一个给出结果的算数。
	check("unconfigured", false, "From One", [2]int{1, 0})
	choose(t, d, id, "t.two")
	check("second only", false, "From Two", [2]int{1, 1})
	// 选择没变、文件没变：不重复询问。
	check("unchanged", false, "From Two", [2]int{1, 1})
	choose(t, d, id)
	check("nothing chosen", false, "Odd Name", [2]int{1, 1})
	// 选回原来的那个：文件没变，记住的结果还作数。重新读取全部信息才会忘掉它，逐个文件重新询问。
	choose(t, d, id, "t.two")
	check("remembered", false, "From Two", [2]int{1, 1})
	check("full rescan", true, "From Two", [2]int{1, 2})
	// 两个都选、换了先后：排在前面的先问，它给出了结果，后面的就不用问。
	choose(t, d, id, "t.one", "t.two")
	check("reordered", false, "From One", [2]int{2, 2})
}

// 扫描结束之后刮削在后台排队执行：这段时间分类的状态里一直带着刮削进度，
// 轮到之前是"排队"，轮到之后是"进行中"和完成的数量，全部结束才清空。
func TestScrapeStatusFollowsTheBackgroundQueue(t *testing.T) {
	e, d, root, first := scanTest(t, "movie")
	ctx := context.Background()
	m := withPlugins(t, e, d)
	otherRoot := t.TempDir()
	result, err := d.Write.Exec("INSERT INTO libraries(name,kind,position,watch,created_at) VALUES('second','movie',1,0,0)")
	if err != nil {
		t.Fatal(err)
	}
	second, _ := result.LastInsertId()
	if _, err = d.Write.Exec("INSERT INTO library_folders(library_id,path) VALUES(?,?)", second, otherRoot); err != nil {
		t.Fatal(err)
	}
	put(t, filepath.Join(root, "One.2001.mkv"), "one")
	put(t, filepath.Join(root, "Two.2002.mkv"), "two")
	put(t, filepath.Join(otherRoot, "Three.2003.mkv"), "three")
	answering(t, m, "t.meta", `{ overview: 'Scraped' }`)
	// 有人在看需要转码的视频时刮削让路：借它把刮削停在半路，看清楚这时候的状态。
	var transcoding atomic.Bool
	transcoding.Store(true)
	e.options.Transcoding = transcoding.Load
	if err = e.Start(ctx); err != nil {
		t.Fatal(err)
	}
	defer e.Close()

	if _, err = e.Scan(ctx, first, false); err != nil {
		t.Fatal(err)
	}
	eventually(t, func() bool {
		state := scraping(e, first)
		return state != nil && state.State == "running"
	})
	if state := scraping(e, first); state.Completed != 0 || state.Total != 2 {
		t.Fatalf("running scrape = %+v, want 0 of 2", state)
	}
	if _, err = e.Scan(ctx, second, false); err != nil {
		t.Fatal(err)
	}
	if state := scraping(e, second); state == nil || state.State != "queued" {
		t.Fatalf("a scrape waiting for its turn = %+v, want queued", state)
	}
	// 扫描本身已经结束：状态是空闲，刮削进度另外带着。
	var busy int
	if err = d.Read.QueryRow("SELECT count(*) FROM libraries WHERE scan_state<>'idle'").Scan(&busy); err != nil || busy != 0 {
		t.Fatalf("scans still marked as running: %d %v", busy, err)
	}
	if progress, _ := e.Status(first).(Progress); progress.Phase != "idle" {
		t.Fatalf("scan phase while scraping = %q", progress.Phase)
	}

	transcoding.Store(false)
	eventually(t, func() bool { return scraping(e, first) == nil && scraping(e, second) == nil })
	var scraped int
	if err = d.Read.QueryRow("SELECT count(*) FROM items WHERE overview='Scraped'").Scan(&scraped); err != nil || scraped != 3 {
		t.Fatalf("items scraped in the background = %d %v, want 3", scraped, err)
	}
	if n := asked(t, m, "t.meta"); n != 3 {
		t.Fatalf("the plugin was asked %d times, want 3", n)
	}
}

// 刮削被叫停时，问到一半的条目不留下任何记录：之后的刮削照样会问它。
func TestStoppedScrapeLeavesTheInterruptedItemUnasked(t *testing.T) {
	arrived, release := make(chan struct{}, 8), make(chan struct{})
	var once sync.Once
	open := func() { once.Do(func() { close(release) }) }
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		arrived <- struct{}{}
		select {
		case <-release:
		case <-r.Context().Done():
		}
	}))
	defer upstream.Close()
	defer open()

	e, d, root, id := scanTest(t, "movie")
	ctx := context.Background()
	m := withPlugins(t, e, d)
	put(t, filepath.Join(root, "Bare.Film.2001.mkv"), "bare")
	installPlugin(t, m, map[string]string{
		"plugin.json": `{"id":"t.slow","name":"Slow","version":"1.0.0","apiVersion":1,"provides":["metadata"],"permissions":{"network":["config:server"]},"config":[{"key":"server","type":"text","label":"S"}]}`,
		"main.js": `module.exports = { metadata: { lookup(req) {
			cs.http.fetch(cs.config.get('server') + '/wait', { timeoutMs: 20000 })
			return { overview: 'Late answer' }
		} } }`,
	}, map[string]any{"server": upstream.URL})
	if _, err := e.Scan(ctx, id, false); err != nil {
		t.Fatal(err)
	}
	finished := make(chan error, 1)
	go func() { finished <- e.Enrich(ctx, id, false) }()
	select {
	case <-arrived:
	case <-time.After(10 * time.Second):
		t.Fatal("the plugin never asked its server")
	}
	if state := scraping(e, id); state == nil || state.State != "running" || state.Completed != 0 || state.Total != 1 {
		t.Fatalf("scrape in the middle of an item = %+v", state)
	}
	if err := e.stopEnrich(ctx, id); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-finished:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("a stopped scrape returned %v", err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("the scrape did not stop")
	}
	if state := scraping(e, id); state != nil {
		t.Fatalf("a stopped scrape is still shown: %+v", state)
	}
	var overview string
	if err := d.Read.QueryRow("SELECT coalesce(overview,'') FROM items WHERE type='movie'").Scan(&overview); err != nil || overview != "" {
		t.Fatalf("an interrupted answer was saved: %q %v", overview, err)
	}
	if n := lookups(t, d); n != 0 {
		t.Fatalf("an interrupted item was recorded as asked: %d", n)
	}
	open()
	if err := e.Enrich(ctx, id, false); err != nil {
		t.Fatal(err)
	}
	if err := d.Read.QueryRow("SELECT coalesce(overview,'') FROM items WHERE type='movie'").Scan(&overview); err != nil || overview != "Late answer" {
		t.Fatalf("the interrupted item was not asked again: %q %v", overview, err)
	}
}

// 分类的文件夹或读取方式被修改时（Cancel），排着队的刮削一并丢掉，恢复之前不再接受新的。
func TestCancelDropsQueuedScrapeUntilTheLibraryResumes(t *testing.T) {
	e, d, root, id := scanTest(t, "movie")
	ctx := context.Background()
	m := withPlugins(t, e, d)
	put(t, filepath.Join(root, "Bare.Film.2001.mkv"), "bare")
	answering(t, m, "t.meta", `{ overview: 'Scraped' }`)
	if _, err := e.Scan(ctx, id, false); err != nil {
		t.Fatal(err)
	}
	if state := scraping(e, id); state == nil || state.State != "queued" {
		t.Fatalf("scrape after a scan = %+v, want queued", state)
	}
	if err := e.Cancel(ctx, id); err != nil {
		t.Fatal(err)
	}
	e.PluginsChanged(ctx, []string{plugin.MetadataX})
	e.enrichMu.Lock()
	waiting := len(e.enrichJobs)
	e.enrichMu.Unlock()
	if state := scraping(e, id); state != nil || waiting != 0 {
		t.Fatalf("a cancelled library kept its scrape: %+v, %d queued", state, waiting)
	}
	if err := e.Reconfigure(ctx, id); err != nil {
		t.Fatal(err)
	}
	e.PluginsChanged(ctx, []string{plugin.MetadataX})
	if state := scraping(e, id); state == nil || state.State != "queued" {
		t.Fatalf("scrape after the library resumed = %+v, want queued", state)
	}
}

// 重新读取全部信息会清掉选用插件缓存着的查询结果（cs.cache），否则重新刮削拿到的还是旧答案；
// 插件自己长期保存的内容（cs.storage）和没被选用的插件的缓存不动。
func TestFullRescanClearsTheCachesOfTheChosenScrapers(t *testing.T) {
	e, d, root, id := scanTest(t, "movie")
	ctx := context.Background()
	m := withPlugins(t, e, d)
	put(t, filepath.Join(root, "Bare.Film.2001.mkv"), "bare")
	for _, pluginID := range []string{"t.cached", "t.unused"} {
		installPlugin(t, m, map[string]string{
			"plugin.json": `{"id":"` + pluginID + `","name":"` + pluginID + `","version":"1.0.0","apiVersion":1,"provides":["metadata"]}`,
			"main.js": `module.exports = { metadata: { lookup(req) {
				const hit = cs.cache.get('answer')
				if (hit) return hit
				const round = (cs.storage.get('rounds') || 0) + 1
				cs.storage.set('rounds', round)
				const answer = { overview: 'Answer ' + round }
				cs.cache.set('answer', answer, 3600)
				return answer
			} } }`,
		}, nil)
	}
	overview := func() string {
		t.Helper()
		var text string
		if err := d.Read.QueryRow("SELECT coalesce(overview,'') FROM items WHERE type='movie'").Scan(&text); err != nil {
			t.Fatal(err)
		}
		return text
	}
	stored := func(pluginID string) string {
		t.Helper()
		rows, err := d.Read.Query("SELECT key FROM plugin_storage WHERE plugin_id=? ORDER BY key", pluginID)
		if err != nil {
			t.Fatal(err)
		}
		defer rows.Close()
		keys := []string{}
		for rows.Next() {
			var key string
			if err = rows.Scan(&key); err != nil {
				t.Fatal(err)
			}
			keys = append(keys, key)
		}
		return strings.Join(keys, " ")
	}
	if _, err := e.Scan(ctx, id, false); err != nil {
		t.Fatal(err)
	}
	if err := e.Enrich(ctx, id, false); err != nil {
		t.Fatal(err)
	}
	if got := overview(); got != "Answer 1" {
		t.Fatalf("first answer = %q", got)
	}
	if got := stored("t.cached") + " | " + stored("t.unused"); got != "c:answer s:rounds | c:answer s:rounds" {
		t.Fatalf("plugin storage before the rescan = %q", got)
	}

	choose(t, d, id, "t.cached")
	if _, err := e.Scan(ctx, id, true); err != nil {
		t.Fatal(err)
	}
	if got := stored("t.cached") + " | " + stored("t.unused"); got != "s:rounds | c:answer s:rounds" {
		t.Fatalf("plugin storage after the rescan = %q", got)
	}
	if err := e.Enrich(ctx, id, true); err != nil {
		t.Fatal(err)
	}
	if got := overview(); got != "Answer 2" {
		t.Fatalf("answer after a full rescan = %q, want a fresh one", got)
	}
}

// 重新读取全部信息时某个文件夹暂时连不上：它里面的条目没有被重新读取，
// 插件此前为它们刮到的资料、图片和询问记录原样留着，等文件夹回来之后再说。
func TestFullRescanKeepsScrapedDataOfUnavailableFolders(t *testing.T) {
	png, _ := base64.StdEncoding.DecodeString(tinyPNG)
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "image/png")
		_, _ = w.Write(png)
	}))
	defer upstream.Close()
	e, d, root, id := scanTest(t, "movie")
	ctx := context.Background()
	m := withPlugins(t, e, d)
	away := t.TempDir()
	if _, err := d.Write.Exec("INSERT INTO library_folders(library_id,path) VALUES(?,?)", id, away); err != nil {
		t.Fatal(err)
	}
	put(t, filepath.Join(root, "Here.2001.mkv"), "here")
	put(t, filepath.Join(away, "Away.2002.mkv"), "away")
	invalidated := []string{}
	e.options.InvalidateImages = func(_ context.Context, sources []string) error {
		invalidated = append(invalidated, sources...)
		return nil
	}
	installPlugin(t, m, map[string]string{
		"plugin.json": `{"id":"t.art","name":"Art","version":"1.0.0","apiVersion":1,"provides":["metadata"],"permissions":{"network":["config:server"]},"config":[{"key":"server","type":"text","label":"S"}]}`,
		"main.js": `let calls = 0
		module.exports = { metadata: { lookup(req) { calls++; return { overview: 'Scraped ' + req.title, images: { poster: cs.config.get('server') + '/poster.png' } } } }, rpc: { calls() { return calls } } }`,
	}, map[string]any{"server": upstream.URL})
	type row struct {
		overview, poster string
		stored           bool
		lookups          int
	}
	read := func(name string) row {
		t.Helper()
		var r row
		if err := d.Read.QueryRow("SELECT coalesce(overview,''),coalesce(poster,''),plugin_meta IS NOT NULL,(SELECT count(*) FROM plugin_lookups l WHERE l.item_id=items.id) FROM items WHERE path LIKE ?", "%"+name).Scan(&r.overview, &r.poster, &r.stored, &r.lookups); err != nil {
			t.Fatal(err)
		}
		return r
	}
	if _, err := e.Scan(ctx, id, false); err != nil {
		t.Fatal(err)
	}
	if err := e.Enrich(ctx, id, false); err != nil {
		t.Fatal(err)
	}
	here, kept := read("Here.2001.mkv"), read("Away.2002.mkv")
	if here.overview != "Scraped Here" || !exists(here.poster) || kept.overview != "Scraped Away" || !exists(kept.poster) || !kept.stored || kept.lookups != 1 {
		t.Fatalf("first scrape: here=%+v away=%+v", here, kept)
	}

	offline := away + "-offline"
	if err := os.Rename(away, offline); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Rename(offline, away) })
	report, err := e.Scan(ctx, id, true)
	if err != nil {
		t.Fatal(err)
	}
	unavailable := false
	for _, warning := range report.Warnings {
		unavailable = unavailable || warning.Code == "folder_unavailable"
	}
	if !unavailable {
		t.Fatalf("the offline folder was not reported: %+v", report.Warnings)
	}
	// 读到的那一部清空了：资料、图片、询问记录和由图片生成的缩略图缓存。
	if cleared := read("Here.2001.mkv"); cleared.overview != "" || cleared.poster != "" || cleared.stored || cleared.lookups != 0 || exists(here.poster) {
		t.Fatalf("the rescanned item kept scraped data: %+v", cleared)
	}
	if len(invalidated) != 1 || invalidated[0] != here.poster {
		t.Fatalf("derived images invalidated for %v, want only %s", invalidated, here.poster)
	}
	// 没读到的那一部原样留着。
	if after := read("Away.2002.mkv"); after != kept || !exists(kept.poster) {
		t.Fatalf("the offline item lost scraped data: %+v, want %+v", after, kept)
	}
	// 随后的重新刮削只问读到的那一部。
	calls := asked(t, m, "t.art")
	if err = e.Enrich(ctx, id, true); err != nil {
		t.Fatal(err)
	}
	if again := read("Here.2001.mkv"); again.overview != "Scraped Here" || !exists(again.poster) {
		t.Fatalf("the rescanned item was not scraped again: %+v", again)
	}
	if n := asked(t, m, "t.art") - calls; n != 1 {
		t.Fatalf("the plugin was asked %d more times, want 1", n)
	}
	if after := read("Away.2002.mkv"); after != kept {
		t.Fatalf("the offline item changed during the rescrape: %+v, want %+v", after, kept)
	}
}
