package api

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/mmyysnd/CineSail/internal/auth"
	"github.com/mmyysnd/CineSail/internal/httpx"
	"github.com/mmyysnd/CineSail/internal/library"
)

// 夹具里的媒体路径都带这个记号：普通用户拿到的任何响应里都不该出现它。
const mediaMarker = "media-root-marker"

const browseStreams = `[{"index":0,"type":"video","codec":"hevc","width":3840,"height":2160,"default":true},` +
	`{"index":1,"type":"audio","codec":"eac3","channels":6,"language":"zh","title":"国语","default":true},` +
	`{"index":2,"type":"audio","codec":"aac","channels":2,"language":"en","default":false},` +
	`{"index":3,"type":"subtitle","codec":"subrip","language":"zh-Hans","default":true,"text":true},` +
	`{"index":4,"type":"subtitle","codec":"hdmv_pgs_subtitle","language":"en","default":false}]`

// browseFixture 建好四个分类：电影（1）、剧集（2）、只有管理员能看的电影（3）、普通视频（4），
// 并注册一个只被允许分类 1、2、4 的普通用户。
func browseFixture(t *testing.T) (*Server, http.Handler, *http.Cookie, *http.Cookie) {
	t.Helper()
	s, h := fixture(t)
	admin := setupAccount(t, h)
	ctx := context.Background()
	p := func(name string) string { return "/" + mediaMarker + "/" + name }
	// 每条语句单独执行：一次执行多条语句时，各条语句的参数都从头取。
	exec := func(query string, args ...any) {
		t.Helper()
		if _, err := s.Database.Write.ExecContext(ctx, query, args...); err != nil {
			t.Fatal(err)
		}
	}
	exec(`INSERT INTO libraries(id,name,kind,position,created_at) VALUES(1,'电影','movie',0,0),(2,'剧集','series',1,0),(3,'私藏','movie',2,0),(4,'录像','video',3,0)`)
	exec(`INSERT INTO items(id,library_id,type,path,title,sort_title,original_title,year,rating,overview,runtime_ms,poster,backdrop,thumb,art_version,is_uhd,added_at,updated_at,missing_since) VALUES
(101,1,'movie',?,'Alpha','alpha','Alpha Original',2020,8.5,'Alpha overview',7200000,?,?,NULL,3,1,1000,0,NULL),
(102,1,'movie',?,'Bravo','bravo',NULL,2019,7.0,NULL,NULL,NULL,NULL,NULL,0,0,2000,0,NULL),
(103,1,'movie',?,'Charlie','charlie',NULL,2021,9.1,'Charlie overview',NULL,NULL,?,NULL,1,0,3000,0,NULL),
(104,1,'movie',?,'Delta','delta',NULL,NULL,NULL,NULL,NULL,NULL,NULL,NULL,0,0,4000,0,NULL),
(105,1,'movie',?,'Echo','echo',NULL,2018,6.5,NULL,NULL,NULL,NULL,NULL,0,0,5000,0,NULL),
(108,1,'movie',?,'Gone','gone',NULL,2022,9.9,NULL,NULL,NULL,?,NULL,0,0,9999,0,1),
(301,3,'movie',?,'Secret','secret',NULL,2023,9.8,'Secret overview',NULL,NULL,?,NULL,0,0,8000,0,NULL),
(401,4,'video',?,'Clip','clip',NULL,NULL,NULL,NULL,60000,NULL,NULL,?,2,0,7000,0,NULL)`,
		p("Alpha (2020)"), p("Alpha (2020)/poster.jpg"), p("Alpha (2020)/fanart.jpg"), p("Bravo.mkv"), p("Charlie (2021)"), p("Charlie (2021)/fanart.jpg"),
		p("Delta.mkv"), p("Echo.mkv"), p("Gone.mkv"), p("Gone-fanart.jpg"), p("private/Secret (2023)"), p("private/Secret (2023)/fanart.jpg"), p("clips/旅行/Clip.strm"), p("clips/旅行/Clip-thumb.jpg"))
	exec(`INSERT INTO items(id,library_id,parent_id,series_id,type,path,title,sort_title,year,rating,overview,backdrop,art_version,season_number,episode_number,child_count,season_count,runtime_ms,added_at,updated_at) VALUES
(201,2,NULL,NULL,'series',?,'Show','show',2017,8.0,'Show overview',?,5,NULL,NULL,3,2,NULL,6000,0),
(202,2,201,201,'season',?,'Season 1','season 1',NULL,NULL,NULL,NULL,0,1,NULL,2,0,NULL,6000,0),
(203,2,201,201,'season',?,'Season 2','season 2',NULL,NULL,NULL,NULL,0,2,NULL,1,0,NULL,6000,0),
(204,2,202,201,'episode',?,'Pilot','pilot',NULL,NULL,'Pilot overview',NULL,0,1,1,0,0,1500000,5000,0),
(205,2,202,201,'episode',?,'Second','second',NULL,NULL,NULL,NULL,0,1,2,0,0,1500000,5500,0),
(206,2,203,201,'episode',?,'Return','return',NULL,NULL,NULL,NULL,0,2,1,0,0,1500000,6000,0)`,
		p("Show"), p("Show/fanart.jpg"), p("Show/Season 1"), p("Show/Season 2"), p("Show/Season 1/S01E01.mkv"), p("Show/Season 1/S01E02.mkv"), p("Show/Season 2/S02E01.mkv"))
	exec(`INSERT INTO genres(id,name) VALUES(1,'剧情'),(2,'科幻'),(3,'喜剧'),(4,'旅行')`)
	exec(`INSERT INTO item_genres(item_id,genre_id,position) VALUES(101,2,0),(101,1,1),(102,1,0),(103,2,0),(105,3,0),(301,1,0),(401,4,0)`)
	exec(`INSERT INTO people(id,name) VALUES(1,'Lead Actor'),(2,'Second Actor'),(3,'The Director')`)
	exec(`INSERT INTO credits(item_id,person_id,kind,role,position) VALUES(101,1,'actor','Hero',0),(101,2,'actor',NULL,1),(101,3,'director',NULL,0),(301,1,'actor','Villain',0)`)
	exec(`INSERT INTO media_files(id,item_id,path,size,mtime,fingerprint,version_label,is_default,container,duration_ms,bitrate,width,height,video_codec,bit_depth,fps,hdr,audio_codec,audio_channels,streams,probed_at,added_at) VALUES
(1001,101,?,9000000000,0,'a','4K HDR',1,'mkv',7200000,20000000,3840,2160,'hevc',10,24,'hdr10','eac3',6,?,1,0),
(1002,101,?,3000000000,0,'b','1080p',0,'mp4',7200000,6000000,1920,1080,'h264',8,24,'','aac',2,NULL,1,0),
(1003,204,?,500,0,'c','720p',1,'mkv',1500000,2000000,1280,720,'h264',8,25,'','aac',2,NULL,1,0)`,
		p("Alpha (2020)/Alpha.2160p.mkv"), browseStreams, p("Alpha (2020)/Alpha.1080p.mp4"), p("Show/Season 1/S01E01.mkv"))
	exec(`INSERT INTO media_files(id,item_id,path,size,mtime,fingerprint,is_strm,target,target_kind,version_label,is_default,added_at) VALUES
(1004,401,?,40,0,'d',1,?,'hls','',1,0)`, p("clips/旅行/Clip.strm"), "https://example.invalid/"+mediaMarker+"/clip.m3u8")
	exec(`INSERT INTO subtitles(id,media_file_id,path,format,language,title,is_default) VALUES(9,1001,?,'ass','en','English',0)`, p("Alpha (2020)/Alpha.2160p.en.ass"))
	policy := auth.DefaultPolicy()
	policy.Libraries = json.RawMessage(`[1,2,4]`)
	if err := s.Settings.Set(ctx, "guest.policy", policy); err != nil {
		t.Fatal(err)
	}
	if err := s.Settings.Set(ctx, "access.registration", true); err != nil {
		t.Fatal(err)
	}
	return s, h, admin, registerAccount(t, h, "reader")
}

