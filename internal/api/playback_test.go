package api

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/mmyysnd/CineSail/internal/library"
	"github.com/mmyysnd/CineSail/internal/playback"
)

const playCaps = `"caps":{"containers":["mp4","webm"],"video":[{"codec":"h264","maxBitDepth":8}],"audio":["aac","mp3"]}`

type playWorld struct {
	s             *Server
	h             http.Handler
	admin, reader *http.Cookie
	dir           string
	remote, evil  *httptest.Server
	remoteHits    []string
	evilHits      int
}

// playFixture 在浏览测试的片库上补出能真正播放的文件：本地 MP4（电影 101 的 1080p 版本、两集分集、私藏电影）
// 与一个指向本机"远端"服务的 .strm（电影 102）。
func playFixture(t *testing.T) *playWorld {
	t.Helper()
	w := &playWorld{dir: t.TempDir()}
	w.s, w.h, w.admin, w.reader = browseFixture(t)
	t.Cleanup(w.s.Playback.Close)
	w.remote = httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		w.remoteHits = append(w.remoteHits, r.URL.String())
		rw.Header().Set("Content-Type", "video/mp4")
		_, _ = rw.Write([]byte("remote-bytes"))
	}))
	t.Cleanup(w.remote.Close)
	w.evil = httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { w.evilHits++ }))
	t.Cleanup(w.evil.Close)
	file := func(name string) string {
		path := filepath.Join(w.dir, name)
		if err := os.WriteFile(path, []byte("bytes-of-"+name), 0o600); err != nil {
			t.Fatal(err)
		}
		return path
	}
	exec := func(query string, args ...any) {
		t.Helper()
		if _, err := w.s.Database.Write.ExecContext(context.Background(), query, args...); err != nil {
			t.Fatal(err)
		}
	}
	exec(`UPDATE media_files SET path=? WHERE id=1002`, file("alpha.mp4"))
	exec(`UPDATE media_files SET path=?,container='mp4' WHERE id=1003`, file("s01e01.mp4"))
	exec(`INSERT INTO media_files(id,item_id,path,size,mtime,fingerprint,is_default,container,duration_ms,video_codec,audio_codec,probed_at,added_at) VALUES
(1005,205,?,1,0,'e',1,'mp4',1500000,'h264','aac',1,0),(1006,301,?,1,0,'f',1,'mp4',600000,'h264','aac',1,0)`, file("s01e02.mp4"), file("secret.mp4"))
	exec(`INSERT INTO media_files(id,item_id,path,size,mtime,fingerprint,is_strm,target,target_kind,is_default,added_at) VALUES(1007,102,?,1,0,'g',1,?,'http',1,0)`,
		filepath.Join(w.dir, "bravo.strm"), w.remote.URL+"/"+mediaMarker+"/bravo.mp4")
	return w
}

// send 发一个可以自己决定请求头的请求。
func send(h http.Handler, method, path, body string, headers map[string]string, cookies ...*http.Cookie) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	r := httptest.NewRequest(method, path, strings.NewReader(body))
	for name, value := range headers {
		r.Header.Set(name, value)
	}
	for _, cookie := range cookies {
		r.AddCookie(cookie)
	}
	h.ServeHTTP(rec, r)
	return rec
}

func (w *playWorld) start(t *testing.T, body string, cookies ...*http.Cookie) playback.Info {
	t.Helper()
	rec := request(w.h, "POST", "/api/playback/start", body, cookies...)
	if rec.Code != 200 {
		t.Fatalf("start %s = %d %s", body, rec.Code, rec.Body.String())
	}
	var info playback.Info
	if err := json.Unmarshal(rec.Body.Bytes(), &info); err != nil {
		t.Fatal(err)
	}
	// 响应里不出现文件路径（浏览器直连远端时，远端地址本来就要交给浏览器）。
	direct := info.Remote && !info.Proxied
	if body := rec.Body.String(); !direct && (strings.Contains(body, ".mp4") || strings.Contains(body, mediaMarker) || strings.Contains(body, filepath.ToSlash(w.dir))) {
		t.Fatalf("start response leaks a path: %s", rec.Body.String())
	}
	return info
}

