package media

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"
)

// ErrFFmpegMissing allows scans to continue without optional media tools.
var ErrFFmpegMissing = errors.New("ffmpeg or ffprobe is unavailable")

// ErrNotLocal prevents remote media from being contacted while scanning.
var ErrNotLocal = errors.New("media source must be an absolute local file path")

// Stream preserves ffprobe's original track index for playback selection.
type Stream struct {
	Index    int     `json:"index"`
	Type     string  `json:"type"`
	Codec    string  `json:"codec"`
	Profile  string  `json:"profile,omitempty"`
	Width    int     `json:"width,omitempty"`
	Height   int     `json:"height,omitempty"`
	BitDepth int     `json:"bitDepth,omitempty"`
	FPS      float64 `json:"fps,omitempty"`
	HDR      string  `json:"hdr,omitempty"`
	Bitrate  int64   `json:"bitrate,omitempty"`
	Channels int     `json:"channels,omitempty"`
	Layout   string  `json:"layout,omitempty"`
	Atmos    bool    `json:"atmos,omitempty"`
	Language string  `json:"language,omitempty"`
	Title    string  `json:"title,omitempty"`
	Default  bool    `json:"default"`
	Forced   bool    `json:"forced,omitempty"`
	SDH      bool    `json:"sdh,omitempty"`
	Text     bool    `json:"text,omitempty"`
}

// Chapter is retained for future chapter navigation.
type Chapter struct {
	StartMs int64  `json:"startMs"`
	Title   string `json:"title,omitempty"`
}

// Info is the database-ready summary of the default video and audio streams.
type Info struct {
	Container                string
	DurationMs               int64
	Bitrate                  int64
	Width, Height            int
	VideoCodec, VideoProfile string
	VideoLevel, BitDepth     int
	FPS                      float64
	HDR, AudioCodec          string
	AudioChannels            int
	AudioAtmos               bool
	Streams                  []Stream
	Chapters                 []Chapter
}

// Prober keeps executable paths, never a context or remote source address.
type Prober struct{ FFmpeg, FFprobe string }

// NewProber finds ffprobe beside the configured ffmpeg before trying PATH.
func NewProber(configured string) *Prober {
	p := &Prober{FFmpeg: FindFFmpeg(configured)}
	name := exeName("ffprobe")
	var candidates []string
	if p.FFmpeg != "" {
		candidates = append(candidates, filepath.Join(filepath.Dir(p.FFmpeg), name))
	}
	if configured != "" {
		if fi, err := os.Stat(configured); err == nil && fi.IsDir() {
			candidates = append(candidates, filepath.Join(configured, name))
		}
	}
	candidates = append(candidates, filepath.Join(jellyfinDir, name))
	p.FFprobe = findBinary("ffprobe", candidates...)
	return p
}

// Available reports whether local media can be probed.
func (p *Prober) Available() bool { return p != nil && p.FFprobe != "" }

func localSource(path string) error {
	if !filepath.IsAbs(path) || strings.Contains(path, "://") {
		return ErrNotLocal
	}
	fi, err := os.Stat(path)
	if err != nil {
		return fmt.Errorf("inspect local media: %w", err)
	}
	if !fi.Mode().IsRegular() {
		return ErrNotLocal
	}
	return nil
}

// Probe limits execution and output, and does not accept network protocols.
func (p *Prober) Probe(ctx context.Context, path string) (Info, error) {
	if err := localSource(path); err != nil {
		return Info{}, err
	}
	if !p.Available() {
		return Info{}, ErrFFmpegMissing
	}
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	return p.probe(ctx, path, "file,crypto,data")
}

func (p *Prober) ProbeRemote(ctx context.Context, target string) (Info, error) {
	if !p.Available() {
		return Info{}, ErrFFmpegMissing
	}
	address, err := url.Parse(target)
	if err != nil || address.Hostname() == "" {
		return Info{}, errors.New("invalid remote media address")
	}
	protocols := "http,https,tcp,tls,crypto"
	switch address.Scheme {
	case "http", "https":
	case "rtmp", "rtmps", "rtsp", "rtsps", "rtp", "udp", "mms", "mmsh", "mmst":
		protocols += ",rtmp,rtmps,rtsp,rtsps,rtp,udp,mms,mmsh,mmst"
	default:
		return Info{}, errors.New("unsupported remote media protocol")
	}
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	return p.probe(ctx, target, protocols, "-rw_timeout", "10000000")
}

