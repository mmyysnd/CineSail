package playback

import (
	"bytes"
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/mmyysnd/CineSail/internal/media"
)

func TestNestedHLSRelayIsBoundToOwnerSourceAndRevision(t *testing.T) {
	w := newWorld(t)
	var calls atomic.Int32
	origin := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, req *http.Request) {
		calls.Add(1)
		if req.Header.Get("Cookie") != "" || req.Header.Get("Authorization") != "" {
			t.Error("upstream received client credentials")
		}
		switch req.URL.Path {
		case "/index.m3u8":
			http.Redirect(rw, req, "/source/master", http.StatusFound)
		case "/source/master":
			fmt.Fprint(rw, "#EXTM3U\n#EXT-X-MEDIA:TYPE=AUDIO,GROUP-ID=\"a\",URI=\"tracks/audio?secret=track\"\n#EXT-X-STREAM-INF:BANDWIDTH=10\ntracks/main?secret=child\n")
		case "/source/tracks/main", "/source/tracks/audio":
			fmt.Fprint(rw, "#EXTM3U\n#EXT-X-KEY:METHOD=AES-128,URI=\"../key?secret=key\"\n#EXT-X-MAP:URI=\"../init?secret=init\"\n#EXTINF:6,\nchunk?secret=segment\n#EXT-X-ENDLIST\n")
		case "/source/key", "/source/init", "/source/tracks/chunk":
			if req.URL.Query().Get("secret") == "" {
				t.Error("upstream lost query")
			}
			if req.Header.Get("Range") == "bytes=2-4" {
				rw.Header().Set("Content-Range", "bytes 2-4/8")
				rw.WriteHeader(206)
				fmt.Fprint(rw, "234")
				return
			}
			fmt.Fprint(rw, "01234567")
		default:
			http.NotFound(rw, req)
		}
	}))
	defer origin.Close()
	_, err := w.db.Write.Exec("UPDATE media_files SET target=? WHERE id=9", origin.URL+"/index.m3u8")
	if err != nil {
		t.Fatal(err)
	}
	admin := w.admin()
	info := w.mustStart(admin, 109)
	if info.Mode != "direct" || !info.Proxied || info.Stream.Type != "hls" {
		t.Fatal(info)
	}
	serve := func(sessionID, name string, owner Owner) (*httptest.ResponseRecorder, error) {
		recorder := httptest.NewRecorder()
		request := httptest.NewRequest("GET", "/?url=http://arbitrary.invalid", nil)
		request.Header.Set("Cookie", "cs_session=private")
		request.Header.Set("Range", "bytes=2-4")
		return recorder, w.svc.ServeRelayHLS(recorder, request, owner, sessionID, name)
	}
	tokens := regexp.MustCompile(`/proxy/hls/([A-Za-z0-9_-]+\.(?:bin|m3u8))`)
	playlist := func(name string, expected int) []string {
		rec, err := serve(info.SessionID, name, admin.Owner)
		body := rec.Body.String()
		if err != nil || strings.Contains(body, "secret=") || strings.Contains(body, origin.URL) || !strings.HasPrefix(body, "#EXTM3U") {
			t.Fatalf("playlist = %s; %v", body, err)
		}
		var names []string
		for _, match := range tokens.FindAllStringSubmatch(body, -1) {
			names = append(names, match[1])
		}
		if len(names) != expected {
			t.Fatal(body)
		}
		return names
	}
	children := playlist("index.m3u8", 2)
	for _, name := range playlist(children[0], 3) {
		rec, err := serve(info.SessionID, name, admin.Owner)
		if err != nil || rec.Code != 206 || rec.Body.String() != "234" {
			t.Fatalf("relay = %d %q %v", rec.Code, rec.Body, err)
		}
	}
	segment := playlist(children[1], 3)[2]
	other := w.mustStart(admin, 109)
	before := calls.Load()
	for _, trial := range []struct {
		sid, token string
		owner      Owner
	}{
		{other.SessionID, segment, admin.Owner}, {info.SessionID, segment, w.reader().Owner}, {info.SessionID, "wrong.bin", admin.Owner}, {info.SessionID, "X" + segment, admin.Owner},
	} {
		_, err := serve(trial.sid, trial.token, trial.owner)
		wantError(t, err, 404, "not_found")
	}
	if _, err := w.svc.Switch(context.Background(), admin, info.SessionID, SwitchRequest{Caps: chrome}); err != nil {
		t.Fatal(err)
	}
	if calls.Load() != before {
		t.Fatal("invalid relay token reached upstream")
	}
	if _, err = serve(info.SessionID, segment, admin.Owner); err != nil {
		t.Fatal("unchanged HLS source lost its existing tokens", err)
	}
	if _, err = w.db.Write.Exec("UPDATE media_files SET target=? WHERE id=9", origin.URL+"/index.m3u8?edition=2"); err != nil {
		t.Fatal(err)
	}
	if _, err = w.svc.Switch(t.Context(), admin, info.SessionID, SwitchRequest{Caps: chrome}); err != nil {
		t.Fatal(err)
	}
	_, err = serve(info.SessionID, segment, admin.Owner)
	wantError(t, err, 404, "not_found")
}

