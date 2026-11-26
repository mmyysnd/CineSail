package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// 播放演示片库（playdemo）：专门用来试播放器的几样内容，放在 testdata/playdemo。
//
//	movies/长夜航行 (2024)   一部五分钟的 MP4 电影，带一条外挂中文字幕：试直接播放、拖动、续播与字幕
//	movies/旧胶片 (1998)     MPEG-4 + MP3 的 AVI：浏览器放不了，要转码，用来看失败时的说明
//	movies/远方来信 (2023)   一个 .strm，指向本机临时文件服务上的视频：试远端直连与代理（给了 --remote-base 才写）
//	series/短途 (2025)       两集、每集九十秒的剧集：试下一集与选集
//	remote/                  临时文件服务对外提供的目录（不在片库里）
func (g *generator) playdemo(remoteBase string) error {
	root := filepath.Join(g.root, "playdemo")
	clip := func(relative, duration, tone string, encode ...string) error {
		path := filepath.Join(root, filepath.FromSlash(relative))
		if fi, err := os.Stat(path); err == nil && fi.Size() > 0 {
			return nil
		}
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			return err
		}
		fmt.Println("生成", relative)
		args := []string{"-f", "lavfi", "-i", "testsrc2=size=640x360:rate=24", "-f", "lavfi", "-i", "sine=frequency=" + tone + ":sample_rate=48000", "-t", duration, "-vf", g.filter(), "-pix_fmt", "yuv420p"}
		return g.command(append(append(args, encode...), path)...)
	}
	mp4 := []string{"-c:v", "libx264", "-preset", "ultrafast", "-crf", "26", "-g", "48", "-c:a", "aac", "-ac", "2", "-movflags", "+faststart"}
	if err := clip("movies/长夜航行 (2024)/长夜航行 (2024).mp4", "300", "440", mp4...); err != nil {
		return err
	}
	if err := clip("movies/旧胶片 (1998)/旧胶片 (1998).avi", "30", "330", "-c:v", "mpeg4", "-q:v", "5", "-c:a", "libmp3lame"); err != nil {
		return err
	}
	for n, tone := range []string{"523", "587"} {
		if err := clip(fmt.Sprintf("series/短途 (2025)/Season 01/短途 S01E%02d.mp4", n+1), "90", tone, mp4...); err != nil {
			return err
		}
	}
	if err := clip("remote/letter.mp4", "120", "392", mp4...); err != nil {
		return err
	}

	// 外挂字幕：前两分钟每十秒一句，拖到哪里都很快能看到字幕。
	var srt strings.Builder
	lines := []string{"夜色落下来的时候，船离了岸", "灯塔在身后，一点一点变小", "海面很静，只听得见引擎的声音", "他们说，天亮之前能到", "可是没有人睡得着", "风从北边吹过来，带着盐的味道"}
	for i := 0; i < 12; i++ {
		start, end := 2+i*10, 8+i*10
		fmt.Fprintf(&srt, "%d\n00:%02d:%02d,000 --> 00:%02d:%02d,000\n%s\n\n", i+1, start/60, start%60, end/60, end%60, lines[i%len(lines)])
	}
	files := map[string]string{"movies/长夜航行 (2024)/长夜航行 (2024).zh.srt": srt.String()}
	strm := "movies/远方来信 (2023)/远方来信 (2023).strm"
	if remoteBase != "" {
		files[strm] = strings.TrimRight(remoteBase, "/") + "/letter.mp4\n"
	}
	for relative, text := range files {
		path := filepath.Join(root, filepath.FromSlash(relative))
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			return err
		}
		if old, err := os.ReadFile(path); err == nil && string(old) == text {
			continue
		}
		if err := os.WriteFile(path, []byte(text), 0600); err != nil {
			return err
		}
	}
	fmt.Println("播放演示片库：", root)
	return nil
}