func TestPlaybackSessionBelongsToItsOwner(t *testing.T) {
	w := playFixture(t)
	info := w.start(t, `{"itemId":101,"versionId":1002,`+playCaps+`}`, w.reader)
	if info.Mode != "direct" || info.Stream.URL != "/api/stream/"+info.SessionID+"/file" {
		t.Fatalf("info = %+v", info)
	}
	sid := info.SessionID

	// 所有者按范围读取。
	rec := send(w.h, "GET", info.Stream.URL, "", map[string]string{"Range": "bytes=0-4"}, w.reader)
	if rec.Code != 206 || rec.Body.String() != "bytes" || rec.Header().Get("Content-Type") != "video/mp4" {
		t.Fatalf("owner range = %d %q", rec.Code, rec.Body.String())
	}
	// 别的账户（哪怕是管理员）、没登录的人：与不存在的会话一样。
	for name, cookies := range map[string][]*http.Cookie{"admin": {w.admin}} {
		for _, path := range []string{info.Stream.URL, "/api/stream/" + sid + "/proxy", "/api/stream/" + sid + "/subtitles/x:9.vtt"} {
			if rec = request(w.h, "GET", path, "", cookies...); rec.Code != 404 {
				t.Errorf("%s GET %s = %d", name, path, rec.Code)
			}
		}
		for _, action := range []string{"progress", "stop", "switch"} {
			if rec = request(w.h, "POST", "/api/playback/"+sid+"/"+action, `{"positionMs":1}`, cookies...); rec.Code != 404 {
				t.Errorf("%s POST %s = %d %s", name, action, rec.Code, rec.Body.String())
			}
		}
	}
	if rec = request(w.h, "GET", info.Stream.URL, ""); rec.Code != 401 {
		t.Errorf("anonymous stream with guest access off = %d", rec.Code)
	}
	if rec = request(w.h, "GET", "/api/stream/"+strings.Repeat("0", 32)+"/file", "", w.reader); rec.Code != 404 {
		t.Errorf("unknown session = %d", rec.Code)
	}

	// 写接口照常要求站内请求的标记。
	if rec = send(w.h, "POST", "/api/playback/start", `{"itemId":101}`, map[string]string{"Content-Type": "application/json"}, w.reader); rec.Code != 403 {
		t.Errorf("start without the request marker = %d", rec.Code)
	}
	// 离开页面时用 sendBeacon 上报：没有自定义请求头，内容类型是 text/plain；别的网站发来的照样拒绝。
	beacon := map[string]string{"Content-Type": "text/plain;charset=UTF-8"}
	if rec = send(w.h, "POST", "/api/playback/"+sid+"/progress", `{"positionMs":900000,"paused":true}`, beacon, w.reader); rec.Code != 204 {
		t.Fatalf("beacon progress = %d %s", rec.Code, rec.Body.String())
	}
	if rec = send(w.h, "POST", "/api/playback/"+sid+"/progress", `{"positionMs":1}`, map[string]string{"Content-Type": "text/plain", "Origin": "https://evil.example"}, w.reader); rec.Code != 403 {
		t.Errorf("cross-site beacon = %d", rec.Code)
	}
	if rec = send(w.h, "POST", "/api/playback/"+sid+"/progress", `{"positionMs":-5}`, beacon, w.reader); rec.Code != 400 {
		t.Errorf("negative position = %d", rec.Code)
	}
	if rec = send(w.h, "POST", "/api/me/played/101", `{"played":true}`, beacon, w.reader); rec.Code != 403 {
		t.Errorf("beacon exception reaches other routes: %d", rec.Code)
	}
	// 进度进了详情与首页的"继续观看"。
	detail := fetch[library.Detail](t, w.h, "/api/items/101", w.reader)
	if detail.Resume == nil || detail.Resume.ItemID != 101 || detail.Resume.PositionMs != 900000 {
		t.Errorf("detail resume = %+v", detail.Resume)
	}
	home := fetch[library.Home](t, w.h, "/api/home", w.reader)
	if len(home.Rows) == 0 || home.Rows[0].Key != "resume" || home.Rows[0].Style != "wide" || !sameIDs(cardIDs(home.Rows[0].Items), 101) {
		t.Errorf("home first row = %+v", home.Rows[0])
	}
	// 结束之后，流地址随即失效。
	if rec = send(w.h, "POST", "/api/playback/"+sid+"/stop", `{"positionMs":1200000}`, beacon, w.reader); rec.Code != 204 {
		t.Fatalf("beacon stop = %d", rec.Code)
	}
	if rec = request(w.h, "GET", info.Stream.URL, "", w.reader); rec.Code != 404 {
		t.Errorf("stream after stop = %d", rec.Code)
	}
	if d := fetch[library.Detail](t, w.h, "/api/items/101", w.reader); d.Resume == nil || d.Resume.PositionMs != 1200000 {
		t.Errorf("resume after stop = %+v", d.Resume)
	}
}