func registerAccount(t *testing.T, h http.Handler, name string) *http.Cookie {
	t.Helper()
	rec := request(h, "POST", "/api/auth/register", fmt.Sprintf(`{"username":%q,"displayName":%q,"password":"%s-password"}`, name, name, name))
	if rec.Code != 200 {
		t.Fatalf("register %s: %d %s", name, rec.Code, rec.Body.String())
	}
	for _, cookie := range rec.Result().Cookies() {
		if cookie.Name == "cs_session" {
			return cookie
		}
	}
	t.Fatal("registered account has no session")
	return nil
}

// fetch 请求一个应当成功的接口并解码；普通用户的响应里不允许出现媒体路径。
func fetch[T any](t *testing.T, h http.Handler, path string, cookies ...*http.Cookie) T {
	t.Helper()
	rec := request(h, "GET", path, "", cookies...)
	if rec.Code != 200 {
		t.Fatalf("GET %s = %d %s", path, rec.Code, rec.Body.String())
	}
	var value T
	if err := json.Unmarshal(rec.Body.Bytes(), &value); err != nil {
		t.Fatalf("GET %s: %v", path, err)
	}
	return value
}

func cardIDs(cards []library.Card) []int64 {
	ids := make([]int64, len(cards))
	for i, c := range cards {
		ids[i] = c.ID
	}
	return ids
}

func sameIDs(a []int64, b ...int64) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

type itemList struct {
	Items []library.Card `json:"items"`
}

// 用户只被允许部分分类时，其余分类的条目在所有接口里都表现为不存在。
func TestBrowseHidesInvisibleLibrariesEverywhere(t *testing.T) {
	s, h, admin, reader := browseFixture(t)
	for _, tc := range []struct{ method, path, body string }{
		{"GET", "/api/libraries/3", ""}, {"GET", "/api/libraries/3/items", ""},
		{"GET", "/api/items/301", ""}, {"GET", "/api/items/301/related", ""}, {"GET", "/api/items/301/episodes", ""},
		{"GET", "/api/items/301/source-status", ""},
		{"PUT", "/api/me/favorites/301", ""}, {"DELETE", "/api/me/favorites/301", ""}, {"PUT", "/api/me/played/301", `{"played":true}`},
		{"POST", "/api/search/hit", `{"itemId":301}`}, {"DELETE", "/api/me/history/301", ""},
		{"POST", "/api/search/hit", `{"itemId":108}`}, {"POST", "/api/search/hit", `{"itemId":999999}`}, {"POST", "/api/search/hit", `{"itemId":0}`},
		// 文件已经不在的条目、不存在的 id、写法不对的 id 同样是 404。
		{"GET", "/api/items/108", ""}, {"GET", "/api/items/999999", ""}, {"GET", "/api/items/abc", ""}, {"GET", "/api/libraries/0", ""},
		{"PUT", "/api/me/favorites/108", ""},
	} {
		rec := request(h, tc.method, tc.path, tc.body, reader)
		if rec.Code != 404 || !strings.Contains(rec.Body.String(), `"not_found"`) {
			t.Errorf("reader %s %s = %d %s, want 404 not_found", tc.method, tc.path, rec.Code, rec.Body.String())
		}
	}
	// 普通用户在不可见分类的条目上留有收藏、观看记录和搜索点击时（比如分类后来被收回），这些接口同样不能把它带出来。
	if _, err := s.Database.Write.ExecContext(context.Background(), `INSERT INTO user_data(user_id,item_id,favorite,favorited_at,position_ms,duration_ms,last_played_at)
		SELECT id,301,1,99,1000,2000,99 FROM users WHERE username='reader'`); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Database.Write.ExecContext(context.Background(), "INSERT INTO search_hits(item_id,hits,hit_at) VALUES(301,99,?),(108,99,?)", time.Now().Unix(), time.Now().Unix()); err != nil {
		t.Fatal(err)
	}
	// 普通用户能看到的每一个接口：没有不可见分类的内容，也没有任何文件路径。
	for _, path := range []string{"/api/home", "/api/libraries/1", "/api/libraries/1/items?limit=200", "/api/libraries/2/items", "/api/libraries/4/items",
		"/api/items/101", "/api/items/101/related", "/api/items/201", "/api/items/201/episodes?season=1", "/api/items/204", "/api/items/401", "/api/bootstrap",
		// 搜索：片名、演员名、错别字、能命中多个条目的单个字母，各种类别与排序。
		"/api/search/suggest?q=secret", "/api/search/suggest?q=sec", "/api/search/suggest?q=sceret", "/api/search/suggest?q=gone", "/api/search/suggest?q=lead", "/api/search/suggest?q=e",
		"/api/search?q=secret", "/api/search?q=e", "/api/search?q=e&type=movie&sort=rating", "/api/search?q=e&sort=year", "/api/search?q=e&sort=name", "/api/search?q=lead&type=person", "/api/search?q=actor",
		"/api/search/trending", "/api/me/favorites", "/api/me/history"} {
		rec := request(h, "GET", path, "", reader)
		body := rec.Body.String()
		if rec.Code != 200 {
			t.Fatalf("reader GET %s = %d %s", path, rec.Code, body)
		}
		if strings.Contains(body, "Secret") || strings.Contains(body, `"id":301`) || strings.Contains(body, "Gone") || strings.Contains(body, "私藏") {
			t.Errorf("reader GET %s exposes a hidden item: %s", path, body)
		}
		if strings.Contains(body, mediaMarker) {
			t.Errorf("reader GET %s exposes a media path: %s", path, body)
		}
	}
	// 相关推荐按类型重合：管理员能看到私藏分类里的那一部，普通用户看不到。
	if ids := cardIDs(fetch[itemList](t, h, "/api/items/101/related", reader).Items); !sameIDs(ids, 103, 102) {
		t.Errorf("reader related = %v", ids)
	}
	if ids := cardIDs(fetch[itemList](t, h, "/api/items/101/related", admin).Items); !sameIDs(ids, 301, 103, 102) {
		t.Errorf("admin related = %v", ids)
	}
	// 管理员可以看到全部分类，并且只有管理员拿得到文件位置。
	for _, path := range []string{"/api/libraries/3", "/api/libraries/3/items", "/api/items/301"} {
		if rec := request(h, "GET", path, "", admin); rec.Code != 200 {
			t.Errorf("admin GET %s = %d", path, rec.Code)
		}
	}
	if d := fetch[library.Detail](t, h, "/api/items/101", admin); !strings.Contains(d.Path, mediaMarker) {
		t.Errorf("admin detail path = %q", d.Path)
	}
	if rec := request(h, "GET", "/api/items/108", "", admin); rec.Code != 404 {
		t.Errorf("admin sees a missing item: %d", rec.Code)
	}
}

