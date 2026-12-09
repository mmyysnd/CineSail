package transcode

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestQualityRespectsSourceDeviceAndAccount(t *testing.T) {
	for _, tc := range []struct {
		quality                   string
		width, height, maxW, maxH int
		capKbps, wantW, wantH     int
		sourceRate                int64
		rate                      int64
	}{
		{"auto", 3840, 2160, 0, 0, 0, 1920, 1080, 55_000_000, 8_000_000},
		{"original", 7680, 4320, 0, 0, 0, 3840, 2160, 30_000_000, 20_000_000},
		{"auto", 1600, 900, 0, 0, 0, 1280, 720, 10_000_000, 4_000_000},
		{"1080p", 640, 360, 0, 0, 0, 640, 360, 900_000, 900_000},
		{"720p", 3840, 2160, 800, 800, 1000, 800, 450, 8_500_000, 1_000_000},
		{"480p", 1919, 1080, 0, 0, 0, 852, 480, 0, 1_500_000},
	} {
		spec := Spec{Mode: "video", Quality: tc.quality, Width: tc.width, Height: tc.height, MaxWidth: tc.maxW, MaxHeight: tc.maxH, MaxBitrateKbps: tc.capKbps, Bitrate: tc.sourceRate}
		width, height := OutputSize(spec)
		if width != tc.wantW || height != tc.wantH || videoBitrate(spec) != tc.rate {
			t.Fatalf("quality %s, source %dx%d: %dx%d at %d", tc.quality, tc.width, tc.height, width, height, videoBitrate(spec))
		}
	}
}

func TestStreamMapsRemoteIsolationAndCodecParameters(t *testing.T) {
	spec := Spec{Mode: "remux", Input: "https://example.invalid/known?secret=value", Remote: true, VideoCodec: "hevc", AudioIndex: 4, SubtitleIndex: -1}
	args, _, err := pipelineArgs(spec, 2, 12_000, hardwareDevice{}, filterSet{})
	if err != nil {
		t.Fatal(err)
	}
	line := strings.Join(args, " ")
	for _, expect := range []string{"-ss 12.000 -threads:v", "-i " + spec.Input, "-map 0:V:0 -c:v copy -tag:v hvc1", "-map 0:4", "-c:a copy", "-start_number 2", "-protocol_whitelist http,https,tcp,tls,crypto"} {
		if !strings.Contains(line, expect) {
			t.Fatalf("missing %q from %s", expect, line)
		}
	}
	for _, input := range []string{"file:///unused.mkv", "pipe:0", "subfile://host/resource"} {
		spec.Input = input
		if _, _, err := pipelineArgs(spec, 0, 0, hardwareDevice{}, filterSet{}); err == nil {
			t.Fatal("accepted invalid remote protocol")
		}
	}
	spec.Remote, spec.Mode, spec.Input, spec.SubtitleIndex = false, "video", filepath.Join(t.TempDir(), "movie.mkv"), 5
	spec.Quality, spec.FPS, spec.Channels, spec.HDR = "480p", 120, 1, "hdr10"
	args, mapped, err := pipelineArgs(spec, 0, 0, hardwareDevice{}, filterSet{zscale: true, tonemap: true})
	if err != nil || !mapped {
		t.Fatal("failed to build HDR/burn plan", err)
	}
	line = strings.Join(args, " ")
	for _, expect := range []string{"-protocol_whitelist file", "-c:v libx264", "-profile:v high", "-ac 1 -b:a 96k", "[0:5]", "overlay=", "tonemap=tonemap=hable", "-colorspace bt709", "-r:v 60", "-g 360"} {
		if !strings.Contains(line, expect) {
			t.Fatalf("missing %q from %s", expect, line)
		}
	}
}

