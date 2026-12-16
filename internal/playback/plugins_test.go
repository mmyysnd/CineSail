package playback

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/mmyysnd/CineSail/internal/plugin"
)

const playbackPlugin = `
const base = () => cs.config.get('server')
module.exports = {
  resolver: { resolve(req) {
    if (req.url === 'demo://fail') throw new Error('upstream said no')
    if (req.url === 'demo://nothing') return null
    const n = (cs.storage.get('n') || 0) + 1
    cs.storage.set('n', n)
    if (req.url === 'demo://token') return { url: base() + '/guarded.mp4', headers: { 'X-Token': 't' + n }, container: 'mp4' }
    return { url: base() + '/movie.mp4?p=' + req.proxied + '&ua=' + encodeURIComponent(req.userAgent.slice(0, 7)), container: 'mp4', expiresInSec: 600 }
  } },
  subtitles: {
    search(req) {
      cs.storage.set('query', { languages: req.languages.join(',') })
      return [{ id: 'a', language: req.languages[0], title: req.title + ' / ' + req.file.name, format: 'srt', score: 90, data: { secret: 'server-side' } }]
    },
    download(c) { return { content: '1\n00:00:01,000 --> 00:00:02,000\n' + c.data.secret + '\n' } }
  },
  events: {
    'playback.started'(e) { cs.storage.set('started', e) },
    'playback.stopped'(e) { cs.storage.set('stopped', e) }
  },
  rpc: { read(key) { return cs.storage.get(key) || null } }
}`

func (w *world) withPlugin(server string) *plugin.Manager {
	w.t.Helper()
	ctx := context.Background()
	m, err := plugin.Open(ctx, plugin.Options{Database: w.db, Version: "0.1.0"})
	if err != nil {
		w.t.Fatal(err)
	}
	w.t.Cleanup(m.Close)
	var buf bytes.Buffer
	archive := zip.NewWriter(&buf)
	for name, body := range map[string]string{
		"plugin.json": `{"id":"t.play","name":"Play","version":"1.0.0","apiVersion":1,"provides":["resolver","subtitles"],"resolver":{"schemes":["demo"]},"events":["playback.started","playback.stopped"],"config":[{"key":"server","type":"text","label":"S"}]}`,
		"main.js":     playbackPlugin,
	} {
		f, _ := archive.Create(name)
		_, _ = f.Write([]byte(body))
	}
	_ = archive.Close()
	if _, err = m.Install(ctx, buf.Bytes(), false); err != nil {
		w.t.Fatal(err)
	}
	if _, err = m.SetEnabled(ctx, "t.play", true); err != nil {
		w.t.Fatal(err)
	}
	if result, err := m.SaveConfig(ctx, "t.play", map[string]any{"server": server}); err != nil || !result.OK {
		w.t.Fatalf("config: %v %+v", err, result)
	}
	w.svc.Plugins = m
	return m
}

