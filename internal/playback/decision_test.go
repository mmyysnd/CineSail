package playback

import (
	"errors"
	"testing"

	"github.com/mmyysnd/CineSail/internal/auth"
	"github.com/mmyysnd/CineSail/internal/httpx"
)

// 几种有代表性的浏览器。
var (
	chrome = Capabilities{Containers: []string{"mp4", "webm", "mse"}, Video: []VideoCap{{Codec: "h264", MaxBitDepth: 8}, {Codec: "vp9", MaxBitDepth: 10}, {Codec: "av1", MaxBitDepth: 10}},
		Audio: []string{"aac", "mp3", "opus", "flac"}}
	chromeHEVC = Capabilities{Containers: []string{"mp4", "webm", "mse"}, Video: []VideoCap{{Codec: "h264", MaxBitDepth: 8}, {Codec: "hevc", MaxBitDepth: 10, HDR: true}, {Codec: "vp9", MaxBitDepth: 10}},
		Audio: []string{"aac", "mp3", "opus", "flac"}}
	safari = Capabilities{Containers: []string{"mp4", "hls-native", "mse"}, Video: []VideoCap{{Codec: "h264", MaxBitDepth: 8}, {Codec: "hevc", MaxBitDepth: 10, HDR: true, DV: true}},
		Audio: []string{"aac", "mp3", "flac", "ac3", "eac3"}}
)

func policyOf(remux, audio, video bool) auth.Policy {
	p := auth.DefaultPolicy()
	p.Remux, p.AudioTranscode, p.VideoTranscode = remux, audio, video
	return p
}

