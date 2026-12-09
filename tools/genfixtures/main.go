// genfixtures is a development-only authoring tool, never part of the server.
package main

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/mmyysnd/CineSail/internal/media"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

type generator struct {
	ffmpeg, root, mediaDir, libraryDir, font string
	quick                                    bool
}

func run() error {
	output := flag.String("output", "testdata", "generated testdata directory")
	quick := flag.Bool("quick", false, "generate the short stage-3 demo set (skip 4K and long/GOP samples)")
	showcase := flag.Bool("showcase", false, "generate only the showcase library used to look at the browsing pages")
	playdemo := flag.Bool("playdemo", false, "generate only the playback demo library used to try the player")
	matrix := flag.Bool("matrix", false, "generate the stage 7 playback matrix and a remote HLS sample")
	remoteBase := flag.String("remote-base", "", "with --playdemo: base URL the remote .strm should point to")
	flag.Parse()
	if flag.NArg() != 0 {
		return errors.New("unexpected arguments")
	}
	root, err := filepath.Abs(*output)
	if err != nil {
		return err
	}
	ffmpeg := media.FindFFmpeg("")
	if ffmpeg == "" {
		return media.ErrFFmpegMissing
	}
	g := generator{ffmpeg: ffmpeg, root: root, mediaDir: filepath.Join(root, "media"), libraryDir: filepath.Join(root, "library"), quick: *quick}
	for _, f := range []string{"C:/Windows/Fonts/consola.ttf", "/usr/share/fonts/truetype/dejavu/DejaVuSansMono.ttf", "/usr/share/fonts/truetype/liberation2/LiberationMono-Regular.ttf", "/System/Library/Fonts/Menlo.ttc"} {
		if fi, e := os.Stat(f); e == nil && fi.Mode().IsRegular() {
			g.font = f
			break
		}
	}
	if g.font == "" {
		return errors.New("no monospaced test font found; install DejaVu Sans Mono or Liberation Mono")
	}
	if err = os.MkdirAll(g.mediaDir, 0700); err != nil {
		return err
	}
	if err = os.MkdirAll(g.libraryDir, 0700); err != nil {
		return err
	}
	if err = g.writeSubtitles(); err != nil {
		return err
	}
	if *matrix {
		return g.matrix(*remoteBase)
	}
	if *playdemo {
		return g.playdemo(*remoteBase)
	}
	if *showcase {
		return g.showcase()
	}
	if err = g.generate(); err != nil {
		return err
	}
	if err = g.library(); err != nil {
		return err
	}
	fmt.Println("测试素材：", g.mediaDir)
	fmt.Println("演示片库：", g.libraryDir)
	if *quick {
		fmt.Println("已生成短片段；运行不带 --quick 的命令可补齐 4K、长片和 GOP 素材。")
	}
	return nil
}

func (g *generator) command(args ...string) error {
	return g.commandIn("", args...)
}

func (g *generator) commandIn(dir string, args ...string) error {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, g.ffmpeg, append([]string{"-hide_banner", "-loglevel", "error", "-nostdin", "-y"}, args...)...)
	cmd.Dir = dir
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("generate fixture: %w: %s", err, strings.TrimSpace(stderr.String()))
	}
	return nil
}
func existsNonEmpty(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.Size() > 0
}

func writeIfChanged(path string, data []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return err
	}
	if old, err := os.ReadFile(path); err == nil && bytes.Equal(old, data) {
		return nil
	}
	return os.WriteFile(path, data, 0600)
}

