package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

func (g *generator) matrix(remoteBase string) error {
	if err := g.generate(); err != nil {
		return err
	}
	root := filepath.Join(g.root, "playdemo", "matrix")
	if err := os.MkdirAll(root, 0700); err != nil {
		return err
	}
	for _, name := range []string{"h264-aac.mp4", "h264-aac.mkv", "h264-ac3.mkv", "h264-dts.mkv", "hevc10-aac.mkv", "hevc10-hdr.mkv", "mpeg4-mp3.avi", "vp9-opus.webm", "multi-audio.mkv", "subs-text.mkv", "subs-pgs.mkv", "gop2.mkv", "gop10.mkv", "4k-high.mkv"} {
		if err := os.WriteFile(filepath.Join(root, name+".strm"), []byte(filepath.Join(g.mediaDir, name)+"\n"), 0600); err != nil {
			return err
		}
	}
	raw, err := os.ReadFile(filepath.Join(g.mediaDir, "ext-gbk.srt"))
	if err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(root, "subs-text.mkv.zh.srt"), raw, 0600); err != nil {
		return err
	}
	versions := filepath.Join(g.root, "playdemo", "movies", "双轨航线 (2025)")
	if err := os.MkdirAll(versions, 0700); err != nil {
		return err
	}
	for label, name := range map[string]string{"标准版": "h264-aac.mp4", "剧场版": "multi-audio.mkv"} {
		if err := os.WriteFile(filepath.Join(versions, "双轨航线 (2025) - "+label+".strm"), []byte(filepath.Join(g.mediaDir, name)+"\n"), 0600); err != nil {
			return err
		}
	}
	if remoteBase != "" {
		dir := filepath.Join(g.root, "playdemo", "remote", "hls")
		if err := os.MkdirAll(dir, 0700); err != nil {
			return err
		}
		if err := g.commandIn(dir, "-i", filepath.Join(g.mediaDir, "h264-aac.mp4"), "-map", "0:v:0", "-map", "0:a:0", "-c", "copy", "-f", "hls", "-hls_segment_type", "fmp4", "-hls_time", "6", "-hls_playlist_type", "vod", "-hls_segment_filename", "seg-%03d.m4s", "index.m3u8"); err != nil {
			return err
		}
		if err := os.WriteFile(filepath.Join(root, "remote-HLS.strm"), []byte(strings.TrimRight(remoteBase, "/")+"/hls/index.m3u8\n"), 0600); err != nil {
			return err
		}
	}
	fmt.Println("播放格式验收片库：", root)
	return nil
}
