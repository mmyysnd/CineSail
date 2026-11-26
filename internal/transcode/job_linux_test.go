package transcode

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestLinuxThrottlesAndReleasesFFmpeg(t *testing.T) {
	if testing.Short() {
		t.Skip("FFmpeg process integration")
	}
	ffmpeg, err := exec.LookPath("ffmpeg")
	if err != nil {
		t.Skip("FFmpeg not installed")
	}
	path := filepath.Join(t.TempDir(), "throttle.mp4")
	args := []string{"-loglevel", "error", "-nostdin", "-f", "lavfi", "-i", "color=size=640x360:rate=24", "-t", "540", "-c:v", "libx264", "-preset", "ultrafast", "-threads", "2", "-g", "144", path}
	if out, err := exec.CommandContext(t.Context(), ffmpeg, args...).CombinedOutput(); err != nil {
		t.Fatalf("create test film: %v %s", err, out)
	}
	engine := testEngine(t)
	engine.pipeline = NewPipeline(ffmpeg, func(string) {})
	sid := strings.Repeat("d", 32)
	job, err := engine.Configure(t.Context(), sid, Spec{Input: path, Mode: "video", DurationMs: 540_000, Quality: "480p", Width: 640, Height: 360, FPS: 24, AudioIndex: -1, SubtitleIndex: -1}, 0)
	if err != nil {
		t.Fatal(err)
	}
	job.mu.Lock()
	job.timeline(t.Context())
	err = job.start(0)
	process := job.proc
	job.mu.Unlock()
	if err != nil {
		t.Fatal(err)
	}
	stopped := func() bool {
		state, _ := os.ReadFile(fmt.Sprintf("/proc/%d/status", process.cmd.Process.Pid))
		return strings.Contains(string(state), "State:\tT")
	}
	deadline := time.Now().Add(25 * time.Second)
	for !stopped() && time.Now().Before(deadline) {
		select {
		case <-process.Done():
			t.Fatalf("FFmpeg ended without reaching high watermark: %v", process.Err())
		case <-time.After(50 * time.Millisecond):
		}
	}
	if !stopped() || !engine.VideoActive() {
		t.Fatal("encoder was not stopped above high watermark")
	}
	job.mu.Lock()
	edge := job.line.atoms[job.frontier]
	job.mu.Unlock()
	job.Heartbeat(edge-10_000, false)
	for stopped() && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if stopped() {
		t.Fatal("encoder did not resume below low watermark")
	}
	job.Heartbeat(edge-10_000, true)
	job.mu.Lock()
	job.pausedAt = time.Now().Add(-3 * time.Minute)
	job.mu.Unlock()
	job.maintain()
	select {
	case <-process.Done():
	default:
		t.Fatal("paused FFmpeg process survived release")
	}
	if job.reserved.Load() || engine.VideoActive() {
		t.Fatal("idle encoder still occupies a slot")
	}
	if _, err := os.Stat(job.dir); err != nil {
		t.Fatal("idle release removed active playback session")
	}
	engine.Stop(sid)
	if _, err := os.Stat(job.dir); !os.IsNotExist(err) {
		t.Fatal("ended session retained files", err)
	}
	t.Logf("FFmpeg paused by SIGSTOP at %d ms, resumed by SIGCONT, then reaped on idle", edge)
}