// 访客关闭时，未登录访问任何"浏览"级别接口都是 401；访客开启时可以浏览，但没有个人数据接口。
func TestBrowseLevelsAndGuests(t *testing.T) {
	s, h, _, _ := browseFixture(t)
	ctx := context.Background()
	fill := strings.NewReplacer("{id}", "101", "{itemId}", "101", "{kind}", "poster")
	browse, user := 0, 0
	for _, route := range s.Router().Routes() {
		method, pattern, ok := strings.Cut(route.Pattern, " ")
		if !ok || route.Access != httpx.Browse && route.Access != httpx.User {
			continue
		}
		rec := request(h, method, fill.Replace(pattern), `{"played":true}`)
		if rec.Code != 401 || !strings.Contains(rec.Body.String(), `"unauthorized"`) {
			t.Errorf("guest off: %s = %d %s, want 401", route.Pattern, rec.Code, rec.Body.String())
		}
		if route.Access == httpx.Browse {
			browse++
		} else {
			user++
		}
	}
	if browse < 6 || user < 3 {
		t.Fatalf("checked %d browse and %d user routes", browse, user)
	}
	if err := s.Settings.Set(ctx, "access.guest", true); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{"/api/home", "/api/libraries/1", "/api/libraries/1/items", "/api/items/101", "/api/items/201/episodes", "/api/items/101/related"} {
		rec := request(h, "GET", path, "")
		if rec.Code != 200 {
			t.Errorf("guest on: GET %s = %d", path, rec.Code)
		}
		// 访客没有个人数据，响应里不带 user。
		if strings.Contains(rec.Body.String(), `"user"`) || strings.Contains(rec.Body.String(), mediaMarker) {
			t.Errorf("guest GET %s carries user data or a path: %s", path, rec.Body.String())
		}
	}
	if rec := request(h, "GET", "/api/items/301", ""); rec.Code != 404 {
		t.Errorf("guest sees a hidden item: %d", rec.Code)
	}
	for _, tc := range []struct{ method, path string }{{"PUT", "/api/me/favorites/101"}, {"DELETE", "/api/me/favorites/101"}, {"PUT", "/api/me/played/101"}} {
		if rec := request(h, tc.method, tc.path, `{"played":true}`); rec.Code != 401 {
			t.Errorf("guest %s %s = %d, want 401", tc.method, tc.path, rec.Code)
		}
	}
	// 访客只被允许普通视频分类时：首页只有那一行，没有"最近添加"和"片库高分"。
	policy := auth.DefaultPolicy()
	policy.Libraries = json.RawMessage(`[4]`)
	if err := s.Settings.Set(ctx, "guest.policy", policy); err != nil {
		t.Fatal(err)
	}
	home := fetch[library.Home](t, h, "/api/home")
	if len(home.Hero) != 0 || len(home.Rows) != 1 || home.Rows[0].Key != "library:4" || home.Rows[0].Style != "wide" {
		t.Errorf("guest home = %+v", home)
	}
	if rec := request(h, "GET", "/api/items/101", ""); rec.Code != 404 {
		t.Errorf("guest outside its libraries = %d", rec.Code)
	}
}

