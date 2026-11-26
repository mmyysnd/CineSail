package transcode

import (
	"fmt"
	"math"
	"runtime"
	"strconv"
	"strings"
)

func qualityLimit(spec Spec) (int, int64) {
	switch spec.Quality {
	case "original":
		return 2160, 20_000_000
	case "1080p":
		return 1080, 8_000_000
	case "720p":
		return 720, 4_000_000
	case "480p":
		return 480, 1_500_000
	}
	switch {
	case spec.Height == 0 || spec.Height >= 1080:
		return 1080, 8_000_000
	case spec.Height >= 720:
		return 720, 4_000_000
	default:
		return 480, 1_500_000
	}
}

func outputLimits(spec Spec) (width, height int) {
	height, _ = qualityLimit(spec)
	if spec.MaxHeight > 0 {
		height = min(height, spec.MaxHeight)
	}
	return spec.MaxWidth, height
}

func OutputSize(spec Spec) (width, height int) {
	if spec.Mode != "video" || spec.Width <= 0 || spec.Height <= 0 {
		return spec.Width, spec.Height
	}
	limitW, limitH := outputLimits(spec)
	ratio := min(1, float64(limitH)/float64(spec.Height))
	if limitW > 0 {
		ratio = min(ratio, float64(limitW)/float64(spec.Width))
	}
	return max(2, 2*int(math.Floor(float64(spec.Width)*ratio/2+1e-9))), max(2, 2*int(math.Floor(float64(spec.Height)*ratio/2+1e-9)))
}

func encodingRate(spec Spec) string {
	_, rate := qualityLimit(spec)
	if spec.Bitrate > 0 {
		rate = min(rate, spec.Bitrate)
	}
	if spec.MaxBitrateKbps > 0 {
		rate = min(rate, int64(spec.MaxBitrateKbps)*1000)
	}
	return strconv.FormatInt(rate, 10)
}

func scaleDimensions(spec Spec) string {
	width, height := OutputSize(spec)
	if width > 0 && height > 0 {
		return fmt.Sprintf("w=%d:h=%d", width, height)
	}
	limitW, limitH := outputLimits(spec)
	ratio := fmt.Sprintf("min(1,%d/ih)", limitH)
	if limitW > 0 {
		ratio = fmt.Sprintf("min(%s,%d/iw)", ratio, limitW)
	}
	return fmt.Sprintf("w='max(2,trunc(iw*%s/2)*2)':h='max(2,trunc(ih*%s/2)*2)'", ratio, ratio)
}

func encodeVideo(spec Spec, device hardwareDevice, seekMs int64) []string {
	rate := encodingRate(spec)
	bitrate, _ := strconv.ParseInt(rate, 10, 64)
	fps := spec.FPS
	if fps <= 0 || math.IsNaN(fps) || math.IsInf(fps, 0) {
		fps = 60
	}
	fps = min(fps, 60)
	gop := max(1, int(math.Round(fps*6)))
	args := []string{"-c:v", device.encoder(), "-profile:v", "high", "-b:v", rate, "-maxrate:v", rate, "-bufsize:v", strconv.FormatInt(2*bitrate, 10),
		"-g", strconv.Itoa(gop), "-force_key_frames", fmt.Sprintf("expr:gte(t,%.3f+n_forced*6)", float64(seekMs)/1000)}
	if spec.FPS > 60 {
		args = append(args, "-r:v", "60", "-fps_mode:v", "cfr")
	} else if spec.FPS == 0 {
		args = append(args, "-fpsmax:v", "60")
	}
	switch device.kind {
	case "nvenc":
		return append(args, "-preset", "p4", "-no-scenecut", "1", "-forced-idr", "1")
	case "qsv":
		return append(args, "-preset", "veryfast", "-adaptive_i", "0", "-forced_idr", "1")
	case "vaapi":
		return append(args, "-idr_interval", "0")
	case "videotoolbox":
		return append(args, "-allow_sw", "0", "-realtime", "1")
	default:
		return append(args, "-pix_fmt", "yuv420p", "-preset", "veryfast", "-sc_threshold", "0", "-threads:v", strconv.Itoa(encodingThreads()))
	}
}

func encodingThreads() int { return max(1, min(16, runtime.GOMAXPROCS(0)-1)) }

