package api

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/mmyysnd/CineSail/internal/library"
)

func itemIDs(items []library.SearchItem) []int64 {
	ids := make([]int64, len(items))
	for i, item := range items {
		ids[i] = item.ID
	}
	return ids
}

func personNames(people []library.SearchPerson) string {
	parts := make([]string, len(people))
	for i, p := range people {
		parts[i] = fmt.Sprintf("%s×%d", p.Name, p.Count)
	}
	return strings.Join(parts, ",")
}

// 搜索下拉预览：标题、原始标题、演员名都能搜到，错别字与部分输入仍能找到，并且严格遵守分类可见性。
func TestSearchSuggest(t *testing.T) {
	s, h, admin, reader := browseFixture(t)
	suggest := func(q string, cookie *http.Cookie) library.Suggest {
		t.Helper()
		return fetch[library.Suggest](t, h, "/api/search/suggest?q="+url.QueryEscape(q), cookie)
	}
	for _, tc := range []struct {
		name   string
		q      string
		ids    []int64
		people string
		total  int
	}{
		{"标题开头在前，字符按顺序出现的在后", "cli", []int64{401, 103}, "", 2},
		{"只输入一两个字母时只看开头，不从词的中间找", "al", []int64{101}, "", 1},
		{"一个字母：开头是它的才算，也不带出演员的作品", "s", []int64{201}, "Second Actor×1", 1},
		{"大小写、全角、空白都不影响", " ＡＬＰＨＡ ", []int64{101}, "", 1},
		{"原始标题", "original", []int64{101}, "", 1},
		{"部分输入", "arli", []int64{103}, "", 1},
		{"错别字：写错一个字母", "charlee", []int64{103}, "", 1},
		{"错别字：相邻两个字母写反", "barvo", []int64{102}, "", 1},
		{"演员名：作品带着演员一起返回", "lead", []int64{101}, "Lead Actor×1", 1},
		{"演员名的后半段", "second act", []int64{101}, "Second Actor×1", 1},
		{"导演不算演员", "director", []int64{}, "", 0},
		{"不可见分类的条目搜不到", "secret", []int64{}, "", 0},
		{"文件已经不在的条目搜不到", "gone", []int64{}, "", 0},
		{"普通视频也能搜到", "clip", []int64{401}, "", 1},
		{"剧集只返回剧集本身，不返回季与分集", "pilot", []int64{}, "", 0},
		{"剧集", "show", []int64{201}, "", 1},
		{"空查询没有结果", "", []int64{}, "", 0},
		{"只有标点", "…！", []int64{}, "", 0},
		{"没有命中", "zzzzzz", []int64{}, "", 0},
	} {
		got := suggest(tc.q, reader)
		if !sameIDs(itemIDs(got.Items), tc.ids...) || personNames(got.People) != tc.people || got.Total != tc.total {
			t.Errorf("%s: suggest(%q) = %v [%s] total %d, want %v [%s] total %d", tc.name, tc.q, itemIDs(got.Items), personNames(got.People), got.Total, tc.ids, tc.people, tc.total)
		}
	}
	// 因演员命中的条目带 via；标题自己命中的不带。
	if got := suggest("lead", reader); got.Items[0].Via == nil || got.Items[0].Via.Person != "Lead Actor" || got.Items[0].User == nil {
		t.Errorf("via = %+v", got.Items[0])
	}
	if got := suggest("alpha", reader); got.Items[0].Via != nil || got.Items[0].Art.Poster == "" || got.Items[0].Year != 2020 {
		t.Errorf("title match = %+v", got.Items[0])
	}
	// 管理员看得到私藏分类：同一位演员的作品数随可见范围变化，同分时评分高的在前。
	if got := suggest("lead", admin); !sameIDs(itemIDs(got.Items), 301, 101) || personNames(got.People) != "Lead Actor×2" {
		t.Errorf("admin suggest = %v [%s]", itemIDs(got.Items), personNames(got.People))
	}
	if got := suggest("secret", admin); !sameIDs(itemIDs(got.Items), 301) {
		t.Errorf("admin cannot find its own item: %v", itemIDs(got.Items))
	}
	// 超过 64 个字符的查询只取前 64 个字符，不报错。
	if got := suggest("alpha"+strings.Repeat(" ", 100)+"zzz", reader); !sameIDs(itemIDs(got.Items), 101) {
		t.Errorf("long query = %v", itemIDs(got.Items))
	}
	// 片库变化后索引随之更新：条目改名、文件不在了、分类被删除。
	ctx := context.Background()
	exec := func(query string, args ...any) {
		t.Helper()
		if _, err := s.Database.Write.ExecContext(ctx, query, args...); err != nil {
			t.Fatal(err)
		}
	}
	exec("UPDATE items SET title='Renamed' WHERE id=102")
	exec("UPDATE items SET missing_since=1 WHERE id=103")
	s.catalog.RefreshSearch(1)
	if got := suggest("renamed", reader); !sameIDs(itemIDs(got.Items), 102) {
		t.Errorf("renamed item = %v", itemIDs(got.Items))
	}
	if got := suggest("charlie", reader); len(got.Items) != 0 {
		t.Errorf("missing item still found: %v", itemIDs(got.Items))
	}
	if got := suggest("bravo", reader); len(got.Items) != 0 {
		t.Errorf("old title still found: %v", itemIDs(got.Items))
	}
	exec("DELETE FROM libraries WHERE id=4")
	s.catalog.RefreshSearch(4)
	if got := suggest("clip", admin); len(got.Items) != 0 {
		t.Errorf("deleted library still found: %v", itemIDs(got.Items))
	}
	// 中文片名可以用拼音、拼音首字母搜到；命中的位置随结果一起返回，原名命中的带上原名。
	exec("INSERT INTO items(id,library_id,type,path,title,sort_title,original_title,added_at,updated_at) VALUES(601,1,'movie',?,'潮汐信号','chaoxixinhao','Tidal Signal',0,0)", "/"+mediaMarker+"/tide")
	exec("INSERT INTO people(id,name) VALUES(60,'闻筝')")
	exec("INSERT INTO credits(item_id,person_id,kind,position) VALUES(601,60,'actor',0)")
	s.catalog.RefreshSearch(1)
	for _, tc := range []struct{ q, marks, original, people string }{
		{"潮汐", "[[0 2]]", "", ""},
		{"cx", "[[0 2]]", "", ""},
		{"chaoxixin", "[[0 3]]", "", ""},
		{"xinhao", "[[2 4]]", "", ""},
		{"tidal", "[]", "Tidal Signal [[0 5]]", ""},
		{"signal", "[]", "Tidal Signal [[6 12]]", ""},
		{"wz", "[]", "", "闻筝 [[0 2]]"},
		{"潮夕信号", "[]", "", ""},
	} {
		got := suggest(tc.q, reader)
		if len(got.Items) == 0 || got.Items[0].ID != 601 {
			t.Errorf("suggest(%q) = %v, want 601 first", tc.q, itemIDs(got.Items))
			continue
		}
		original, people := "", ""
		if o := got.Items[0].Original; o != nil {
			original = fmt.Sprint(o.Title, " ", o.Marks)
		}
		if len(got.People) > 0 {
			people = fmt.Sprint(got.People[0].Name, " ", got.People[0].Marks)
		}
		if marks := fmt.Sprint(got.Items[0].Marks); marks != tc.marks || original != tc.original || people != tc.people {
			t.Errorf("suggest(%q) marks = %s original = %q people = %q, want %s %q %q", tc.q, marks, original, people, tc.marks, tc.original, tc.people)
		}
	}
	if rec := request(h, "GET", "/api/search/suggest?q=zzzz", "", reader); !strings.Contains(rec.Body.String(), `"items":[]`) {
		t.Errorf("empty suggest = %s", rec.Body.String())
	}
	if rec := request(h, "GET", "/api/search/suggest?q=clip", "", admin); strings.Contains(rec.Body.String(), "null") {
		t.Errorf("suggest has null: %s", rec.Body.String())
	}
	// 预览最多 5 部影片、3 位演员；total 是全部命中的影片数。
	for i := 1; i <= 7; i++ {
		exec("INSERT INTO items(id,library_id,type,path,title,sort_title,added_at,updated_at) VALUES(?,1,'movie',?,?,?,0,0)", 500+i, fmt.Sprintf("/%s/extra-%d", mediaMarker, i), fmt.Sprintf("Extra %d", i), fmt.Sprintf("extra %d", i))
		exec("INSERT INTO people(id,name) VALUES(?,?)", 50+i, fmt.Sprintf("Extra Person %d", i))
		exec("INSERT INTO credits(item_id,person_id,kind,position) VALUES(?,?,'actor',0)", 500+i, 50+i)
	}
	s.catalog.RefreshSearch(1)
	if got := suggest("extra", reader); len(got.Items) != 5 || len(got.People) != 3 || got.Total != 7 {
		t.Errorf("suggest(extra) = %d items, %d people, total %d", len(got.Items), len(got.People), got.Total)
	}
}