func TestHomeRows(t *testing.T) {
	_, h, admin, reader := browseFixture(t)
	home := fetch[library.Home](t, h, "/api/home", admin)
	keys := []string{}
	rows := map[string]library.HomeRow{}
	for _, row := range home.Rows {
		keys = append(keys, row.Key+"/"+row.Kind+"/"+row.Style)
		rows[row.Key] = row
	}
	if want := "recent/recent/poster library:1/library/poster library:2/library/poster library:3/library/poster top/top/ranked library:4/library/wide"; strings.Join(keys, " ") != want {
		t.Fatalf("rows = %v", keys)
	}
	// 最近添加：电影与剧集按入库时间倒序，不含普通视频与文件已不在的条目。
	if ids := cardIDs(rows["recent"].Items); !sameIDs(ids, 301, 201, 105, 104, 103, 102, 101) {
		t.Errorf("recent = %v", ids)
	}
	if ids := cardIDs(rows["top"].Items); !sameIDs(ids, 301, 103, 101, 201, 102, 105) {
		t.Errorf("top = %v", ids)
	}
	if row := rows["library:2"]; row.Library == nil || row.Library.Name != "剧集" || !sameIDs(cardIDs(row.Items), 201) {
		t.Errorf("series row = %+v", row)
	}
	// 大图只取有背景图的条目：最近入库的与评分最高的交替。
	hero := []int64{}
	for _, item := range home.Hero {
		hero = append(hero, item.ID)
		if item.Art.Backdrop == "" || item.Overview == "" {
			t.Errorf("hero item %d has no backdrop or overview", item.ID)
		}
	}
	if !sameIDs(hero, 301, 201, 103, 101) {
		t.Errorf("hero = %v", hero)
	}
	series := rows["library:2"].Items[0]
	if series.SeasonCount != 2 || series.EpisodeCount != 3 || series.Art.Backdrop != "/api/images/items/201/backdrop?v=5" || len(series.Badges) != 1 || series.Badges[0] != "hd" {
		t.Errorf("series card = %+v", series)
	}
	movie := rows["library:1"].Items[4]
	if movie.ID != 101 || movie.Year != 2020 || movie.Rating != 8.5 || movie.Art.Poster != "/api/images/items/101/poster?v=3" || strings.Join(movie.Genres, ",") != "科幻,剧情" || strings.Join(movie.Badges, ",") != "hdr10,4k,5.1" {
		t.Errorf("movie card = %+v", movie)
	}
	if clip := rows["library:4"].Items[0]; clip.Art.Thumb != "/api/images/items/401/thumb?v=2" || clip.Type != "video" || len(clip.Badges) != 0 {
		t.Errorf("video card = %+v", clip)
	}
	// 普通用户正好有 5 个带评分的条目：仍有"片库高分"，但没有私藏分类那一行。
	readerHome := fetch[library.Home](t, h, "/api/home", reader)
	keys = keys[:0]
	for _, row := range readerHome.Rows {
		keys = append(keys, row.Key)
	}
	if strings.Join(keys, " ") != "recent library:1 library:2 top library:4" {
		t.Errorf("reader rows = %v", keys)
	}
}

func TestLibraryInfoAndItems(t *testing.T) {
	_, h, _, reader := browseFixture(t)
	info := fetch[library.Info](t, h, "/api/libraries/1", reader)
	genres := []string{}
	for _, g := range info.Genres {
		genres = append(genres, fmt.Sprintf("%s:%d", g.Name, g.Count))
	}
	if info.Name != "电影" || info.Kind != "movie" || info.Total != 5 || !info.HasUhd || strings.Join(genres, " ") != "剧情:2 科幻:2 喜剧:1" {
		t.Errorf("library info = %+v", info)
	}
	if series := fetch[library.Info](t, h, "/api/libraries/2", reader); series.Total != 1 || series.HasUhd || len(series.Genres) != 0 {
		t.Errorf("series library info = %+v", series)
	}
	if video := fetch[library.Info](t, h, "/api/libraries/4", reader); video.Total != 1 || len(video.Genres) != 1 || video.Genres[0].Name != "旅行" {
		t.Errorf("video library info = %+v", video)
	}
	for _, tc := range []struct {
		query string
		total int
		ids   []int64
	}{
		{"", 5, []int64{105, 104, 103, 102, 101}},
		{"?sort=added&order=asc", 5, []int64{101, 102, 103, 104, 105}},
		{"?sort=year", 5, []int64{103, 101, 102, 105, 104}},
		{"?sort=year&order=asc", 5, []int64{105, 102, 101, 103, 104}},
		{"?sort=rating", 5, []int64{103, 101, 102, 105, 104}},
		{"?sort=name", 5, []int64{101, 102, 103, 104, 105}},
		{"?sort=name&order=desc", 5, []int64{105, 104, 103, 102, 101}},
		{"?genre=%E7%A7%91%E5%B9%BB", 2, []int64{103, 101}},
		{"?genre=%E7%A7%91%E5%B9%BB&uhd=1", 1, []int64{101}},
		{"?uhd=1", 1, []int64{101}},
		{"?uhd=0&genre=none", 0, []int64{}},
		{"?limit=2&offset=2", 5, []int64{103, 102}},
		{"?limit=500&offset=4", 5, []int64{101}},
		{"?offset=50", 5, []int64{}},
	} {
		page := fetch[library.Page](t, h, "/api/libraries/1/items"+tc.query, reader)
		if page.Total != tc.total || !sameIDs(cardIDs(page.Items), tc.ids...) {
			t.Errorf("items%s = total %d %v, want %d %v", tc.query, page.Total, cardIDs(page.Items), tc.total, tc.ids)
		}
	}
	// 剧集分类只列出剧集本身，不列出季与分集。
	if page := fetch[library.Page](t, h, "/api/libraries/2/items", reader); page.Total != 1 || !sameIDs(cardIDs(page.Items), 201) {
		t.Errorf("series items = %+v", page)
	}
	for _, query := range []string{"?sort=size", "?order=up", "?limit=0", "?limit=x", "?offset=-1", "?uhd=yes", "?genre=" + strings.Repeat("a", 101)} {
		if rec := request(h, "GET", "/api/libraries/1/items"+query, "", reader); rec.Code != 400 || !strings.Contains(rec.Body.String(), `"bad_request"`) {
			t.Errorf("items%s = %d %s, want 400", query, rec.Code, rec.Body.String())
		}
	}
}

