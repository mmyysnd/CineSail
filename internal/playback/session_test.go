package playback

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"golang.org/x/text/encoding/simplifiedchinese"

	"github.com/mmyysnd/CineSail/internal/auth"
	"github.com/mmyysnd/CineSail/internal/db"
	"github.com/mmyysnd/CineSail/internal/httpx"
	"github.com/mmyysnd/CineSail/internal/library"
	"github.com/mmyysnd/CineSail/internal/media"
	"github.com/mmyysnd/CineSail/internal/settings"
)

const worldStreams = `[{"index":0,"type":"video","codec":"h264","width":1920,"height":1080,"default":true},` +
	`{"index":1,"type":"audio","codec":"aac","channels":2,"language":"en","default":true},` +
	`{"index":2,"type":"audio","codec":"aac","channels":2,"language":"zh","default":false},` +
	`{"index":3,"type":"subtitle","codec":"subrip","language":"zh","default":false,"text":true},` +
	`{"index":4,"type":"subtitle","codec":"hdmv_pgs_subtitle","language":"en","default":false}]`

// world 是播放测试用的一个小片库：真实的 SQLite、临时目录里的文件、一个本机的"远端"服务，以及一只可以拨动的钟。
type world struct {
	t      *testing.T
	svc    *Service
	db     *db.DB
	store  *settings.Store
	now    time.Time
	media  string
	remote *httptest.Server
	// 远端服务收到的请求。
	mu   sync.Mutex
	hits []*http.Request
}

var remoteBody = []byte(strings.Repeat("0123456789", 100))

func newWorld(t *testing.T) *world {
	t.Helper()
	ctx := context.Background()
	database, err := db.Open(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { database.Close() })
	store, err := settings.New(ctx, database)
	if err != nil {
		t.Fatal(err)
	}
	media := filepath.Join(t.TempDir(), "private-playback-fixtures")
	if err := os.Mkdir(media, 0o700); err != nil {
		t.Fatal(err)
	}
	w := &world{t: t, db: database, store: store, now: time.Unix(1_700_000_000, 0), media: media}
	w.remote = httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		w.mu.Lock()
		w.hits = append(w.hits, r.Clone(context.Background()))
		w.mu.Unlock()
		switch r.URL.Path {
		case "/movie.mp4":
			rw.Header().Set("Set-Cookie", "upstream=1")
			rw.Header().Set("X-Upstream-Secret", "hidden")
			rw.Header().Set("Content-Type", "application/octet-stream")
			http.ServeContent(rw, r, "", time.Time{}, strings.NewReader(string(remoteBody)))
		case "/moved.mp4":
			http.Redirect(rw, r, "/movie.mp4", http.StatusFound)
		default:
			http.Error(rw, "gone", http.StatusGone)
		}
	}))
	t.Cleanup(w.remote.Close)
	w.svc = &Service{Catalog: &library.Service{Database: database}, Settings: store, sessions: map[string]*session{}, now: func() time.Time { return w.now }, upstream: newUpstream(), stop: make(chan struct{})}

	file := func(name string) string {
		path := filepath.Join(w.media, name)
		if err := os.WriteFile(path, []byte("media:"+name+":"+strings.Repeat("x", 200)), 0o600); err != nil {
			t.Fatal(err)
		}
		return path
	}
	gbk, err := simplifiedchinese.GBK.NewEncoder().String("1\r\n00:00:01,000 --> 00:00:03,000\r\n你好，世界\r\n")
	if err != nil {
		t.Fatal(err)
	}
	subtitle := filepath.Join(w.media, "feature.zh.srt")
	if err := os.WriteFile(subtitle, []byte(gbk), 0o600); err != nil {
		t.Fatal(err)
	}
	exec := func(query string, args ...any) {
		t.Helper()
		if _, err := database.Write.ExecContext(ctx, query, args...); err != nil {
			t.Fatal(err)
		}
	}
	exec(`INSERT INTO users(id,username,display_name,password_hash,role,policy,created_at) VALUES(1,'admin','Admin','x','admin','{}',0),(2,'reader','Reader','x','user','{}',0),(3,'other','Other','x','user','{}',0)`)
	exec(`INSERT INTO libraries(id,name,kind,position,created_at) VALUES(1,'电影','movie',0,0),(2,'剧集','series',1,0),(3,'私藏','movie',2,0)`)
	exec(`INSERT INTO items(id,library_id,type,path,title,sort_title,year,added_at,updated_at) VALUES
(101,1,'movie','/m/101','Feature','feature',2020,0,0),(102,1,'movie','/m/102','Matroska','matroska',2020,0,0),(103,1,'movie','/m/103','Old','old',2001,0,0),
(104,1,'movie','/m/104','Remote','remote',2020,0,0),(105,1,'movie','/m/105','Gone','gone',2020,0,0),(106,1,'movie','/m/106','Link','link',2020,0,0),
(107,1,'movie','/m/107','Short','short',2020,0,0),(108,1,'movie','/m/108','Tracks','tracks',2020,0,0),(109,1,'movie','/m/109','Playlist','playlist',2020,0,0),
(110,1,'movie','/m/110','Moved','moved',2020,0,0),(301,3,'movie','/m/301','Secret','secret',2020,0,0)`)
	exec(`INSERT INTO items(id,library_id,parent_id,series_id,type,path,title,sort_title,season_number,episode_number,added_at,updated_at) VALUES
(201,2,NULL,NULL,'series','/s/201','Show','show',NULL,NULL,0,0),
(202,2,201,201,'season','/s/202','Season 1','season 1',1,NULL,0,0),(203,2,201,201,'season','/s/203','Specials','specials',0,NULL,0,0),
(211,2,202,201,'episode','/s/211','Pilot','pilot',1,1,0,0),(212,2,202,201,'episode','/s/212','Second','second',1,2,0,0),(213,2,203,201,'episode','/s/213','Extra','extra',0,1,0,0)`)
	local := func(id, item int64, name, container, video, audio string, duration int64, streams any) {
		exec(`INSERT INTO media_files(id,item_id,path,size,mtime,fingerprint,is_default,container,duration_ms,bitrate,width,height,video_codec,bit_depth,hdr,audio_codec,streams,probed_at,added_at)
VALUES(?,?,?,1,0,?,1,?,?,4000000,1920,1080,?,8,'',?,?,1,0)`, id, item, file(name), "fp"+name, container, duration, video, audio, streams)
	}
	local(1, 101, "feature.mp4", "mp4", "h264", "aac", 600_000, nil)
	local(2, 102, "matroska.mkv", "mkv", "h264", "aac", 600_000, nil)
	local(3, 103, "old.avi", "avi", "mpeg4", "mp3", 600_000, nil)
	local(7, 107, "short.mp4", "mp4", "h264", "aac", 30_000, nil)
	local(8, 108, "tracks.mp4", "mp4", "h264", "aac", 600_000, worldStreams)
	local(11, 211, "s01e01.mp4", "mp4", "h264", "aac", 120_000, nil)
	local(12, 212, "s01e02.mp4", "mp4", "h264", "aac", 120_000, nil)
	local(13, 213, "s00e01.mp4", "mp4", "h264", "aac", 120_000, nil)
	local(31, 301, "secret.mp4", "mp4", "h264", "aac", 600_000, nil)
	exec(`INSERT INTO media_files(id,item_id,path,size,mtime,fingerprint,is_default,container,duration_ms,video_codec,audio_codec,probed_at,added_at) VALUES(5,105,?,1,0,'fp5',1,'mp4',600000,'h264','aac',1,0)`, filepath.Join(w.media, "not-there.mp4"))
	strm := func(id, item int64, target string, kind any) {
		exec(`INSERT INTO media_files(id,item_id,path,size,mtime,fingerprint,is_strm,target,target_kind,is_default,added_at) VALUES(?,?,?,1,0,'s',1,?,?,1,0)`, id, item, filepath.Join(w.media, "x.strm"), target, kind)
	}
	strm(4, 104, w.remote.URL+"/movie.mp4", "http")
	strm(6, 106, "magnet:?xt=urn:btih:abc", nil)
	strm(9, 109, w.remote.URL+"/vod/index.m3u8", "hls")
	strm(10, 110, w.remote.URL+"/moved.mp4", "http")
	exec(`INSERT INTO subtitles(id,media_file_id,path,format,language,title,is_default) VALUES(9,1,?,'srt','zh','中文',1)`, subtitle)
	return w
}