func TestPlaybackVisibilityAndGuests(t *testing.T) {
	w := playFixture(t)
	// 看不到的分类里的条目，播放接口同样按不存在处理：响应与真的不存在一模一样。
	hidden := request(w.h, "POST", "/api/playback/start", `{"itemId":301,`+playCaps+`}`, w.reader)
	absent := request(w.h, "POST", "/api/playback/start", `{"itemId":999999,`+playCaps+`}`, w.reader)
	if hidden.Code != 404 || hidden.Body.String() != absent.Body.String() {
		t.Fatalf("hidden = %d %s, absent = %d %s", hidden.Code, hidden.Body.String(), absent.Code, absent.Body.String())
	}
	secret := w.start(t, `{"itemId":301,`+playCaps+`}`, w.admin)
	if rec := request(w.h, "GET", secret.Stream.URL, "", w.reader); rec.Code != 404 {
		t.Errorf("reader reads the admin's stream: %d", rec.Code)
	}

	// 访客关闭时一律要登录。
	if rec := request(w.h, "POST", "/api/playback/start", `{"itemId":101,"versionId":1002,`+playCaps+`}`); rec.Code != 401 {
		t.Fatalf("guest off start = %d", rec.Code)
	}
	if err := w.s.Settings.Set(context.Background(), "access.guest", true); err != nil {
		t.Fatal(err)
	}
	rec := request(w.h, "POST", "/api/playback/start", `{"itemId":101,"versionId":1002,`+playCaps+`}`)
	if rec.Code != 200 {
		t.Fatalf("guest start = %d %s", rec.Code, rec.Body.String())
	}
	var guest *http.Cookie
	for _, cookie := range rec.Result().Cookies() {
		if cookie.Name == "cs_guest" {
			guest = cookie
		}
	}
	if guest == nil || !guest.HttpOnly || len(guest.Value) != 32 {
		t.Fatalf("guest cookie = %+v", guest)
	}
	var info playback.Info
	_ = json.Unmarshal(rec.Body.Bytes(), &info)
	if rec = request(w.h, "GET", info.Stream.URL, "", guest); rec.Code != 200 {
		t.Errorf("guest owner stream = %d", rec.Code)
	}
	// 另一个访客、没有 Cookie 的访客、登录用户：都拿不到这个访客的流。
	stranger := &http.Cookie{Name: "cs_guest", Value: strings.Repeat("ab", 16)}
	for name, cookies := range map[string][]*http.Cookie{"another guest": {stranger}, "no cookie": nil, "a user": {w.reader}} {
		if rec = request(w.h, "GET", info.Stream.URL, "", cookies...); rec.Code != 404 {
			t.Errorf("%s reads a guest stream: %d", name, rec.Code)
		}
	}
	// 访客看不到的分类同样是 404；访客的播放不留记录。
	if rec = request(w.h, "POST", "/api/playback/start", `{"itemId":301,`+playCaps+`}`, guest); rec.Code != 404 {
		t.Errorf("guest starts a hidden item: %d", rec.Code)
	}
	if rec = request(w.h, "POST", "/api/playback/"+info.SessionID+"/progress", `{"positionMs":900000,"paused":true}`, guest); rec.Code != 204 {
		t.Errorf("guest progress = %d", rec.Code)
	}
	var rows int
	if err := w.s.Database.Read.QueryRow(`SELECT count(*) FROM user_data`).Scan(&rows); err != nil || rows != 0 {
		t.Errorf("guest playback left %d rows, %v", rows, err)
	}
	// 访客观看一关，访客的播放立刻终止。
	if err := w.s.Settings.Set(context.Background(), "access.guest", false); err != nil {
		t.Fatal(err)
	}
	if err := w.s.Settings.Set(context.Background(), "access.guest", true); err != nil {
		t.Fatal(err)
	}
	if rec = request(w.h, "GET", info.Stream.URL, "", guest); rec.Code != 404 {
		t.Errorf("guest stream after guest access was closed = %d", rec.Code)
	}

	// 分类被收回后，下一次心跳就结束播放。
	mine := w.start(t, `{"itemId":101,"versionId":1002,`+playCaps+`}`, w.reader)
	if _, err := w.s.Database.Write.Exec(`UPDATE users SET policy=json_set(policy,'$.libraries',json('[2]')) WHERE username='reader'`); err != nil {
		t.Fatal(err)
	}
	if rec = request(w.h, "POST", "/api/playback/"+mine.SessionID+"/progress", `{"positionMs":5000}`, w.reader); rec.Code != 404 {
		t.Errorf("heartbeat after losing the library = %d", rec.Code)
	}
	if rec = request(w.h, "GET", mine.Stream.URL, "", w.reader); rec.Code != 404 {
		t.Errorf("stream after losing the library = %d", rec.Code)
	}
}