func TestTailRedactsAddressesAndBoundsMemory(t *testing.T) {
	var tail outputTail
	_, _ = tail.Write(bytes.Repeat([]byte("private"), stderrLimit))
	_, _ = io.WriteString(&tail, "\nhttp://username:password@example.invalid/path?key=secret missing\n/relative.ts?token=secret is unavailable\n")
	if text := tail.text(); len(tail.data) > stderrLimit || !strings.Contains(text, "missing") || strings.Contains(text, "secret") || strings.Contains(text, "example.invalid") || strings.Contains(text, "private") {
		t.Fatal("unexpected diagnostic", text)
	}
	var noNewline outputTail
	suffix := " https://example.invalid/a?token=secret decoder failed"
	_, _ = noNewline.Write(bytes.Repeat([]byte("x"), stderrLimit))
	_, _ = io.WriteString(&noNewline, suffix)
	if text := noNewline.text(); !noNewline.truncated || !strings.Contains(text, "decoder failed") || strings.Contains(text, "secret") {
		t.Fatalf("truncated single-line tail lost diagnostic: %q", text)
	}
	var trailingNewline outputTail
	_, _ = trailingNewline.Write(bytes.Repeat([]byte("x"), stderrLimit))
	_, _ = io.WriteString(&trailingNewline, suffix+"\n")
	if text := trailingNewline.text(); !trailingNewline.truncated || !strings.Contains(text, "decoder failed") || strings.Contains(text, "secret") {
		t.Fatalf("truncated trailing-newline tail lost diagnostic: %q", text)
	}
	var exactLimit outputTail
	firstLine := "first line kept\n"
	_, _ = io.WriteString(&exactLimit, firstLine)
	_, _ = exactLimit.Write(bytes.Repeat([]byte("y"), stderrLimit-len(firstLine)))
	if text := exactLimit.text(); exactLimit.truncated || !strings.HasPrefix(text, "first line kept\n") {
		t.Fatalf("untruncated exact-limit tail dropped first line: %q", text)
	}
}

func TestHardwareSelectionAndCircuitBreaker(t *testing.T) {
	var warnings []string
	lineup := NewPipeline("", func(key string) { warnings = append(warnings, key) })
	lineup.devices = map[string]hardwareDevice{"qsv": {kind: "qsv"}, "nvenc": {kind: "nvenc"}}
	if lineup.Hardware("auto") != "nvenc" || lineup.Hardware("qsv") != "qsv" || lineup.Hardware("none") != "software" || lineup.Hardware("vaapi") != "software" {
		t.Fatal("incorrect encoder selection")
	}
	finished := lineup.recordExit(true)
	failure := errors.New("encoder failed")
	if finished(failure, time.Second, true, "") || finished(failure, 11*time.Second, false, "") || !finished(failure, time.Second, false, "") || finished(nil, time.Second, false, "") {
		t.Fatal("unexpected fallback on stop/success/late loss")
	}
	for range 3 {
		if lineup.Hardware("auto") != "nvenc" || !finished(failure, time.Second, false, "") {
			t.Fatal("premature breaker or missed fallback")
		}
	}
	finished(nil, time.Second, false, "")
	if lineup.Hardware("auto") != "software" || lineup.Hardware("nvenc") != "software" || len(warnings) != 4 {
		t.Fatal("three successive failures must disable hardware for the rest of the run")
	}
}

func pipelineTools(t *testing.T) string {
	t.Helper()
	ffmpeg, err := exec.LookPath("ffmpeg")
	if testing.Short() || err != nil {
		t.Skip("requires FFmpeg")
	}
	if _, err := exec.LookPath("ffprobe"); err != nil {
		t.Skip("requires ffprobe")
	}
	return ffmpeg
}

func generatedClip(t *testing.T, ffmpeg string) Spec {
	t.Helper()
	input := filepath.Join(t.TempDir(), "clip.mkv")
	cmd := exec.CommandContext(t.Context(), ffmpeg, "-v", "error", "-f", "lavfi", "-i", "testsrc2=s=256x144:r=25", "-f", "lavfi", "-i", "sine=frequency=500:sample_rate=48000", "-t", "2", "-c:v", "libx264", "-threads", "1", "-c:a", "aac", input)
	if data, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("make pipeline clip: %v: %s", err, data)
	}
	return Spec{Input: input, Mode: "video", VideoCodec: "h264", BitDepth: 8, Width: 256, Height: 144, DurationMs: 2000, FPS: 25, HasVideoIndex: true, AudioIndex: 1, Channels: 1, SubtitleIndex: -1}
}