// 搜索结果页：类别数量、类别筛选、排序、分页与参数校验。
func TestSearchResults(t *testing.T) {
	s, h, admin, reader := browseFixture(t)
	// 让几个条目共用一个词，好看排序与分页：开头命中的在前，其余按评分、年份。
	for _, stmt := range []string{
		"UPDATE items SET title='Act Alpha',original_title='Time Original' WHERE id=101",
		"UPDATE items SET title='Bravo Act Time' WHERE id=102",
		"UPDATE items SET title='Charlie Act' WHERE id=103",
		"UPDATE items SET title='Delta Act' WHERE id=104",
		"UPDATE items SET title='Echo Time' WHERE id=105",
		"UPDATE items SET title='Show Time' WHERE id=201",
		"UPDATE items SET title='Secret Act' WHERE id=301",
	} {
		if _, err := s.Database.Write.ExecContext(context.Background(), stmt); err != nil {
			t.Fatal(err)
		}
	}
	search := func(query string, cookie *http.Cookie) library.SearchResult {
		t.Helper()
		return fetch[library.SearchResult](t, h, "/api/search?"+query, cookie)
	}
	all := search("q=act", reader)
	if all.Counts != (library.SearchCounts{All: 4, Movie: 4, Person: 2}) || all.Total != 4 || !sameIDs(itemIDs(all.Items), 101, 103, 102, 104) || personNames(all.People) != "Lead Actor×1,Second Actor×1" {
		t.Errorf("search(act) = %+v %v [%s] total %d", all.Counts, itemIDs(all.Items), personNames(all.People), all.Total)
	}
	for _, tc := range []struct {
		query string
		total int
		ids   []int64
	}{
		{"q=act&sort=relevance", 4, []int64{101, 103, 102, 104}},
		{"q=act&sort=year", 4, []int64{103, 101, 102, 104}},
		{"q=act&sort=rating", 4, []int64{103, 101, 102, 104}},
		{"q=act&sort=name", 4, []int64{101, 102, 103, 104}},
		{"q=act&type=movie", 4, []int64{101, 103, 102, 104}},
		{"q=act&type=series", 0, []int64{}},
		{"q=time", 4, []int64{101, 201, 102, 105}},
		{"q=time&type=series", 1, []int64{201}},
		{"q=time&type=movie&sort=name", 3, []int64{101, 102, 105}},
		{"q=c&type=video", 1, []int64{401}},
		{"q=act&limit=2&offset=1", 4, []int64{103, 102}},
		{"q=act&offset=10", 4, []int64{}},
		{"q=", 0, []int64{}},
		{"", 0, []int64{}},
	} {
		got := search(tc.query, reader)
		if got.Total != tc.total || !sameIDs(itemIDs(got.Items), tc.ids...) {
			t.Errorf("search?%s = total %d %v, want %d %v", tc.query, got.Total, itemIDs(got.Items), tc.total, tc.ids)
		}
	}
	// 类别为演员时返回演员并按演员分页；数量仍然齐全。
	people := search("q=act&type=person", reader)
	if people.Total != 2 || len(people.Items) != 0 || personNames(people.People) != "Lead Actor×1,Second Actor×1" || people.Counts.All != 4 {
		t.Errorf("people = %+v", people)
	}
	if page := search("q=act&type=person&limit=1&offset=1", reader); page.Total != 2 || personNames(page.People) != "Second Actor×1" {
		t.Errorf("people page = %+v", page)
	}
	// 演员区只跟着"全部"的第一页；翻页与其他类别不重复返回。
	if page := search("q=act&offset=1", reader); len(page.People) != 0 {
		t.Errorf("people repeated on a later page: %+v", page.People)
	}
	if page := search("q=act&type=movie", reader); len(page.People) != 0 {
		t.Errorf("people returned for a title type: %+v", page.People)
	}
	// 管理员多一个私藏分类里的条目。
	if got := search("q=act&sort=rating", admin); got.Counts.All != 5 || got.Items[0].ID != 301 {
		t.Errorf("admin search = %+v %v", got.Counts, itemIDs(got.Items))
	}
	if got := search("q=act", reader); got.Counts.All != 4 {
		t.Errorf("reader search counts = %+v", got.Counts)
	}
	for _, query := range []string{"q=act&type=people", "q=act&type=episode", "q=act&sort=added", "q=act&limit=0", "q=act&offset=-1", "q=act&limit=x"} {
		if rec := request(h, "GET", "/api/search?"+query, "", reader); rec.Code != 400 || !strings.Contains(rec.Body.String(), `"bad_request"`) {
			t.Errorf("search?%s = %d %s, want 400", query, rec.Code, rec.Body.String())
		}
	}
}

