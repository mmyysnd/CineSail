package transcode

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
)

type timeProbe struct {
	Packets []struct {
		Stream int    `json:"stream_index"`
		PTS    string `json:"pts_time"`
		DTS    string `json:"dts_time"`
		Flags  string `json:"flags"`
	} `json:"packets"`
}

func checkPackets(t *testing.T, path string, start, duration float64) {
	t.Helper()
	probe, err := exec.Command("ffprobe", "-v", "error", "-show_packets", "-show_entries", "packet=stream_index,pts_time,dts_time,flags", "-of", "json", path).Output()
	if err != nil {
		t.Fatalf("probe joined fragments: %v", err)
	}
	var data timeProbe
	if err := json.Unmarshal(probe, &data); err != nil {
		t.Fatal(err)
	}
	last := map[int]float64{}
	first := map[int]float64{}
	for _, packet := range data.Packets {
		dts, err := strconv.ParseFloat(packet.DTS, 64)
		if err != nil {
			t.Fatal("invalid DTS", packet)
		}
		prior, ok := last[packet.Stream]
		if ok && (dts <= prior || dts-prior > 0.51) {
			t.Fatalf("stream %d timeline discontinuity %.3f -> %.3f", packet.Stream, prior, dts)
		}
		if !ok {
			first[packet.Stream], err = strconv.ParseFloat(packet.PTS, 64)
			if err != nil {
				t.Fatal("invalid PTS", packet)
			}
			if packet.Stream == 0 && !strings.Contains(packet.Flags, "K") {
				t.Fatal("segment does not begin with a keyframe")
			}
		}
		last[packet.Stream] = dts
	}
	if len(last) != 2 || math.Abs(first[0]-start) > 0.18 || math.Abs(first[1]-start) > 0.18 || math.Abs(last[1]-last[0]) > 0.5 {
		t.Fatalf("start %.3f; stream starts %v, final DTS %v", start, first, last)
	}
	if duration > 0 && (math.Abs(last[0]-start-duration) > 0.5 || math.Abs(last[1]-start-duration) > 0.5) {
		t.Fatalf("expected end %.3f, got %v", start+duration, last)
	}
}

func makeGOPFixture(t *testing.T, ffmpeg string, gop int) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "source.mkv")
	args := []string{"-loglevel", "error", "-nostdin", "-f", "lavfi", "-i", "testsrc2=size=160x96:rate=12", "-f", "lavfi", "-i", "sine=frequency=800:sample_rate=48000", "-t", "68", "-c:v", "libx264", "-preset", "veryfast", "-threads", "2", "-g", strconv.Itoa(12 * gop), "-keyint_min", strconv.Itoa(12 * gop), "-sc_threshold", "0", "-c:a", "aac", path}
	if out, err := exec.CommandContext(t.Context(), ffmpeg, args...).CombinedOutput(); err != nil {
		t.Fatalf("generate test media: %v %s", err, out)
	}
	return path
}

func testMux(t *testing.T, input, mode string, duration int64, gop int) {
	t.Helper()
	ffmpeg, err := exec.LookPath("ffmpeg")
	if err != nil {
		t.Skip("FFmpeg not installed")
	}
	if _, err := exec.LookPath("ffprobe"); err != nil {
		t.Skip("ffprobe not installed")
	}
	if input == "" {
		input = makeGOPFixture(t, ffmpeg, gop)
	}
	engine := testEngine(t)
	engine.pipeline = NewPipeline(ffmpeg, func(string) {})
	spec := Spec{Input: input, Mode: mode, DurationMs: duration, AudioIndex: 1, Channels: 1, VideoCodec: "h264", Quality: "480p", Width: 160, Height: 96, FPS: 12, SubtitleIndex: -1}
	sid := strings.Repeat("1", 32)
	newJob := func(position int64) *Job {
		t.Helper()
		job, err := engine.Configure(t.Context(), sid, spec, position)
		if err != nil {
			t.Fatal(err)
		}
		var playlist bytes.Buffer
		stageAsset(t, job, "index.m3u8", &playlist)
		if !strings.HasSuffix(playlist.String(), "#EXT-X-ENDLIST\n") {
			t.Fatal("incomplete VOD playlist")
		}
		if mode != "video" && (!job.line.cued || len(job.line.atoms) < 3) {
			t.Fatalf("video keyframe index not read: %v", job.line)
		}
		return job
	}
	job := newJob(0)
	combined := filepath.Join(t.TempDir(), "joined.mp4")
	file, err := os.Create(combined)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = file.Close() })
	var init bytes.Buffer
	stageAsset(t, job, "init.mp4", &init)
	if _, err := file.Write(init.Bytes()); err != nil {
		t.Fatal(err)
	}
	for index := 0; index < len(job.line.cuts)-1; index++ {
		stageAsset(t, job, segmentName(index), file)
		job.Heartbeat(job.line.atoms[job.line.cuts[index]], false)
	}
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}
	checkPackets(t, combined, 0, float64(duration)/1000)
	index := len(job.line.cuts) / 2
	start := job.line.atoms[job.line.cuts[index]]
	job = newJob(start)
	var middle, newInit bytes.Buffer
	stageAsset(t, job, "init.mp4", &newInit)
	if !bytes.Equal(init.Bytes(), newInit.Bytes()) {
		t.Fatal("init changed after seek")
	}
	middle.Write(init.Bytes())
	stageAsset(t, job, segmentName(index), &middle)
	if err := os.WriteFile(combined, middle.Bytes(), 0600); err != nil {
		t.Fatal(err)
	}
	checkPackets(t, combined, float64(start)/1000, float64(job.line.atoms[job.line.cuts[index+1]]-start)/1000)
	var back bytes.Buffer
	back.Write(init.Bytes())
	job.Heartbeat(0, false)
	stageAsset(t, job, segmentName(0), &back)
	if err := os.WriteFile(combined, back.Bytes(), 0600); err != nil {
		t.Fatal(err)
	}
	checkPackets(t, combined, 0, float64(job.line.atoms[job.line.cuts[1]])/1000)
	engine.Stop(sid)
	if _, err := os.Stat(filepath.Dir(job.dir)); !os.IsNotExist(err) || job.running.Load() {
		t.Fatal("stop left a process or a directory", err)
	}
	t.Logf("%s, %d ms: %d continuous segments, seek %d ms, backward seek and stop verified", mode, duration, len(job.line.cuts)-1, start)
}

