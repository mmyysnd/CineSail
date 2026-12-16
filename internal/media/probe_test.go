package media

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func TestChineseTrackLanguage(t *testing.T) {
	for tag, want := range map[string]string{
		"zh": "zh", "zho": "zh", "chs": "zh-Hans", "zh-SG": "zh-Hans", "ZH_Hans_TW": "zh-Hans",
		"cht": "zh-Hant", "zh-Hant-CN": "zh-Hant", "zh-MO": "zh-Hant", "zh_HK": "zh-Hant",
	} {
		if got := normalizeLanguage(tag); got != want {
			t.Errorf("%s = %s, want %s", tag, got, want)
		}
	}
}

func TestNormalizeProbe(t *testing.T) {
	raw := []byte(`{"format":{"format_name":"matroska,webm","duration":"20.500","bit_rate":"62000000"},"streams":[{"index":0,"codec_type":"video","codec_name":"hevc","profile":"Main 10","width":3840,"height":2160,"level":153,"pix_fmt":"yuv420p10le","r_frame_rate":"24000/1001","color_transfer":"smpte2084","side_data_list":[{"side_data_type":"DOVI configuration record","dv_profile":8,"dv_bl_signal_compatibility_id":1}],"disposition":{"default":1}},{"index":1,"codec_type":"audio","codec_name":"aac","channels":2},{"index":2,"codec_type":"audio","codec_name":"truehd","channels":8,"channel_layout":"7.1","profile":"Dolby TrueHD + Dolby Atmos","tags":{"language":"eng","title":"Main"},"disposition":{"default":1}},{"index":3,"codec_type":"subtitle","codec_name":"subrip","tags":{"language":"chi"},"disposition":{"forced":1,"hearing_impaired":1}}],"chapters":[{"start_time":"3.25","tags":{"title":"Opening"}}]}`)
	i, err := NormalizeProbe(raw)
	if err != nil {
		t.Fatal(err)
	}
	if i.Container != "mkv" || i.DurationMs != 20500 || i.Bitrate != 62000000 || i.BitDepth != 10 || i.HDR != "dv+hdr10" || i.AudioCodec != "truehd" || !i.AudioAtmos || i.AudioChannels != 8 {
		t.Fatalf("unexpected normalized information: %+v", i)
	}
	if i.FPS < 23.97 || i.FPS > 23.98 {
		t.Fatalf("fps = %v", i.FPS)
	}
	if len(i.Streams) != 4 || i.Streams[2].Language != "en" || i.Streams[3].Language != "zh" || !i.Streams[3].Text || !i.Streams[3].Forced || !i.Streams[3].SDH {
		t.Fatalf("streams = %+v", i.Streams)
	}
	if len(i.Chapters) != 1 || i.Chapters[0].StartMs != 3250 {
		t.Fatalf("chapters = %+v", i.Chapters)
	}
}

func TestHDRNormalization(t *testing.T) {
	for _, tc := range []struct{ transfer, side, want string }{
		{"smpte2084", "", "hdr10"}, {"arib-std-b67", "", "hlg"},
		{"smpte2084", `,"side_data_list":[{"side_data_type":"HDR Dynamic Metadata SMPTE2094-40 (HDR10+)"}]`, "hdr10plus"},
		{"arib-std-b67", `,"side_data_list":[{"side_data_type":"DOVI configuration record","dv_profile":8,"dv_bl_signal_compatibility_id":4}]`, "dv+hlg"},
		{"", `,"side_data_list":[{"side_data_type":"DOVI configuration record","dv_profile":5}]`, "dv"},
	} {
		i, err := NormalizeProbe([]byte(`{"streams":[{"index":0,"codec_type":"video","codec_name":"hevc","color_transfer":"` + tc.transfer + `"` + tc.side + `}]}`))
		if err != nil || i.HDR != tc.want {
			t.Errorf("transfer %s: got %q, %v; want %q", tc.transfer, i.HDR, err, tc.want)
		}
	}
	if _, err := NormalizeProbe([]byte(`broken`)); err == nil {
		t.Fatal("invalid probe JSON accepted")
	}
}

func TestProbeRejectsRemoteAndMissingTool(t *testing.T) {
	p := &Prober{}
	if _, err := p.Probe(context.Background(), "https://example.test/video.mp4"); !errors.Is(err, ErrNotLocal) {
		t.Fatalf("remote error = %v", err)
	}
	source := filepath.Join(t.TempDir(), "movie.mkv")
	if err := os.WriteFile(source, []byte("bad"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := p.Probe(context.Background(), source); !errors.Is(err, ErrFFmpegMissing) {
		t.Fatalf("missing tool error = %v", err)
	}
}

func TestProbeAndThumbnailWithFFmpeg(t *testing.T) {
	p := NewProber("")
	if !p.Available() || p.FFmpeg == "" {
		t.Skip("FFmpeg/ffprobe unavailable; real media integration skipped")
	}
	source := filepath.Join(t.TempDir(), "signal.mp4")
	cmd := exec.Command(p.FFmpeg, "-hide_banner", "-loglevel", "error", "-f", "lavfi", "-i", "testsrc2=size=320x180:rate=10", "-f", "lavfi", "-i", "sine=frequency=440:sample_rate=48000", "-t", "8", "-c:v", "libx264", "-preset", "ultrafast", "-c:a", "aac", "-ac", "2", source)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("generate signal: %v: %s", err, out)
	}
	i, err := p.Probe(context.Background(), source)
	if err != nil {
		t.Fatal(err)
	}
	if i.Container != "mp4" || i.Width != 320 || i.Height != 180 || i.VideoCodec != "h264" || i.AudioChannels != 2 || i.DurationMs < 7900 {
		t.Fatalf("signal info: %+v", i)
	}
	dataDir := t.TempDir()
	path, err := p.Thumbnail(context.Background(), source, dataDir, 12, i.DurationMs)
	if err != nil {
		t.Fatal(err)
	}
	if path != filepath.Join(dataDir, "metadata", "items", "12", "thumb.jpg") {
		t.Fatalf("thumbnail path = %s", path)
	}
	if fi, err := os.Stat(path); err != nil || fi.Size() == 0 {
		t.Fatalf("thumbnail missing: %v", err)
	}
	if _, err := p.Thumbnail(context.Background(), source, dataDir, -1, i.DurationMs); err == nil {
		t.Fatal("invalid item id accepted")
	}
	canceled, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := p.Probe(canceled, source); err == nil {
		t.Fatal("canceled probe accepted")
	}
}