func TestItemDetailEpisodesAndVersions(t *testing.T) {
	s, h, admin, reader := browseFixture(t)
	rec := request(h, "GET", "/api/items/101", "", reader)
	if strings.Contains(rec.Body.String(), `"path"`) {
		t.Errorf("reader detail carries a path field: %s", rec.Body.String())
	}
	d := fetch[library.Detail](t, h, "/api/items/101", reader)
	if d.Title != "Alpha" || d.OriginalTitle != "Alpha Original" || d.Overview != "Alpha overview" || d.RuntimeMs != 7200000 || strings.Join(d.Genres, ",") != "科幻,剧情" {
		t.Errorf("detail = %+v", d)
	}
	if len(d.Cast) != 2 || d.Cast[0].Name != "Lead Actor" || d.Cast[0].Role != "Hero" || d.Cast[1].Role != "" || len(d.Directors) != 1 || d.Directors[0].Name != "The Director" {
		t.Errorf("credits = %+v %+v", d.Cast, d.Directors)
	}
	if len(d.Versions) != 2 {
		t.Fatalf("versions = %+v", d.Versions)
	}
	main, alt := d.Versions[0], d.Versions[1]
	if main.ID != 1001 || main.Label != "4K HDR" || !main.IsDefault || main.Remote || !main.Probed || main.Container != "mkv" || main.SizeBytes != 9000000000 || main.Bitrate != 20000000 ||
		main.Video == nil || main.Video.Codec != "hevc" || main.Video.Width != 3840 || main.Video.HDR != "hdr10" || main.Video.BitDepth != 10 {
		t.Errorf("default version = %+v %+v", main, main.Video)
	}
	if len(main.Audio) != 2 || main.Audio[0].Codec != "eac3" || main.Audio[0].Channels != 6 || main.Audio[0].Language != "zh" || !main.Audio[0].IsDefault || main.Audio[1].IsDefault {
		t.Errorf("audio = %+v", main.Audio)
	}
	if len(main.Subtitles) != 3 || main.Subtitles[0].Ref != "e:3" || !main.Subtitles[0].Text || main.Subtitles[0].External || main.Subtitles[1].Format != "hdmv_pgs_subtitle" || main.Subtitles[1].Text ||
		main.Subtitles[2].Ref != "x:9" || !main.Subtitles[2].External || main.Subtitles[2].Format != "ass" || main.Subtitles[2].Language != "en" {
		t.Errorf("subtitles = %+v", main.Subtitles)
	}
	if alt.ID != 1002 || alt.IsDefault || alt.Label != "1080p" || len(alt.Audio) != 0 || len(alt.Subtitles) != 0 {
		t.Errorf("second version = %+v", alt)
	}
	if d.LastVersionID != 0 || d.LastSubtitle != "" {
		t.Errorf("fresh detail choice = %d %q", d.LastVersionID, d.LastSubtitle)
	}
	// 登录用户上次选过的版本与字幕会随详情返回；字幕或版本已不存在时忽略无效部分。
	if _, err := s.Database.Write.ExecContext(context.Background(),
		`INSERT INTO user_data(user_id,item_id,media_file_id,subtitle_ref) SELECT id,101,1001,'x:9' FROM users WHERE username='reader'`); err != nil {
		t.Fatal(err)
	}
	if chosen := fetch[library.Detail](t, h, "/api/items/101", reader); chosen.LastVersionID != 1001 || chosen.LastSubtitle != "x:9" {
		t.Errorf("remembered choice = %d %q", chosen.LastVersionID, chosen.LastSubtitle)
	}
	if _, err := s.Database.Write.ExecContext(context.Background(),
		`UPDATE user_data SET subtitle_ref='off' WHERE item_id=101 AND user_id=(SELECT id FROM users WHERE username='reader')`); err != nil {
		t.Fatal(err)
	}
	if off := fetch[library.Detail](t, h, "/api/items/101", reader); off.LastVersionID != 1001 || off.LastSubtitle != "off" {
		t.Errorf("remembered off = %d %q", off.LastVersionID, off.LastSubtitle)
	}
	if _, err := s.Database.Write.ExecContext(context.Background(),
		`UPDATE user_data SET media_file_id=1002,subtitle_ref='x:999' WHERE item_id=101 AND user_id=(SELECT id FROM users WHERE username='reader')`); err != nil {
		t.Fatal(err)
	}
	if stale := fetch[library.Detail](t, h, "/api/items/101", reader); stale.LastVersionID != 1002 || stale.LastSubtitle != "" {
		t.Errorf("stale subtitle = %d %q", stale.LastVersionID, stale.LastSubtitle)
	}
	if _, err := s.Database.Write.ExecContext(context.Background(),
		`DELETE FROM user_data WHERE item_id=101 AND user_id=(SELECT id FROM users WHERE username='reader')`); err != nil {
		t.Fatal(err)
	}
	// 指向网络地址的 .strm：没有大小，首次播放前没有技术信息。
	if clip := fetch[library.Detail](t, h, "/api/items/401", reader); len(clip.Versions) != 1 || !clip.Versions[0].Remote || clip.Versions[0].Probed || clip.Versions[0].SizeBytes != 0 || clip.Versions[0].Video != nil {
		t.Errorf("remote version = %+v", clip.Versions)
	}
	show := fetch[library.Detail](t, h, "/api/items/201", reader)
	if show.Type != "series" || len(show.Versions) != 0 || len(show.Seasons) != 2 || show.Seasons[0].Number != 1 || show.Seasons[0].EpisodeCount != 2 || show.Seasons[1].Number != 2 {
		t.Errorf("series detail = %+v", show)
	}
	type episodeList struct {
		Items []library.Episode `json:"items"`
	}
	for _, query := range []string{"?season=1", ""} {
		eps := fetch[episodeList](t, h, "/api/items/201/episodes"+query, reader).Items
		if len(eps) != 2 || eps[0].ID != 204 || eps[0].Episode != 1 || eps[0].Title != "Pilot" || eps[0].RuntimeMs != 1500000 || eps[1].ID != 205 || eps[0].Art.Thumb != "/api/images/items/204/thumb?v=s5" || eps[0].User == nil {
			t.Errorf("episodes%s = %+v", query, eps)
		}
	}
	if eps := fetch[episodeList](t, h, "/api/items/201/episodes?season=2", reader).Items; len(eps) != 1 || eps[0].ID != 206 || eps[0].Season != 2 {
		t.Errorf("season 2 = %+v", eps)
	}
	if eps := fetch[episodeList](t, h, "/api/items/201/episodes?season=9", reader).Items; eps == nil || len(eps) != 0 {
		t.Errorf("unknown season = %+v", eps)
	}
	for _, path := range []string{"/api/items/101/episodes", "/api/items/204/episodes"} {
		if rec = request(h, "GET", path, "", reader); rec.Code != 404 {
			t.Errorf("GET %s = %d, want 404", path, rec.Code)
		}
	}
	if rec = request(h, "GET", "/api/items/201/episodes?season=x", "", reader); rec.Code != 400 {
		t.Errorf("bad season = %d", rec.Code)
	}
	// 季与分集也可以查询，series 指回所属剧集；它们没有相关推荐。
	ep := fetch[library.Detail](t, h, "/api/items/204", admin)
	if ep.Type != "episode" || ep.Series == nil || ep.Series.ID != 201 || ep.Series.Title != "Show" || ep.Series.Season != 1 || ep.Series.Episode != 1 || len(ep.Versions) != 1 || ep.Art.Backdrop != "/api/images/items/201/backdrop?v=5" {
		t.Errorf("episode detail = %+v %+v", ep, ep.Series)
	}
	if season := fetch[library.Detail](t, h, "/api/items/203", reader); season.Type != "season" || season.Series == nil || season.Series.Season != 2 || season.EpisodeCount != 1 {
		t.Errorf("season detail = %+v", season)
	}
	if related := fetch[itemList](t, h, "/api/items/204/related", reader).Items; related == nil || len(related) != 0 {
		t.Errorf("episode related = %+v", related)
	}
}