// 测试里的三种人。
func (w *world) caller(userID int64, policy auth.Policy) Caller {
	w.t.Helper()
	viewer, err := w.svc.Catalog.Viewer(context.Background(), userID, userID == 1, policy)
	if err != nil {
		w.t.Fatal(err)
	}
	return Caller{Owner: Owner{UserID: userID, IP: "10.0.0.1"}, Viewer: viewer, Policy: policy, UserAgent: "Mozilla/5.0 (Windows NT 10.0) Chrome/130.0 Safari/537.36"}
}

func (w *world) admin() Caller { return w.caller(1, auth.AdminPolicy()) }

func (w *world) reader() Caller {
	policy := auth.DefaultPolicy()
	policy.Libraries = json.RawMessage(`[1,2]`)
	return w.caller(2, policy)
}

func (w *world) guest(token, ip string) Caller {
	c := w.reader()
	c.Viewer.UserID = 0
	c.Owner = Owner{Guest: token, IP: ip}
	return c
}

func (w *world) start(c Caller, req StartRequest) (Info, error) {
	w.t.Helper()
	if req.Caps.Containers == nil {
		req.Caps = chrome
	}
	return w.svc.Start(context.Background(), c, req)
}

func (w *world) mustStart(c Caller, itemID int64) Info {
	w.t.Helper()
	info, err := w.start(c, StartRequest{ItemID: itemID})
	if err != nil {
		w.t.Fatalf("start %d: %v", itemID, err)
	}
	return info
}

// beat 把钟拨快 seconds 秒，然后上报一次进度。
func (w *world) beat(c Caller, sid string, seconds int, report Report) error {
	w.now = w.now.Add(time.Duration(seconds) * time.Second)
	return w.svc.Progress(context.Background(), c.Owner, sid, report, nil)
}

type row struct {
	found                    bool
	position, duration, file int64
	played                   bool
	count                    int
	subtitle                 string
	hasHistory               bool
}

func (w *world) row(userID, itemID int64) row {
	w.t.Helper()
	var r row
	var last, file *int64
	var sub *string
	err := w.db.Read.QueryRow(`SELECT position_ms,duration_ms,played,play_count,last_played_at,media_file_id,subtitle_ref FROM user_data WHERE user_id=? AND item_id=?`, userID, itemID).
		Scan(&r.position, &r.duration, &r.played, &r.count, &last, &file, &sub)
	if err != nil {
		return row{}
	}
	r.found, r.hasHistory = true, last != nil
	if file != nil {
		r.file = *file
	}
	if sub != nil {
		r.subtitle = *sub
	}
	return r
}

func wantError(t *testing.T, err error, status int, code string) *httpx.APIError {
	t.Helper()
	var apiErr *httpx.APIError
	if !errors.As(err, &apiErr) || apiErr.Status != status || apiErr.Code != code {
		t.Fatalf("error = %v, want %d %s", err, status, code)
	}
	return apiErr
}

func TestStartOutcomes(t *testing.T) {
	w := newWorld(t)
	admin, reader := w.admin(), w.reader()

	// 本地 MP4：直接播放，地址是站内的流接口，响应里没有文件路径。
	info := w.mustStart(reader, 101)
	if info.Mode != "direct" || info.Remote || info.Proxied || info.Stream.Type != "file" || info.Stream.URL != "/api/stream/"+info.SessionID+"/file" || len(info.SessionID) != 32 {
		t.Fatalf("local direct = %+v", info)
	}
	if info.DurationMs != 600_000 || info.HeartbeatSec != 10 || info.Item.Title != "Feature" || len(info.Versions) != 1 || info.Video == nil || info.Video.Codec != "h264" {
		t.Errorf("info = %+v", info)
	}
	raw, err := json.Marshal(info)
	if err != nil {
		t.Fatal(err)
	}
	for _, private := range []string{filepath.Base(w.media), "feature.mp4", "feature.zh.srt", "/m/101"} {
		if strings.Contains(string(raw), private) {
			t.Errorf("response leaks %q: %s", private, raw)
		}
	}
	// 标记为默认的外挂字幕自动选中，并带着可以直接交给播放器的地址。
	if len(info.Subtitles.Tracks) != 1 || info.Subtitles.Selected != "x:9" || !strings.HasPrefix(info.Subtitles.Tracks[0].URL, "/api/stream/"+info.SessionID+"/subtitles/x:9.vtt?v=") {
		t.Errorf("subtitles = %+v", info.Subtitles)
	}

	// 需要服务器处理的片源：权限不够时说缺哪一项；权限够时如实说服务器现在处理不了。
	_, err = w.start(reader, StartRequest{ItemID: 102})
	if detail := wantError(t, err, 503, "ffmpeg_missing").Detail; detail["need"] != "remux" {
		t.Errorf("mkv detail = %v", detail)
	}
	direct := reader
	direct.Policy.Remux, direct.Policy.AudioTranscode = false, false
	_, err = w.start(direct, StartRequest{ItemID: 102})
	if detail := wantError(t, err, 403, "transcode_required").Detail; detail["need"] != "remux" {
		t.Errorf("mkv without remux detail = %v", detail)
	}
	_, err = w.start(reader, StartRequest{ItemID: 103})
	if detail := wantError(t, err, 403, "transcode_required").Detail; detail["need"] != "video" {
		t.Errorf("avi detail = %v", detail)
	}
	_, err = w.start(admin, StartRequest{ItemID: 103})
	if detail := wantError(t, err, 503, "ffmpeg_missing").Detail; detail["need"] != "video" {
		t.Errorf("avi as admin detail = %v", detail)
	}

	_, err = w.start(reader, StartRequest{ItemID: 105})
	wantError(t, err, 404, "source_missing")
	_, err = w.start(reader, StartRequest{ItemID: 106})
	wantError(t, err, 422, "unresolvable")
	// 剧集本身不能播放；看不到的分类里的条目与不存在的一样。
	_, err = w.start(reader, StartRequest{ItemID: 201})
	wantError(t, err, 404, "not_found")
	_, err = w.start(reader, StartRequest{ItemID: 301})
	wantError(t, err, 404, "not_found")
	if w.mustStart(admin, 301).Mode != "direct" {
		t.Error("admin cannot play the private item")
	}
	for _, bad := range []StartRequest{{ItemID: 0}, {ItemID: 101, Quality: "8k"}, {ItemID: 101, FailedMode: "video"}, {ItemID: 101, FailedMode: "nope"}, {ItemID: 101, VersionID: 999}, {ItemID: 101, Subtitle: "x:999"}} {
		if _, err = w.start(reader, bad); err == nil {
			t.Errorf("request %+v accepted", bad)
		} else {
			wantError(t, err, 400, "bad_request")
		}
	}
}

