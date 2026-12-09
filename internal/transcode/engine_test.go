package transcode

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/mmyysnd/CineSail/internal/db"
	"github.com/mmyysnd/CineSail/internal/httpx"
	"github.com/mmyysnd/CineSail/internal/settings"
)

func testEngine(t *testing.T) *Engine {
	t.Helper()
	engine, err := New(t.TempDir(), "", nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	engine.ffmpeg = "unused"
	t.Cleanup(engine.Close)
	return engine
}

func expectCode(t *testing.T, err error, code string) {
	t.Helper()
	var api *httpx.APIError
	if !errors.As(err, &api) || api.Code != code {
		t.Fatalf("want %s, got %v", code, err)
	}
}

func sampleSpec(mode string) Spec {
	return Spec{Input: "server-known.mp4", Mode: mode, DurationMs: 120_000, AudioIndex: -1, SubtitleIndex: -1}
}

func TestReservationsAndSwitchAreAtomic(t *testing.T) {
	engine := testEngine(t)
	var jobs []*Job
	for index := range 8 {
		mode := []string{"audio", "remux"}[index%2]
		job, err := engine.Configure(t.Context(), fmt.Sprintf("%032x", index), sampleSpec(mode), 0)
		if err != nil {
			t.Fatal(err)
		}
		jobs = append(jobs, job)
	}
	sid := strings.Repeat("b", 32)
	_, err := engine.Configure(t.Context(), sid, sampleSpec("remux"), 0)
	expectCode(t, err, "busy")
	video, err := engine.Configure(t.Context(), sid, sampleSpec("video"), 0)
	if err != nil {
		t.Fatal(err)
	}
	_, err = engine.Configure(t.Context(), sid, sampleSpec("audio"), 0)
	expectCode(t, err, "busy")
	if video.dead || engine.jobs[sid] != video {
		t.Fatal("failed switch replaced working stream")
	}
	engine.Stop(jobs[0].sid)
	newJob, err := engine.Configure(t.Context(), sid, sampleSpec("audio"), 0)
	if err != nil || newJob.ID() == video.ID() || !video.dead {
		t.Fatalf("switch: %+v %v", newJob, err)
	}
	_, err = os.Stat(video.dir)
	if !os.IsNotExist(err) {
		t.Fatal("old stream generation still on disk", err)
	}
}

func TestDiskPressureAndPaths(t *testing.T) {
	engine := testEngine(t)
	var warnings int
	engine.warn = func(string) { warnings++ }
	engine.free = func(string) (uint64, error) { return (1 << 30) - 1, nil }
	for range 2 {
		_, err := engine.Configure(t.Context(), strings.Repeat("a", 32), sampleSpec("video"), 0)
		expectCode(t, err, "busy")
	}
	if warnings != 1 {
		t.Fatalf("low disk warnings: %d", warnings)
	}
	for _, sid := range []string{"", "../outside", strings.Repeat("a", 31) + "/"} {
		_, err := engine.Configure(t.Context(), sid, sampleSpec("remux"), 0)
		expectCode(t, err, "not_found")
	}
	engine.ffmpeg = ""
	_, err := engine.Configure(t.Context(), strings.Repeat("a", 32), sampleSpec("video"), 0)
	expectCode(t, err, "ffmpeg_missing")
}

func TestPartialFragmentWaitsForMuxerConfirmation(t *testing.T) {
	engine := testEngine(t)
	job, err := engine.Configure(t.Context(), strings.Repeat("c", 32), sampleSpec("remux"), 0)
	if err != nil {
		t.Fatal(err)
	}
	job.mu.Lock()
	defer job.mu.Unlock()
	job.proc = &Process{done: make(chan struct{})}
	defer func() { job.proc = nil }()
	path := filepath.Join(job.dir, segmentName(0))
	if err = os.WriteFile(path, []byte("partial"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, ready, err := job.asset(segmentName(0), 0, 1); err != nil || ready {
		t.Fatalf("unsealed fragment served: ready=%v err=%v", ready, err)
	}
	if err = os.WriteFile(filepath.Join(job.dir, "work.m3u8"), []byte("#EXTM3U\n#EXTINF:6,\nseg-00000.m4s\n"), 0600); err != nil {
		t.Fatal(err)
	}
	file, ready, err := job.asset(segmentName(0), 0, 1)
	if err != nil || !ready {
		t.Fatalf("sealed fragment unavailable: ready=%v err=%v", ready, err)
	}
	job.mu.Unlock()
	file.close()
	job.mu.Lock()
}

func TestVideoLimitAndCachePressure(t *testing.T) {
	database, err := db.Open(t.Context(), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()
	store, err := settings.New(t.Context(), database)
	if err != nil {
		t.Fatal(err)
	}
	for key, value := range map[string]int{"transcode.max_video": 1, "transcode.cache_limit_gb": 1} {
		if err := store.Set(t.Context(), key, value); err != nil {
			t.Fatal(err)
		}
	}
	engine, err := New(t.TempDir(), "", store, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer engine.Close()
	engine.ffmpeg = "unused"
	first, err := engine.Configure(t.Context(), strings.Repeat("a", 32), sampleSpec("video"), 0)
	if err != nil {
		t.Fatal(err)
	}
	_, err = engine.Configure(t.Context(), strings.Repeat("b", 32), sampleSpec("video"), 0)
	expectCode(t, err, "busy")
	path := filepath.Join(first.dir, segmentName(0))
	file, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	err = file.Truncate(1 << 30)
	_ = file.Close()
	if err != nil {
		t.Fatal(err)
	}
	_, err = engine.Configure(t.Context(), strings.Repeat("c", 32), sampleSpec("audio"), 0)
	expectCode(t, err, "busy")
	first.reserved.Store(false)
	_, err = engine.Configure(t.Context(), strings.Repeat("b", 32), sampleSpec("video"), 0)
	if err != nil {
		t.Fatal("could not reclaim inactive cache", err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatal("inactive fragments not reclaimed", err)
	}
}

func TestStartupCleansOnlyOwnDirectory(t *testing.T) {
	cache, media := t.TempDir(), t.TempDir()
	protected := filepath.Join(media, "media.mp4")
	if err := os.WriteFile(protected, []byte("safe"), 0600); err != nil {
		t.Fatal(err)
	}
	root := filepath.Join(cache, "transcode")
	if err := os.Symlink(media, root); err != nil {
		t.Skip("no symlink privilege")
	}
	if engine, err := New(cache, "", nil, nil); err == nil {
		engine.Close()
		t.Fatal("accepted linked cache")
	}
	if err := os.Remove(root); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(root, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(media, filepath.Join(root, "stale")); err != nil {
		t.Fatal(err)
	}
	engine, err := New(cache, "", nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer engine.Close()
	if _, err = os.Stat(protected); err != nil {
		t.Fatal("linked media was touched", err)
	}
	if entries, err := os.ReadDir(root); err != nil || len(entries) != 0 {
		t.Fatalf("stale files after startup: %v, %v", entries, err)
	}
}

func TestIdleReleaseAndSlidingWindow(t *testing.T) {
	engine := testEngine(t)
	job, err := engine.Configure(t.Context(), strings.Repeat("a", 32), sampleSpec("audio"), 0)
	if err != nil {
		t.Fatal(err)
	}
	job.mu.Lock()
	job.line = makeTimeline(120_000, nil)
	job.lastActive = time.Now().Add(-91 * time.Second)
	job.mu.Unlock()
	job.maintain()
	if job.reserved.Load() {
		t.Fatal("idle process reservation not released")
	}
	if err := os.WriteFile(filepath.Join(job.dir, segmentName(0)), []byte("old"), 0600); err != nil {
		t.Fatal(err)
	}
	job.Heartbeat(67_000, true)
	if _, err := os.Stat(filepath.Join(job.dir, segmentName(0))); !os.IsNotExist(err) {
		t.Fatal("old segment still in window", err)
	}
	if err := engine.reserve(job); err != nil {
		t.Fatal(err)
	}
	job.mu.Lock()
	job.pausedAt = time.Now().Add(-3 * time.Minute)
	job.mu.Unlock()
	job.Heartbeat(67_000, true)
	job.maintain()
	if job.reserved.Load() {
		t.Fatal("paused heartbeat retained encoder")
	}
	for _, name := range []string{"../init.mp4", "work.m3u8", "seg-00000.m4s.tmp", "seg--0001.m4s", "seg-00100.m4s"} {
		err := job.Serve(httptest.NewRecorder(), httptest.NewRequest("GET", "/", nil), name)
		expectCode(t, err, "not_found")
	}
}

func TestTrueCutDurationsAndRange(t *testing.T) {
	line := makeTimeline(26_000, []int64{21, 10_021, 20_021})
	want := "#EXTINF:10.000,\nseg-00000.m4s\n#EXTINF:10.000,\nseg-00001.m4s\n#EXTINF:6.000,\nseg-00002.m4s\n#EXT-X-ENDLIST"
	if !strings.Contains(line.playlist(), want) || !strings.Contains(line.playlist(), "#EXT-X-TARGETDURATION:10") || line.atomAt(13_000) != 1 {
		t.Fatal(line.playlist())
	}
	line = makeTimeline(14_000, []int64{0, 2000, 4000, 6000, 8000, 10_000, 12_000})
	if !slices.Equal(line.cuts, []int{0, 3, 6, 7}) || line.atomAt(6000) != 3 {
		t.Fatalf("wrong grouping: %v", line.cuts)
	}
	job, err := testEngine(t).Configure(t.Context(), strings.Repeat("f", 32), sampleSpec("remux"), 0)
	if err != nil {
		t.Fatal(err)
	}
	job.mu.Lock()
	job.line = line
	job.mu.Unlock()
	for index, data := range []string{"abc", "def", "ghi"} {
		if err := os.WriteFile(filepath.Join(job.dir, segmentName(index)), []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
	}
	request := httptest.NewRequest("GET", "/", nil)
	request.Header.Set("Range", "bytes=2-6")
	response := httptest.NewRecorder()
	if err := job.Serve(response, request, segmentName(0)); err != nil || response.Code != 206 || response.Body.String() != "cdefg" {
		t.Fatalf("range across fragments %d %q %v", response.Code, response.Body.String(), err)
	}
}

func TestCuesRejectMalformedValues(t *testing.T) {
	for _, data := range [][]byte{{}, {0}, {0xff, 0xfe}, {0xbb, 0xfe, 0xb3}, bytes.Repeat([]byte{0xff}, 100)} {
		if got := cueTimes(context.Background(), data, 1_000_000, 1); len(got) != 0 {
			t.Fatalf("malformed cues %x: %v", data, got)
		}
	}
	if got := makeTimeline(20_000, []int64{9000, 1000}); got.cued || !slices.Equal(got.atoms, []int64{0, 6000, 12_000, 18_000, 20_000}) {
		t.Fatalf("bad cache did not fall back: %+v", got)
	}
}

func makeMP4Box(name string, payload []byte) []byte {
	box := make([]byte, 8+len(payload))
	binary.BigEndian.PutUint32(box[:4], uint32(len(box)))
	copy(box[4:8], name)
	copy(box[8:], payload)
	return box
}

func TestRemoteCuesForwardCustomHeaders(t *testing.T) {
	hdlr := make([]byte, 12)
	copy(hdlr[8:12], "vide")
	mdhd := make([]byte, 16)
	binary.BigEndian.PutUint32(mdhd[12:16], 1000)
	stss := make([]byte, 16)
	binary.BigEndian.PutUint32(stss[4:8], 2)
	binary.BigEndian.PutUint32(stss[8:12], 1)
	binary.BigEndian.PutUint32(stss[12:16], 61)
	stts := make([]byte, 16)
	binary.BigEndian.PutUint32(stts[4:8], 1)
	binary.BigEndian.PutUint32(stts[8:12], 120)
	binary.BigEndian.PutUint32(stts[12:16], 100)
	stbl := makeMP4Box("stbl", bytes.Join([][]byte{makeMP4Box("stss", stss), makeMP4Box("stts", stts)}, nil))
	minf := makeMP4Box("minf", stbl)
	mdia := makeMP4Box("mdia", bytes.Join([][]byte{makeMP4Box("hdlr", hdlr), makeMP4Box("mdhd", mdhd), minf}, nil))
	mp4 := makeMP4Box("moov", makeMP4Box("trak", mdia))

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Token") != "secret-token" || r.Header.Get("Referer") != "https://origin.example/watch" {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		if r.Header.Get("Accept-Encoding") != "identity" {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		http.ServeContent(w, r, "video.mp4", time.Time{}, bytes.NewReader(mp4))
	}))
	defer server.Close()

	if cues := remoteCues(t.Context(), server.URL+"/video.mp4", "", 0); len(cues) != 0 {
		t.Fatalf("expected unauthenticated remoteCues to fail, got %v", cues)
	}
	headers := "Referer: https://origin.example/watch\r\nX-Token: secret-token\r\n"
	cues := remoteCues(t.Context(), server.URL+"/video.mp4", headers, 0)
	if !slices.Equal(cues, []int64{0, 6000}) {
		t.Fatalf("remoteCues with headers = %v, want [0 6000]", cues)
	}
}

func TestServeTimeoutPrefersRecordedTranscodeFailure(t *testing.T) {
	engine := testEngine(t)
	job, err := engine.Configure(t.Context(), strings.Repeat("e", 32), sampleSpec("audio"), 0)
	if err != nil {
		t.Fatal(err)
	}
	expired, cancel := context.WithDeadline(t.Context(), time.Now().Add(-time.Second))
	defer cancel()
	req := httptest.NewRequest("GET", "/", nil).WithContext(expired)
	expectCode(t, job.Serve(httptest.NewRecorder(), req, "init.mp4"), "busy")

	job.mu.Lock()
	job.err = failure(500, "transcode_failed", "media processing stopped producing segments")
	job.mu.Unlock()
	expectCode(t, job.Serve(httptest.NewRecorder(), req, "init.mp4"), "transcode_failed")
}

func stageAsset(t *testing.T, job *Job, name string, out io.Writer) {
	t.Helper()
	res := httptest.NewRecorder()
	if err := job.Serve(res, httptest.NewRequest("GET", "/", nil), name); err != nil {
		t.Fatalf("serve %s: %v", name, err)
	}
	if res.Code != 200 || res.Body.Len() == 0 {
		t.Fatalf("empty %s: %d", name, res.Code)
	}
	if _, err := io.Copy(out, res.Body); err != nil {
		t.Fatal(err)
	}
}