func (p *Prober) probe(ctx context.Context, input, protocols string, options ...string) (Info, error) {
	args := append([]string{"-v", "error", "-protocol_whitelist", protocols}, options...)
	cmd := BackgroundCommand(ctx, p.FFprobe, append(args, "-print_format", "json", "-show_format", "-show_streams", "-show_chapters", "-i", input)...)
	var out limitedBuffer
	out.limit = 8 << 20
	cmd.Stdout = &out
	if err := cmd.Run(); err != nil {
		if ctx.Err() != nil {
			return Info{}, ctx.Err()
		}
		return Info{}, fmt.Errorf("probe media: %w", err)
	}
	return NormalizeProbe(out.Bytes())
}

// Thumbnail writes only beneath the configured data directory.
func (p *Prober) Thumbnail(ctx context.Context, source, dataDir string, itemID, durationMs int64) (string, error) {
	if err := localSource(source); err != nil {
		return "", err
	}
	if p == nil || p.FFmpeg == "" {
		return "", ErrFFmpegMissing
	}
	if itemID <= 0 || durationMs <= 0 {
		return "", errors.New("thumbnail requires a valid item and duration")
	}
	base, err := filepath.Abs(dataDir)
	if err != nil {
		return "", err
	}
	base, err = filepath.EvalSymlinks(base)
	if err != nil {
		return "", fmt.Errorf("resolve data directory: %w", err)
	}
	dir := base
	for _, component := range []string{"metadata", "items", strconv.FormatInt(itemID, 10)} {
		dir = filepath.Join(dir, component)
		if fi, e := os.Lstat(dir); e == nil {
			if fi.Mode()&os.ModeSymlink != 0 || !fi.IsDir() {
				return "", errors.New("thumbnail directory must not contain symbolic links")
			}
		} else if !errors.Is(e, os.ErrNotExist) {
			return "", e
		} else if e = os.Mkdir(dir, 0700); e != nil {
			return "", fmt.Errorf("create thumbnail directory: %w", e)
		}
	}
	realDir, err := filepath.EvalSymlinks(dir)
	if err != nil {
		return "", err
	}
	rel, err := filepath.Rel(base, realDir)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", errors.New("thumbnail directory escapes data directory")
	}
	f, err := os.CreateTemp(realDir, ".thumb-*.jpg")
	if err != nil {
		return "", err
	}
	temp := f.Name()
	if err = f.Close(); err != nil {
		return "", err
	}
	defer os.Remove(temp)
	seek := math.Max(5, float64(durationMs)/10000)
	if seek >= float64(durationMs)/1000 {
		seek = float64(durationMs) * 0.9 / 1000
	}
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	cmd := BackgroundCommand(ctx, p.FFmpeg, "-hide_banner", "-loglevel", "error", "-nostdin", "-y", "-protocol_whitelist", "file,crypto,data", "-ss", strconv.FormatFloat(seek, 'f', 3, 64), "-i", source, "-frames:v", "1", "-an", "-vf", "scale=640:-2", "-q:v", "3", temp)
	if err = cmd.Run(); err != nil {
		if ctx.Err() != nil {
			return "", fmt.Errorf("create thumbnail: %w", ctx.Err())
		}
		return "", fmt.Errorf("create thumbnail: %w", err)
	}
	if fi, e := os.Stat(temp); e != nil || fi.Size() == 0 {
		return "", errors.New("thumbnail produced no image")
	}
	path := filepath.Join(realDir, "thumb.jpg")
	if err = os.Rename(temp, path); err != nil {
		return "", fmt.Errorf("save thumbnail: %w", err)
	}
	return path, nil
}

func BackgroundCommand(ctx context.Context, program string, args ...string) *exec.Cmd {
	if runtime.GOOS == "linux" {
		if nice, e := exec.LookPath("nice"); e == nil {
			args = append([]string{"-n", "10", program}, args...)
			program = nice
		}
		if ionice, e := exec.LookPath("ionice"); e == nil {
			args = append([]string{"-t", "-c", "3", program}, args...)
			program = ionice
		}
	}
	cmd := exec.CommandContext(ctx, program, args...)
	watchParent(cmd)
	return cmd
}

type limitedBuffer struct {
	bytes.Buffer
	limit int
}

func (b *limitedBuffer) Write(p []byte) (int, error) {
	if b.Len()+len(p) > b.limit {
		return 0, errors.New("media probe output exceeds limit")
	}
	return b.Buffer.Write(p)
}

type number float64