func TestStartRemote(t *testing.T) {
	w := newWorld(t)
	admin, reader := w.admin(), w.reader()
	target := w.remote.URL + "/movie.mp4"

	// 代理关闭：浏览器直连，地址就是 .strm 里的那一个。
	info := w.mustStart(reader, 104)
	if info.Mode != "direct" || !info.Remote || info.Proxied || info.Stream.URL != target {
		t.Fatalf("remote without proxy = %+v", info)
	}
	// 代理开启：响应里只有站内地址，远端地址一个字都不出现。
	info = w.mustStart(admin, 104)
	if !info.Remote || !info.Proxied || info.Stream.URL != "/api/stream/"+info.SessionID+"/proxy" {
		t.Fatalf("remote with proxy = %+v", info)
	}
	if raw, _ := json.Marshal(info); strings.Contains(string(raw), strings.TrimPrefix(w.remote.URL, "http://")) {
		t.Errorf("proxied response leaks the remote address: %s", raw)
	}
	// 站点走 HTTPS 而远端是 HTTP：没有代理权限就播不了。
	secure := reader
	secure.Secure = true
	_, err := w.start(secure, StartRequest{ItemID: 104})
	wantError(t, err, 403, "proxy_required")

	// 远端 HLS：浏览器能播时直连；不能播，或要经服务器中继时，需要服务器处理。
	hls := Capabilities{Containers: []string{"mp4", "hls-native"}, Video: chrome.Video, Audio: chrome.Audio}
	info, err = w.start(reader, StartRequest{ItemID: 109, Caps: hls})
	if err != nil || info.Stream.Type != "hls" || info.Stream.URL != w.remote.URL+"/vod/index.m3u8" {
		t.Fatalf("remote hls = %+v, %v", info, err)
	}
	_, err = w.start(reader, StartRequest{ItemID: 109, Caps: Capabilities{Containers: []string{"mp4"}}})
	wantError(t, err, 503, "ffmpeg_missing")
	info, err = w.start(admin, StartRequest{ItemID: 109, Caps: hls})
	if err != nil || !info.Proxied || !strings.HasSuffix(info.Stream.URL, "/proxy/hls/index.m3u8") {
		t.Fatalf("proxied HLS needs no FFmpeg: %+v %v", info, err)
	}

	// 直接播放失败后再来：地址还通，说明确实需要服务器处理；地址不通，就说片源没有响应。
	_, err = w.start(reader, StartRequest{ItemID: 104, FailedMode: "direct"})
	wantError(t, err, 503, "ffmpeg_missing")
	w.remote.Close()
	_, err = w.start(reader, StartRequest{ItemID: 104, FailedMode: "direct"})
	wantError(t, err, 502, "source_unreachable")
}

func TestPreferredAudioLanguage(t *testing.T) {
	tracks := []media.Stream{{Language: "zh-Hans"}, {Language: "zh"}, {Language: "zh-Hant"}, {Language: "zh-HK"}, {Language: "en-US"}}
	for _, tc := range []struct {
		tag    string
		tracks []media.Stream
		want   *media.Stream
	}{
		{"ZH_TW", tracks, &tracks[2]}, {"zh-MO", tracks, &tracks[2]},
		{"zh-Hans-TW", tracks, &tracks[0]}, {"zh-Hant", tracks[:2], &tracks[1]},
		{"zh-SG", tracks[1:], &tracks[1]}, {"zh-Hant", tracks[:1], &tracks[0]},
		{"zh", tracks, &tracks[0]}, {"EN", tracks, &tracks[4]},
		{"ja", tracks, nil}, {"", tracks, nil},
	} {
		got := preferredTrack(tc.tracks, tc.tag, func(t media.Stream) string { return t.Language })
		if got != tc.want {
			t.Errorf("%s: got %v, want %v", tc.tag, got, tc.want)
		}
	}
}

func TestStartChineseSubtitles(t *testing.T) {
	w := newWorld(t)
	// 文件已有一条默认通用中文轨，后面才是明确标注脚本的轨道。
	for i, tag := range []string{"zh-Hans", "zh-Hant"} {
		if _, err := w.db.Write.Exec(`INSERT INTO subtitles(id,media_file_id,path,format,language,is_default)
			VALUES(?,1,?,'srt',?,0)`, 10+i, filepath.Join(w.media, "feature."+tag+".srt"), tag); err != nil {
			t.Fatal(err)
		}
	}
	for _, tc := range []struct{ pref, explicit, want string }{
		{"zh-TW", "", "x:11"}, {"ZH_Hant_CN", "", "x:11"}, {"zh-SG", "", "x:10"},
		{"zh-TW", "x:10", "x:10"}, {"zh-TW", "off", "off"},
	} {
		info, err := w.start(w.reader(), StartRequest{ItemID: 101, Subtitle: tc.explicit, Prefs: Prefs{SubtitleLang: tc.pref}})
		if err != nil || info.Subtitles.Selected != tc.want {
			t.Errorf("%+v: got %q, %v", tc, info.Subtitles.Selected, err)
		}
	}
	// 从另一版本切过来时，按新文件的语言选轨，不沿用旧文件的轨道编号。
	if _, err := w.db.Write.Exec("UPDATE media_files SET item_id=101, is_default=0 WHERE id=7"); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		caller Caller
		want   string
	}{
		{w.guest("viewer", "10.0.0.9"), "x:11"},
		{w.reader(), "off"}, // 上面已明确关闭字幕，优先于本机偏好
	} {
		start, err := w.start(tc.caller, StartRequest{ItemID: 101, VersionID: 7})
		if err != nil {
			t.Fatal(err)
		}
		next, err := w.svc.Switch(context.Background(), tc.caller, start.SessionID, SwitchRequest{
			VersionID: 1, Caps: chrome, Prefs: Prefs{SubtitleLang: "zh-TW"},
		})
		if err != nil || next.Subtitles.Selected != tc.want {
			t.Fatalf("version switch: got %q, want %q, %v", next.Subtitles.Selected, tc.want, err)
		}
	}
}

