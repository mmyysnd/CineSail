package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/mmyysnd/CineSail/internal/media"
)

func (g *generator) hdrSample(base string) error {
	prober := media.NewProber(g.ffmpeg)
	if !prober.Available() {
		return media.ErrFFmpegMissing
	}
	valid := func(path string) bool {
		info, err := prober.Probe(context.Background(), path)
		return err == nil && info.VideoCodec == "hevc" && info.BitDepth == 10 && info.HDR == "hdr10" && info.DurationMs > 0
	}
	path := filepath.Join(g.mediaDir, "hevc10-hdr.mkv")
	if valid(path) {
		return nil
	}
	fmt.Println("生成", filepath.Base(path))
	temp, err := os.CreateTemp(g.mediaDir, ".hdr-*.mkv")
	if err != nil {
		return err
	}
	defer os.Remove(temp.Name())
	if err := temp.Close(); err != nil {
		return err
	}
	err = g.command("-i", base, "-c:v", "libx265", "-preset", "ultrafast", "-pix_fmt", "yuv420p10le", "-vf", "setparams=color_primaries=bt2020:color_trc=smpte2084:colorspace=bt2020nc", "-x265-params", "pools=2:frame-threads=1:log-level=error:hdr10=1:colorprim=bt2020:transfer=smpte2084:colormatrix=bt2020nc:master-display=G(13250,34500)B(7500,3000)R(34000,16000)WP(15635,16450)L(10000000,1):max-cll=1000,400", "-c:a", "copy", temp.Name())
	if err != nil {
		return err
	}
	if !valid(temp.Name()) {
		return errors.New("generated sample has no verifiable 10-bit HDR10 stream")
	}
	return os.Rename(temp.Name(), path)
}
