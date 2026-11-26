package playback

import (
	"strings"

	"github.com/mmyysnd/CineSail/internal/auth"
	"github.com/mmyysnd/CineSail/internal/httpx"
)

// Mode 是播放方式，数值越大服务器做得越多。
type Mode int

// 四种播放方式，见 docs/07-playback.md 第 2 节。
const (
	Direct Mode = iota
	Remux
	Audio
	Video
)

func (m Mode) String() string {
	return [...]string{"direct", "remux", "audio", "video"}[m]
}

// parseMode 读取请求里的播放方式；写法不对时第二个返回值为假。
func parseMode(text string) (Mode, bool) {
	for m := Direct; m <= Video; m++ {
		if m.String() == text {
			return m, true
		}
	}
	return Direct, false
}

// VideoCap 是浏览器对一种视频编码的支持情况。
type VideoCap struct {
	Codec       string `json:"codec"`
	MaxBitDepth int    `json:"maxBitDepth"`
	HDR         bool   `json:"hdr"`
	DV          bool   `json:"dv"`
}

// Capabilities 是浏览器上报的播放能力，结构见 docs/05-api.md 第 9 节。
type Capabilities struct {
	Containers []string   `json:"containers"`
	Video      []VideoCap `json:"video"`
	Audio      []string   `json:"audio"`
	MaxWidth   int        `json:"maxWidth"`
	MaxHeight  int        `json:"maxHeight"`
}

var (
	knownContainers = []string{"mp4", "webm", "hls-native", "mse"}
	knownVideo      = []string{"h264", "hevc", "av1", "vp9", "vp8"}
	knownAudio      = []string{"aac", "mp3", "opus", "flac", "ac3", "eac3"}
)

func known(list []string, value string) bool {
	for _, item := range list {
		if item == value {
			return true
		}
	}
	return false
}

// Normalize 把浏览器上报的内容归纳成服务端认识的那几样：统一小写、去掉重复与不认识的项，
// 位深只认 8 与 10。上报的是别人的输入，这里不信任它的形状。没有上报分辨率上限时不限制。
func (c Capabilities) Normalize() Capabilities {
	out := Capabilities{Containers: []string{}, Video: []VideoCap{}, Audio: []string{}}
	for _, name := range c.Containers {
		name = strings.ToLower(strings.TrimSpace(name))
		if known(knownContainers, name) && !known(out.Containers, name) {
			out.Containers = append(out.Containers, name)
		}
	}
	for _, v := range c.Video {
		v.Codec = strings.ToLower(strings.TrimSpace(v.Codec))
		if !known(knownVideo, v.Codec) {
			continue
		}
		if v.MaxBitDepth >= 10 {
			v.MaxBitDepth = 10
		} else {
			v.MaxBitDepth = 8
		}
		// HDR 与杜比视界都要 10 位解码。
		if v.MaxBitDepth < 10 {
			v.HDR, v.DV = false, false
		}
		merged := false
		for i := range out.Video {
			if out.Video[i].Codec == v.Codec {
				out.Video[i].MaxBitDepth = max(out.Video[i].MaxBitDepth, v.MaxBitDepth)
				out.Video[i].HDR = out.Video[i].HDR || v.HDR
				out.Video[i].DV = out.Video[i].DV || v.DV
				merged = true
			}
		}
		if !merged {
			out.Video = append(out.Video, v)
		}
	}
	for _, name := range c.Audio {
		name = strings.ToLower(strings.TrimSpace(name))
		if known(knownAudio, name) && !known(out.Audio, name) {
			out.Audio = append(out.Audio, name)
		}
	}
	if c.MaxWidth > 0 && c.MaxWidth <= 16384 {
		out.MaxWidth = c.MaxWidth
	}
	if c.MaxHeight > 0 && c.MaxHeight <= 16384 {
		out.MaxHeight = c.MaxHeight
	}
	return out
}

func (c Capabilities) container(name string) bool { return known(c.Containers, name) }

func (c Capabilities) video(codec string) (VideoCap, bool) {
	for _, v := range c.Video {
		if v.Codec == codec {
			return v, true
		}
	}
	return VideoCap{}, false
}

// Source 是播放决策要看的片源信息。编码为空表示还没有读到媒体信息（远端片源首次播放前）：
// 这样的项目不参与判断，先按能播来试，播不了再靠自动降级。
type Source struct {
	// Kind 是片源的种类：file（本地文件或远端文件）、hls（远端 HLS）、live（直播流）。
	Kind       string
	Remote     bool
	Container  string
	VideoCodec string
	BitDepth   int
	HDR        string
	Width      int
	Height     int
	Bitrate    int64
	// AudioCodec 是所选音轨的编码；AudioIsDefault 表示它就是浏览器在原文件里会播的那一条。
	AudioCodec     string
	AudioIsDefault bool
	// NoRange 表示远端地址不支持按范围读取，拖动要靠服务器定位。
	NoRange bool
}

// Choice 是这一次播放请求里影响决策的选择。
type Choice struct {
	// GraphicSubtitle 表示选中了图形字幕（只能烧进画面）。
	GraphicSubtitle bool
	// Quality 是 auto / original / 1080p / 720p / 480p。
	Quality string
	// FailedMode 是上一次失败的方式（自动降级时带上）；HasFailed 为假表示没有。
	FailedMode Mode
	HasFailed  bool
}