func TestStartSelections(t *testing.T) {
	w := newWorld(t)
	admin, reader := w.admin(), w.reader()
	index := func(n int) *int { return &n }

	info := w.mustStart(reader, 108)
	if info.Audio.Index != 1 || len(info.Audio.Tracks) != 2 || len(info.Subtitles.Tracks) != 2 || info.Subtitles.Selected != "off" {
		t.Fatalf("tracks = %+v %+v", info.Audio, info.Subtitles)
	}
	// 内嵌字幕列在清单里，但没有可以直接用的地址。
	for _, track := range info.Subtitles.Tracks {
		if track.URL != "" {
			t.Errorf("embedded subtitle %s carries a url", track.Ref)
		}
	}
	// 语言偏好选中的音轨不该让本来能播的视频播不了：退回默认音轨。
	info, err := w.start(reader, StartRequest{ItemID: 108, Prefs: Prefs{AudioLang: "zh-CN"}})
	if err != nil || info.Mode != "direct" || info.Audio.Index != 1 {
		t.Fatalf("preferred audio = %+v, %v", info.Audio, err)
	}
	// 明确指定的音轨必须照办。
	_, err = w.start(reader, StartRequest{ItemID: 108, AudioIndex: index(2)})
	if detail := wantError(t, err, 503, "ffmpeg_missing").Detail; detail["need"] != "remux" {
		t.Errorf("second audio detail = %v", detail)
	}
	_, err = w.start(reader, StartRequest{ItemID: 108, AudioIndex: index(7)})
	wantError(t, err, 400, "bad_request")
	// 内嵌文本字幕要服务器提取；图形字幕要烧进画面——没有视频转码权限时放弃字幕，视频照常播放。
	_, err = w.start(reader, StartRequest{ItemID: 108, Subtitle: "e:3"})
	wantError(t, err, 503, "ffmpeg_missing")
	info, err = w.start(reader, StartRequest{ItemID: 108, Subtitle: "e:4"})
	if err != nil || info.Mode != "direct" || info.Subtitles.Selected != "off" {
		t.Fatalf("graphic subtitle without permission = %+v, %v", info.Subtitles, err)
	}
	_, err = w.start(admin, StartRequest{ItemID: 108, Subtitle: "e:4"})
	if detail := wantError(t, err, 503, "ffmpeg_missing").Detail; detail["need"] != "video" {
		t.Errorf("graphic subtitle detail = %v", detail)
	}
	// 字幕的语言偏好：关闭优先于默认字幕；指定语言时选对应的外挂字幕。
	if info, _ = w.start(reader, StartRequest{ItemID: 101, Prefs: Prefs{SubtitleLang: "off"}}); info.Subtitles.Selected != "off" {
		t.Errorf("subtitle preference off → %s", info.Subtitles.Selected)
	}
	if info, _ = w.start(reader, StartRequest{ItemID: 101, Prefs: Prefs{SubtitleLang: "zh-Hans"}}); info.Subtitles.Selected != "x:9" {
		t.Errorf("subtitle preference zh → %s", info.Subtitles.Selected)
	}
	if info, _ = w.start(reader, StartRequest{ItemID: 101, Prefs: Prefs{SubtitleLang: "en"}}); info.Subtitles.Selected != "x:9" {
		t.Errorf("subtitle preference en → %s", info.Subtitles.Selected)
	}
	if info, err = w.start(reader, StartRequest{ItemID: 101, Prefs: Prefs{Quality: "480p"}}); err != nil || info.Mode != "direct" {
		t.Fatalf("an earlier account's quality preference blocked a direct file: %v %v", info, err)
	}

	// 分集：标题是剧集名，副标题带季集号；下一集按顺序取，特别篇不参与接续。
	info = w.mustStart(reader, 211)
	if info.Item.Title != "Show" || info.Item.Subtitle != "S1 E1　Pilot" || info.Item.SeriesID != 201 || info.Item.Next == nil || info.Item.Next.ItemID != 212 || info.Item.Next.Title != "S1 E2　Second" {
		t.Errorf("episode = %+v next %+v", info.Item, info.Item.Next)
	}
	if info = w.mustStart(reader, 212); info.Item.Next != nil {
		t.Errorf("last episode has next %+v", info.Item.Next)
	}
	if info = w.mustStart(reader, 213); info.Item.Next != nil {
		t.Errorf("special has next %+v", info.Item.Next)
	}
}