func (g *generator) output(name string, args ...string) error {
	path := filepath.Join(g.mediaDir, name)
	if existsNonEmpty(path) {
		return nil
	}
	fmt.Println("生成", name)
	return g.command(append(args, path)...)
}
func (g *generator) filter() string {
	font := escapeFilterPath(g.font)
	return "drawtext=fontfile='" + font + "':text='CineSail %{pts\\:hms}  frame %{n}':fontcolor=white:fontsize=18:box=1:boxcolor=black@0.7:x=10:y=10"
}
func (g *generator) signal(duration, size, rate string) []string {
	return []string{"-f", "lavfi", "-i", "testsrc2=size=" + size + ":rate=" + rate, "-f", "lavfi", "-i", "sine=frequency=660:sample_rate=48000", "-t", duration, "-vf", g.filter(), "-pix_fmt", "yuv420p"}
}
func (g *generator) generate() error {
	base := filepath.Join(g.mediaDir, "h264-aac.mp4")
	args := append(g.signal("20", "640x360", "24"), "-c:v", "libx264", "-preset", "ultrafast", "-crf", "24", "-c:a", "aac", "-ac", "2", "-movflags", "+faststart")
	if err := g.output("h264-aac.mp4", args...); err != nil {
		return err
	}
	if err := g.output("h264-aac.mkv", "-i", base, "-c", "copy"); err != nil {
		return err
	}
	for _, tc := range []struct {
		name, codec string
		extra       []string
	}{{"h264-ac3.mkv", "ac3", []string{"-ac", "6", "-b:a", "384k"}}, {"h264-dts.mkv", "dca", []string{"-strict", "-2", "-ac", "6", "-b:a", "768k"}}} {
		args = []string{"-i", base, "-c:v", "copy", "-c:a", tc.codec}
		args = append(args, tc.extra...)
		if err := g.output(tc.name, args...); err != nil {
			return err
		}
	}
	args = []string{"-i", base, "-c:v", "libx265", "-preset", "ultrafast", "-pix_fmt", "yuv420p10le", "-x265-params", "pools=2:frame-threads=1:log-level=error", "-c:a", "copy"}
	if err := g.output("hevc10-aac.mkv", args...); err != nil {
		return err
	}
	if err := g.hdrSample(base); err != nil {
		return err
	}
	if err := g.output("mpeg4-mp3.avi", "-i", base, "-c:v", "mpeg4", "-q:v", "5", "-c:a", "libmp3lame"); err != nil {
		return err
	}
	if err := g.output("vp9-opus.webm", "-i", base, "-c:v", "libvpx-vp9", "-deadline", "realtime", "-cpu-used", "8", "-b:v", "700k", "-c:a", "libopus"); err != nil {
		return err
	}
	if err := g.output("multi-audio.mkv", "-i", base, "-f", "lavfi", "-i", "sine=frequency=880:sample_rate=48000", "-map", "0:v", "-map", "0:a", "-map", "1:a", "-c:v", "copy", "-c:a", "aac", "-ac", "2", "-t", "20", "-metadata:s:a:0", "language=eng", "-metadata:s:a:1", "language=jpn"); err != nil {
		return err
	}
	if err := g.output("subs-text.mkv", "-i", base, "-i", filepath.Join(g.mediaDir, "ext-utf8.zh.srt"), "-i", filepath.Join(g.mediaDir, "ext.en.ass"), "-map", "0", "-map", "1", "-map", "2", "-c", "copy", "-metadata:s:s:0", "language=zho", "-metadata:s:s:1", "language=eng"); err != nil {
		return err
	}
	if err := g.output("subs-pgs.mkv", "-i", base, "-i", filepath.Join(g.mediaDir, "test.sup"), "-map", "0", "-map", "1", "-c", "copy", "-metadata:s:s:0", "language=eng"); err != nil {
		return err
	}
	if !g.quick {
		for _, gop := range []int{2, 10} {
			args = append(g.signal("720", "320x180", "12"), "-c:v", "libx264", "-preset", "ultrafast", "-g", strconv.Itoa(gop*12), "-keyint_min", strconv.Itoa(gop*12), "-sc_threshold", "0", "-c:a", "aac", "-ac", "2")
			if err := g.output("gop"+strconv.Itoa(gop)+".mkv", args...); err != nil {
				return err
			}
		}
		args = append(g.signal("30", "3840x2160", "24"), "-c:v", "libx264", "-preset", "ultrafast", "-b:v", "40M", "-minrate", "40M", "-maxrate", "40M", "-bufsize", "80M", "-x264-params", "nal-hrd=cbr", "-c:a", "aac", "-ac", "2")
		if err := g.output("4k-high.mkv", args...); err != nil {
			return err
		}
		args = append(g.signal("1800", "320x180", "6"), "-c:v", "libx264", "-preset", "ultrafast", "-crf", "32", "-c:a", "aac", "-ac", "2", "-movflags", "+faststart")
		if err := g.output("long.mp4", args...); err != nil {
			return err
		}
	}
	raw, err := os.ReadFile(filepath.Join(g.mediaDir, "h264-aac.mkv"))
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(g.mediaDir, "broken.mkv"), raw[:min(len(raw), 128)], 0600)
}
func (g *generator) writeSubtitles() error {
	srt := "1\n00:00:05,000 --> 00:00:10,000\nCineSail 测试字幕\n\n2\n00:00:12,000 --> 00:00:17,000\n时间码与提示音核对\n"
	ass := "[Script Info]\nScriptType: v4.00+\nPlayResX: 640\nPlayResY: 360\n[V4+ Styles]\nFormat: Name, Fontname, Fontsize, PrimaryColour, SecondaryColour, OutlineColour, BackColour, Bold, Italic, Underline, StrikeOut, ScaleX, ScaleY, Spacing, Angle, BorderStyle, Outline, Shadow, Alignment, MarginL, MarginR, MarginV, Encoding\nStyle: Default,Arial,24,&H00FFFFFF,&H000000FF,&H00000000,&H80000000,0,0,0,0,100,100,0,0,1,2,0,2,10,10,20,1\n[Events]\nFormat: Layer, Start, End, Style, Name, MarginL, MarginR, MarginV, Effect, Text\nDialogue: 0,0:00:05.00,0:00:10.00,Default,,0,0,0,,CineSail subtitle signal\n"
	for name, data := range map[string][]byte{"ext-utf8.zh.srt": []byte(srt), "ext.en.ass": []byte(ass), "ext-gbk.srt": append([]byte("1\n00:00:05,000 --> 00:00:10,000\n"), []byte{0xb2, 0xe2, 0xca, 0xd4, 0xd7, 0xd6, 0xc4, 0xbb, 0x0a}...), "test.sup": pgs()} {
		if err := os.WriteFile(filepath.Join(g.mediaDir, name), data, 0600); err != nil {
			return err
		}
	}
	return nil
}

