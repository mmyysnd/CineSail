package scanner

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/base64"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/mmyysnd/CineSail/internal/db"
	"github.com/mmyysnd/CineSail/internal/plugin"
)

// 1x1 的 PNG。
const tinyPNG = "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNkYPhfDwAChwGA60e6kgAAAABJRU5ErkJggg=="

func pluginZip(t *testing.T, files map[string]string) []byte {
	t.Helper()
	var buf bytes.Buffer
	w := zip.NewWriter(&buf)
	for name, body := range files {
		f, _ := w.Create(name)
		_, _ = f.Write([]byte(body))
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func installPlugin(t *testing.T, m *plugin.Manager, files map[string]string, config map[string]any) string {
	t.Helper()
	ctx := context.Background()
	info, err := m.Install(ctx, pluginZip(t, files), false)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = m.SetEnabled(ctx, info.ID, true); err != nil {
		t.Fatal(err)
	}
	if config != nil {
		if result, err := m.SaveConfig(ctx, info.ID, config); err != nil || !result.OK {
			t.Fatalf("config: %v %+v", err, result)
		}
	}
	for _, p := range m.List() {
		if p.ID == info.ID && p.Status != plugin.StatusRunning {
			t.Fatalf("plugin %s is %s: %+v", p.ID, p.Status, p.Detail)
		}
	}
	return info.ID
}

func withPlugins(t *testing.T, e *Engine, d *db.DB) *plugin.Manager {
	t.Helper()
	m, err := plugin.Open(context.Background(), plugin.Options{Database: d, Version: "0.1.0"})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(m.Close)
	e.options.Plugins = m
	return m
}

func TestPluginsFillGapsWithoutTouchingMediaFolders(t *testing.T) {
	png, _ := base64.StdEncoding.DecodeString(tinyPNG)
	asked := map[string]int{}
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked[r.URL.Path]++
		switch {
		case strings.HasSuffix(r.URL.Path, ".png"):
			w.Header().Set("Content-Type", "image/png")
			_, _ = w.Write(png)
		case strings.HasSuffix(r.URL.Path, ".html"):
			_, _ = w.Write([]byte("<html>not an image</html>"))
		default:
			http.NotFound(w, r)
		}
	}))
	defer upstream.Close()

	e, d, root, id := scanTest(t, "movie")
	ctx := context.Background()
	m := withPlugins(t, e, d)
	put(t, filepath.Join(root, "Bare.Film.2001.mkv"), "bare")
	put(t, filepath.Join(root, "Known (1999)", "Known (1999).mkv"), "known")
	put(t, filepath.Join(root, "Known (1999)", "movie.nfo"), `<movie><title>Known Local</title><plot>Local plot</plot><genre>Drama</genre></movie>`)
	put(t, filepath.Join(root, "Known (1999)", "poster.jpg"), "local poster")
	put(t, filepath.Join(root, "Broken.2005.mkv"), "broken")

	network := `"permissions":{"network":["config:server"]},"config":[{"key":"server","type":"text","label":"S"}]`
	// 排在前面：对 Broken 抛错，对其余条目只给一部分资料。
	installPlugin(t, m, map[string]string{
		"plugin.json": `{"id":"t.first","name":"First","version":"1.0.0","apiVersion":1,"provides":["metadata"],` + network + `}`,
		"main.js": `module.exports = { metadata: { lookup(req) {
			if (req.title.indexOf('Broken') === 0) throw new Error('boom')
			if (req.title === 'Known Local') return { title: 'Should Not Win', overview: 'Should not win', tagline: 'First tagline', genres: ['Wrong'], externalIds: { tmdb: '9' } }
			return { title: 'Bare Film Proper', year: 2002, overview: 'First overview', externalIds: { tmdb: '42' }, people: [{ name: 'Ann Actor', kind: 'actor', role: 'Lead', image: cs.config.get('server') + '/ann.png' }] }
		} } }`,
	}, map[string]any{"server": upstream.URL})
	// 排在后面：只能补前一个没给的。
	installPlugin(t, m, map[string]string{
		"plugin.json": `{"id":"t.second","name":"Second","version":"1.0.0","apiVersion":1,"provides":["metadata","artwork"],` + network + `}`,
		"main.js": `module.exports = {
			metadata: { lookup(req) { return { overview: 'Second overview', tagline: 'Second tagline', genres: ['Sci-Fi', 'Drama'], rating: 7.5, runtimeMinutes: 100, images: { backdrop: cs.config.get('server') + '/back.png' } } } },
			artwork: { lookup(req) { const s = cs.config.get('server'); return { poster: [{ url: 'https://not-allowed.example/p.png' }, { url: s + '/bad.html' }, { url: s + '/' + req.need.join('-') + '.png' }], backdrop: [{ url: s + '/unused.png' }] } } }
		}`,
	}, map[string]any{"server": upstream.URL})

	before := snapshot(t, root)
	if _, err := e.Scan(ctx, id, false); err != nil {
		t.Fatal(err)
	}
	if err := e.Enrich(ctx, id, false); err != nil {
		t.Fatal(err)
	}
	if after := snapshot(t, root); !reflect.DeepEqual(before, after) {
		t.Fatal("the plugin step changed the media folder")
	}
	type row struct {
		title, overview, tagline, source, poster, backdrop, ids string
		year                                                    int
		rating                                                  float64
	}
	read := func(path string) row {
		t.Helper()
		var r row
		err := d.Read.QueryRow("SELECT title,coalesce(overview,''),coalesce(tagline,''),meta_source,coalesce(poster,''),coalesce(backdrop,''),coalesce(external_ids,''),coalesce(year,0),coalesce(rating,0) FROM items WHERE path LIKE ?", "%"+path).Scan(&r.title, &r.overview, &r.tagline, &r.source, &r.poster, &r.backdrop, &r.ids, &r.year, &r.rating)
		if err != nil {
			t.Fatal(err)
		}
		return r
	}
	genres := func(title string) string {
		rows, _ := d.Read.Query("SELECT g.name FROM item_genres ig JOIN genres g ON g.id=ig.genre_id JOIN items i ON i.id=ig.item_id WHERE i.title=? ORDER BY ig.position", title)
		defer rows.Close()
		names := []string{}
		for rows.Next() {
			var name string
			_ = rows.Scan(&name)
			names = append(names, name)
		}
		return strings.Join(names, ",")
	}
	// knownTagline 是 Known 这一部期望的短评：平时已有简介的条目不再询问元数据插件，所以为空；
	// 重新读取全部信息之后，全部条目都重新询问，本地没写的短评由排在前面的插件补上。
	check := func(stage, knownTagline string) {
		t.Helper()
		bare := read("Bare.Film.2001.mkv")
		data := filepath.Join(d.DataDir, "metadata")
		if bare.title != "Bare Film Proper" || bare.year != 2002 || bare.overview != "First overview" || bare.tagline != "Second tagline" || bare.source != "plugin:t.first" || bare.rating != 7.5 || !strings.Contains(bare.ids, `"tmdb":"42"`) {
			t.Fatalf("%s: bare item not filled in order: %+v", stage, bare)
		}
		if !inside(data, bare.poster) || !inside(data, bare.backdrop) || !exists(bare.poster) || !exists(bare.backdrop) {
			t.Fatalf("%s: plugin images must live in the data directory: %+v", stage, bare)
		}
		if g := genres("Bare Film Proper"); g != "Sci-Fi,Drama" {
			t.Fatalf("%s: genres %q", stage, g)
		}
		var role, image string
		if err := d.Read.QueryRow("SELECT coalesce(c.role,''),coalesce(p.image,'') FROM credits c JOIN people p ON p.id=c.person_id JOIN items i ON i.id=c.item_id WHERE i.title='Bare Film Proper' AND p.name='Ann Actor'").Scan(&role, &image); err != nil || role != "Lead" || !inside(data, image) {
			t.Fatalf("%s: credits: %q %q %v", stage, role, image, err)
		}
		// NFO 与本地图片永远优先：已有简介的条目不再询问元数据插件，缺的背景图由海报插件补上。
		known := read("Known (1999)")
		if known.title != "Known Local" || known.overview != "Local plot" || known.tagline != knownTagline || known.source != "nfo" || !strings.HasSuffix(known.poster, "poster.jpg") || !inside(data, known.backdrop) || !exists(known.backdrop) {
			t.Fatalf("%s: local metadata was overridden: %+v", stage, known)
		}
		if g := genres("Known Local"); g != "Drama" {
			t.Fatalf("%s: local genres replaced: %q", stage, g)
		}
		// 第一个插件对它抛错：第二个照常补上，扫描不受影响。
		broken := read("Broken.2005.mkv")
		if broken.overview != "Second overview" || broken.title != "Broken" || broken.poster == "" {
			t.Fatalf("%s: a failing plugin blocked the others: %+v", stage, broken)
		}
	}
	check("first pass", "")
	if asked["/poster.png"] == 0 || asked["/unused.png"] != 1 {
		t.Fatalf("artwork must only fetch what is missing, first usable candidate per kind: %v", asked)
	}

	// 再跑一遍不重复询问（已经问到过）。
	requests := len(asked) + asked["/poster.png"]
	if err := e.Enrich(ctx, id, false); err != nil {
		t.Fatal(err)
	}
	if len(asked)+asked["/poster.png"] != requests {
		t.Fatalf("items were asked again: %v", asked)
	}
	// 文件改动引起的普通重扫会重写条目：插件补过的资料要原样留着。
	put(t, filepath.Join(root, "Known (1999)", "movie.nfo"), `<movie><title>Known Local</title><plot>Local plot</plot><genre>Drama</genre><year>1999</year></movie>`)
	if _, err := e.Scan(ctx, id, false); err != nil {
		t.Fatal(err)
	}
	check("after incremental rescan", "")

	// 重新读取全部信息：插件此前刮到的资料、下载的图片和询问记录先清掉，条目回到只有本地内容的样子……
	scraped, backdrop := read("Bare.Film.2001.mkv"), read("Known (1999)").backdrop
	before = snapshot(t, root)
	if _, err := e.Scan(ctx, id, true); err != nil {
		t.Fatal(err)
	}
	if bare := read("Bare.Film.2001.mkv"); bare.title != "Bare Film" || bare.year != 2001 || bare.source != "filename" || bare.overview != "" || bare.tagline != "" || bare.poster != "" || bare.backdrop != "" || bare.rating != 0 || strings.Contains(bare.ids, "tmdb") {
		t.Fatalf("a full rescan kept what plugins had scraped: %+v", bare)
	}
	if known := read("Known (1999)"); known.title != "Known Local" || known.overview != "Local plot" || known.source != "nfo" || !strings.HasSuffix(known.poster, "poster.jpg") || known.backdrop != "" {
		t.Fatalf("a full rescan must leave exactly the local metadata: %+v", known)
	}
	for _, path := range []string{scraped.poster, scraped.backdrop, backdrop} {
		if exists(path) {
			t.Fatalf("a full rescan left a downloaded plugin image behind: %s", path)
		}
	}
	var stored, lookups, credits int
	if err := d.Read.QueryRow("SELECT (SELECT count(*) FROM items WHERE plugin_meta IS NOT NULL),(SELECT count(*) FROM plugin_lookups),(SELECT count(*) FROM credits)").Scan(&stored, &lookups, &credits); err != nil || stored != 0 || lookups != 0 || credits != 0 {
		t.Fatalf("a full rescan left plugin records behind: meta=%d lookups=%d credits=%d %v", stored, lookups, credits, err)
	}
	// ……再对全部条目重新询问、重新下载，覆盖旧结果。媒体文件夹始终不动。
	posters, backdrops, portraits := asked["/poster.png"], asked["/back.png"], asked["/ann.png"]
	if err := e.Enrich(ctx, id, true); err != nil {
		t.Fatal(err)
	}
	check("after full rescan", "First tagline")
	if asked["/poster.png"] <= posters || asked["/back.png"] <= backdrops || asked["/ann.png"] <= portraits {
		t.Fatalf("images were not fetched again after a full rescan: %v", asked)
	}
	if after := snapshot(t, root); !reflect.DeepEqual(before, after) {
		t.Fatal("a full rescan with plugins changed the media folder")
	}
}