func (n *number) UnmarshalJSON(raw []byte) error {
	s := strings.Trim(string(raw), "\"")
	v, _ := strconv.ParseFloat(s, 64)
	*n = number(v)
	return nil
}

type rawStream struct {
	Index       int                          `json:"index"`
	Type        string                       `json:"codec_type"`
	Codec       string                       `json:"codec_name"`
	Profile     string                       `json:"profile"`
	Width       int                          `json:"width"`
	Height      int                          `json:"height"`
	Level       int                          `json:"level"`
	PixFmt      string                       `json:"pix_fmt"`
	Bits        number                       `json:"bits_per_raw_sample"`
	Rate        string                       `json:"r_frame_rate"`
	AvgRate     string                       `json:"avg_frame_rate"`
	Transfer    string                       `json:"color_transfer"`
	Bitrate     number                       `json:"bit_rate"`
	Duration    number                       `json:"duration"`
	Channels    int                          `json:"channels"`
	Layout      string                       `json:"channel_layout"`
	Tags        map[string]string            `json:"tags"`
	Disposition map[string]int               `json:"disposition"`
	SideData    []map[string]json.RawMessage `json:"side_data_list"`
}

func secondsToMs(sec number) int64 { return int64(math.Round(float64(sec) * 1000)) }

// NormalizeProbe is pure so HDR and track rules can be tested without FFmpeg.
func NormalizeProbe(raw []byte) (Info, error) {
	var doc struct {
		Format struct {
			Name     string `json:"format_name"`
			Duration number `json:"duration"`
			Bitrate  number `json:"bit_rate"`
		} `json:"format"`
		Streams  []rawStream `json:"streams"`
		Chapters []struct {
			Start number            `json:"start_time"`
			Tags  map[string]string `json:"tags"`
		} `json:"chapters"`
	}
	if err := json.Unmarshal(raw, &doc); err != nil {
		return Info{}, fmt.Errorf("decode media probe: %w", err)
	}
	i := Info{
		Container: normalizeContainer(doc.Format.Name, doc.Streams), DurationMs: secondsToMs(doc.Format.Duration),
		Bitrate: int64(doc.Format.Bitrate), Streams: []Stream{}, Chapters: []Chapter{},
	}
	videoIndex, audioIndex := -1, -1
	for _, r := range doc.Streams {
		if r.Type != "video" && r.Type != "audio" && r.Type != "subtitle" {
			continue
		}
		if r.Type == "video" && r.Disposition["attached_pic"] != 0 {
			continue
		}
		s := Stream{
			Index: r.Index, Type: r.Type, Codec: r.Codec, Profile: r.Profile,
			Width: r.Width, Height: r.Height, Bitrate: int64(r.Bitrate),
			Channels: r.Channels, Layout: r.Layout,
			Default: r.Disposition["default"] != 0, Forced: r.Disposition["forced"] != 0,
			SDH:      r.Disposition["hearing_impaired"] != 0 || r.Disposition["captions"] != 0,
			Language: normalizeLanguage(r.Tags["language"]), Title: r.Tags["title"],
		}
		switch r.Type {
		case "video":
			s.BitDepth = bitDepth(r)
			s.FPS = frameRate(r.AvgRate)
			if s.FPS == 0 {
				s.FPS = frameRate(r.Rate)
			}
			s.HDR = detectHDR(r)
			if videoIndex < 0 || (!i.Streams[videoIndex].Default && s.Default) {
				videoIndex = len(i.Streams)
				i.VideoLevel = r.Level
			}
		case "audio":
			if r.Codec == "truehd" || r.Codec == "eac3" {
				side, _ := json.Marshal(r.SideData)
				profile := strings.ToLower(r.Profile + " " + r.Tags["title"] + " " + string(side))
				s.Atmos = strings.Contains(profile, "atmos") || strings.Contains(profile, "joc")
			}
			if audioIndex < 0 || (!i.Streams[audioIndex].Default && s.Default) {
				audioIndex = len(i.Streams)
			}
		case "subtitle":
			switch r.Codec {
			case "subrip", "srt", "ass", "ssa", "webvtt", "mov_text", "text", "ttml":
				s.Text = true
			}
		}
		i.Streams = append(i.Streams, s)
		if i.DurationMs == 0 && r.Duration > 0 {
			i.DurationMs = secondsToMs(r.Duration)
		}
	}
	if videoIndex >= 0 {
		v := i.Streams[videoIndex]
		i.Width, i.Height, i.VideoCodec, i.VideoProfile = v.Width, v.Height, v.Codec, v.Profile
		i.BitDepth, i.FPS, i.HDR = v.BitDepth, v.FPS, v.HDR
	}
	if audioIndex >= 0 {
		a := i.Streams[audioIndex]
		i.AudioCodec, i.AudioChannels, i.AudioAtmos = a.Codec, a.Channels, a.Atmos
	}
	for _, c := range doc.Chapters {
		i.Chapters = append(i.Chapters, Chapter{StartMs: secondsToMs(c.Start), Title: c.Tags["title"]})
	}
	return i, nil
}