// TestProgressRules 核对不记续播、保存位置和标为已看的三档边界。
func TestProgressRules(t *testing.T) {
	w := newWorld(t)
	reader := w.reader()
	sid := w.mustStart(reader, 101).SessionID

	// 位置不足 60 秒、累计观看也不足 60 秒：什么都不记。
	if err := w.beat(reader, sid, 10, Report{PositionMs: 30_000}); err != nil {
		t.Fatal(err)
	}
	if w.row(2, 101).found {
		t.Fatal("a glance was recorded")
	}
	// 位置仍不足 60 秒，但累计看够了 60 秒：进观看历史，不留续播位置。
	for i := 0; i < 6; i++ {
		if err := w.beat(reader, sid, 10, Report{PositionMs: 59_999}); err != nil {
			t.Fatal(err)
		}
	}
	if r := w.row(2, 101); !r.found || !r.hasHistory || r.position != 0 || r.played || r.count != 0 {
		t.Fatalf("watched a minute near the start: %+v", r)
	}
	// 60 秒整：开始保存续播位置。
	_ = w.beat(reader, sid, 10, Report{PositionMs: 60_000})
	if r := w.row(2, 101); r.position != 60_000 || r.played || r.duration != 600_000 || r.file != 1 || r.subtitle != "x:9" {
		t.Fatalf("at 60s: %+v", r)
	}
	// 差一毫秒到 90%：仍是续播位置。
	_ = w.beat(reader, sid, 10, Report{PositionMs: 539_999})
	if r := w.row(2, 101); r.position != 539_999 || r.played {
		t.Fatalf("just under 90%%: %+v", r)
	}
	// 90% 整：标记已看，位置归零，播放次数加一；同一次播放不重复计数。
	_ = w.beat(reader, sid, 10, Report{PositionMs: 540_000})
	if r := w.row(2, 101); r.position != 0 || !r.played || r.count != 1 {
		t.Fatalf("at 90%%: %+v", r)
	}
	_ = w.beat(reader, sid, 10, Report{PositionMs: 590_000})
	if err := w.svc.Stop(context.Background(), reader.Owner, sid, Report{PositionMs: 600_000}); err != nil {
		t.Fatal(err)
	}
	if r := w.row(2, 101); r.position != 0 || !r.played || r.count != 1 {
		t.Fatalf("after finishing: %+v", r)
	}
	// 再看一遍并播到结尾：播放次数再加一。看完之后的起始位置是开头。
	info := w.mustStart(reader, 101)
	if info.StartMs != 0 {
		t.Errorf("start after finishing = %d", info.StartMs)
	}
	_ = w.beat(reader, info.SessionID, 10, Report{PositionMs: 600_000, Ended: true})
	if r := w.row(2, 101); !r.played || r.count != 2 {
		t.Fatalf("second run: %+v", r)
	}
	// 已看的条目再看一部分：保留已看，同时有续播位置。
	info = w.mustStart(reader, 101)
	_ = w.beat(reader, info.SessionID, 10, Report{PositionMs: 100_000})
	if r := w.row(2, 101); !r.played || r.position != 100_000 || r.count != 2 {
		t.Fatalf("rewatching: %+v", r)
	}

	// 很短的视频也能看完：播到结尾，或位置过了 90%。
	short := w.mustStart(reader, 107).SessionID
	_ = w.beat(reader, short, 10, Report{PositionMs: 27_000})
	if r := w.row(2, 107); !r.played || r.position != 0 || r.count != 1 {
		t.Fatalf("short clip: %+v", r)
	}
}

func TestProgressWritesAndResume(t *testing.T) {
	w := newWorld(t)
	reader := w.reader()
	ctx := context.Background()

	// 写库有节流：10 秒内的第二次上报不写；暂停时立即写。
	sid := w.mustStart(reader, 101).SessionID
	_ = w.beat(reader, sid, 3, Report{PositionMs: 100_000})
	if w.row(2, 101).found {
		t.Fatal("progress written before the interval")
	}
	_ = w.beat(reader, sid, 3, Report{PositionMs: 103_000, Paused: true, Subtitle: "off"})
	if r := w.row(2, 101); r.position != 103_000 || r.subtitle != "off" {
		t.Fatalf("paused: %+v", r)
	}
	// 结束时立即写；会话随即消失。
	if err := w.svc.Stop(ctx, reader.Owner, sid, Report{PositionMs: 200_000}); err != nil {
		t.Fatal(err)
	}
	if r := w.row(2, 101); r.position != 200_000 {
		t.Fatalf("stopped: %+v", r)
	}
	wantError(t, w.svc.Stop(ctx, reader.Owner, sid, Report{}), 404, "not_found")

	// 续播：从保存的位置开始，沿用上次的字幕选择；请求里给了位置就用请求里的。
	info := w.mustStart(reader, 101)
	if info.StartMs != 200_000 || info.Subtitles.Selected != "off" {
		t.Fatalf("resume = %d, subtitle %s", info.StartMs, info.Subtitles.Selected)
	}
	zero := int64(0)
	if info, _ = w.start(reader, StartRequest{ItemID: 101, StartMs: &zero}); info.StartMs != 0 {
		t.Errorf("explicit start = %d", info.StartMs)
	}
	// 自动续播离结尾不足 60 秒才从头；主动选择时间（含短片断线恢复）保留原位置。
	late := int64(545_000)
	if info, _ = w.start(reader, StartRequest{ItemID: 101, StartMs: &late}); info.StartMs != late {
		t.Errorf("start near the end = %d", info.StartMs)
	}

	// 长时间没有任何活动的会话被销毁，销毁前把进度存好。
	sid = w.mustStart(reader, 108).SessionID
	_ = w.beat(reader, sid, 3, Report{PositionMs: 150_000})
	w.now = w.now.Add(idleLifetime + time.Second)
	w.svc.sweep()
	if r := w.row(2, 108); r.position != 150_000 {
		t.Fatalf("swept session: %+v", r)
	}
	wantError(t, w.beat(reader, sid, 1, Report{PositionMs: 151_000}), 404, "not_found")

	// 访客不留任何记录。
	guest := w.guest("0123456789abcdef0123456789abcdef", "10.0.0.9")
	sid = w.mustStart(guest, 101).SessionID
	_ = w.beat(guest, sid, 10, Report{PositionMs: 300_000, Paused: true})
	if err := w.svc.Stop(ctx, guest.Owner, sid, Report{PositionMs: 400_000}); err != nil {
		t.Fatal(err)
	}
	var rows int
	if err := w.db.Read.QueryRow(`SELECT count(*) FROM user_data WHERE user_id NOT IN (2)`).Scan(&rows); err != nil || rows != 0 {
		t.Fatalf("guest left %d rows, %v", rows, err)
	}

	// 条目被收回后，下一次心跳就结束会话。
	sid = w.mustStart(reader, 101).SessionID
	hidden := func(int64) (bool, error) { return false, nil }
	w.now = w.now.Add(10 * time.Second)
	wantError(t, w.svc.Progress(ctx, reader.Owner, sid, Report{PositionMs: 1}, hidden), 404, "not_found")
	if _, err := w.svc.touch(reader.Owner, sid); err == nil {
		t.Error("session survived losing access")
	}
}

func TestShortPlaybackRemembersSelectionWithoutAddingHistory(t *testing.T) {
	w := newWorld(t)
	reader := w.reader()
	info := w.mustStart(reader, 101)
	err := w.beat(reader, info.SessionID, 2, Report{PositionMs: 2000, Paused: true, Subtitle: "off"})
	if err != nil {
		t.Fatal(err)
	}
	if saved := w.row(2, 101); saved.hasHistory || saved.position != 0 || saved.subtitle != "off" {
		t.Fatal(saved)
	}
	if next := w.mustStart(reader, 101); next.Subtitles.Selected != "off" {
		t.Fatal(next.Subtitles)
	}
}