func TestPlaybackProxyTakesNoAddress(t *testing.T) {
	w := playFixture(t)
	target := w.remote.URL + "/" + mediaMarker + "/bravo.mp4"
	// 没有代理权限的用户：浏览器直连 .strm 里的地址。
	direct := w.start(t, `{"itemId":102,`+playCaps+`}`, w.reader)
	if !direct.Remote || direct.Proxied || direct.Stream.URL != target {
		t.Fatalf("direct = %+v", direct)
	}
	if rec := request(w.h, "GET", "/api/stream/"+direct.SessionID+"/proxy", "", w.reader); rec.Code != 404 {
		t.Errorf("proxy without permission = %d", rec.Code)
	}
	// 管理员走代理：响应里只有站内地址。
	rec := request(w.h, "POST", "/api/playback/start", `{"itemId":102,`+playCaps+`}`, w.admin)
	if rec.Code != 200 || strings.Contains(rec.Body.String(), mediaMarker) || strings.Contains(rec.Body.String(), strings.TrimPrefix(w.remote.URL, "http://")) {
		t.Fatalf("proxied start = %d %s", rec.Code, rec.Body.String())
	}
	var info playback.Info
	_ = json.Unmarshal(rec.Body.Bytes(), &info)
	if !info.Proxied || info.Stream.URL != "/api/stream/"+info.SessionID+"/proxy" {
		t.Fatalf("proxied = %+v", info)
	}
	// 请求里带什么地址都没用：转发的永远是会话里的那一个。
	for _, query := range []string{"", "?url=" + w.evil.URL, "?target=" + w.evil.URL + "&src=" + w.evil.URL + "/a.mp4", "?" + w.evil.URL} {
		rec = send(w.h, "GET", info.Stream.URL+query, "", map[string]string{"X-Proxy-Target": w.evil.URL, "Referer": w.evil.URL}, w.admin)
		if rec.Code != 200 || rec.Body.String() != "remote-bytes" {
			t.Errorf("proxy%s = %d %q", query, rec.Code, rec.Body.String())
		}
	}
	// 也没有别的路径可以拼出新的目标。
	for _, path := range []string{"/proxy/" + w.evil.URL, "/proxy/hls/index.m3u8", "/proxy/../file"} {
		// 带 // 或 .. 的路径会先被要求改走规范的写法（307），规范之后仍然是 404。
		if rec = request(w.h, "GET", "/api/stream/"+info.SessionID+path, "", w.admin); rec.Code != 404 && rec.Code != 307 {
			t.Errorf("GET %s = %d", path, rec.Code)
		}
	}
	if w.evilHits != 0 {
		t.Errorf("proxy contacted an address from the request %d times", w.evilHits)
	}
	for _, hit := range w.remoteHits {
		if hit != "/"+mediaMarker+"/bravo.mp4" {
			t.Errorf("upstream saw %s", hit)
		}
	}
	if len(w.remoteHits) != 4 {
		t.Errorf("upstream requests = %v", w.remoteHits)
	}
}

