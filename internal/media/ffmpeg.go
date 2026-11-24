// Package media 封装 ffprobe / ffmpeg 的查找与调用，以及媒体信息模型。
package media

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
)

// jellyfinDir 是 jellyfin-ffmpeg 安装包的固定位置（Docker 镜像与安装脚本都用它）。
const jellyfinDir = "/usr/lib/jellyfin-ffmpeg"

// FindFFmpeg 返回 ffmpeg 可执行文件的路径。
// 查找顺序：configured（目录或可执行文件）→ jellyfin-ffmpeg 目录 → 程序同目录 → PATH。
// 找不到时返回空字符串；程序仍可启动，只是需要 FFmpeg 的功能不可用。
func FindFFmpeg(configured string) string {
	name := "ffmpeg"
	if runtime.GOOS == "windows" {
		name += ".exe"
	}

	var candidates []string
	if configured != "" {
		if info, err := os.Stat(configured); err == nil && info.IsDir() {
			candidates = append(candidates, filepath.Join(configured, name))
		} else {
			candidates = append(candidates, configured)
		}
	}
	candidates = append(candidates, filepath.Join(jellyfinDir, name))
	if exe, err := os.Executable(); err == nil {
		candidates = append(candidates, filepath.Join(filepath.Dir(exe), name))
	}
	for _, c := range candidates {
		if info, err := os.Stat(c); err == nil && !info.IsDir() {
			return c
		}
	}
	if p, err := exec.LookPath("ffmpeg"); err == nil {
		return p
	}
	return ""
}

// FFmpegVersion 运行 `ffmpeg -version` 并返回版本号（如 "7.1" 或 "7.1.1-Jellyfin"）。
func FFmpegVersion(ctx context.Context, ffmpegPath string) (string, error) {
	out, err := exec.CommandContext(ctx, ffmpegPath, "-version").Output()
	if err != nil {
		return "", fmt.Errorf("run ffmpeg -version: %w", err)
	}
	return parseFFmpegVersion(string(out))
}

// parseFFmpegVersion 从首行 "ffmpeg version <版本> Copyright ..." 中取出版本。
func parseFFmpegVersion(output string) (string, error) {
	line, _, _ := strings.Cut(output, "\n")
	fields := strings.Fields(line)
	if len(fields) < 3 || fields[0] != "ffmpeg" || fields[1] != "version" {
		return "", fmt.Errorf("unrecognized ffmpeg version output: %q", strings.TrimSpace(line))
	}
	return fields[2], nil
}