func TestAnalyzerPluginOverridesFilenameGuessButNotNFO(t *testing.T) {
	e, d, root, id := scanTest(t, "series")
	ctx := context.Background()
	m := withPlugins(t, e, d)
	put(t, filepath.Join(root, "[Group] Odd Show", "[Group] Odd Show - 05 [1080p].mkv"), "a")
	put(t, filepath.Join(root, "[Group] Odd Show", "[Group] Odd Show - 06 [1080p].mkv"), "b")
	put(t, filepath.Join(root, "[Group] Odd Show", "[Group] Odd Show - 06 [1080p].nfo"), `<episodedetails><title>From NFO</title><season>3</season><episode>9</episode></episodedetails>`)
	put(t, filepath.Join(root, "Plain", "Plain S01E01.mkv"), "c")
	installPlugin(t, m, map[string]string{
		"plugin.json": `{"id":"t.analyzer","name":"A","version":"1.0.0","apiVersion":1,"provides":["analyzer"]}`,
		"main.js": `let calls = 0
		module.exports = { analyzer: { identify(req) {
			calls++
			if (req.fileName.indexOf('Plain') === 0) throw new Error('boom')
			if (req.libraryKind !== 'series' || req.folderName !== '[Group] Odd Show') return null
			return { title: 'Odd Show', year: 2020, season: 2, episode: req.guess.episode + 100, externalIds: { tvdb: '77' } }
		} }, rpc: { calls() { return calls } } }`,
	}, nil)
	if _, err := e.Scan(ctx, id, false); err != nil {
		t.Fatal(err)
	}
	var title, ids string
	var year int
	if err := d.Read.QueryRow("SELECT title,coalesce(year,0),coalesce(external_ids,'') FROM items WHERE type='series' AND path LIKE '%Odd Show'").Scan(&title, &year, &ids); err != nil || title != "Odd Show" || year != 2020 || !strings.Contains(ids, "77") {
		t.Fatalf("series not rewritten by the analyzer: %q %d %s %v", title, year, ids, err)
	}
	var season, episode int
	if err := d.Read.QueryRow("SELECT season_number,episode_number FROM items WHERE type='episode' AND path LIKE '%- 05 [1080p].mkv'").Scan(&season, &episode); err != nil || season != 2 || episode != 105 {
		t.Fatalf("episode numbers: %d %d %v", season, episode, err)
	}
	// NFO 的内容始终优先于插件的结果。
	if err := d.Read.QueryRow("SELECT season_number,episode_number FROM items WHERE type='episode' AND path LIKE '%- 06 [1080p].mkv'").Scan(&season, &episode); err != nil || season != 3 || episode != 9 {
		t.Fatalf("NFO lost to the plugin: %d %d %v", season, episode, err)
	}
	// 插件对它抛错的文件按内置规则照常入库。
	if err := d.Read.QueryRow("SELECT season_number,episode_number FROM items WHERE type='episode' AND path LIKE '%Plain S01E01.mkv'").Scan(&season, &episode); err != nil || season != 1 || episode != 1 {
		t.Fatalf("a failing analyzer broke recognition: %d %d %v", season, episode, err)
	}
	// 没有变化的文件不再询问。
	first, _ := m.RPC(ctx, "t.analyzer", "calls", nil, plugin.Caller{})
	if _, err := e.Scan(ctx, id, false); err != nil {
		t.Fatal(err)
	}
	second, _ := m.RPC(ctx, "t.analyzer", "calls", nil, plugin.Caller{})
	if string(first) != string(second) || string(first) == "0" {
		t.Fatalf("unchanged files were analyzed again: %s -> %s", first, second)
	}
}