func TestVersionOrderIgnoresProbeAndExplicitFlagExposed(t *testing.T) {
	s, h, _, reader := browseFixture(t)
	ctx := context.Background()
	// 插入一部未打标签的多版本电影，刻意把第 3 个文件标成 4K 高码率且 is_default=1，
	// 再插入一部单文件打了明确标签的电影与一部单文件未打标签的电影。
	if _, err := s.Database.Write.ExecContext(ctx, `
		INSERT INTO items(id,library_id,type,path,title,sort_title,added_at,updated_at) VALUES
			(501,1,'movie','/media/晨钟暮鼓','晨钟暮鼓','晨钟暮鼓',100,0),
			(502,1,'movie','/media/单文件标','单文件标','单文件标',100,0),
			(503,1,'movie','/media/单文件无标','单文件无标','单文件无标',100,0);
		INSERT INTO media_files(id,item_id,path,size,mtime,fingerprint,version_label,version_explicit,is_default,width,height,bitrate,probed_at,added_at) VALUES
			(5001,501,'/media/晨钟暮鼓/晨钟暮鼓10.mp4',100,0,'a10','晨钟暮鼓10',0,0,1280,720,2000000,1,0),
			(5002,501,'/media/晨钟暮鼓/晨钟暮鼓3.mp4',100,0,'a3','晨钟暮鼓3',0,1,3840,2160,40000000,1,0),
			(5003,501,'/media/晨钟暮鼓/晨钟暮鼓1.mp4',100,0,'a1','晨钟暮鼓1',0,0,0,0,0,NULL,0),
			(5004,501,'/media/晨钟暮鼓/晨钟暮鼓2.mp4',100,0,'a2','晨钟暮鼓2',0,0,1920,1080,8000000,1,0),
			(5005,502,'/media/单文件标/单文件标 - [1080p].mp4',100,0,'b1','1080p',1,1,1920,1080,8000000,1,0),
			(5006,503,'/media/单文件无标/单文件无标.mp4',100,0,'c1','单文件无标',0,1,1920,1080,8000000,1,0);
	`); err != nil {
		t.Fatal(err)
	}
	bell := fetch[library.Detail](t, h, "/api/items/501", reader)
	if len(bell.Versions) != 4 {
		t.Fatalf("versions = %+v", bell.Versions)
	}
	gotOrder := []string{bell.Versions[0].Label, bell.Versions[1].Label, bell.Versions[2].Label, bell.Versions[3].Label}
	wantOrder := []string{"晨钟暮鼓1", "晨钟暮鼓2", "晨钟暮鼓3", "晨钟暮鼓10"}
	if strings.Join(gotOrder, ",") != strings.Join(wantOrder, ",") {
		t.Fatalf("detail version order = %v, want %v", gotOrder, wantOrder)
	}
	// 默认标记保留在 晨钟暮鼓3 上，但不改变列表顺序。
	if !bell.Versions[2].IsDefault || bell.Versions[0].IsDefault {
		t.Fatalf("unexpected default flags: %+v", bell.Versions)
	}

	// 播放器读取同一条目的文件顺序与详情页完全一致。
	viewer, err := s.catalog.Viewer(ctx, 1, true, auth.DefaultPolicy())
	if err != nil {
		t.Fatal(err)
	}
	playItem, err := s.catalog.PlayItem(ctx, viewer, 501)
	if err != nil {
		t.Fatal(err)
	}
	playOrder := []string{playItem.Files[0].Label, playItem.Files[1].Label, playItem.Files[2].Label, playItem.Files[3].Label}
	if strings.Join(playOrder, ",") != strings.Join(wantOrder, ",") {
		t.Fatalf("player version order = %v, want %v", playOrder, wantOrder)
	}

	// 单文件明确标签 vs 未打标签的 explicitLabel 字段。
	labeled := fetch[library.Detail](t, h, "/api/items/502", reader)
	if len(labeled.Versions) != 1 || !labeled.Versions[0].ExplicitLabel || labeled.Versions[0].Label != "1080p" {
		t.Fatalf("labeled single version = %+v", labeled.Versions)
	}
	plain := fetch[library.Detail](t, h, "/api/items/503", reader)
	if len(plain.Versions) != 1 || plain.Versions[0].ExplicitLabel || plain.Versions[0].Label != "单文件无标" {
		t.Fatalf("plain single version = %+v", plain.Versions)
	}
}

