package main

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/mmyysnd/CineSail/internal/media"
)

func TestHDRFixtureUpgradesUnlabelledSample(t *testing.T) {
	prober := media.NewProber("")
	if testing.Short() || !prober.Available() || prober.FFmpeg == "" {
		t.Skip("requires FFmpeg and ffprobe")
	}
	gen := generator{ffmpeg: prober.FFmpeg, mediaDir: t.TempDir()}
	base := filepath.Join(gen.mediaDir, "base.mkv")
	if err := gen.command("-f", "lavfi", "-i", "testsrc2=s=160x96:r=10", "-t", "1", "-c:v", "libx264", base); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(gen.mediaDir, "hevc10-hdr.mkv")
	if err := os.WriteFile(path, []byte("legacy fixture"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := gen.hdrSample(base); err != nil {
		t.Fatal(err)
	}
	info, err := prober.Probe(t.Context(), path)
	if err != nil || info.HDR != "hdr10" || info.BitDepth != 10 {
		t.Fatalf("probe after upgrade: %+v, %v", info, err)
	}
	if err := gen.hdrSample(filepath.Join(gen.mediaDir, "not-needed.mkv")); err != nil {
		t.Fatalf("regenerated a valid sample: %v", err)
	}
}