func (g *generator) write(relative string, data []byte) error {
	path := filepath.Join(g.libraryDir, filepath.FromSlash(relative))
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return err
	}
	return os.WriteFile(path, data, 0600)
}
func (g *generator) link(relative, fixture string) error {
	return g.write(relative, []byte(filepath.Join(g.mediaDir, fixture)+"\n"))
}
func (g *generator) art(relative, label, size string) error {
	path := filepath.Join(g.libraryDir, filepath.FromSlash(relative))
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return err
	}
	if existsNonEmpty(path) {
		return nil
	}
	font := escapeFilterPath(g.font)
	return g.command("-f", "lavfi", "-i", "color=c=0x174959:s="+size, "-vf", "drawtext=fontfile='"+font+"':text='"+label+"':fontcolor=white:fontsize=36:x=(w-tw)/2:y=(h-th)/2", "-frames:v", "1", "-update", "1", path)
}
func (g *generator) library() error {
	links := map[string]string{
		"movies/Inception (2010)/Inception (2010) - 1080p.strm":                  "h264-aac.mkv",
		"movies/Inception (2010)/Inception (2010) - HDR.strm":                    "hevc10-hdr.mkv",
		"movies/Avatar (2009).strm":                                              "h264-aac.mp4",
		"movies/Mixed/Arrival (2016).strm":                                       "h264-aac.mp4",
		"movies/Mixed/Dune (2021).strm":                                          "h264-aac.mkv",
		"movies/Segmented (2020)/Segmented (2020) - cd1.strm":                    "h264-aac.mp4",
		"movies/Segmented (2020)/Segmented (2020) - cd2.strm":                    "h264-aac.mkv",
		"series/Three Body (2023)/Season 1/Three Body - S01E01 - Countdown.strm": "h264-aac.mkv",
		"series/Three Body (2023)/Season 1/Three Body - S01E02.strm":             "h264-aac.mp4",
		"series/Three Body (2023)/Specials/Three Body - S00E01 - Behind.strm":    "h264-aac.mkv",
		"series/Breaking Bad/Season 01/Breaking.Bad.S01E01E02.1080p.strm":        "h264-aac.mp4",
		"series/Breaking Bad/S02/03.strm":                                        "h264-aac.mkv",
		"series/Chinese Show/第二季/第一集.strm":                                       "h264-aac.mp4",
		"series/Anime/Season1/[Group][Title][02][1080p].strm":                    "h264-aac.mp4",
		"series/Anime/Season1/unrecognized.strm":                                 "h264-aac.mkv",
		"videos/Trips/海边_散步.strm":                                                "h264-aac.mp4",
		"videos/Trips/Nested/夕阳.strm":                                            "h264-aac.mkv",
		"videos/Presentation.strm":                                               "h264-aac.mp4",
	}
	for relative, fixture := range links {
		if err := g.link(relative, fixture); err != nil {
			return err
		}
	}
	for relative, url := range map[string]string{"movies/流浪地球 (2019)/流浪地球 (2019).strm": "https://example.invalid/media.mp4?secret=fixture", "movies/Remote HLS (2024).strm": "https://example.invalid/live/index.m3u8", "videos/Remote.strm": "https://example.invalid/video.mp4", "videos/Broken target.strm": filepath.Join(g.mediaDir, "not-present.mkv")} {
		if err := g.write(relative, []byte(url+"\n")); err != nil {
			return err
		}
	}
	metadata := map[string]string{
		"movies/Inception (2010)/movie.nfo":                                     `<movie><title>Inception</title><year>2010</year><plot>A generated library fixture.</plot><rating>8.8</rating><genre>Science Fiction</genre><uniqueid type="imdb">tt1375666</uniqueid><actor><name>Test Actor</name><role>Lead</role><order>0</order></actor><director>Test Director</director></movie>`,
		"series/Three Body (2023)/tvshow.nfo":                                   `<tvshow><title>Three Body</title><year>2023</year><genre>Drama</genre><status>ended</status></tvshow>`,
		"series/Three Body (2023)/Season 1/season.nfo":                          `<season><title>First season</title><season>1</season></season>`,
		"series/Three Body (2023)/Season 1/Three Body - S01E01 - Countdown.nfo": `<episodedetails><title>Countdown</title><season>1</season><episode>1</episode><plot>A timed signal.</plot></episodedetails>`,
		"series/Breaking Bad/Season 01/Breaking.Bad.S01E01E02.1080p.nfo":        `<episodedetails><title>Two-part signal</title><season>1</season><episode>1</episode></episodedetails><episodedetails><season>1</season><episode>2</episode></episodedetails>`,
		"videos/Presentation.nfo":                                               `<movie><title>This title must be ignored</title></movie>`,
	}
	for relative, value := range metadata {
		if err := g.write(relative, []byte(value)); err != nil {
			return err
		}
	}
	for relative, fixture := range map[string]string{"movies/Inception (2010)/Inception (2010) - 1080p.zh.srt": "ext-utf8.zh.srt", "movies/Inception (2010)/Subs/Inception (2010) - HDR.en.forced.ass": "ext.en.ass", "series/Three Body (2023)/Season 1/Three Body - S01E01 - Countdown.zh.ass": "ext.en.ass", "videos/Trips/海边_散步.zh.srt": "ext-utf8.zh.srt"} {
		data, err := os.ReadFile(filepath.Join(g.mediaDir, fixture))
		if err != nil {
			return err
		}
		if err = g.write(relative, data); err != nil {
			return err
		}
	}
	for _, a := range []struct{ path, label, size string }{{"movies/Inception (2010)/poster.jpg", "INCEPTION", "480x720"}, {"movies/Inception (2010)/fanart.jpg", "INCEPTION", "1280x720"}, {"movies/Mixed/Arrival (2016)-poster.jpg", "ARRIVAL", "480x720"}, {"series/Three Body (2023)/poster.jpg", "THREE BODY", "480x720"}, {"series/Three Body (2023)/fanart.jpg", "THREE BODY", "1280x720"}, {"series/Three Body (2023)/season01-poster.jpg", "SEASON 1", "480x720"}, {"series/Three Body (2023)/Season 1/Three Body - S01E01 - Countdown-thumb.jpg", "COUNTDOWN", "640x360"}, {"videos/Trips/海边_散步-thumb.jpg", "WALK", "640x360"}} {
		if err := g.art(a.path, a.label, a.size); err != nil {
			return err
		}
	}
	// Non-empty ignored files verify that ignore rules are independent of size.
	for _, path := range []string{"movies/extras/trailer.mp4", "movies/.hidden.mp4", "movies/Ignored/.nomedia", "movies/Ignored/ignore.mp4", "series/Empty/marker.txt"} {
		if err := g.write(path, []byte("ignored fixture\n")); err != nil {
			return err
		}
	}
	return nil
}