func TestFavoritesAndPlayedBelongToOneUser(t *testing.T) {
	s, h, admin, reader := browseFixture(t)
	ctx := context.Background()
	state := func(path string, cookie *http.Cookie) library.UserState {
		t.Helper()
		d := fetch[library.Detail](t, h, path, cookie)
		if d.User == nil {
			t.Fatalf("%s has no user state", path)
		}
		return *d.User
	}
	must := func(method, path, body string, status int, cookie *http.Cookie) {
		t.Helper()
		if rec := request(h, method, path, body, cookie); rec.Code != status {
			t.Fatalf("%s %s = %d %s, want %d", method, path, rec.Code, rec.Body.String(), status)
		}
	}
	must("PUT", "/api/me/favorites/101", "", 204, reader)
	if !state("/api/items/101", reader).Favorite {
		t.Fatal("favorite was not saved")
	}
	// 用户之间互不可见。
	if state("/api/items/101", admin).Favorite {
		t.Fatal("another user's favorite is visible")
	}
	// 重复收藏保持最初的收藏时间；取消后可以再收藏。
	if _, err := s.Database.Write.ExecContext(ctx, "UPDATE user_data SET favorited_at=42 WHERE item_id=101"); err != nil {
		t.Fatal(err)
	}
	must("PUT", "/api/me/favorites/101", "", 204, reader)
	var at int64
	if err := s.Database.Read.QueryRowContext(ctx, "SELECT favorited_at FROM user_data WHERE item_id=101 AND favorite=1").Scan(&at); err != nil || at != 42 {
		t.Fatalf("favorited_at = %d %v", at, err)
	}
	home := fetch[library.Home](t, h, "/api/home", reader)
	for _, item := range home.Hero {
		if item.User == nil || item.User.Favorite != (item.ID == 101) {
			t.Errorf("hero item %d user state = %+v", item.ID, item.User)
		}
	}
	must("DELETE", "/api/me/favorites/101", "", 204, reader)
	must("DELETE", "/api/me/favorites/101", "", 204, reader)
	if state("/api/items/101", reader).Favorite {
		t.Fatal("favorite was not removed")
	}
	must("PUT", "/api/me/favorites/201", "", 204, reader)
	must("PUT", "/api/me/favorites/401", "", 204, reader)
	// 收藏只记在电影、剧集、普通视频上。
	must("PUT", "/api/me/favorites/204", "", 400, reader)
	must("PUT", "/api/me/favorites/202", "", 400, reader)

	// 已看：对剧集操作时作用于其下全部分集，剧集的状态由分集得出。
	if _, err := s.Database.Write.ExecContext(ctx, "INSERT INTO user_data(user_id,item_id,position_ms,duration_ms,last_played_at) SELECT id,204,600000,1500000,77 FROM users WHERE username='reader'"); err != nil {
		t.Fatal(err)
	}
	must("PUT", "/api/me/played/201", `{"played":true}`, 204, reader)
	var played, position, history int
	if err := s.Database.Read.QueryRowContext(ctx, "SELECT count(*),coalesce(sum(position_ms),0),coalesce(sum(last_played_at IS NOT NULL),0) FROM user_data u JOIN users ON users.id=u.user_id WHERE users.username='reader' AND u.played=1 AND u.item_id IN (204,205,206)").Scan(&played, &position, &history); err != nil || played != 3 || position != 0 || history != 1 {
		t.Fatalf("played episodes=%d position=%d history=%d %v", played, position, history, err)
	}
	if show := state("/api/items/201", reader); !show.Played || !show.Favorite {
		t.Errorf("series state = %+v", show)
	}
	if state("/api/items/201", admin).Played {
		t.Error("another user's played state is visible")
	}
	must("PUT", "/api/me/played/205", `{"played":false}`, 204, reader)
	if state("/api/items/201", reader).Played {
		t.Error("series still played after one episode was unmarked")
	}
	if state("/api/items/202", reader).Played || !state("/api/items/203", reader).Played {
		t.Error("season state does not follow its episodes")
	}
	must("PUT", "/api/me/played/202", `{"played":true}`, 204, reader)
	if !state("/api/items/201", reader).Played {
		t.Error("marking the season did not complete the series")
	}
	must("PUT", "/api/me/played/101", `{"played":true}`, 204, reader)
	must("PUT", "/api/me/played/101", `{"played":false}`, 204, reader)
	if state("/api/items/101", reader).Played {
		t.Error("movie still played")
	}
	for _, body := range []string{``, `{}`, `{"played":"yes"}`, `{"played":true,"extra":1}`} {
		must("PUT", "/api/me/played/101", body, 400, reader)
	}
	// 改变状态的请求必须带 CSRF 请求头。
	raw := httptest.NewRequest("PUT", "/api/me/favorites/102", nil)
	raw.AddCookie(reader)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, raw)
	if rec.Code != 403 || !strings.Contains(rec.Body.String(), `"csrf"`) {
		t.Errorf("favorite without the CSRF header = %d %s", rec.Code, rec.Body.String())
	}
}

// 一万个条目的片库里，首页与分类列表接口的服务端耗时不超过 100 毫秒。
func TestBrowseStaysFastWithTenThousandItems(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping the 10,000 item timing check in short mode")
	}
	s, h := fixture(t)
	admin := setupAccount(t, h)
	seedTenThousand(t, s)
	timed(t, h, admin, 100*time.Millisecond,
		"/api/home",
		"/api/libraries/1",
		"/api/libraries/1/items",
		"/api/libraries/1/items?sort=rating&offset=3000",
		"/api/libraries/1/items?sort=year&genre=%E5%89%A7%E6%83%85&uhd=1",
		"/api/libraries/1/items?sort=name&offset=5940",
		"/api/libraries/2/items?sort=rating",
		"/api/items/3000",
		"/api/items/3000/related",
	)
}