func TestExplicitSubtitleOnStartAndDuringPlayback(t *testing.T) {
	w := newWorld(t)
	reader := w.reader()

	// 详情页选好"关闭"后直接起播：即使立刻退出，也会记住选择且不写入观看历史。
	info, err := w.start(reader, StartRequest{ItemID: 101, Subtitle: "off"})
	if err != nil || info.Subtitles.Selected != "off" {
		t.Fatalf("start off = %+v, %v", info.Subtitles, err)
	}
	if saved := w.row(2, 101); !saved.found || saved.hasHistory || saved.position != 0 || saved.file != 1 || saved.subtitle != "off" {
		t.Fatalf("after explicit off start: %+v", saved)
	}

	// 播放中（未暂停、未满 10 秒节流窗口）切换为开启字幕：同样立刻记住字幕，不提前写入进度或观看历史。
	if err = w.beat(reader, info.SessionID, 2, Report{PositionMs: 120_000, Subtitle: "x:9"}); err != nil {
		t.Fatal(err)
	}
	if saved := w.row(2, 101); saved.hasHistory || saved.position != 0 || saved.subtitle != "x:9" {
		t.Fatalf("after unpaused subtitle switch: %+v", saved)
	}

	// 详情页再显式选择该字幕起播：覆盖任何其它偏好直接生效。
	again, err := w.start(reader, StartRequest{ItemID: 101, Subtitle: "x:9", Prefs: Prefs{SubtitleLang: "off"}})
	if err != nil || again.Subtitles.Selected != "x:9" {
		t.Fatalf("explicit track overrides off pref = %+v, %v", again.Subtitles, err)
	}
}

func TestSessionOwnership(t *testing.T) {
	w := newWorld(t)
	reader := w.reader()
	other := w.caller(3, reader.Policy)
	guestA, guestB := w.guest(strings.Repeat("a", 32), "10.0.0.5"), w.guest(strings.Repeat("b", 32), "10.0.0.5")
	ctx := context.Background()

	mine := w.mustStart(reader, 101).SessionID
	theirs := w.mustStart(guestA, 101).SessionID
	denied := func(name string, owner Owner, sid string) {
		t.Helper()
		if _, err := w.svc.touch(owner, sid); err == nil {
			t.Errorf("%s: stream allowed", name)
		} else {
			wantError(t, err, 404, "not_found")
		}
		wantError(t, w.svc.Progress(ctx, owner, sid, Report{PositionMs: 1}, nil), 404, "not_found")
		wantError(t, w.svc.Stop(ctx, owner, sid, Report{}), 404, "not_found")
		rec := httptest.NewRecorder()
		wantError(t, w.svc.ServeFile(rec, httptest.NewRequest("GET", "/", nil), owner, sid), 404, "not_found")
		if _, err := w.svc.Switch(ctx, Caller{Owner: owner, Viewer: reader.Viewer, Policy: reader.Policy}, sid, SwitchRequest{Caps: chrome}); err == nil {
			t.Errorf("%s: switch allowed", name)
		}
	}
	denied("another user", other.Owner, mine)
	denied("a guest", guestA.Owner, mine)
	denied("a guest without cookie", Owner{IP: "10.0.0.5"}, mine)
	denied("another guest", guestB.Owner, theirs)
	denied("a guest without cookie on a guest session", Owner{IP: "10.0.0.5"}, theirs)
	denied("a signed-in user on a guest session", reader.Owner, theirs)
	denied("unknown session", reader.Owner, strings.Repeat("0", 32))
	// 所有者自己可以用。
	if _, err := w.svc.touch(reader.Owner, mine); err != nil {
		t.Errorf("owner denied: %v", err)
	}
	if _, err := w.svc.touch(guestA.Owner, theirs); err != nil {
		t.Errorf("guest owner denied: %v", err)
	}
	// 过期的会话与不存在的一样。
	w.now = w.now.Add(idleLifetime + time.Second)
	if _, err := w.svc.touch(reader.Owner, mine); err == nil {
		t.Error("expired session still usable")
	}
}

func TestStreamLimits(t *testing.T) {
	w := newWorld(t)
	reader := w.reader()
	reader.Policy.MaxStreams = 2
	first := w.mustStart(reader, 101).SessionID
	w.mustStart(reader, 107)
	_, err := w.start(reader, StartRequest{ItemID: 108})
	wantError(t, err, 429, "stream_limit")
	// 别的账户不受影响。
	other := w.caller(3, reader.Policy)
	w.mustStart(other, 101)
	// 结束一个之后可以再开。
	if err = w.svc.Stop(context.Background(), reader.Owner, first, Report{}); err != nil {
		t.Fatal(err)
	}
	w.mustStart(reader, 108)
	_, err = w.start(reader, StartRequest{ItemID: 101})
	wantError(t, err, 429, "stream_limit")
	// 90 秒没有心跳也没有流请求的会话不再占名额。
	w.now = w.now.Add(activeWindow + time.Second)
	w.mustStart(reader, 101)

	// 访客按来源 IP 计数。
	guestA, guestB := w.guest(strings.Repeat("a", 32), "10.0.0.5"), w.guest(strings.Repeat("b", 32), "10.0.0.5")
	guestA.Policy.MaxStreams, guestB.Policy.MaxStreams = 1, 1
	w.mustStart(guestA, 101)
	_, err = w.start(guestB, StartRequest{ItemID: 101})
	wantError(t, err, 429, "stream_limit")
	elsewhere := w.guest(strings.Repeat("c", 32), "10.0.0.6")
	elsewhere.Policy.MaxStreams = 1
	w.mustStart(elsewhere, 101)

	// 同时经服务器中继的播放数有上限，超出时拒绝；不走中继的播放不受影响。
	if err = w.store.Set(context.Background(), "network.proxy_concurrency", 1); err != nil {
		t.Fatal(err)
	}
	admin := w.admin()
	w.mustStart(admin, 104)
	_, err = w.start(admin, StartRequest{ItemID: 104})
	wantError(t, err, 503, "busy")
	w.mustStart(admin, 101)
}

func TestGuestSessionsEndWhenGuestAccessCloses(t *testing.T) {
	w := newWorld(t)
	ctx := context.Background()
	if err := w.store.Set(ctx, "access.guest", true); err != nil {
		t.Fatal(err)
	}
	svc := New(w.svc.Catalog, w.store)
	t.Cleanup(svc.Close)
	guest, reader := w.guest(strings.Repeat("a", 32), "10.0.0.5"), w.reader()
	g, err := svc.Start(ctx, guest, StartRequest{ItemID: 101, Caps: chrome})
	if err != nil {
		t.Fatal(err)
	}
	u, err := svc.Start(ctx, reader, StartRequest{ItemID: 101, Caps: chrome})
	if err != nil {
		t.Fatal(err)
	}
	if err = w.store.Set(ctx, "access.guest", false); err != nil {
		t.Fatal(err)
	}
	if _, err = svc.touch(guest.Owner, g.SessionID); err == nil {
		t.Error("guest session survived closing guest access")
	}
	if _, err = svc.touch(reader.Owner, u.SessionID); err != nil {
		t.Errorf("user session ended: %v", err)
	}
}