func TestSeriesAnalyzerKeepsTitleWhenLaterEpisodeFails(t *testing.T) {
	e, d, root, id := scanTest(t, "series")
	ctx := context.Background()
	m := withPlugins(t, e, d)
	put(t, filepath.Join(root, "[Group] Raw Show", "Ep01.mkv"), "ep1")
	put(t, filepath.Join(root, "[Group] Raw Show", "Ep02.mkv"), "ep2")
	installPlugin(t, m, map[string]string{
		"plugin.json": `{"id":"t.partial","name":"Partial","version":"1.0.0","apiVersion":1,"provides":["analyzer"]}`,
		"main.js": `module.exports = { analyzer: { identify(req) {
			if (req.fileName === 'Ep01.mkv') return { title: 'Refined Show', year: 2021, season: 1, episode: 1 }
			return null
		} } }`,
	}, nil)
	if _, err := e.Scan(ctx, id, false); err != nil {
		t.Fatal(err)
	}
	var title string
	var year int
	if err := d.Read.QueryRow("SELECT title,coalesce(year,0) FROM items WHERE type='series'").Scan(&title, &year); err != nil {
		t.Fatal(err)
	}
	if title != "Refined Show" || year != 2021 {
		t.Fatalf("series title=%q year=%d, want Refined Show (2021)", title, year)
	}
}