// TestDecisionTable 把 docs/07-playback.md 4.5 与第 11 节的每一行固定下来。
func TestDecisionTable(t *testing.T) {
	all, noVideo, directOnly := policyOf(true, true, true), policyOf(true, true, false), policyOf(false, false, false)
	capped := all
	capped.MaxBitrateKbps = 20000
	file := func(container, video string, depth int, hdr, audio string) Source {
		return Source{Kind: "file", Container: container, VideoCodec: video, BitDepth: depth, HDR: hdr, Width: 1920, Height: 1080, Bitrate: 6_000_000, AudioCodec: audio, AudioIsDefault: true}
	}
	second := file("mp4", "h264", 8, "", "aac")
	second.AudioIsDefault = false
	secondMKV := file("mkv", "h264", 8, "", "aac")
	secondMKV.AudioIsDefault = false
	uhd := file("mp4", "h264", 8, "", "aac")
	uhd.Width, uhd.Height, uhd.Bitrate = 3840, 2160, 60_000_000
	remote := file("mp4", "h264", 8, "", "aac")
	remote.Remote = true
	remoteMKV := file("mkv", "hevc", 8, "", "aac")
	remoteMKV.Remote = true
	hls := Source{Kind: "hls", Remote: true, AudioIsDefault: true}
	unknown := Source{Kind: "file", Remote: true, AudioIsDefault: true}
	noRange := remote
	noRange.NoRange = true
	dvOnly := file("mp4", "hevc", 10, "dv", "aac")
	tall := file("mp4", "h264", 8, "", "aac")
	tall.Width, tall.Height = 3840, 2160
	small := chrome
	small.MaxWidth, small.MaxHeight = 1920, 1080

	tests := []struct {
		name    string
		src     Source
		caps    Capabilities
		policy  auth.Policy
		choice  Choice
		want    Mode
		need    string // 非空表示应当返回 transcode_required，并指明这一项
		dropped bool
	}{
		// 4.5 示例
		{name: "MP4 H.264+AAC", src: file("mp4", "h264", 8, "", "aac"), caps: chrome, policy: all, want: Direct},
		{name: "MP4 H.264+AAC 只允许直接播放", src: file("mp4", "h264", 8, "", "aac"), caps: safari, policy: directOnly, want: Direct},
		{name: "MKV H.264+AAC", src: file("mkv", "h264", 8, "", "aac"), caps: chrome, policy: all, want: Remux},
		{name: "MKV HEVC 10 位 HDR+E-AC-3，Safari", src: file("mkv", "hevc", 10, "hdr10", "eac3"), caps: safari, policy: all, want: Remux},
		{name: "MKV HEVC 10 位 HDR+TrueHD，Safari", src: file("mkv", "hevc", 10, "hdr10", "truehd"), caps: safari, policy: all, want: Audio},
		{name: "MKV HEVC+DTS，不支持 HEVC 的 Chrome", src: file("mkv", "hevc", 8, "", "dts"), caps: chrome, policy: all, want: Video},
		{name: "MP4 选第二条音轨", src: second, caps: chrome, policy: all, want: Remux},
		{name: "MKV 选 PGS 字幕", src: file("mkv", "h264", 8, "", "aac"), caps: chrome, policy: all, choice: Choice{GraphicSubtitle: true}, want: Video},
		{name: "4K 60 Mbps，码率上限 20 Mbps", src: uhd, caps: chrome, policy: capped, want: Video},
		{name: "AVI MPEG-4+MP3", src: file("avi", "mpeg4", 8, "", "mp3"), caps: chrome, policy: all, want: Video},
		{name: "远端 MP4，代理关闭", src: remote, caps: chrome, policy: directOnly, want: Direct},
		{name: "远端 MKV HEVC+AAC，Safari", src: remoteMKV, caps: safari, policy: all, want: Remux},

		// 第 11 节验收矩阵
		{name: "MP4 H.264+AAC，关闭视频转码", src: file("mp4", "h264", 8, "", "aac"), caps: chrome, policy: noVideo, want: Direct},
		{name: "MKV H.264+AAC，关闭视频转码", src: file("mkv", "h264", 8, "", "aac"), caps: chrome, policy: noVideo, want: Remux},
		{name: "MKV H.264+AC-3，支持 AC-3", src: file("mkv", "h264", 8, "", "ac3"), caps: safari, policy: noVideo, want: Remux},
		{name: "MKV H.264+AC-3，不支持 AC-3", src: file("mkv", "h264", 8, "", "ac3"), caps: chrome, policy: noVideo, want: Audio},
		{name: "MKV H.264+DTS", src: file("mkv", "h264", 8, "", "dts"), caps: safari, policy: noVideo, want: Audio},
		{name: "MKV HEVC 10 位+AAC，支持 HEVC", src: file("mkv", "hevc", 10, "", "aac"), caps: chromeHEVC, policy: noVideo, want: Remux},
		{name: "MKV HEVC 10 位+AAC，不支持 HEVC", src: file("mkv", "hevc", 10, "", "aac"), caps: chrome, policy: all, want: Video},
		{name: "MKV HEVC 10 位+AAC，不支持 HEVC 且关闭视频转码", src: file("mkv", "hevc", 10, "", "aac"), caps: chrome, policy: noVideo, need: "video"},
		{name: "AVI MPEG-4+MP3，关闭视频转码", src: file("avi", "mpeg4", 8, "", "mp3"), caps: chrome, policy: noVideo, need: "video"},
		{name: "MKV 两条音轨选第二条", src: secondMKV, caps: chrome, policy: noVideo, want: Remux},
		{name: "MKV 选 PGS 字幕，关闭视频转码", src: file("mkv", "h264", 8, "", "aac"), caps: chrome, policy: noVideo, choice: Choice{GraphicSubtitle: true}, want: Remux, dropped: true},
		{name: "远端 HLS，支持 MSE", src: hls, caps: chrome, policy: directOnly, want: Direct},
		{name: "远端 HLS，原生支持", src: hls, caps: Capabilities{Containers: []string{"mp4", "hls-native"}}, policy: directOnly, want: Direct},
		{name: "远端 HLS，都不支持", src: hls, caps: Capabilities{Containers: []string{"mp4"}}, policy: all, want: Remux},

		// 4.1、4.2 的其余条件
		{name: "WebM VP9+Opus", src: file("webm", "vp9", 8, "", "opus"), caps: chrome, policy: directOnly, want: Direct},
		{name: "WebM，不能直出时 VP9 不复制进 fMP4", src: file("webm", "vp9", 8, "", "opus"), caps: Capabilities{Containers: []string{"mp4"}, Video: []VideoCap{{Codec: "vp9", MaxBitDepth: 8}}, Audio: []string{"opus"}}, policy: all, want: Video},
		{name: "MKV 里的 VP9 不能原样复制", src: file("mkv", "vp9", 8, "", "opus"), caps: chrome, policy: all, want: Video},
		{name: "H.264 10 位一律不支持", src: file("mp4", "h264", 10, "", "aac"), caps: chromeHEVC, policy: all, want: Video},
		{name: "HDR 片源而浏览器不支持 HDR", src: file("mp4", "hevc", 10, "hdr10", "aac"), caps: Capabilities{Containers: []string{"mp4"}, Video: []VideoCap{{Codec: "hevc", MaxBitDepth: 10}}, Audio: []string{"aac"}}, policy: all, want: Video},
		{name: "只有杜比视界层，设备不支持杜比视界", src: dvOnly, caps: chromeHEVC, policy: all, want: Video},
		{name: "只有杜比视界层，设备支持", src: dvOnly, caps: safari, policy: all, want: Direct},
		{name: "杜比视界带 HDR10 兼容层", src: file("mp4", "hevc", 10, "dv+hdr10", "aac"), caps: chromeHEVC, policy: all, want: Direct},
		{name: "选择低于原画的画质", src: file("mp4", "h264", 8, "", "aac"), caps: chrome, policy: all, choice: Choice{Quality: "720p"}, want: Video},
		{name: "选择不低于原画的画质档位", src: file("mp4", "h264", 8, "", "aac"), caps: chrome, policy: all, choice: Choice{Quality: "1080p"}, want: Direct},
		{name: "分辨率超过浏览器上限", src: tall, caps: small, policy: all, want: Video},
		{name: "码率没超过上限", src: file("mp4", "h264", 8, "", "aac"), caps: chrome, policy: capped, want: Direct},
		{name: "直播流", src: Source{Kind: "live", Remote: true, AudioIsDefault: true}, caps: chrome, policy: all, want: Remux},
		{name: "远端地址不支持按范围读取", src: noRange, caps: chrome, policy: all, want: Remux},
		{name: "远端片源还没有媒体信息", src: unknown, caps: chrome, policy: directOnly, want: Direct},
		{name: "只允许直接播放时的 MKV", src: file("mkv", "h264", 8, "", "aac"), caps: chrome, policy: directOnly, need: "remux"},
		{name: "只允许重新封装时的 DTS", src: file("mkv", "h264", 8, "", "dts"), caps: chrome, policy: policyOf(true, false, false), need: "audio"},

		// 4.4 自动降级
		{name: "直接播放失败后", src: file("mp4", "h264", 8, "", "aac"), caps: chrome, policy: all, choice: Choice{HasFailed: true, FailedMode: Direct}, want: Remux},
		{name: "重新封装失败后", src: file("mkv", "h264", 8, "", "aac"), caps: chrome, policy: all, choice: Choice{HasFailed: true, FailedMode: Remux}, want: Audio},
		{name: "音频转码失败后", src: file("mkv", "h264", 8, "", "dts"), caps: chrome, policy: all, choice: Choice{HasFailed: true, FailedMode: Audio}, want: Video},
		{name: "降级仍受权限约束", src: file("mp4", "h264", 8, "", "aac"), caps: chrome, policy: directOnly, choice: Choice{HasFailed: true, FailedMode: Direct}, need: "remux"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got, err := Decide(test.src, test.caps.Normalize(), test.policy, test.choice)
			if test.need != "" {
				var apiErr *httpx.APIError
				if !errors.As(err, &apiErr) || apiErr.Status != 403 || apiErr.Code != "transcode_required" {
					t.Fatalf("Decide = %+v, %v; want transcode_required", got, err)
				}
				if apiErr.Detail["need"] != test.need {
					t.Fatalf("need = %v, want %s", apiErr.Detail, test.need)
				}
				return
			}
			if err != nil {
				t.Fatalf("Decide: %v", err)
			}
			if got.Mode != test.want || got.SubtitleDropped != test.dropped {
				t.Fatalf("Decide = %s (dropped %v), want %s (dropped %v)", got.Mode, got.SubtitleDropped, test.want, test.dropped)
			}
		})
	}
}