func normalizeContainer(name string, streams []rawStream) string {
	n, _, _ := strings.Cut(name, ",")
	switch n {
	case "matroska":
		for _, s := range streams {
			if s.Type == "video" && (s.Codec == "vp8" || s.Codec == "vp9" || s.Codec == "av1") {
				for _, other := range streams {
					if other.Type == "audio" && other.Codec != "opus" && other.Codec != "vorbis" {
						return "mkv"
					}
				}
				return "webm"
			}
		}
		return "mkv"
	case "mov":
		return "mp4"
	case "mpegts":
		return "ts"
	case "asf":
		return "wmv"
	case "mpeg":
		return "mpg"
	}
	return n
}

func frameRate(rate string) float64 {
	a, b, ok := strings.Cut(rate, "/")
	x, _ := strconv.ParseFloat(a, 64)
	if !ok {
		return x
	}
	y, _ := strconv.ParseFloat(b, 64)
	if y == 0 {
		return 0
	}
	return x / y
}

func bitDepth(r rawStream) int {
	if r.Bits > 0 {
		return int(r.Bits)
	}
	for _, n := range []int{16, 14, 12, 10, 9} {
		s := strconv.Itoa(n)
		if strings.Contains(r.PixFmt, s+"le") || strings.Contains(r.PixFmt, s+"be") {
			return n
		}
	}
	if r.PixFmt != "" {
		return 8
	}
	return 0
}
func detectHDR(r rawStream) string {
	hdr := ""
	switch r.Transfer {
	case "smpte2084":
		hdr = "hdr10"
	case "arib-std-b67":
		hdr = "hlg"
	}
	dv := false
	compat := 0
	for _, data := range r.SideData {
		var name string
		_ = json.Unmarshal(data["side_data_type"], &name)
		lower := strings.ToLower(name)
		if strings.Contains(lower, "hdr10+") || strings.Contains(lower, "smpte2094-40") {
			hdr = "hdr10plus"
		}
		if strings.Contains(lower, "dovi") || strings.Contains(lower, "dolby vision") {
			dv = true
			_ = json.Unmarshal(data["dv_bl_signal_compatibility_id"], &compat)
		}
	}
	if dv {
		if compat == 1 || hdr == "hdr10" || hdr == "hdr10plus" {
			return "dv+hdr10"
		}
		if compat == 4 || hdr == "hlg" {
			return "dv+hlg"
		}
		return "dv"
	}
	return hdr
}

// ParseLanguageTag 返回主语言和中文变体（zh-Hans、zh-Hant 或空串）。显式脚本优先于地区。
func ParseLanguageTag(tag string) (primary, variant string) {
	tag = strings.ToLower(strings.TrimSpace(tag))
	primary, rest, _ := strings.Cut(strings.ReplaceAll(tag, "_", "-"), "-")
	if primary != "zh" {
		return primary, ""
	}
	for part := range strings.SplitSeq(rest, "-") {
		if len(part) == 1 {
			break // 扩展或私有标签
		}
		switch part {
		case "hans":
			return primary, "zh-Hans"
		case "hant":
			return primary, "zh-Hant"
		case "cn", "sg":
			variant = "zh-Hans"
		case "tw", "hk", "mo":
			variant = "zh-Hant"
		}
	}
	return primary, variant
}

func normalizeLanguage(value string) string {
	if _, variant := ParseLanguageTag(value); variant != "" {
		return variant
	}
	value = strings.ToLower(value)
	switch value {
	case "chi", "zho", "zh":
		return "zh"
	case "chs":
		return "zh-Hans"
	case "cht":
		return "zh-Hant"
	case "eng":
		return "en"
	case "jpn":
		return "ja"
	case "kor":
		return "ko"
	case "fre", "fra":
		return "fr"
	case "ger", "deu":
		return "de"
	case "spa":
		return "es"
	case "ita":
		return "it"
	case "por":
		return "pt"
	case "rus":
		return "ru"
	case "und":
		return ""
	}
	return value
}