// Decision 是决策结果。
type Decision struct {
	Mode Mode
	// SubtitleDropped 表示选中的图形字幕因为没有视频转码权限被放弃了，视频照常播放。
	SubtitleDropped bool
}

// qualityHeights 是各画质档位的最大高度。
var qualityHeights = map[string]int{"1080p": 1080, "720p": 720, "480p": 480}

// copyableVideo 与 copyableAudio 是重新封装（HLS / fMP4）时可以原样复制的编码。
var (
	copyableVideo = []string{"h264", "hevc", "av1"}
	copyableAudio = []string{"aac", "mp3", "ac3", "eac3", "opus", "flac"}
)

// videoPlayable 判断浏览器能不能解码片源的画面。
func videoPlayable(src Source, caps Capabilities) bool {
	if src.VideoCodec == "" {
		return true
	}
	c, ok := caps.video(src.VideoCodec)
	if !ok {
		return false
	}
	// H.264 的 10 位（Hi10P）一律视为不支持。
	if src.BitDepth > 8 && (src.VideoCodec == "h264" || src.BitDepth > c.MaxBitDepth) {
		return false
	}
	if src.HDR != "" && !c.HDR {
		return false
	}
	// 只有杜比视界层、没有 HDR10 / HLG 兼容层的片源必须由支持杜比视界的设备解码。
	if src.HDR == "dv" && !c.DV {
		return false
	}
	return true
}

// required 按 docs/07-playback.md 4.1 的顺序判断所需的最低方式。
func required(src Source, caps Capabilities, policy auth.Policy, choice Choice) Mode {
	webm := src.Container == "webm"
	needVideo := !videoPlayable(src, caps) || choice.GraphicSubtitle
	// VP9、VP8 只能在 WebM 里直接播放；其余不能原样复制的编码都要重新编码。
	if src.VideoCodec != "" && !known(copyableVideo, src.VideoCodec) && !webm {
		needVideo = true
	}
	if height, lower := qualityHeights[choice.Quality]; lower && (src.Height == 0 || src.Height > height) {
		needVideo = true
	}
	if policy.VideoTranscode && policy.MaxBitrateKbps > 0 && src.Bitrate > int64(policy.MaxBitrateKbps)*1000 {
		needVideo = true
	}
	if caps.MaxWidth > 0 && src.Width > caps.MaxWidth || caps.MaxHeight > 0 && src.Height > caps.MaxHeight {
		needVideo = true
	}
	if choice.HasFailed && choice.FailedMode >= Audio {
		needVideo = true
	}
	if needVideo {
		return Video
	}

	needAudio := src.AudioCodec != "" && !known(caps.Audio, src.AudioCodec)
	if src.AudioCodec != "" && !known(copyableAudio, src.AudioCodec) && !webm {
		needAudio = true
	}
	if choice.HasFailed && choice.FailedMode == Remux {
		needAudio = true
	}
	if needAudio {
		if src.VideoCodec != "" && !known(copyableVideo, src.VideoCodec) {
			return Video
		}
		return Audio
	}

	needRemux := false
	switch src.Kind {
	case "hls":
		// 远端 HLS：浏览器原生支持，或支持 MSE（由 hls.js 播放）时可以直接交给播放器。
		needRemux = !caps.container("hls-native") && !caps.container("mse")
	case "live":
		needRemux = true
	default:
		switch src.Container {
		case "mp4", "m4v", "mov":
			needRemux = !caps.container("mp4")
		case "webm":
			needRemux = !caps.container("webm")
		case "":
			// 还没读到媒体信息：先试直接播放。
		default:
			needRemux = true
		}
	}
	if !src.AudioIsDefault || src.NoRange || choice.HasFailed && choice.FailedMode == Direct {
		needRemux = true
	}
	if needRemux {
		if src.VideoCodec != "" && !known(copyableVideo, src.VideoCodec) {
			return Video
		}
		if src.AudioCodec != "" && !known(copyableAudio, src.AudioCodec) {
			return Audio
		}
		return Remux
	}
	return Direct
}

// allowed 是播放设置允许的最高方式。
func allowed(policy auth.Policy) Mode {
	switch {
	case policy.VideoTranscode:
		return Video
	case policy.AudioTranscode:
		return Audio
	case policy.Remux:
		return Remux
	}
	return Direct
}

// Decide 得出这一次该用哪种方式播放。需要的方式超出播放设置时返回 transcode_required，
// 并指明缺哪一项权限；不做"降级凑合"。唯一的例外是图形字幕：没有视频转码权限时放弃这条字幕，视频照常播放。
func Decide(src Source, caps Capabilities, policy auth.Policy, choice Choice) (Decision, error) {
	limit := allowed(policy)
	need := required(src, caps, policy, choice)
	dropped := false
	if need == Video && limit < Video && choice.GraphicSubtitle {
		choice.GraphicSubtitle = false
		dropped = true
		need = required(src, caps, policy, choice)
	}
	if need > limit {
		return Decision{}, &httpx.APIError{Status: 403, Code: "transcode_required", Message: "playback needs " + need.String() + " which this account is not allowed to use", Detail: map[string]any{"need": need.String()}}
	}
	return Decision{Mode: need, SubtitleDropped: dropped}, nil
}
