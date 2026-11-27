package transcode

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"path/filepath"
	"strconv"
	"strings"
)

func inputOptions(spec Spec) ([]string, error) {
	if !spec.Remote {
		if !filepath.IsAbs(spec.Input) {
			return nil, errors.New("local transcode input must be an absolute path")
		}
		return []string{"-protocol_whitelist", "file"}, nil
	}
	address, err := url.Parse(spec.Input)
	if err != nil || address.Host == "" {
		return nil, errors.New("invalid remote transcode input")
	}
	args := []string{"-rw_timeout", "15000000"}
	switch strings.ToLower(address.Scheme) {
	case "http", "https":
		if spec.Headers != "" {
			args = append(args, "-headers", spec.Headers)
		}
		return append(args, "-protocol_whitelist", "http,https,tcp,tls,crypto", "-reconnect", "1", "-reconnect_streamed", "1", "-reconnect_on_network_error", "1", "-reconnect_on_http_error", "5xx", "-reconnect_delay_max", "3"), nil
	case "rtsp", "rtsps":
		return append(args, "-protocol_whitelist", "rtsp,rtsps,rtp,udp,tcp,tls", "-rtsp_transport", "tcp", "-timeout", "15000000"), nil
	case "rtmp", "rtmps", "rtp", "udp", "mms", "mmst", "mmsh":
		return append(args, "-protocol_whitelist", "rtmp,rtmps,rtp,udp,tcp,tls,mms,mmst,mmsh,http"), nil
	default:
		return nil, errors.New("unsupported remote transcode protocol")
	}
}

func pipelineArgs(spec Spec, first int, seekMs int64, device hardwareDevice, filters filterSet) ([]string, bool, error) {
	if spec.Mode != "video" && spec.Mode != "audio" && spec.Mode != "remux" || first < 0 || seekMs < 0 {
		return nil, false, errors.New("invalid transcode plan")
	}
	protocol, err := inputOptions(spec)
	if err != nil {
		return nil, false, err
	}
	seek := fmt.Sprintf("%.3f", float64(seekMs)/1000)
	segment := spec.SegmentSeconds
	if segment <= 0 {
		segment = 6
	}
	inputs, outputs, toneMapped := videoFilters(spec, device, filters)
	args := []string{"-hide_banner", "-loglevel", "warning", "-nostats", "-y", "-filter_threads", strconv.Itoa(encodingThreads()), "-filter_complex_threads", strconv.Itoa(encodingThreads())}
	args = append(args, inputs...)
	args = append(args, protocol...)
	if !spec.Live {
		args = append(args, "-copyts", "-start_at_zero")
		if seekMs > 0 {
			args = append(args, "-ss", seek)
			if spec.Mode == "audio" && segment >= 1 {
				args = append(args, "-noaccurate_seek")
			}
		}
	}
	args = append(args, "-threads:v", strconv.Itoa(encodingThreads()), "-i", spec.Input, "-map_metadata", "-1", "-map_chapters", "-1")
	args = append(args, outputs...)
	if spec.Mode == "video" {
		args = append(args, encodeVideo(spec, device, seekMs)...)
	}
	audio := "0:a:0?"
	if spec.AudioIndex >= 0 {
		audio = "0:" + strconv.Itoa(spec.AudioIndex)
	}
	args = append(args, "-map", audio, "-dn", "-sn")
	args = append(args, audioOptions(spec)...)
	if !spec.Live && seekMs > 0 && spec.Mode != "video" && segment < 1 {
		cut := fmt.Sprintf("noise=drop='lt(pts*tb,%.3f)'", float64(seekMs-1)/1000)
		args = append(args, "-bsf:v", cut)
		if spec.Mode == "audio" {
			args = append(args, "-af", "atrim=start="+seek)
		} else {
			args = append(args, "-bsf:a", cut)
		}
	}
	args = append(args, "-avoid_negative_ts", "disabled", "-strict", "-2", "-f", "hls", "-start_number", strconv.Itoa(first), "-hls_time", strconv.FormatFloat(segment, 'f', -1, 64),
		"-hls_segment_type", "fmp4", "-hls_segment_options", "movflags=+frag_discont", "-hls_fmp4_init_filename", "init.mp4", "-hls_segment_filename", "seg-%05d.m4s")
	if spec.Live {
		args = append(args, "-hls_flags", "temp_file+independent_segments+delete_segments", "-hls_list_size", "10")
	} else {
		args = append(args, "-hls_flags", "temp_file+independent_segments", "-hls_list_size", "8")
	}
	return append(args, "work.m3u8"), toneMapped, nil
}

func (lineup *Pipeline) Start(spec Spec, dir string, first int, seekMs int64, hardware string) (*Process, error) {
	if lineup.ffmpeg == "" {
		return nil, errors.New("ffmpeg unavailable")
	}
	lineup.mu.RLock()
	device, filters, ready := lineup.devices[hardware], lineup.filters, lineup.filtersReady
	if lineup.disabled || spec.Mode != "video" {
		device = hardwareDevice{}
	}
	lineup.mu.RUnlock()
	if spec.Mode == "video" && spec.HDR != "" && !ready {
		filters = lineup.detectFilters(context.Background())
		lineup.mu.Lock()
		lineup.filters, lineup.filtersReady = filters, true
		lineup.mu.Unlock()
	}
	args, toneMapped, err := pipelineArgs(spec, first, seekMs, device, filters)
	if err != nil {
		return nil, err
	}
	if spec.Mode == "video" && spec.HDR != "" && !toneMapped {
		lineup.noTone.Do(func() { lineup.warn("playback.tonemap_unavailable") })
	}
	return startProcess(lineup.ffmpeg, args, dir, nil, nil, lineup.recordExit(device.accelerated()))
}