// TestCapabilitiesNormalize：浏览器上报的内容是别人的输入，只留下认识的那几样。
func TestCapabilitiesNormalize(t *testing.T) {
	raw := Capabilities{
		Containers: []string{" MP4 ", "mp4", "mkv", "hls-native", "<script>"},
		Video:      []VideoCap{{Codec: "H264", MaxBitDepth: 8, HDR: true}, {Codec: "hevc", MaxBitDepth: 12, HDR: true, DV: true}, {Codec: "hevc", MaxBitDepth: 8}, {Codec: "wmv"}},
		Audio:      []string{"AAC", "aac", "dts", "eac3"},
		MaxWidth:   3840, MaxHeight: 99999,
	}
	got := raw.Normalize()
	if len(got.Containers) != 2 || got.Containers[0] != "mp4" || got.Containers[1] != "hls-native" {
		t.Errorf("containers = %v", got.Containers)
	}
	if len(got.Video) != 2 {
		t.Fatalf("video = %+v", got.Video)
	}
	// 8 位的解码器不可能支持 HDR；同一种编码报了两次时取较强的一条。
	if h264 := got.Video[0]; h264.Codec != "h264" || h264.MaxBitDepth != 8 || h264.HDR {
		t.Errorf("h264 = %+v", h264)
	}
	if hevc := got.Video[1]; hevc.Codec != "hevc" || hevc.MaxBitDepth != 10 || !hevc.HDR || !hevc.DV {
		t.Errorf("hevc = %+v", hevc)
	}
	if len(got.Audio) != 2 || got.Audio[0] != "aac" || got.Audio[1] != "eac3" {
		t.Errorf("audio = %v", got.Audio)
	}
	if got.MaxWidth != 3840 || got.MaxHeight != 0 {
		t.Errorf("limits = %d x %d", got.MaxWidth, got.MaxHeight)
	}
	empty := Capabilities{}.Normalize()
	if empty.Containers == nil || empty.Video == nil || empty.Audio == nil {
		t.Error("normalized capabilities must not carry nil lists")
	}
}