func TestPipelineMapsNonFirstDefaultVideo(t *testing.T) {
	ffmpeg := pipelineTools(t)
	input := filepath.Join(t.TempDir(), "two-pictures.mkv")
	cmd := exec.CommandContext(t.Context(), ffmpeg, "-v", "error", "-f", "lavfi", "-i", "color=red:s=320x192:r=10", "-f", "lavfi", "-i", "color=blue:s=240x144:r=10", "-t", "1", "-map", "0:v", "-map", "1:v", "-c:v", "libx264", "-threads", "1", "-disposition:v:0", "0", "-disposition:v:1", "default", input)
	if data, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("generate two video tracks: %v %s", err, data)
	}
	spec := Spec{Input: input, Mode: "remux", VideoCodec: "h264", HasVideoIndex: true, VideoIndex: 1, VideoOrdinal: 1, BitDepth: 8, Width: 240, Height: 144, FPS: 10, DurationMs: 1000, AudioIndex: -1, SubtitleIndex: -1}
	file := pipelineOutput(t, NewPipeline(ffmpeg, nil), spec, "software")
	data, err := exec.CommandContext(t.Context(), "ffprobe", "-v", "error", "-select_streams", "v:0", "-show_entries", "stream=width,height", "-of", "csv=p=0", file).Output()
	if err != nil || !bytes.Contains(data, []byte("240,144")) {
		t.Fatalf("copied wrong picture: %v %s", err, data)
	}
	spec.Mode = "video"
	device := hardwareDevice{kind: "nvenc", formats: map[decodeFormat]bool{{"h264", 8}: true}}
	inputs, outputs, _ := videoFilters(spec, device, filterSet{})
	if !slices.Contains(inputs, "-hwaccel:1") || !slices.Contains(outputs, "0:1") {
		t.Fatalf("used hardware for another stream: %v, %v", inputs, outputs)
	}
	spec.SubtitleIndex = 3
	_, outputs, _ = videoFilters(spec, device, filterSet{})
	if !strings.Contains(strings.Join(outputs, " "), "[0:1]null[picture];[0:3]") {
		t.Fatal("overlaid subtitles on another video stream", outputs)
	}
}

func pipelineOutput(t *testing.T, lineup *Pipeline, spec Spec, hardware string) string {
	t.Helper()
	dir := t.TempDir()
	process, err := lineup.Start(spec, dir, 0, 0, hardware)
	if err != nil {
		t.Fatal(err)
	}
	defer process.Stop()
	select {
	case <-process.Done():
		if err := process.Err(); err != nil {
			t.Fatal("transcode failed", err)
		}
	case <-time.After(20 * time.Second):
		t.Fatal("transcode timed out")
	}
	return filepath.Join(dir, "work.m3u8")
}

func TestRealHardwareDetectionAndProcessing(t *testing.T) {
	ffmpeg := pipelineTools(t)
	lineup := NewPipeline(ffmpeg, nil)
	lineup.Detect(t.Context())
	if len(lineup.devices) == 0 {
		if lineup.Hardware("auto") != "software" {
			t.Fatal("empty hardware scan must select software")
		}
		t.Skip("no hardware encoder on this host")
	}
	spec := generatedClip(t, ffmpeg)
	for _, device := range hardwareOrder {
		if _, ok := lineup.devices[device]; !ok {
			continue
		}
		t.Run(device, func(t *testing.T) {
			file := pipelineOutput(t, lineup, spec, device)
			data, err := exec.CommandContext(t.Context(), "ffprobe", "-v", "error", "-select_streams", "v:0", "-show_entries", "stream=codec_name,profile,pix_fmt", "-of", "csv=p=0", file).Output()
			if err != nil || !bytes.Contains(data, []byte("h264,High,yuv420p")) {
				t.Fatalf("wrong output on %s: %s, %v", device, data, err)
			}
			t.Logf("%s: %s; GPU decoding: %v", device, strings.TrimSpace(string(data)), lineup.devices[device].formats)
		})
	}
}

func TestHardwareFailureRestartsJobInSoftware(t *testing.T) {
	ffmpeg := pipelineTools(t)
	spec := generatedClip(t, ffmpeg)
	engine := testEngine(t)
	activity := make(chan string, 2)
	engine.pipeline = NewPipeline(ffmpeg, func(key string) { activity <- key })
	engine.pipeline.devices = map[string]hardwareDevice{"nvenc": {kind: "missing_encoder"}}
	job, err := engine.Configure(t.Context(), strings.Repeat("9", 32), spec, 0)
	if err != nil {
		t.Fatal(err)
	}
	stageAsset(t, job, "init.mp4", io.Discard)
	stageAsset(t, job, "seg-00000.m4s", io.Discard)
	if !job.soft || len(activity) != 1 || <-activity != "playback.hardware_fallback" {
		t.Fatal("failed hardware path did not transparently retry the same segment once in software")
	}
}