func TestRealContinuousOutputAndSeek(t *testing.T) {
	if testing.Short() {
		t.Skip("FFmpeg integration")
	}
	for _, tc := range []struct {
		mode string
		gop  int
	}{{"remux", 2}, {"remux", 10}, {"audio", 10}, {"video", 10}} {
		t.Run(fmt.Sprintf("%s-gop%d", tc.mode, tc.gop), func(t *testing.T) { testMux(t, "", tc.mode, 68_000, tc.gop) })
	}
}

func TestGeneratedTwelveMinuteTimelines(t *testing.T) {
	if testing.Short() {
		t.Skip("extended FFmpeg fixtures")
	}
	for _, gop := range []int{2, 10} {
		t.Run(fmt.Sprintf("gop%d", gop), func(t *testing.T) {
			path, err := filepath.Abs(fmt.Sprintf("../../testdata/media/gop%d.mkv", gop))
			if err != nil {
				t.Fatal(err)
			}
			if _, err := os.Stat(path); os.IsNotExist(err) {
				t.Skip("generate with bash scripts/gen-fixtures.sh")
			}
			if gop == 10 {
				server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { http.ServeFile(w, r, path) }))
				defer server.Close()
				if local, remote := readCues(t.Context(), path, 0), remoteCues(t.Context(), server.URL+"/movie.mkv", "", 0); len(local) == 0 || !slices.Equal(local, remote) {
					t.Fatalf("remote byte-range cue lookup differs: %d local, %d remote", len(local), len(remote))
				}
			}
			testMux(t, path, "remux", 720_021, gop)
		})
	}
}

