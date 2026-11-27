// cinesail 是 CineSail 的唯一可执行程序：启动服务，并提供少量运维子命令。
package main

import (
	"bufio"
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/mmyysnd/CineSail/internal/app"
	"github.com/mmyysnd/CineSail/internal/auth"
	"github.com/mmyysnd/CineSail/internal/config"
	"github.com/mmyysnd/CineSail/internal/db"
	"github.com/mmyysnd/CineSail/internal/media"
	"github.com/mmyysnd/CineSail/internal/plugin"
	"github.com/mmyysnd/CineSail/internal/settings"
	"golang.org/x/term"
)

const usage = `CineSail - lightweight self-hosted video streaming site

Usage:
  cinesail [serve] [options]   Start the server
  cinesail version             Print version information
  cinesail health [options]    Check the local server; exit code 0 when healthy
  cinesail reset-password <username> [options]  Interactively set a new password
  cinesail backup [target] [options]  Back up the database while serving
  cinesail restore <backup> [options] Restore while the service is stopped
  cinesail plugin validate <path>     Check a plugin folder or package before installing it

Options (each also has an environment variable):
  --port <n>          CINESAIL_PORT       Listen port (default 7245)
  --host <addr>       CINESAIL_HOST       Listen address (default 0.0.0.0)
  --data <dir>        CINESAIL_DATA       Data directory (default ./data)
  --cache <dir>       CINESAIL_CACHE      Cache directory (default <data>/cache)
  --ffmpeg <path>     CINESAIL_FFMPEG     ffmpeg directory or executable (default: auto-detect)
  --log-level <lvl>   CINESAIL_LOG_LEVEL  debug, info, warn or error (default info)

Plugin development:
  CINESAIL_PLUGIN_DEV=<dir>   Load every subfolder of <dir> as an unpacked plugin and reload on change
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
	case "plugin":
		return runPlugin(args)
	case "serve", "version", "health", "reset-password", "backup", "restore":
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

	positionals := []string{}
	if cmd == "reset-password" || cmd == "backup" || cmd == "restore" {
		var options []string
		for i := 0; i < len(args); i++ {
			arg := args[i]
			if strings.HasPrefix(arg, "-") {
				options = append(options, arg)
				if !strings.Contains(arg, "=") && i+1 < len(args) {
					i++
					options = append(options, args[i])
				}
			} else {
				positionals = append(positionals, arg)
			}
		}
		args = options
		if len(positionals) > 1 || (cmd != "backup" && len(positionals) != 1) {
			fmt.Fprintln(os.Stderr, "cinesail: command requires exactly one argument (backup accepts an optional target)")
			return 2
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
	case "reset-password", "backup", "restore":
		target := ""
		if len(positionals) > 0 {
			target = positionals[0]
		}
		return runMaintenance(cmd, target, cfg)
	default:
		return runServe(cfg)
	}
}

// runPlugin 处理 plugin 子命令。目前只有 validate：校验一个插件目录或压缩包，不需要服务在运行。
func runPlugin(args []string) int {
	if len(args) != 2 || args[0] != "validate" {
		fmt.Fprintln(os.Stderr, "usage: cinesail plugin validate <folder or package>")
		return 2
	}
	report, err := plugin.Validate(args[1], app.Version)
	if err != nil {
		fmt.Fprintln(os.Stderr, "invalid plugin:", err)
		return 1
	}
	m := report.Manifest
	fmt.Println(m.Name.In("en"), m.Version, "("+m.ID+")")
	fmt.Println("  api version:", m.APIVersion)
	fmt.Println("  provides:   ", strings.Join(m.Provides, ", "))
	fmt.Println("  files:      ", report.Files, "("+strconv.FormatInt(report.Bytes, 10)+" bytes)")
	if len(m.Permissions.Network) > 0 {
		fmt.Println("  network:    ", strings.Join(m.Permissions.Network, ", "))
	}
	for _, warning := range report.Warnings {
		fmt.Println("  warning:    ", warning)
	}
	fmt.Println("OK")
	return 0
}

func runMaintenance(command, target string, cfg config.Config) int {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	if command == "restore" {
		if err := db.Restore(ctx, cfg.DataDir, target); err != nil {
			fmt.Fprintf(os.Stderr, "cinesail: %v\n", err)
			return 1
		}
		fmt.Println("Database restored. Start CineSail to use it.")
		return 0
	}
	if _, err := os.Stat(filepath.Join(cfg.DataDir, "cinesail.db")); err != nil {
		fmt.Fprintln(os.Stderr, "cinesail: database not found in the selected data directory")
		return 1
	}
	maintenance, err := db.AcquireMaintenanceLock(cfg.DataDir, false)
	if err != nil {
		fmt.Fprintf(os.Stderr, "cinesail: %v\n", err)
		return 1
	}
	defer maintenance.Close()
	database, err := db.Open(ctx, cfg.DataDir)
	if err != nil {
		fmt.Fprintf(os.Stderr, "cinesail: %v\n", err)
		return 1
	}
	defer database.Close()
	if command == "backup" {
		path, err := database.Backup(ctx, target, "manual")
		if err != nil {
			fmt.Fprintf(os.Stderr, "cinesail: %v\n", err)
			return 1
		}
		fmt.Println(path)
		return 0
	}
	store, err := settings.New(ctx, database)
	if err != nil {
		fmt.Fprintf(os.Stderr, "cinesail: %v\n", err)
		return 1
	}
	password, err := readPassword()
	if err != nil {
		fmt.Fprintf(os.Stderr, "cinesail: %v\n", err)
		return 1
	}
	if err := auth.New(database, store).ResetPassword(ctx, strings.TrimSpace(target), password, false); err != nil {
		fmt.Fprintf(os.Stderr, "cinesail: %v\n", err)
		return 1
	}
	fmt.Println("Password changed. All previous sessions have ended.")
	return 0
}

func readPassword() (string, error) {
	fd := int(os.Stdin.Fd())
	reader := bufio.NewReader(os.Stdin)
	read := func(prompt string) (string, error) {
		fmt.Fprint(os.Stderr, prompt)
		if term.IsTerminal(fd) {
			value, err := term.ReadPassword(fd)
			fmt.Fprintln(os.Stderr)
			return string(value), err
		}
		value, err := reader.ReadString('\n')
		if err != nil {
			return "", fmt.Errorf("read password: %w", err)
		}
		return strings.TrimSuffix(strings.TrimSuffix(value, "\n"), "\r"), nil
	}
	first, err := read("New password (8–128 characters): ")
	if err != nil {
		return "", err
	}
	second, err := read("Confirm password: ")
	if err != nil {
		return "", err
	}
	if first != second {
		return "", fmt.Errorf("passwords do not match")
	}
	return first, nil
}

func runServe(cfg config.Config) int {
	slog.SetDefault(slog.New(slog.NewTextHandler(os.Stdout, &slog.HandlerOptions{Level: cfg.LogLevel})))

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	if err := waitForShutdown(ctx, app.ShutdownTimeout, func() error { return app.Run(ctx, cfg) }); err != nil {
		slog.Error("cinesail exited with error", "err", err)
		return 1
	}
	slog.Info("stopped")
	return 0
}

func waitForShutdown(ctx context.Context, limit time.Duration, serve func() error) error {
	finished := make(chan error, 1)
	go func() { finished <- serve() }()
	select {
	case err := <-finished:
		return err
	case <-ctx.Done():
		timer := time.NewTimer(limit)
		defer timer.Stop()
		select {
		case err := <-finished:
			return err
		case <-timer.C:
			return fmt.Errorf("shutdown exceeded %s; stopping the process", limit)
		}
	}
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
