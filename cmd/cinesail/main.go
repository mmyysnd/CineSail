// cinesail 是 CineSail 的唯一可执行程序：启动服务，并提供少量运维子命令。
package main

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/mmyysnd/CineSail/internal/app"
	"github.com/mmyysnd/CineSail/internal/config"
	"github.com/mmyysnd/CineSail/internal/media"
)

const usage = `CineSail - lightweight self-hosted video streaming site

Usage:
  cinesail [serve] [options]   Start the server
  cinesail version             Print version information
  cinesail health [options]    Check the local server; exit code 0 when healthy

Options (each also has an environment variable):
  --port <n>          CINESAIL_PORT       Listen port (default 7245)
  --host <addr>       CINESAIL_HOST       Listen address (default 0.0.0.0)
  --data <dir>        CINESAIL_DATA       Data directory (default ./data)
  --cache <dir>       CINESAIL_CACHE      Cache directory (default <data>/cache)
  --ffmpeg <path>     CINESAIL_FFMPEG     ffmpeg directory or executable (default: auto-detect)
  --log-level <lvl>   CINESAIL_LOG_LEVEL  debug, info, warn or error (default info)
`

func main() {
	os.Exit(run(os.Args[1:]))
}

func run(args []string) int {
	cmd := "serve"
	// 第一个参数不以 "-" 开头时是子命令；否则是 serve 的选项。
	if len(args) > 0 && args[0] != "" && args[0][0] != '-' {
		cmd, args = args[0], args[1:]
	}

	switch cmd {
	case "help", "-h", "--help":
		fmt.Print(usage)
		return 0
	case "serve", "version", "health":
	default:
		fmt.Fprintf(os.Stderr, "cinesail: unknown command %q\n\n%s", cmd, usage)
		return 2
	}
	for _, a := range args {
		if a == "-h" || a == "--help" || a == "-help" {
			fmt.Print(usage)
			return 0
		}
	}

	cfg, err := config.Load(args, os.Getenv)
	if err != nil {
		fmt.Fprintf(os.Stderr, "cinesail: %v\n\n%s", err, usage)
		return 2
	}

	switch cmd {
	case "version":
		return runVersion(cfg)
	case "health":
		return runHealth(cfg)
	default:
		return runServe(cfg)
	}
}

func runServe(cfg config.Config) int {
	slog.SetDefault(slog.New(slog.NewTextHandler(os.Stdout, &slog.HandlerOptions{Level: cfg.LogLevel})))

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	if err := app.Run(ctx, cfg); err != nil {
		slog.Error("cinesail exited with error", "err", err)
		return 1
	}
	return 0
}

func runVersion(cfg config.Config) int {
	fmt.Printf("CineSail %s\n", app.Version)
	fmt.Printf("Plugin API %d\n", app.PluginAPIVersion)

	ffmpeg := "not found"
	if path := media.FindFFmpeg(cfg.FFmpeg); path != "" {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if v, err := media.FFmpegVersion(ctx, path); err == nil {
			ffmpeg = fmt.Sprintf("%s (%s)", v, path)
		} else {
			ffmpeg = fmt.Sprintf("unusable (%s)", path)
		}
	}
	fmt.Printf("FFmpeg %s\n", ffmpeg)
	return 0
}

func runHealth(cfg config.Config) int {
	client := &http.Client{Timeout: 4 * time.Second}
	resp, err := client.Get(cfg.LocalURL() + "/api/health")
	if err != nil {
		fmt.Fprintf(os.Stderr, "unhealthy: %v\n", err)
		return 1
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		fmt.Fprintf(os.Stderr, "unhealthy: HTTP %d\n", resp.StatusCode)
		return 1
	}
	fmt.Println("ok")
	return 0
}