func TestSwitch(t *testing.T) {
	w := newWorld(t)
	reader := w.reader()
	ctx := context.Background()
	info := w.mustStart(reader, 101)
	// 关掉字幕：同一个会话，位置不变。
	next, err := w.svc.Switch(ctx, reader, info.SessionID, SwitchRequest{Subtitle: "off", PositionMs: 123_000, Caps: chrome})
	if err != nil || next.SessionID != info.SessionID || next.StartMs != 123_000 || next.Subtitles.Selected != "off" || next.Stream.URL != info.Stream.URL {
		t.Fatalf("switch = %+v, %v", next, err)
	}
	// 决策不通过时会话保持原样。
	sid := w.mustStart(reader, 108).SessionID
	two := 2
	_, err = w.svc.Switch(ctx, reader, sid, SwitchRequest{AudioIndex: &two, PositionMs: 5_000, Caps: chrome})
	wantError(t, err, 503, "ffmpeg_missing")
	if src, err := w.svc.touch(reader.Owner, sid); err != nil || src.audioIndex != 1 {
		t.Errorf("session changed after a failed switch: %+v, %v", src, err)
	}
	_, err = w.svc.Switch(ctx, reader, sid, SwitchRequest{VersionID: 999, Caps: chrome})
	wantError(t, err, 400, "bad_request")
}

func TestServeFile(t *testing.T) {
	w := newWorld(t)
	reader := w.reader()
	sid := w.mustStart(reader, 101).SessionID
	want, err := os.ReadFile(filepath.Join(w.media, "feature.mp4"))
	if err != nil {
		t.Fatal(err)
	}
	// 请求里的参数改变不了播放的文件。
	req := httptest.NewRequest("GET", "/api/stream/"+sid+"/file?path=/etc/passwd&file=secret.mp4", nil)
	req.Header.Set("Range", "bytes=6-16")
	rec := httptest.NewRecorder()
	if err = w.svc.ServeFile(rec, req, reader.Owner, sid); err != nil {
		t.Fatal(err)
	}
	if rec.Code != 206 || rec.Body.String() != string(want[6:17]) || rec.Header().Get("Content-Type") != "video/mp4" || rec.Header().Get("ETag") != `"fpfeature.mp4"` || rec.Header().Get("Accept-Ranges") != "bytes" {
		t.Fatalf("range = %d %q %v", rec.Code, rec.Body.String(), rec.Header())
	}
	rec = httptest.NewRecorder()
	if err = w.svc.ServeFile(rec, httptest.NewRequest("GET", "/", nil), reader.Owner, sid); err != nil || rec.Code != 200 || rec.Body.Len() != len(want) {
		t.Fatalf("whole file = %d, %d bytes, %v", rec.Code, rec.Body.Len(), err)
	}
	// 文件在播放中途被拿走。
	if err = os.Remove(filepath.Join(w.media, "feature.mp4")); err != nil {
		t.Fatal(err)
	}
	wantError(t, w.svc.ServeFile(httptest.NewRecorder(), httptest.NewRequest("GET", "/", nil), reader.Owner, sid), 404, "source_missing")
	// 远端片源的会话没有本地文件可给。
	remote := w.mustStart(w.admin(), 104).SessionID
	wantError(t, w.svc.ServeFile(httptest.NewRecorder(), httptest.NewRequest("GET", "/", nil), w.admin().Owner, remote), 404, "not_found")
}

// TestProxyOnlyForwardsTheSessionTarget：代理只转发会话里的那个地址，请求带来的任何东西都改变不了它。
func TestProxyOnlyForwardsTheSessionTarget(t *testing.T) {
	w := newWorld(t)
	admin := w.admin()
	evilHits := 0
	evil := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { evilHits++ }))
	defer evil.Close()
	sid := w.mustStart(admin, 104).SessionID

	req := httptest.NewRequest("GET", "/api/stream/"+sid+"/proxy?url="+evil.URL+"&target="+evil.URL+"&u="+evil.URL+"/x.mp4", nil)
	req.Header.Set("Range", "bytes=10-29")
	req.Header.Set("If-Range", `"tag"`)
	req.Header.Set("X-Forwarded-Host", strings.TrimPrefix(evil.URL, "http://"))
	req.Header.Set("X-Target", evil.URL)
	req.Header.Set("Cookie", "cs_session=secret-session")
	req.Header.Set("Authorization", "Bearer secret")
	rec := httptest.NewRecorder()
	if err := w.svc.ServeProxy(rec, req, admin.Owner, sid); err != nil {
		t.Fatal(err)
	}
	if evilHits != 0 {
		t.Fatal("proxy contacted an address taken from the request")
	}
	w.mu.Lock()
	hits := w.hits
	w.mu.Unlock()
	if len(hits) != 1 || hits[0].URL.Path != "/movie.mp4" || hits[0].URL.RawQuery != "" {
		t.Fatalf("upstream requests = %d %v", len(hits), hits)
	}
	up := hits[0]
	// 透传 Range / If-Range；不把浏览器的 Cookie 等带给远端。
	if up.Header.Get("Range") != "bytes=10-29" || up.Header.Get("If-Range") != `"tag"` || up.Header.Get("Cookie") != "" || up.Header.Get("Authorization") != "" || up.Header.Get("X-Target") != "" {
		t.Errorf("upstream headers = %v", up.Header)
	}
	// If-Range 对不上时远端回整个文件，这同样是合法的回答。
	if rec.Code != 200 && rec.Code != 206 {
		t.Fatalf("status = %d", rec.Code)
	}

	req = httptest.NewRequest("GET", "/api/stream/"+sid+"/proxy", nil)
	req.Header.Set("Range", "bytes=10-29")
	rec = httptest.NewRecorder()
	if err := w.svc.ServeProxy(rec, req, admin.Owner, sid); err != nil {
		t.Fatal(err)
	}
	h := rec.Header()
	if rec.Code != 206 || rec.Body.String() != string(remoteBody[10:30]) || h.Get("Content-Range") != "bytes 10-29/1000" || h.Get("Content-Length") != "20" || h.Get("Accept-Ranges") != "bytes" {
		t.Fatalf("relay = %d %q %v", rec.Code, rec.Body.String(), h)
	}
	// 远端说不清类型时按片源容器给；其余上游响应头不透传。
	if h.Get("Content-Type") != "video/mp4" || h.Get("Set-Cookie") != "" || h.Get("X-Upstream-Secret") != "" {
		t.Errorf("relayed headers = %v", h)
	}
	// 超出范围的请求照实回 416。
	req = httptest.NewRequest("GET", "/", nil)
	req.Header.Set("Range", "bytes=5000-")
	rec = httptest.NewRecorder()
	if err := w.svc.ServeProxy(rec, req, admin.Owner, sid); err != nil || rec.Code != 416 {
		t.Fatalf("out of range = %d, %v", rec.Code, err)
	}
	// 跟随重定向。
	moved := w.mustStart(admin, 110).SessionID
	rec = httptest.NewRecorder()
	if err := w.svc.ServeProxy(rec, httptest.NewRequest("GET", "/", nil), admin.Owner, moved); err != nil || rec.Code != 200 || rec.Body.Len() != len(remoteBody) {
		t.Fatalf("redirected = %d %d bytes, %v", rec.Code, rec.Body.Len(), err)
	}

	// 没有被允许走代理的会话不能用代理接口；本地文件的会话也不能。
	reader := w.reader()
	direct := w.mustStart(reader, 104).SessionID
	wantError(t, w.svc.ServeProxy(httptest.NewRecorder(), httptest.NewRequest("GET", "/", nil), reader.Owner, direct), 404, "not_found")
	local := w.mustStart(reader, 101).SessionID
	wantError(t, w.svc.ServeProxy(httptest.NewRecorder(), httptest.NewRequest("GET", "/", nil), reader.Owner, local), 404, "not_found")
	wantError(t, w.svc.ServeProxy(httptest.NewRecorder(), httptest.NewRequest("GET", "/", nil), reader.Owner, sid), 404, "not_found")

	// 远端出错时回 502，并记在会话上。
	w.remote.Close()
	wantError(t, w.svc.ServeProxy(httptest.NewRecorder(), httptest.NewRequest("GET", "/", nil), admin.Owner, sid), 502, "source_unreachable")
	if w.svc.sessions[sid].failure == "" {
		t.Error("failure not recorded on the session")
	}
}