// seedTenThousand 在临时数据库里直接写入一万一千个条目：6000 部电影、200 部剧集共 4000 集、400 个普通视频，
// 带类型、简介、媒体文件记录，以及 3000 位演员（每部电影 3 位、每部剧集 2 位）。
func seedTenThousand(t *testing.T, s *Server) {
	t.Helper()
	ctx := context.Background()
	tx, err := s.Database.Write.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	exec := func(query string, args ...any) {
		t.Helper()
		if _, err := tx.ExecContext(ctx, query, args...); err != nil {
			t.Fatal(err)
		}
	}
	exec(`INSERT INTO libraries(id,name,kind,position,created_at) VALUES(1,'Movies','movie',0,0),(2,'Series','series',1,0),(3,'Videos','video',2,0)`)
	genres := []string{"剧情", "喜剧", "动作", "科幻", "悬疑", "爱情", "动画", "纪录", "犯罪", "奇幻", "冒险", "家庭"}
	for i, name := range genres {
		exec("INSERT INTO genres(id,name) VALUES(?,?)", i+1, name)
	}
	const people = 3000
	for i := 1; i <= people; i++ {
		exec("INSERT INTO people(id,name) VALUES(?,?)", i, fmt.Sprintf("演员 %04d 号", i))
	}
	cast := func(item int64, seed, count int) {
		for k := 0; k < count; k++ {
			exec("INSERT OR IGNORE INTO credits(item_id,person_id,kind,position) VALUES(?,?,'actor',?)", item, (seed*7+k*131)%people+1, k)
		}
	}
	overview := strings.Repeat("一段足够长的剧情简介，用来让每一行的体积接近真实片库。", 6)
	next := int64(1)
	file := func(item int64, width, height int) {
		exec(`INSERT INTO media_files(item_id,path,size,mtime,fingerprint,version_label,is_default,container,duration_ms,bitrate,width,height,video_codec,hdr,audio_codec,audio_channels,probed_at,added_at) VALUES(?,?,1,0,'f','1080p',1,'mkv',6000000,8000000,?,?,'h264','','aac',6,1,0)`,
			item, fmt.Sprintf("/m/%d.mkv", item), width, height)
	}
	for i := 0; i < 6000; i++ {
		id := next
		next++
		exec(`INSERT INTO items(id,library_id,type,path,title,sort_title,year,rating,overview,runtime_ms,poster,backdrop,art_version,is_uhd,added_at,updated_at) VALUES(?,1,'movie',?,?,?,?,?,?,6000000,?,?,1,?,?,0)`,
			id, fmt.Sprintf("/m/%d", id), fmt.Sprintf("电影 %04d", i), fmt.Sprintf("电影 %04d", (i*7919)%6000), 1960+i%65, float64(i%90)/10+1, overview, "/p.jpg", "/b.jpg", i%10 == 0, 1_000_000+(i*7919)%6000)
		exec("INSERT INTO item_genres(item_id,genre_id,position) VALUES(?,?,0),(?,?,1)", id, i%12+1, id, (i+5)%12+1)
		cast(id, i, 3)
		if i%10 == 0 {
			file(id, 3840, 2160)
		} else {
			file(id, 1920, 1080)
		}
	}
	for i := 0; i < 200; i++ {
		series := next
		next++
		exec(`INSERT INTO items(id,library_id,type,path,title,sort_title,year,rating,overview,backdrop,art_version,child_count,season_count,added_at,updated_at) VALUES(?,2,'series',?,?,?,?,?,?,?,1,20,2,?,0)`,
			series, fmt.Sprintf("/s/%d", series), fmt.Sprintf("剧集 %03d", i), fmt.Sprintf("剧集 %03d", i), 2000+i%25, float64(i%80)/10+2, overview, "/b.jpg", 2_000_000+i)
		exec("INSERT INTO item_genres(item_id,genre_id,position) VALUES(?,?,0)", series, i%12+1)
		cast(series, i+11, 2)
		for n := 1; n <= 2; n++ {
			season := next
			next++
			exec(`INSERT INTO items(id,library_id,parent_id,series_id,type,path,title,sort_title,season_number,child_count,added_at,updated_at) VALUES(?,2,?,?,'season',?,?,?,?,10,0,0)`,
				season, series, series, fmt.Sprintf("/s/%d/%d", series, n), "Season", "season", n)
			for e := 1; e <= 10; e++ {
				episode := next
				next++
				exec(`INSERT INTO items(id,library_id,parent_id,series_id,type,path,title,sort_title,season_number,episode_number,overview,runtime_ms,added_at,updated_at) VALUES(?,2,?,?,'episode',?,?,?,?,?,?,2400000,0,0)`,
					episode, season, series, fmt.Sprintf("/s/%d/%d/%d", series, n, e), "Episode", "episode", n, e, overview)
				file(episode, 1920, 1080)
			}
		}
	}
	for i := 0; i < 400; i++ {
		id := next
		next++
		exec(`INSERT INTO items(id,library_id,type,path,title,sort_title,runtime_ms,thumb,art_version,added_at,updated_at) VALUES(?,3,'video',?,?,?,600000,?,1,?,0)`,
			id, fmt.Sprintf("/v/%d", id), fmt.Sprintf("视频 %03d", i), fmt.Sprintf("视频 %03d", i), "/t.jpg", 3_000_000+i)
		file(id, 1920, 1080)
	}
	if err = tx.Commit(); err != nil {
		t.Fatal(err)
	}
	var total int
	if err = s.Database.Read.QueryRowContext(ctx, "SELECT count(*) FROM items").Scan(&total); err != nil || total < 10000 {
		t.Fatalf("seeded %d items %v", total, err)
	}
}

// timed 对每个地址请求 7 次取中位数，超过 limit 即失败，并把耗时打在测试日志里。
func timed(t *testing.T, h http.Handler, cookie *http.Cookie, limit time.Duration, paths ...string) {
	t.Helper()
	for _, path := range paths {
		samples := []time.Duration{}
		for i := 0; i < 7; i++ {
			start := time.Now()
			rec := request(h, "GET", path, "", cookie)
			samples = append(samples, time.Since(start))
			if rec.Code != 200 {
				t.Fatalf("GET %s = %d %s", path, rec.Code, rec.Body.String())
			}
		}
		sort.Slice(samples, func(a, b int) bool { return samples[a] < samples[b] })
		median := samples[len(samples)/2]
		t.Logf("%-70s median %v (min %v, max %v)", path, median.Round(time.Microsecond*100), samples[0].Round(time.Microsecond*100), samples[len(samples)-1].Round(time.Microsecond*100))
		if median > limit {
			t.Errorf("GET %s took %v, over the %v target", path, median, limit)
		}
	}
}