func TestResolverPluginProvidesTheAddress(t *testing.T) {
	w := newWorld(t)
	var mu sync.Mutex
	tokens := []string{}
	upstream := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/guarded.mp4":
			mu.Lock()
			tokens = append(tokens, r.Header.Get("X-Token"))
			first := len(tokens) == 1
			mu.Unlock()
			// 第一次带来的令牌已经"过期"。
			if token := r.Header.Get("X-Token"); token == "" || first {
				http.Error(rw, "expired", http.StatusForbidden)
				return
			}
			fallthrough
		case "/movie.mp4":
			http.ServeContent(rw, r, "", time.Time{}, strings.NewReader(string(remoteBody)))
		default:
			http.NotFound(rw, r)
		}
	}))
	defer upstream.Close()
	for id, target := range map[int64]string{120: "demo://plain", 121: "demo://token", 122: "demo://fail", 123: "demo://nothing", 124: "other://x"} {
		if _, err := w.db.Write.Exec(`INSERT INTO items(id,library_id,type,path,title,sort_title,year,added_at,updated_at) VALUES(?,1,'movie',?,'Linked','linked',2020,0,0)`, id, "/m/"+target); err != nil {
			t.Fatal(err)
		}
		if _, err := w.db.Write.Exec(`INSERT INTO media_files(id,item_id,path,size,mtime,fingerprint,is_strm,target,is_default,added_at) VALUES(?,?,?,1,0,'s',1,?,1,0)`, id, id, filepath.Join(w.media, "linked.strm"), target); err != nil {
			t.Fatal(err)
		}
	}
	admin, reader := w.admin(), w.reader()

	// 没有插件认领：与以前一样。
	_, err := w.start(reader, StartRequest{ItemID: 120})
	wantError(t, err, 422, "unresolvable")
	m := w.withPlugin(upstream.URL)
	_, err = w.start(reader, StartRequest{ItemID: 124})
	wantError(t, err, 422, "unresolvable")
	// 认领的插件抛错或说不认识：解析失败。
	_, err = w.start(reader, StartRequest{ItemID: 122})
	wantError(t, err, 502, "resolver_failed")
	_, err = w.start(reader, StartRequest{ItemID: 123})
	wantError(t, err, 502, "resolver_failed")

	// 没有代理权限：浏览器直连解析出的地址，插件知道这一点，也拿到了浏览器的 User-Agent。
	info := w.mustStart(reader, 120)
	if info.Mode != "direct" || !info.Remote || info.Proxied || info.Stream.URL != upstream.URL+"/movie.mp4?p=false&ua=Mozilla" {
		t.Fatalf("direct resolved source = %+v", info)
	}
	// 有效期内再播不重新解析。
	w.mustStart(reader, 120)
	if count, _ := m.RPC(context.Background(), "t.play", "read", json.RawMessage(`"n"`), plugin.Caller{}); string(count) != "1" {
		t.Fatalf("resolver asked %s times within the validity period", count)
	}
	// 有代理权限：响应里只有站内地址。
	info = w.mustStart(admin, 120)
	if !info.Proxied || info.Stream.URL != "/api/stream/"+info.SessionID+"/proxy" {
		t.Fatalf("proxied resolved source = %+v", info)
	}
	if raw, _ := json.Marshal(info); strings.Contains(string(raw), strings.TrimPrefix(upstream.URL, "http://")) {
		t.Fatalf("proxied response leaks the resolved address: %s", raw)
	}

	// 要附带请求头的地址只能由服务器访问。
	_, err = w.start(reader, StartRequest{ItemID: 121})
	wantError(t, err, 403, "proxy_required")
	sid := w.mustStart(admin, 121).SessionID
	// 浏览器传来的任何地址都不被采用；上游拒绝了旧令牌后重新解析一次。
	req := httptest.NewRequest("GET", "/api/stream/"+sid+"/proxy?url="+url.QueryEscape("http://evil.example/x.mp4"), nil)
	req.Header.Set("X-Token", "from-browser")
	rec := httptest.NewRecorder()
	if err = w.svc.ServeProxy(rec, req, admin.Owner, sid); err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	seen := strings.Join(tokens, ",")
	mu.Unlock()
	if rec.Code != 200 || rec.Body.Len() != len(remoteBody) || !strings.HasPrefix(seen, "t") || strings.Contains(seen, "from-browser") || !strings.Contains(seen, ",") {
		t.Fatalf("relay with resolver headers: status %d, %d bytes, tokens %q", rec.Code, rec.Body.Len(), seen)
	}
	// 新地址记进了会话：下一次请求不必再解析。
	before := len(strings.Split(seen, ","))
	if err = w.svc.ServeProxy(httptest.NewRecorder(), httptest.NewRequest("GET", "/", nil), admin.Owner, sid); err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	after := len(tokens)
	mu.Unlock()
	if after != before+1 {
		t.Fatalf("refreshed address was not kept: %d -> %d upstream requests", before, after)
	}

	// 插件停用后立即失效。
	if _, err = m.SetEnabled(context.Background(), "t.play", false); err != nil {
		t.Fatal(err)
	}
	_, err = w.start(reader, StartRequest{ItemID: 121})
	wantError(t, err, 422, "unresolvable")
}