func TestLivePlaylistRolls(t *testing.T) {
	if testing.Short() {
		t.Skip("FFmpeg integration")
	}
	ffmpeg, err := exec.LookPath("ffmpeg")
	if err != nil {
		t.Skip("FFmpeg not installed")
	}
	engine := testEngine(t)
	engine.pipeline = NewPipeline(ffmpeg, func(string) {})
	spec := Spec{Input: makeGOPFixture(t, ffmpeg, 2), Mode: "remux", VideoCodec: "h264", Live: true, AudioIndex: 1, SubtitleIndex: -1}
	job, err := engine.Configure(t.Context(), strings.Repeat("c", 32), spec, 0)
	if err != nil {
		t.Fatal(err)
	}
	var body bytes.Buffer
	stageAsset(t, job, "index.m3u8", &body)
	finished := time.Now().Add(5 * time.Second)
	for {
		job.mu.Lock()
		job.observe()
		done := job.finished
		job.mu.Unlock()
		if done || time.Now().After(finished) {
			break
		}
		time.Sleep(15 * time.Millisecond)
	}
	body.Reset()
	stageAsset(t, job, "index.m3u8", &body)
	if count := strings.Count(body.String(), "#EXTINF:"); count != 10 || strings.Contains(body.String(), "seg-00000.m4s") {
		t.Fatalf("live window contains %d segments:\n%s", count, body.String())
	}
	var init, fragment bytes.Buffer
	stageAsset(t, job, "init.mp4", &init)
	stageAsset(t, job, "seg-00005.m4s", &fragment)
	if !bytes.Contains(init.Bytes(), []byte("moov")) || !bytes.Contains(fragment.Bytes(), []byte("moof")) {
		t.Fatal("live resources are not fragmented MP4")
	}
	err = job.Serve(httptest.NewRecorder(), httptest.NewRequest("GET", "/", nil), "seg-00000.m4s")
	expectCode(t, err, "not_found")
	job.mu.Lock()
	previousEdge := job.liveEdge
	job.mu.Unlock()
	job.Heartbeat(0, true)
	job.mu.Lock()
	job.pausedAt = time.Now().Add(-3 * time.Minute)
	job.mu.Unlock()
	job.maintain()
	job.Heartbeat(0, false)
	body.Reset()
	stageAsset(t, job, "index.m3u8", &body)
	job.mu.Lock()
	floor, epoch := job.liveFloor, job.liveEpoch
	job.mu.Unlock()
	if floor < previousEdge || epoch < previousEdge || !strings.Contains(body.String(), "#EXT-X-DISCONTINUITY-SEQUENCE:") {
		t.Fatalf("resumed media sequence went backward: %d -> %d\n%s", previousEdge, floor, body.String())
	}
	if floor == epoch && !strings.Contains(body.String(), "#EXT-X-DISCONTINUITY\n") {
		t.Fatal("first segment of new live epoch lacks a discontinuity")
	}
}

func TestLongGOPMP4Timeline(t *testing.T) {
	if testing.Short() {
		t.Skip("FFmpeg integration")
	}
	ffmpeg, err := exec.LookPath("ffmpeg")
	if err != nil {
		t.Skip("FFmpeg not installed")
	}
	input := makeGOPFixture(t, ffmpeg, 10)
	output := filepath.Join(t.TempDir(), "multi.mp4")
	if diagnostics, err := exec.Command(ffmpeg, "-v", "error", "-i", input, "-map", "0:v:0", "-map", "0:a:0", "-map", "0:a:0", "-c", "copy", "-movflags", "+faststart", output).CombinedOutput(); err != nil {
		t.Fatalf("create MP4 with B-frames: %v %s", err, diagnostics)
	}
	cues := localMP4Cues(t.Context(), output, 0)
	if len(cues) != 7 || cues[0] != 0 || math.Abs(float64(cues[4]-40000)) > 2 {
		t.Fatalf("bad ISO BMFF index: %v", cues)
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { http.ServeFile(w, r, output) }))
	defer server.Close()
	if remote := remoteCues(t.Context(), server.URL+"/media.mp4", "", 0); !slices.Equal(cues, remote) {
		t.Fatalf("remote MP4 index: %v", remote)
	}
	testMux(t, output, "remux", 68000, 10)
	if original, err := filepath.Abs("../../testdata/media/h264-aac.mp4"); err == nil {
		if _, err = os.Stat(original); err == nil {
			testMux(t, original, "remux", 20000, 10)
		}
	}
}

func TestShutdownCancelsWaitingHLSSource(t *testing.T) {
	ffmpeg, err := exec.LookPath("ffmpeg")
	if err != nil {
		t.Skip("FFmpeg not installed")
	}
	requested := make(chan struct{}, 1)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case requested <- struct{}{}:
		default:
		}
		<-r.Context().Done()
	}))
	defer server.Close()
	engine := testEngine(t)
	engine.pipeline = NewPipeline(ffmpeg, func(string) {})
	defer engine.Close()
	job, err := engine.Configure(t.Context(), strings.Repeat("3", 32), Spec{Input: server.URL + "/live", Remote: true, Live: true, Mode: "remux", AudioIndex: -1, SubtitleIndex: -1}, 0)
	if err != nil {
		t.Fatal(err)
	}
	finished := make(chan error, 1)
	go func() {
		finished <- job.Serve(httptest.NewRecorder(), httptest.NewRequest("GET", "/", nil), "index.m3u8")
	}()
	select {
	case <-requested:
	case <-time.After(5 * time.Second):
		t.Fatal("FFmpeg never connected to source")
	}
	start := time.Now()
	engine.Close()
	select {
	case err := <-finished:
		if err == nil {
			t.Fatal("missing cancellation on shutdown")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("request survived engine shutdown")
	}
	if time.Since(start) > 5*time.Second || job.running.Load() {
		t.Fatal("encoder survived shutdown")
	}
	if _, err = os.Stat(job.dir); !os.IsNotExist(err) {
		t.Fatal("shutdown did not remove job", err)
	}
}