type titleList struct {
	Items []string `json:"items"`
}

// "大家在搜"：来自搜索点击，不够时用最近添加的内容补足；只含访问者看得到的条目。
func TestSearchTrendingAndHits(t *testing.T) {
	s, h, admin, reader := browseFixture(t)
	ctx := context.Background()
	trending := func(cookie *http.Cookie) string {
		t.Helper()
		return strings.Join(fetch[titleList](t, h, "/api/search/trending", cookie).Items, ",")
	}
	// 还没有任何点击：最近添加的电影与剧集在前，不够 8 个时再用普通视频。
	if got := trending(reader); got != "Show,Echo,Delta,Charlie,Bravo,Alpha,Clip" {
		t.Errorf("trending without hits = %s", got)
	}
	if got := trending(admin); got != "Secret,Show,Echo,Delta,Charlie,Bravo,Alpha,Clip" {
		t.Errorf("admin trending without hits = %s", got)
	}
	hit := func(id int64, status int, cookies ...*http.Cookie) {
		t.Helper()
		if rec := request(h, "POST", "/api/search/hit", fmt.Sprintf(`{"itemId":%d}`, id), cookies...); rec.Code != status {
			t.Fatalf("hit %d = %d %s, want %d", id, rec.Code, rec.Body.String(), status)
		}
	}
	hit(101, 204, reader)
	hit(102, 204, reader)
	hit(102, 204, admin)
	for range 3 {
		hit(301, 204, admin)
	}
	// 点击多的在前；私藏分类里的条目只出现在管理员那里。
	if got := trending(reader); got != "Bravo,Alpha,Show,Echo,Delta,Charlie,Clip" {
		t.Errorf("trending = %s", got)
	}
	if got := trending(admin); got != "Secret,Bravo,Alpha,Show,Echo,Delta,Charlie,Clip" {
		t.Errorf("admin trending = %s", got)
	}
	// 季与分集不计入；请求体不对是 400。
	hit(204, 400, reader)
	hit(202, 400, reader)
	for _, body := range []string{``, `{}x`, `{"itemId":"101"}`, `{"itemId":101,"extra":1}`} {
		if rec := request(h, "POST", "/api/search/hit", body, reader); rec.Code != 400 {
			t.Errorf("hit %q = %d, want 400", body, rec.Code)
		}
	}
	// 三十天前的点击不再算数；再被点到时次数从头算。
	old := time.Now().Add(-31 * 24 * time.Hour).Unix()
	if _, err := s.Database.Write.ExecContext(ctx, "UPDATE search_hits SET hits=50,hit_at=? WHERE item_id=101", old); err != nil {
		t.Fatal(err)
	}
	if got := trending(reader); got != "Bravo,Show,Echo,Delta,Charlie,Alpha,Clip" {
		t.Errorf("trending with an old hit = %s", got)
	}
	hit(101, 204, reader)
	var hits int
	if err := s.Database.Read.QueryRowContext(ctx, "SELECT sum(hits) FROM search_hits WHERE item_id=101 AND hit_at>?", old).Scan(&hits); err != nil || hits != 1 {
		t.Fatalf("hits after a long gap = %d %v", hits, err)
	}
	if got := trending(reader); got != "Bravo,Alpha,Show,Echo,Delta,Charlie,Clip" {
		t.Errorf("expired clicks returned to the ranking after a new click: %s", got)
	}
	if _, err := s.Database.Write.ExecContext(ctx, "INSERT INTO search_hits(item_id,hit_at,hits) VALUES(101,?,2)", time.Now().Add(-29*24*time.Hour).Unix()); err != nil {
		t.Fatal(err)
	}
	if got := trending(reader); got != "Alpha,Bravo,Show,Echo,Delta,Charlie,Clip" {
		t.Errorf("clicks across multiple dates were not summed: %s", got)
	}
	// 点击不够时先用近期热播的补足：看过的人多的在前，看的是分集算在剧集上；三十天前看的不算；私藏分类里的只有管理员看得到。
	watch := func(user string, item int64, at int64) {
		t.Helper()
		if _, err := s.Database.Write.ExecContext(ctx, `INSERT INTO user_data(user_id,item_id,last_played_at) SELECT id,?,? FROM users WHERE username=?
			ON CONFLICT(user_id,item_id) DO UPDATE SET last_played_at=excluded.last_played_at`, item, at, user); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := s.Database.Write.ExecContext(ctx, "DELETE FROM search_hits"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Database.Write.ExecContext(ctx, "UPDATE user_data SET last_played_at=NULL"); err != nil {
		t.Fatal(err)
	}
	now := time.Now().Unix()
	watch("reader", 103, now-10)
	watch("admin", 103, now-20)
	watch("reader", 204, now-5)
	watch("admin", 301, now-1)
	watch("reader", 104, old)
	if got := trending(reader); got != "Charlie,Show,Echo,Delta,Bravo,Alpha,Clip" {
		t.Errorf("trending filled with recently watched = %s", got)
	}
	if got := trending(admin); got != "Charlie,Secret,Show,Echo,Delta,Bravo,Alpha,Clip" {
		t.Errorf("admin trending filled with recently watched = %s", got)
	}
	// 访客开启时不登录也可以搜索和上报点击，响应里不带个人数据。
	if err := s.Settings.Set(ctx, "access.guest", true); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{"/api/search/suggest?q=alpha", "/api/search?q=alpha", "/api/search/trending"} {
		rec := request(h, "GET", path, "")
		if rec.Code != 200 || strings.Contains(rec.Body.String(), `"user"`) || strings.Contains(rec.Body.String(), "Secret") {
			t.Errorf("guest GET %s = %d %s", path, rec.Code, rec.Body.String())
		}
	}
	hit(105, 204)
	hit(301, 404)
	for _, path := range []string{"/api/me/favorites", "/api/me/history"} {
		if rec := request(h, "GET", path, ""); rec.Code != 401 {
			t.Errorf("guest GET %s = %d, want 401", path, rec.Code)
		}
	}
}

// 同一个地址上报得太快时，超出的部分不计数，页面也不会收到错误。
func TestSearchHitsAreRateLimited(t *testing.T) {
	s, h, _, reader := browseFixture(t)
	for i := 0; i < searchHitsPerMinute+10; i++ {
		if rec := request(h, "POST", "/api/search/hit", `{"itemId":105}`, reader); rec.Code != 204 {
			t.Fatalf("hit %d = %d", i, rec.Code)
		}
	}
	var hits int
	if err := s.Database.Read.QueryRowContext(context.Background(), "SELECT sum(hits) FROM search_hits WHERE item_id=105").Scan(&hits); err != nil || hits != searchHitsPerMinute {
		t.Fatalf("hits = %d %v, want %d", hits, err, searchHitsPerMinute)
	}
}

// "我的"：收藏列表与观看历史只属于本人，按时间倒序；历史可以逐条移除与清空。
func TestFavoritesListAndHistory(t *testing.T) {
	s, h, admin, reader := browseFixture(t)
	ctx := context.Background()
	exec := func(query string, args ...any) {
		t.Helper()
		if _, err := s.Database.Write.ExecContext(ctx, query, args...); err != nil {
			t.Fatal(err)
		}
	}
	must := func(method, path string, status int, cookie *http.Cookie) {
		t.Helper()
		if rec := request(h, method, path, "", cookie); rec.Code != status {
			t.Fatalf("%s %s = %d %s, want %d", method, path, rec.Code, rec.Body.String(), status)
		}
	}
	list := func(path string, cookie *http.Cookie) library.Page {
		t.Helper()
		return fetch[library.Page](t, h, path, cookie)
	}
	if page := list("/api/me/favorites", reader); page.Total != 0 || page.Items == nil || len(page.Items) != 0 {
		t.Errorf("empty favorites = %+v", page)
	}
	if page := list("/api/me/history", reader); page.Total != 0 || page.Items == nil || len(page.Items) != 0 {
		t.Errorf("empty history = %+v", page)
	}
	for i, id := range []int64{101, 201, 401} {
		must("PUT", fmt.Sprintf("/api/me/favorites/%d", id), 204, reader)
		exec("UPDATE user_data SET favorited_at=? WHERE item_id=? AND favorite=1", 100+i, id)
	}
	must("PUT", "/api/me/favorites/102", 204, admin)
	// 最近收藏的在前；别人的收藏不在其中。
	if page := list("/api/me/favorites", reader); page.Total != 3 || !sameIDs(cardIDs(page.Items), 401, 201, 101) || page.Items[0].User == nil || !page.Items[0].User.Favorite {
		t.Errorf("favorites = %d %v", page.Total, cardIDs(page.Items))
	}
	if page := list("/api/me/favorites?limit=1&offset=1", reader); page.Total != 3 || !sameIDs(cardIDs(page.Items), 201) {
		t.Errorf("favorites page = %d %v", page.Total, cardIDs(page.Items))
	}
	if page := list("/api/me/favorites", admin); !sameIDs(cardIDs(page.Items), 102) {
		t.Errorf("admin favorites = %v", cardIDs(page.Items))
	}
	must("DELETE", "/api/me/favorites/201", 204, reader)
	if page := list("/api/me/favorites", reader); page.Total != 2 || !sameIDs(cardIDs(page.Items), 401, 101) {
		t.Errorf("favorites after removing one = %v", cardIDs(page.Items))
	}

	// 观看历史记在电影、分集、普通视频上（播放在阶段 6 才写入，这里直接放进数据库）。
	history := func(user string, item, position, duration, at int64) {
		exec(`INSERT INTO user_data(user_id,item_id,position_ms,duration_ms,last_played_at) SELECT id,?,?,?,? FROM users WHERE username=?
			ON CONFLICT(user_id,item_id) DO UPDATE SET position_ms=excluded.position_ms,duration_ms=excluded.duration_ms,last_played_at=excluded.last_played_at`, item, position, duration, at, user)
	}
	history("reader", 101, 3600000, 7200000, 200)
	history("reader", 204, 600000, 1500000, 300)
	history("reader", 401, 0, 60000, 100)
	history("admin", 102, 5000, 9000, 500)
	page := list("/api/me/history", reader)
	if page.Total != 3 || !sameIDs(cardIDs(page.Items), 204, 101, 401) {
		t.Fatalf("history = %d %v", page.Total, cardIDs(page.Items))
	}
	if ep := page.Items[0]; ep.Type != "episode" || ep.Series == nil || ep.Series.Title != "Show" || ep.Series.Season != 1 || ep.Series.Episode != 1 || ep.Series.EpisodeTitle != "Pilot" ||
		ep.User == nil || ep.User.LastPlayedAt != 300 || ep.User.PositionMs != 600000 || ep.User.DurationMs != 1500000 || ep.Art.Thumb == "" {
		t.Errorf("history episode = %+v %+v %+v", ep, ep.Series, ep.User)
	}
	if page = list("/api/me/history?limit=2&offset=1", reader); page.Total != 3 || !sameIDs(cardIDs(page.Items), 101, 401) {
		t.Errorf("history page = %d %v", page.Total, cardIDs(page.Items))
	}
	if page = list("/api/me/history", admin); !sameIDs(cardIDs(page.Items), 102) {
		t.Errorf("admin history = %v", cardIDs(page.Items))
	}
	// 移除一条：同时清除续播位置，收藏不受影响；不在历史里的条目同样成功。
	must("DELETE", "/api/me/history/101", 204, reader)
	must("DELETE", "/api/me/history/105", 204, reader)
	if page = list("/api/me/history", reader); page.Total != 2 || !sameIDs(cardIDs(page.Items), 204, 401) {
		t.Errorf("history after removing one = %v", cardIDs(page.Items))
	}
	if d := fetch[library.Detail](t, h, "/api/items/101", reader); d.User == nil || d.User.PositionMs != 0 || d.User.LastPlayedAt != 0 || !d.User.Favorite {
		t.Errorf("removed item state = %+v", d.User)
	}
	must("DELETE", "/api/me/history/abc", 404, reader)
	// 清空：只清自己的。
	must("DELETE", "/api/me/history", 204, reader)
	if page = list("/api/me/history", reader); page.Total != 0 || len(page.Items) != 0 {
		t.Errorf("history after clearing = %+v", page)
	}
	if page = list("/api/me/history", admin); !sameIDs(cardIDs(page.Items), 102) {
		t.Errorf("clearing touched another user's history: %v", cardIDs(page.Items))
	}
	if page = list("/api/me/favorites", reader); page.Total != 2 {
		t.Errorf("clearing history removed favorites: %+v", page)
	}
	for _, query := range []string{"?limit=0", "?offset=-1", "?limit=x"} {
		for _, path := range []string{"/api/me/favorites", "/api/me/history"} {
			if rec := request(h, "GET", path+query, "", reader); rec.Code != 400 {
				t.Errorf("GET %s%s = %d, want 400", path, query, rec.Code)
			}
		}
	}
}

// 一万个条目的片库里，搜索下拉预览的服务端耗时不超过 50 毫秒（docs/01-architecture.md 第 9 节）。
func TestSearchStaysFastWithTenThousandItems(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping the 10,000 item timing check in short mode")
	}
	s, h := fixture(t)
	admin := setupAccount(t, h)
	seedTenThousand(t, s)
	// 第一次搜索要把全部条目读进内存，不计入下面的耗时；正式运行时程序启动后就在后台读好了。
	start := time.Now()
	if got := fetch[library.Suggest](t, h, "/api/search/suggest?q="+url.QueryEscape("电影 0042"), admin); len(got.Items) == 0 {
		t.Fatal("seeded items cannot be found")
	}
	t.Logf("building the index for the first search took %v", time.Since(start).Round(time.Millisecond))
	query := func(path, q string) string { return path + "?q=" + url.QueryEscape(q) }
	timed(t, h, admin, 50*time.Millisecond,
		query("/api/search/suggest", "电"),
		query("/api/search/suggest", "电影 12"),
		query("/api/search/suggest", "0042"),
		query("/api/search/suggest", "剧集 1"),
		query("/api/search/suggest", "演员 0042"),
		query("/api/search/suggest", "影电 0042"),
		query("/api/search/suggest", "完全没有的内容"),
		query("/api/search/suggest", strings.Repeat("很长的查询", 12)),
	)
	timed(t, h, admin, 100*time.Millisecond,
		query("/api/search", "电影"),
		query("/api/search", "电影")+"&sort=rating&offset=3000",
		query("/api/search", "演员")+"&type=person",
		"/api/search/trending",
	)
}