func audioOptions(spec Spec) []string {
	if spec.Mode == "remux" {
		return []string{"-c:a", "copy"}
	}
	channels, rate := "2", "192k"
	if spec.Channels == 1 {
		channels, rate = "1", "96k"
	}
	return []string{"-c:a", "aac", "-profile:a", "aac_low", "-ar", "48000", "-ac", channels, "-b:a", rate, "-threads:a", "1"}
}

type filterSet struct{ tonemapx, zscale, tonemap, qsvTone, vaapiTone, cudaTone bool }

func (filters filterSet) hardwareTone(kind string) string {
	switch {
	case kind == "qsv" && filters.qsvTone:
		return "vpp_qsv=tonemap=1:format=nv12:out_color_matrix=bt709:out_color_primaries=bt709:out_color_transfer=bt709"
	case kind == "vaapi" && filters.vaapiTone:
		return "tonemap_vaapi=format=nv12:p=bt709:t=bt709:m=bt709"
	case kind == "nvenc" && filters.cudaTone:
		return "tonemap_cuda=format=nv12:p=bt709:t=bt709:m=bt709"
	}
	return ""
}

func (filters filterSet) softwareTone(hdr string) string {
	if filters.tonemapx {
		return "tonemapx=tonemap=hable:format=yuv420p"
	}
	if filters.zscale && filters.tonemap {
		transfer := "smpte2084"
		if strings.Contains(hdr, "hlg") {
			transfer = "arib-std-b67"
		}
		return "zscale=pin=bt2020:min=bt2020nc:tin=" + transfer + ":p=bt2020:t=linear:npl=100,format=gbrpf32le,zscale=p=bt709,tonemap=tonemap=hable:desat=0,zscale=t=bt709:m=bt709:r=limited,format=yuv420p"
	}
	return ""
}

func videoFilters(spec Spec, device hardwareDevice, filters filterSet) (inputs, outputs []string, mapped bool) {
	selected := ""
	if spec.HasVideoIndex {
		selected = strconv.Itoa(spec.VideoIndex)
	}
	video := "0:V:0"
	if selected != "" {
		video = "0:" + selected
	}
	if spec.Mode != "video" {
		outputs = []string{"-map", video, "-c:v", "copy"}
		if spec.VideoCodec == "hevc" {
			outputs = append(outputs, "-tag:v", "hvc1")
		}
		return
	}
	inputs = append(inputs, device.init()...)
	dimensions := scaleDimensions(spec)
	hwTone, swTone := "", ""
	if spec.HDR != "" {
		hwTone = filters.hardwareTone(device.kind)
		if hwTone == "" {
			swTone = filters.softwareTone(spec.HDR)
		}
	}
	mapped = hwTone != "" || swTone != ""
	hardwareDecode := device.supports(spec.VideoCodec, spec.BitDepth) && swTone == "" && spec.SubtitleIndex < 0
	if hardwareDecode {
		inputs = append(inputs, device.decode(selected)...)
	}
	var chain []string
	if swTone != "" {
		chain = append(chain, swTone)
	}
	prefix := ""
	if spec.SubtitleIndex >= 0 {
		if len(chain) == 0 {
			chain = append(chain, "null")
		}
		prefix = fmt.Sprintf("[%s]%s[picture];[0:%d][picture]scale2ref=w=iw:h=ih[sub][base];[base][sub]", video, strings.Join(chain, ","), spec.SubtitleIndex)
		chain = []string{"overlay=eof_action=pass"}
	}
	if device.accelerated() && (hardwareDecode || hwTone != "") {
		if !hardwareDecode {
			chain = append(chain, device.upload(true))
		}
		if hwTone != "" {
			chain = append(chain, hwTone)
		}
		chain = append(chain, device.scale(dimensions))
	} else {
		chain = append(chain, "scale="+dimensions)
		if device.accelerated() {
			chain = append(chain, device.upload(false))
		} else {
			chain = append(chain, "format=yuv420p")
		}
	}
	if spec.SubtitleIndex >= 0 {
		outputs = []string{"-filter_complex", prefix + strings.Join(chain, ",") + "[vout]", "-map", "[vout]"}
	} else {
		outputs = []string{"-map", video, "-vf", strings.Join(chain, ",")}
	}
	if mapped {
		outputs = append(outputs, "-colorspace", "bt709", "-color_primaries", "bt709", "-color_trc", "bt709", "-color_range", "tv")
	}
	return
}
