package transcode

import (
	"bytes"
	"context"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"
)

var hardwareOrder = []string{"nvenc", "qsv", "vaapi", "videotoolbox"}

type decodeFormat struct {
	codec string
	depth int
}

type hardwareDevice struct {
	kind    string
	node    string
	formats map[decodeFormat]bool
}

func (device hardwareDevice) accelerated() bool {
	return device.kind != "" && device.kind != "software"
}

func (device hardwareDevice) encoder() string {
	if device.accelerated() {
		return "h264_" + device.kind
	}
	return "libx264"
}

func (device hardwareDevice) supports(codec string, depth int) bool {
	if depth == 0 {
		depth = 8
	}
	return device.formats[decodeFormat{codec, depth}]
}

func (device hardwareDevice) init() []string {
	var selector string
	switch device.kind {
	case "nvenc":
		selector = "cuda=cs:0"
	case "qsv":
		selector = "qsv=cs:hw"
		if device.node != "" {
			selector += ",child_device=" + device.node
		}
	case "vaapi":
		selector = "vaapi=cs:" + device.node
	case "videotoolbox":
		selector = "videotoolbox=cs"
	default:
		return nil
	}
	return []string{"-init_hw_device", selector, "-filter_hw_device", "cs"}
}

func (device hardwareDevice) decode(stream string) []string {
	name := device.kind
	if name == "nvenc" {
		name = "cuda"
	}
	pix := name
	if name == "videotoolbox" {
		pix = "videotoolbox_vld"
	}
	if stream != "" {
		stream = ":" + stream
	}
	return []string{"-hwaccel" + stream, name, "-hwaccel_device" + stream, "cs", "-hwaccel_output_format" + stream, pix}
}

func (device hardwareDevice) upload(hdr bool) string {
	format := "nv12"
	if hdr {
		format = "p010le"
	}
	if device.kind == "videotoolbox" || (device.kind == "qsv" && !hdr) {
		return "format=" + format
	}
	if device.kind == "qsv" {
		return "format=" + format + ",hwupload=extra_hw_frames=64"
	}
	return "format=" + format + ",hwupload"
}

func (device hardwareDevice) scale(dimensions string) string {
	switch device.kind {
	case "nvenc":
		return "scale_cuda=" + dimensions + ":format=nv12"
	case "qsv":
		return "vpp_qsv=" + dimensions + ":format=nv12"
	case "vaapi":
		return "scale_vaapi=" + dimensions + ":format=nv12"
	default:
		return "scale_vt=" + dimensions
	}
}

type Pipeline struct {
	ffmpeg string
	warn   func(string)

	detectMu     sync.Mutex
	mu           sync.RWMutex
	devices      map[string]hardwareDevice
	filters      filterSet
	filtersReady bool
	detected     bool
	failures     int
	disabled     bool
	noTone       sync.Once
}

func NewPipeline(ffmpeg string, warn func(string)) *Pipeline {
	if warn == nil {
		warn = func(string) {}
	}
	return &Pipeline{ffmpeg: ffmpeg, warn: warn}
}

func (lineup *Pipeline) Detect(ctx context.Context) {
	lineup.detectMu.Lock()
	defer lineup.detectMu.Unlock()
	if lineup.ffmpeg == "" || ctx.Err() != nil {
		return
	}
	filters := lineup.detectFilters(ctx)
	lineup.mu.Lock()
	lineup.filters = filters
	lineup.filtersReady = true
	lineup.mu.Unlock()
	devices := map[string]hardwareDevice{}
	nodes, _ := filepath.Glob("/dev/dri/renderD*")
	for _, kind := range hardwareOrder {
		candidates := []string{""}
		if kind == "vaapi" || (kind == "qsv" && runtime.GOOS == "linux") {
			candidates = nodes
		}
		if kind == "videotoolbox" && runtime.GOOS != "darwin" {
			continue
		}
		for _, path := range candidates {
			device := hardwareDevice{kind: kind, node: path, formats: map[decodeFormat]bool{}}
			args := []string{"-v", "error"}
			args = append(args, device.init()...)
			args = append(args, "-f", "lavfi", "-i", "color=s=320x192:r=10", "-t", "1", "-vf", device.upload(false), "-c:v", device.encoder(), "-an")
			if kind == "videotoolbox" {
				args = append(args, "-allow_sw", "0")
			}
			if _, ok := probeCommand(ctx, lineup.ffmpeg, append(args, "-f", "null", "-"), nil); ok {
				devices[kind] = device
				break
			}
		}
	}
	if len(devices) > 0 {
		lineup.detectDecoders(ctx, devices)
	}
	if ctx.Err() == nil {
		lineup.mu.Lock()
		lineup.devices = devices
		lineup.detected = true
		lineup.mu.Unlock()
	}
}

