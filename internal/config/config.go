// Package config 解析部署时决定的启动参数（环境变量与命令行）。
// 运行时可在后台修改的设置不在这里，见 settings 包。
package config

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"path/filepath"
	"strconv"
	"strings"
)

// DefaultPort 是未指定端口时的监听端口。
const DefaultPort = 7245

// Config 是进程的启动参数。
type Config struct {
	Port     int
	Host     string
	DataDir  string
	CacheDir string
	// FFmpeg 是 ffmpeg 所在目录或可执行文件路径；为空表示自动查找。
	FFmpeg   string
	LogLevel slog.Level
	// PluginDev 是插件开发目录（环境变量 CINESAIL_PLUGIN_DEV）：其中每个子文件夹是一个未打包的插件。仅用于开发。
	PluginDev string
}

// Addr 返回 HTTP 服务的监听地址。
func (c Config) Addr() string {
	return joinHostPort(c.Host, c.Port)
}

// LocalURL 返回从本机访问服务的地址，供 health 子命令使用。
// 监听在全部网卡上时改用回环地址。
func (c Config) LocalURL() string {
	host := c.Host
	switch host {
	case "", "0.0.0.0":
		host = "127.0.0.1"
	case "::":
		host = "::1"
	}
	return "http://" + joinHostPort(host, c.Port)
}

func joinHostPort(host string, port int) string {
	if strings.Contains(host, ":") {
		host = "[" + host + "]"
	}
	return host + ":" + strconv.Itoa(port)
}

// Load 按「命令行 > 环境变量 > 默认值」的优先级得到启动参数。
// getenv 由调用方传入，便于测试。
func Load(args []string, getenv func(string) string) (Config, error) {
	env := func(key, def string) string {
		if v := strings.TrimSpace(getenv(key)); v != "" {
			return v
		}
		return def
	}

	fs := flag.NewFlagSet("cinesail", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	port := fs.String("port", env("CINESAIL_PORT", strconv.Itoa(DefaultPort)), "")
	host := fs.String("host", env("CINESAIL_HOST", "0.0.0.0"), "")
	data := fs.String("data", env("CINESAIL_DATA", "./data"), "")
	cache := fs.String("cache", env("CINESAIL_CACHE", ""), "")
	ffmpeg := fs.String("ffmpeg", env("CINESAIL_FFMPEG", ""), "")
	logLevel := fs.String("log-level", env("CINESAIL_LOG_LEVEL", "info"), "")

	if err := fs.Parse(args); err != nil {
		return Config{}, err
	}
	if fs.NArg() > 0 {
		return Config{}, fmt.Errorf("unexpected argument %q", fs.Arg(0))
	}

	cfg := Config{Host: *host, FFmpeg: *ffmpeg, PluginDev: env("CINESAIL_PLUGIN_DEV", "")}

	p, err := strconv.Atoi(*port)
	if err != nil || p < 1 || p > 65535 {
		return Config{}, fmt.Errorf("invalid port %q: must be a number between 1 and 65535", *port)
	}
	cfg.Port = p

	if *data == "" {
		return Config{}, errors.New("data directory must not be empty")
	}
	cfg.DataDir = filepath.Clean(*data)
	if *cache == "" {
		cfg.CacheDir = filepath.Join(cfg.DataDir, "cache")
	} else {
		cfg.CacheDir = filepath.Clean(*cache)
	}

	switch strings.ToLower(*logLevel) {
	case "debug":
		cfg.LogLevel = slog.LevelDebug
	case "info":
		cfg.LogLevel = slog.LevelInfo
	case "warn":
		cfg.LogLevel = slog.LevelWarn
	case "error":
		cfg.LogLevel = slog.LevelError
	default:
		return Config{}, fmt.Errorf("invalid log level %q: use debug, info, warn or error", *logLevel)
	}
	return cfg, nil
}