// TestResumeRowAndNextEpisode：看到一半的进"继续观看"；看完一集后，那里出现下一集。
func TestResumeRowAndNextEpisode(t *testing.T) {
	w := playFixture(t)
	resume := func() []int64 {
		t.Helper()
		home := fetch[library.Home](t, w.h, "/api/home", w.reader)
		for _, row := range home.Rows {
			if row.Key == "resume" {
				return cardIDs(row.Items)
			}
		}
		return nil
	}
	report := func(itemID int64, version, body string) {
		t.Helper()
		info := w.start(t, fmt.Sprintf(`{"itemId":%d,%s%s}`, itemID, version, playCaps), w.reader)
		for _, call := range []struct{ action, body string }{{"progress", body}, {"stop", `{"positionMs":0}`}} {
			if call.action == "stop" {
				call.body = strings.Replace(body, `,"paused":true`, "", 1)
				call.body = strings.Replace(call.body, `,"ended":true`, "", 1)
			}
			if rec := request(w.h, "POST", "/api/playback/"+info.SessionID+"/"+call.action, call.body, w.reader); rec.Code != 204 {
				t.Fatalf("%s = %d %s", call.action, rec.Code, rec.Body.String())
			}
		}
	}
	// 观看时间只精确到秒：给每次播放排上明确的先后。
	tick := 0
	play := report
	report = func(itemID int64, version, body string) {
		t.Helper()
		play(itemID, version, body)
		tick++
		if _, err := w.s.Database.Write.Exec(`UPDATE user_data SET last_played_at=? WHERE item_id=? AND user_id=(SELECT id FROM users WHERE username='reader')`, 1000+tick, itemID); err != nil {
			t.Fatal(err)
		}
	}
	if ids := resume(); ids != nil {
		t.Fatalf("resume row before any playback = %v", ids)
	}
	// 没看过的剧集：播放按钮指向第一集。
	series := fetch[library.Detail](t, w.h, "/api/items/201", w.reader)
	if series.Resume == nil || series.Resume.ItemID != 204 || series.Resume.Label != "S1 E1" || series.Resume.PositionMs != 0 {
		t.Fatalf("fresh series resume = %+v", series.Resume)
	}
	if episode := fetch[library.Detail](t, w.h, "/api/items/204", w.reader); episode.Next == nil || episode.Next.ItemID != 205 {
		t.Errorf("episode next = %+v", episode.Next)
	}

	// 第一集看到一半。
	report(204, "", `{"positionMs":700000,"paused":true}`)
	if ids := resume(); !sameIDs(ids, 204) {
		t.Fatalf("resume after half an episode = %v", ids)
	}
	if series = fetch[library.Detail](t, w.h, "/api/items/201", w.reader); series.Resume == nil || series.Resume.ItemID != 204 || series.Resume.PositionMs != 700000 {
		t.Errorf("series resume = %+v", series.Resume)
	}
	// 电影看到一半：排在更前面（更近）。
	report(101, `"versionId":1002,`, `{"positionMs":900000,"paused":true}`)
	if ids := resume(); !sameIDs(ids, 101, 204) {
		t.Fatalf("resume with a movie = %v", ids)
	}
	// 第一集看完：这部剧在"继续观看"里换成第二集，剧集的播放按钮也指向第二集。
	report(204, "", `{"positionMs":1500000,"ended":true}`)
	if ids := resume(); !sameIDs(ids, 205, 101) {
		t.Fatalf("resume after finishing an episode = %v", ids)
	}
	if series = fetch[library.Detail](t, w.h, "/api/items/201", w.reader); series.Resume == nil || series.Resume.ItemID != 205 || series.Resume.Label != "S1 E2" {
		t.Errorf("series resume after an episode = %+v", series.Resume)
	}
	// 电影看完：从"继续观看"里消失；已看标记留下。
	report(101, `"versionId":1002,`, `{"positionMs":7200000,"ended":true}`)
	if ids := resume(); !sameIDs(ids, 205) {
		t.Fatalf("resume after finishing the movie = %v", ids)
	}
	if d := fetch[library.Detail](t, w.h, "/api/items/101", w.reader); d.User == nil || !d.User.Played || d.User.PositionMs != 0 {
		t.Errorf("finished movie = %+v", d.User)
	}
	// 别人的"继续观看"不受影响。
	if home := fetch[library.Home](t, w.h, "/api/home", w.admin); home.Rows[0].Key == "resume" {
		t.Error("another account sees the reader's resume row")
	}
}