// Detected 返回这台机器上检测到可用的硬件编码方式（按优先顺序）；done 为假表示检测还没有做完。
func (lineup *Pipeline) Detected() (kinds []string, done bool) {
	lineup.mu.RLock()
	defer lineup.mu.RUnlock()
	kinds = []string{}
	for _, kind := range hardwareOrder {
		if _, ok := lineup.devices[kind]; ok {
			kinds = append(kinds, kind)
		}
	}
	return kinds, lineup.detected
}

func (lineup *Pipeline) detectFilters(ctx context.Context) filterSet {
	listing, _ := probeCommand(ctx, lineup.ffmpeg, []string{"-hide_banner", "-filters"}, nil)
	names := map[string]bool{}
	for line := range strings.SplitSeq(string(listing), "\n") {
		fields := strings.Fields(line)
		if len(fields) >= 3 {
			names[fields[1]] = true
		}
	}
	filters := filterSet{tonemapx: names["tonemapx"], zscale: names["zscale"], tonemap: names["tonemap"], vaapiTone: names["tonemap_vaapi"], cudaTone: names["tonemap_cuda"]}
	if names["vpp_qsv"] {
		help, _ := probeCommand(ctx, lineup.ffmpeg, []string{"-hide_banner", "-h", "filter=vpp_qsv"}, nil)
		filters.qsvTone = bytes.Contains(help, []byte(" tonemap "))
	}
	return filters
}

func (lineup *Pipeline) detectDecoders(ctx context.Context, devices map[string]hardwareDevice) {
	for _, sample := range []struct {
		format  decodeFormat
		encoder string
		mux     string
	}{
		{decodeFormat{"h264", 8}, "libx264", "h264"},
		{decodeFormat{"hevc", 8}, "libx265", "hevc"},
		{decodeFormat{"hevc", 10}, "libx265", "hevc"},
		{decodeFormat{"vp9", 8}, "libvpx-vp9", "ivf"},
		{decodeFormat{"av1", 10}, "libaom-av1", "ivf"},
	} {
		pixel := "yuv420p"
		if sample.format.depth > 8 {
			pixel = "yuv420p10le"
		}
		args := []string{"-v", "error", "-f", "lavfi", "-i", "color=s=320x192:r=10", "-frames:v", "2", "-pix_fmt", pixel, "-c:v", sample.encoder, "-threads", "1"}
		switch sample.encoder {
		case "libx265":
			args = append(args, "-preset", "ultrafast", "-x265-params", "pools=none:frame-threads=1:log-level=none")
		case "libaom-av1":
			args = append(args, "-cpu-used", "8")
		}
		data, ok := probeCommand(ctx, lineup.ffmpeg, append(args, "-f", sample.mux, "pipe:1"), nil)
		if !ok || len(data) == 0 {
			continue
		}
		for _, device := range devices {
			args = append([]string{"-v", "error"}, device.init()...)
			args = append(args, device.decode("")...)
			args = append(args, "-f", sample.mux, "-i", "pipe:0", "-vf", device.scale("w=256:h=160"), "-c:v", device.encoder(), "-f", "null", "-")
			_, device.formats[sample.format] = probeCommand(ctx, lineup.ffmpeg, args, data)
		}
	}
}

func (lineup *Pipeline) Hardware(setting string) string {
	lineup.mu.RLock()
	defer lineup.mu.RUnlock()
	if !lineup.disabled {
		for _, kind := range hardwareOrder {
			if _, ok := lineup.devices[kind]; ok && (setting == "auto" || setting == kind) {
				return kind
			}
		}
	}
	return "software"
}

func (lineup *Pipeline) recordExit(accelerated bool) func(error, time.Duration, bool, string) bool {
	return func(err error, duration time.Duration, stopped bool, diagnostic string) bool {
		reportExit(err, duration, stopped, diagnostic)
		if !accelerated || stopped {
			return false
		}
		lineup.mu.Lock()
		if err == nil || duration > 10*time.Second {
			lineup.failures = 0
			lineup.mu.Unlock()
			return false
		}
		lineup.failures++
		lineup.disabled = lineup.disabled || lineup.failures >= 3
		lineup.mu.Unlock()
		lineup.warn("playback.hardware_fallback")
		return true
	}
}