func TestOnlineSubtitlesAndPlaybackEvents(t *testing.T) {
	w := newWorld(t)
	m := w.withPlugin("http://unused.example")
	reader := w.reader()
	guest := w.guest("guest-token", "10.0.0.9")
	ctx := context.Background()
	read := func(key string) map[string]any {
		t.Helper()
		deadline := time.Now().Add(5 * time.Second)
		for {
			raw, _ := m.RPC(ctx, "t.play", "read", json.RawMessage(`"`+key+`"`), plugin.Caller{})
			out := map[string]any{}
			if _ = json.Unmarshal(raw, &out); len(out) > 0 {
				return out
			}
			if time.Now().After(deadline) {
				t.Fatalf("event %s was not delivered", key)
			}
			time.Sleep(10 * time.Millisecond)
		}
	}

	info := w.mustStart(reader, 101)
	if !info.SubtitleSearch {
		t.Fatal("a signed-in user should be offered online subtitle search")
	}
	if started := read("started"); started["itemId"] != float64(101) || started["title"] != "Feature" || started["userId"] != float64(2) || started["mode"] != "direct" || started["remote"] != false {
		t.Fatalf("playback.started = %v", started)
	}
	// 访客不能使用。
	visitor := w.mustStart(guest, 101)
	if visitor.SubtitleSearch {
		t.Fatal("guests must not be offered online subtitle search")
	}
	_, err := w.svc.SearchSubtitles(ctx, guest.Owner, visitor.SessionID, nil)
	wantError(t, err, 404, "not_found")
	// 别人的会话不行。
	_, err = w.svc.SearchSubtitles(ctx, w.admin().Owner, info.SessionID, nil)
	wantError(t, err, 404, "not_found")

	before, _ := os.ReadDir(w.media)
	for _, tc := range []struct{ site, want string }{
		{"zh-CN", "zh-Hans,en"}, {"en", "en,zh-Hans"}, {"zh-TW", "zh-Hant,zh-Hans,en"},
	} {
		if err := w.store.Set(ctx, "site.language", tc.site); err != nil {
			t.Fatal(err)
		}
		if _, err := w.svc.SearchSubtitles(ctx, reader.Owner, info.SessionID, nil); err != nil {
			t.Fatal(err)
		}
		if got := read("query")["languages"]; got != tc.want {
			t.Errorf("site %s: requested %v, want %s", tc.site, got, tc.want)
		}
	}
	hits, err := w.svc.SearchSubtitles(ctx, reader.Owner, info.SessionID, []string{"zh-Hans"})
	if got := read("query")["languages"]; got != "zh-Hans" {
		t.Errorf("explicit language overridden: %v", got)
	}
	if err != nil || len(hits) != 1 || hits[0].Title != "Feature / feature.mp4" || hits[0].Language != "zh-Hans" {
		t.Fatalf("search = %+v %v", hits, err)
	}
	if raw, _ := json.Marshal(hits); strings.Contains(string(raw), "server-side") {
		t.Fatalf("candidate data reached the browser: %s", raw)
	}
	// 候选只在给出它的那个会话里有效。
	other := w.mustStart(reader, 107)
	_, err = w.svc.DownloadSubtitle(ctx, reader.Owner, other.SessionID, hits[0].Key)
	wantError(t, err, 404, "not_found")
	track, err := w.svc.DownloadSubtitle(ctx, reader.Owner, info.SessionID, hits[0].Key)
	if err != nil || !track.External || !track.Text || track.Language != "zh-Hans" || !strings.HasPrefix(track.URL, "/api/stream/"+info.SessionID+"/subtitles/"+track.Ref+".vtt") {
		t.Fatalf("download = %+v %v", track, err)
	}
	rec := httptest.NewRecorder()
	if err = w.svc.ServeSubtitle(rec, httptest.NewRequest("GET", "/", nil), reader.Owner, info.SessionID, track.Ref+".vtt"); err != nil || !strings.Contains(rec.Body.String(), "server-side") {
		t.Fatalf("downloaded subtitle is not served in the current session: %v %q", err, rec.Body.String())
	}
	var path, source string
	if err = w.db.Read.QueryRow("SELECT path,source FROM subtitles WHERE media_file_id=1 AND source<>'local'").Scan(&path, &source); err != nil || source != "plugin:t.play" || !strings.HasPrefix(path, filepath.Join(w.db.DataDir, "metadata", "subtitles", "1")) {
		t.Fatalf("subtitle record: %q %q %v", path, source, err)
	}
	if after, _ := os.ReadDir(w.media); len(after) != len(before) {
		t.Fatal("a downloaded subtitle was written into the media folder")
	}
	// 之后所有人都能选它。
	again := w.mustStart(w.admin(), 101)
	found := false
	for _, sub := range again.Subtitles.Tracks {
		found = found || sub.Ref == track.Ref
	}
	if !found {
		t.Fatalf("downloaded subtitle missing from later sessions: %+v", again.Subtitles.Tracks)
	}

	if err = w.svc.Stop(ctx, reader.Owner, info.SessionID, Report{PositionMs: 590_000}); err != nil {
		t.Fatal(err)
	}
	if stopped := read("stopped"); stopped["itemId"] != float64(101) || stopped["positionMs"] != float64(590_000) || stopped["durationMs"] != float64(600_000) || stopped["played"] != true {
		t.Fatalf("playback.stopped = %v", stopped)
	}
}