// 管理员常常先启用插件、后填设置：改了设置之后，之前"没找到"的答案不再作数，要重新问。
func TestPluginIsAskedAgainAfterItsSettingsChange(t *testing.T) {
	png, _ := base64.StdEncoding.DecodeString(tinyPNG)
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "image/png")
		_, _ = w.Write(png)
	}))
	defer upstream.Close()
	e, d, root, id := scanTest(t, "movie")
	ctx := context.Background()
	m := withPlugins(t, e, d)
	put(t, filepath.Join(root, "Bare.Film.2001.mkv"), "bare")
	pluginID := installPlugin(t, m, map[string]string{
		"plugin.json": `{"id":"t.late","name":"Late","version":"1.0.0","apiVersion":1,"provides":["metadata","artwork"],"permissions":{"network":["config:server"]},"config":[{"key":"server","type":"text","label":"S"}]}`,
		"main.js": `module.exports = {
			metadata: { lookup(req) { return { overview: 'An overview' } } },
			artwork: { lookup(req) { const s = cs.config.get('server'); return s ? { poster: [{ url: s + '/p.png' }] } : null } }
		}`,
	}, nil)
	if _, err := e.Scan(ctx, id, false); err != nil {
		t.Fatal(err)
	}
	poster := func() string {
		t.Helper()
		var overview, poster string
		if err := d.Read.QueryRow("SELECT coalesce(overview,''),coalesce(poster,'') FROM items WHERE type='movie'").Scan(&overview, &poster); err != nil || overview != "An overview" {
			t.Fatalf("overview = %q %v", overview, err)
		}
		return poster
	}
	if err := e.Enrich(ctx, id, false); err != nil {
		t.Fatal(err)
	}
	if got := poster(); got != "" {
		t.Fatalf("poster without an image server = %q", got)
	}
	if result, err := m.SaveConfig(ctx, pluginID, map[string]any{"server": upstream.URL}); err != nil || !result.OK {
		t.Fatalf("save = %+v %v", result, err)
	}
	if err := e.Enrich(ctx, id, false); err != nil {
		t.Fatal(err)
	}
	if got := poster(); !strings.Contains(got, "plugin-poster") {
		t.Fatalf("poster after the settings changed = %q", got)
	}
}