// PGS segments contain a generated white bitmap; no third-party subtitle assets.
func pgs() []byte {
	var out bytes.Buffer
	segment := func(pts uint32, kind byte, data []byte) {
		out.WriteString("PG")
		_ = binary.Write(&out, binary.BigEndian, pts)
		_ = binary.Write(&out, binary.BigEndian, uint32(0))
		out.WriteByte(kind)
		_ = binary.Write(&out, binary.BigEndian, uint16(len(data)))
		out.Write(data)
	}
	pcs := func(num uint16, state byte, objects bool) []byte {
		var b bytes.Buffer
		_ = binary.Write(&b, binary.BigEndian, uint16(640))
		_ = binary.Write(&b, binary.BigEndian, uint16(360))
		b.WriteByte(0x20)
		_ = binary.Write(&b, binary.BigEndian, num)
		b.WriteByte(state)
		b.WriteByte(0)
		b.WriteByte(0)
		if !objects {
			b.WriteByte(0)
			return b.Bytes()
		}
		b.WriteByte(1)
		_ = binary.Write(&b, binary.BigEndian, uint16(0))
		b.WriteByte(0)
		b.WriteByte(0)
		_ = binary.Write(&b, binary.BigEndian, uint16(120))
		_ = binary.Write(&b, binary.BigEndian, uint16(280))
		return b.Bytes()
	}
	pts := uint32(5 * 90000)
	segment(pts, 0x16, pcs(1, 0x80, true))
	segment(pts, 0x17, []byte{1, 0, 0, 120, 1, 24, 1, 144, 0, 40})
	segment(pts, 0x14, []byte{0, 0, 0, 16, 128, 128, 0, 1, 235, 128, 128, 255})
	var bitmap bytes.Buffer
	for y := 0; y < 40; y++ {
		bitmap.Write([]byte{0, 0xc1, 0x90, 1, 0, 0})
	}
	data := []byte{0, 0, 0, 0xc0, 0, byte((bitmap.Len() + 4) >> 8), byte(bitmap.Len() + 4), 1, 144, 0, 40}
	data = append(data, bitmap.Bytes()...)
	segment(pts, 0x15, data)
	segment(pts, 0x80, nil)
	segment(10*90000, 0x16, pcs(2, 0, false))
	segment(10*90000, 0x80, nil)
	return out.Bytes()
}