func TestServeSubtitle(t *testing.T) {
	w := newWorld(t)
	reader := w.reader()
	sid := w.mustStart(reader, 101).SessionID
	before, _ := os.ReadDir(w.media)
	rec := httptest.NewRecorder()
	if err := w.svc.ServeSubtitle(rec, httptest.NewRequest("GET", "/", nil), reader.Owner, sid, "x:9.vtt"); err != nil {
		t.Fatal(err)
	}
	if want := "WEBVTT\n\n00:00:01.000 --> 00:00:03.000\n你好，世界\n\n"; rec.Body.String() != want || rec.Header().Get("Content-Type") != "text/vtt; charset=utf-8" {
		t.Fatalf("subtitle = %q %v", rec.Body.String(), rec.Header())
	}
	for _, name := range []string{"x:9", "x:999.vtt", "e:3.vtt", "../feature.zh.srt", "x:9.srt"} {
		wantError(t, w.svc.ServeSubtitle(httptest.NewRecorder(), httptest.NewRequest("GET", "/", nil), reader.Owner, sid, name), 404, "not_found")
	}
	// 别的会话（另一个条目）拿不到这条字幕。
	other := w.mustStart(reader, 107).SessionID
	wantError(t, w.svc.ServeSubtitle(httptest.NewRecorder(), httptest.NewRequest("GET", "/", nil), reader.Owner, other, "x:9.vtt"), 404, "not_found")
	// 转换是即时的：媒体文件夹里没有多出任何文件。
	after, _ := os.ReadDir(w.media)
	if len(after) != len(before) {
		t.Errorf("media folder changed: %d → %d entries", len(before), len(after))
	}
}

func TestPlaybackVersionsStayFixedWhileStartStillPrefersLastOrDefault(t *testing.T) {
	w := newWorld(t)
	reader := w.reader()
	for _, name := range []string{"晨钟暮鼓1.mp4", "晨钟暮鼓2.mp4", "晨钟暮鼓3.mp4"} {
		if err := os.WriteFile(filepath.Join(w.media, name), []byte("mp4-data"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := w.db.Write.Exec(`INSERT INTO items(id,library_id,type,path,title,sort_title,added_at,updated_at) VALUES(501,1,'movie',?,'晨钟暮鼓','晨钟暮鼓',100,0)`, filepath.Join(w.media, "晨钟暮鼓")); err != nil {
		t.Fatal(err)
	}
	if _, err := w.db.Write.Exec(`INSERT INTO media_files(id,item_id,path,size,mtime,fingerprint,version_label,is_default,container,duration_ms,bitrate,width,height,video_codec,bit_depth,audio_codec,probed_at,added_at) VALUES
		(51,501,?,8,0,'fp51','晨钟暮鼓3',1,'mp4',600000,20000000,3840,2160,'h264',8,'aac',1,0),
		(52,501,?,8,0,'fp52','晨钟暮鼓1',0,'mp4',600000,4000000,1280,720,'h264',8,'aac',1,0),
		(53,501,?,8,0,'fp53','晨钟暮鼓2',0,'mp4',600000,8000000,1920,1080,'h264',8,'aac',1,0)`,
		filepath.Join(w.media, "晨钟暮鼓3.mp4"), filepath.Join(w.media, "晨钟暮鼓1.mp4"), filepath.Join(w.media, "晨钟暮鼓2.mp4")); err != nil {
		t.Fatal(err)
	}

	// 不指定版本时：选默认高画质版本 51（晨钟暮鼓3），但返回的版本列表按 1、2、3 固定排列。
	info := w.mustStart(reader, 501)
	if info.VersionID != 51 {
		t.Fatalf("default start version = %d, want 51", info.VersionID)
	}
	wantLabels := []string{"晨钟暮鼓1", "晨钟暮鼓2", "晨钟暮鼓3"}
	if len(info.Versions) != 3 || info.Versions[0].Label != wantLabels[0] || info.Versions[1].Label != wantLabels[1] || info.Versions[2].Label != wantLabels[2] {
		t.Fatalf("player versions order = %+v, want %v", info.Versions, wantLabels)
	}

	// 记住用户上次播过 53（晨钟暮鼓2）后，直接播放优先 53，列表顺序仍然固定为 1、2、3。
	if _, err := w.db.Write.Exec(`INSERT INTO user_data(user_id,item_id,media_file_id) VALUES(2,501,53)`); err != nil {
		t.Fatal(err)
	}
	info = w.mustStart(reader, 501)
	if info.VersionID != 53 {
		t.Fatalf("last-played start version = %d, want 53", info.VersionID)
	}
	if len(info.Versions) != 3 || info.Versions[0].Label != wantLabels[0] || info.Versions[1].Label != wantLabels[1] || info.Versions[2].Label != wantLabels[2] {
		t.Fatalf("player versions order after last-played = %+v, want %v", info.Versions, wantLabels)
	}
}