func TestSoftwareFailureDoesNotEndOtherPlayback(t *testing.T) {
	ffmpeg := pipelineTools(t)
	spec := generatedClip(t, ffmpeg)
	engine := testEngine(t)
	engine.pipeline = NewPipeline(ffmpeg, nil)
	engine.pipeline.devices = map[string]hardwareDevice{}
	broken := spec
	broken.Input = filepath.Join(t.TempDir(), "missing.mkv")
	broken.Mode = "video"
	bad, err := engine.Configure(t.Context(), strings.Repeat("a", 32), broken, 0)
	if err != nil {
		t.Fatal(err)
	}
	spec.Mode = "remux"
	good, err := engine.Configure(t.Context(), strings.Repeat("b", 32), spec, 0)
	if err != nil {
		t.Fatal(err)
	}
	expectCode(t, bad.Serve(httptest.NewRecorder(), httptest.NewRequest("GET", "/", nil), "init.mp4"), "transcode_failed")
	stageAsset(t, good, "seg-00000.m4s", io.Discard)
}

func TestGeneratedPGSIsBurnedAndHDRBecomesSDR(t *testing.T) {
	ffmpeg := pipelineTools(t)
	lineup := NewPipeline(ffmpeg, nil)
	for _, name := range []string{"subs-pgs", "hevc10-hdr"} {
		t.Run(name, func(t *testing.T) {
			path, err := filepath.Abs("../../testdata/media/" + name + ".mkv")
			if err != nil {
				t.Fatal(err)
			}
			if _, err := os.Stat(path); errors.Is(err, os.ErrNotExist) {
				t.Skip("generate with scripts/gen-fixtures.sh --quick")
			}
			spec := Spec{Input: path, Mode: "video", Width: 640, Height: 360, FPS: 24, AudioIndex: 1, Channels: 2, SubtitleIndex: -1, Bitrate: 1_600_000}
			if name == "subs-pgs" {
				spec.SubtitleIndex = 2
			} else {
				spec.HDR = "hdr10"
				filters := lineup.detectFilters(t.Context())
				if filters.softwareTone(spec.HDR) == "" {
					t.Skip("FFmpeg does not provide tone mapping")
				}
			}
			file := pipelineOutput(t, lineup, spec, "software")
			if name == "hevc10-hdr" {
				data, err := exec.CommandContext(t.Context(), "ffprobe", "-v", "error", "-select_streams", "v:0", "-show_entries", "stream=pix_fmt,color_space,color_transfer,color_primaries", "-of", "csv=p=0", file).Output()
				if err != nil || !bytes.Contains(data, []byte("yuv420p,bt709,bt709,bt709")) {
					t.Fatalf("not SDR: %s %v", data, err)
				}
				return
			}
			crop := func(input string) []byte {
				data, err := exec.CommandContext(t.Context(), ffmpeg, "-v", "error", "-i", input, "-ss", "2", "-map", "0:V:0", "-frames:v", "1", "-vf", "crop=100:16:150:290,format=gray", "-f", "rawvideo", "pipe:1").Output()
				if err != nil || len(data) != 1600 {
					t.Fatalf("read subtitle pixels: %v, %d", err, len(data))
				}
				return data
			}
			pixels := crop(file)
			if slices.Min(pixels) < 220 || slices.Min(crop(path)) >= 220 {
				t.Fatal("white subtitle bitmap was not overlaid on the source")
			}
		})
	}
}

func TestRunningProcessStopsAndClosesHandles(t *testing.T) {
	ffmpeg := pipelineTools(t)
	output := filepath.Join(t.TempDir(), "recording.mkv")
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	process, err := startProcess(ffmpeg, []string{"-v", "error", "-re", "-f", "lavfi", "-i", "color=s=160x96:r=10", "-c:v", "libx264", output}, "", nil, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer process.Stop()
	for {
		if _, err := os.Stat(output); err == nil {
			break
		}
		select {
		case <-ctx.Done():
			t.Fatal("encoder did not open output")
		case <-time.After(15 * time.Millisecond):
		}
	}
	start := time.Now()
	process.Pause(true)
	process.Stop()
	if time.Since(start) > 4*time.Second || process.Fallback() {
		t.Fatal("orderly stop hung or triggered fallback")
	}
	if err := os.Remove(output); err != nil {
		t.Fatal("output handle not closed", err)
	}
}