func TestStoppingSessionCancelsInFlightRelay(t *testing.T) {
	w := newWorld(t)
	started := make(chan struct{})
	origin := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		rw.WriteHeader(http.StatusOK)
		_ = http.NewResponseController(rw).Flush()
		close(started)
		<-r.Context().Done()
	}))
	defer origin.Close()
	if _, err := w.db.Write.Exec("UPDATE media_files SET target=? WHERE id=4", origin.URL+"/movie.mp4"); err != nil {
		t.Fatal(err)
	}
	admin := w.admin()
	info := w.mustStart(admin, 104)
	requestCtx, cancel := context.WithCancel(t.Context())
	req := httptest.NewRequestWithContext(requestCtx, "GET", "/", nil)
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- w.svc.ServeProxy(httptest.NewRecorder(), req, admin.Owner, info.SessionID) }()
	select {
	case <-started:
	case <-time.After(3 * time.Second):
		t.Fatal("upstream was not contacted")
	}
	if err := w.svc.Stop(t.Context(), admin.Owner, info.SessionID, Report{}); err != nil {
		t.Fatal(err)
	}
	select {
	case <-done:
	case <-time.After(3 * time.Second):
		t.Fatal("outgoing stream survived its session")
	}
}

func TestStage7ProcessingAndSubtitles(t *testing.T) {
	w := newWorld(t)
	prober := media.NewProber("")
	if !prober.Available() || prober.FFmpeg == "" {
		t.Skip("requires ffmpeg and ffprobe")
	}
	ctx := context.Background()
	if err := w.store.Set(ctx, "transcode.hwaccel", "none"); err != nil {
		t.Fatal(err)
	}
	if err := w.store.Set(ctx, "transcode.max_video", 1); err != nil {
		t.Fatal(err)
	}
	catalog := w.svc.Catalog
	catalog.CacheDir = filepath.Join(w.db.DataDir, "cache")
	svc, err := Open(catalog, w.store, prober.FFmpeg)
	if err != nil {
		t.Fatal(err)
	}
	defer svc.Close()
	w.svc = svc
	movie := filepath.Join(w.media, "captioned.mkv")
	ass := filepath.Join(w.media, "drawing.ass")
	if err := os.WriteFile(ass, []byte("[Script Info]\nScriptType: v4.00+\n[Events]\nFormat: Layer, Start, End, Style, Name, MarginL, MarginR, MarginV, Effect, Text\nDialogue: 0,0:00:01.00,0:00:04.00,Default,,0,0,0,,{\\an8}Hello{\\p1}m 0 0 l 9 9{\\p0} world\n"), 0600); err != nil {
		t.Fatal(err)
	}
	srt := filepath.Join(w.media, "other.srt")
	if err := os.WriteFile(srt, []byte("1\n00:00:01,000 --> 00:00:04,000\n字幕\n"), 0600); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(prober.FFmpeg, "-v", "error", "-nostdin", "-f", "lavfi", "-i", "testsrc2=s=160x96:r=12", "-f", "lavfi", "-i", "sine=r=48000", "-i", srt, "-i", ass, "-map", "0:v", "-map", "1:a", "-map", "2:s", "-map", "3:s", "-t", "20", "-c:v", "libx264", "-threads", "1", "-g", "24", "-sc_threshold", "0", "-c:a", "aac", "-c:s", "copy", movie)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("create media: %v %s", err, out)
	}
	const streams = `[{"index":0,"type":"video","codec":"h264","fps":12},{"index":1,"type":"audio","codec":"aac","channels":1},{"index":2,"type":"subtitle","codec":"subrip","language":"zh","text":true},{"index":3,"type":"subtitle","codec":"ass","language":"en","text":true}]`
	if _, err := w.db.Write.Exec(`UPDATE media_files SET path=?,container='mkv',streams=?,fps=12,duration_ms=20000,width=160,height=96 WHERE id=8`, movie, streams); err != nil {
		t.Fatal(err)
	}
	admin := w.admin()
	info, err := w.start(admin, StartRequest{ItemID: 108, Prefs: Prefs{SubtitleLang: "en"}})
	if err != nil || info.Mode != "remux" || info.Subtitles.Selected != "e:3" || info.Subtitles.Tracks[0].URL == "" {
		t.Fatalf("plan = %+v %v", info, err)
	}
	req := httptest.NewRequest("GET", "/", nil)
	sid := info.SessionID
	if err := svc.ServeFile(httptest.NewRecorder(), req, admin.Owner, sid); err == nil {
		t.Fatal("processing session could read original file")
	}
	for index, text := range []string{"字幕", "Hello world"} {
		rec := httptest.NewRecorder()
		if err := svc.ServeSubtitle(rec, req, admin.Owner, sid, "e:"+strconv.Itoa(index+2)+".vtt"); err != nil || !strings.Contains(rec.Body.String(), text) || strings.Contains(rec.Body.String(), "m 0 0") {
			t.Fatalf("subtitle: %v %s", err, rec.Body)
		}
		cached, err := filepath.Glob(filepath.Join(catalog.CacheDir, "subtitles", "*", "*.vtt"))
		if err != nil || len(cached) != 2 {
			t.Fatalf("first request must extract both text tracks, got %v %v", cached, err)
		}
	}
	generation := func(info Info) string { parts := strings.Split(info.Stream.URL, "/"); return parts[len(parts)-2] }
	if err := svc.ServeHLS(httptest.NewRecorder(), req, w.reader().Owner, sid, generation(info), "init.mp4"); err == nil {
		t.Fatal("stranger can fetch HLS")
	}
	for _, name := range []string{"index.m3u8", "init.mp4", "seg-00000.m4s"} {
		rec := httptest.NewRecorder()
		if err := svc.ServeHLS(rec, req, admin.Owner, sid, generation(info), name); err != nil || rec.Code != 200 || rec.Body.Len() == 0 {
			t.Fatalf("%s: %d %v", name, rec.Code, err)
		}
	}
	var index string
	if err := w.db.Read.QueryRow(`SELECT keyframes FROM media_files WHERE id=8`).Scan(&index); err != nil || !strings.Contains(index, `"times":[`) {
		t.Fatalf("persisted index = %q %v", index, err)
	}
	switched, err := svc.Switch(ctx, admin, sid, SwitchRequest{Caps: chrome, FailedMode: "remux", PositionMs: 6200})
	if err != nil || switched.Mode != "audio" || switched.StartMs != 6200 || switched.Stream.URL == info.Stream.URL {
		t.Fatalf("switch: %+v %v", switched, err)
	}
	wantError(t, svc.ServeHLS(httptest.NewRecorder(), req, admin.Owner, sid, generation(info), "init.mp4"), 404, "not_found")
	switched, err = svc.Switch(ctx, admin, sid, SwitchRequest{Caps: chrome, FailedMode: "audio", PositionMs: 7200})
	if err != nil || switched.Mode != "video" {
		t.Fatalf("switch: %+v %v", switched, err)
	}
	_, err = w.start(admin, StartRequest{ItemID: 103})
	wantError(t, err, 503, "busy")
	if err := svc.Stop(ctx, admin.Owner, sid, Report{}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(catalog.CacheDir, "transcode", sid)); !os.IsNotExist(err) {
		t.Fatalf("work directory after stop: %v", err)
	}

	var contacts atomic.Int32
	remote := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) { contacts.Add(1); http.ServeFile(rw, r, movie) }))
	defer remote.Close()
	if _, err := w.db.Write.Exec("UPDATE media_files SET target=? WHERE id=4", remote.URL+"/remote.mkv"); err != nil {
		t.Fatal(err)
	}
	first := w.mustStart(admin, 104)
	if first.Mode != "remux" || first.Stream.Type != "hls" || first.DurationMs < 19900 || !first.Remote || first.Proxied || len(first.Subtitles.Tracks) != 0 || contacts.Load() == 0 {
		t.Fatalf("remote first play: %+v", first)
	}
	before := contacts.Load()
	second := w.mustStart(admin, 104)
	if second.Mode != first.Mode || contacts.Load() != before {
		t.Fatal("remote metadata was not reused")
	}
	var saved string
	if err := w.db.Read.QueryRow(`SELECT streams FROM media_files WHERE id=4 AND probed_at IS NOT NULL`).Scan(&saved); err != nil || !bytes.Contains([]byte(saved), []byte("subrip")) {
		t.Fatalf("remote probe not saved: %v", err)
	}
}
