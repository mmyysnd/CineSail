// Package app 组装各模块、启动服务并负责有序退出。
package app

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"sync"
	"time"

	"github.com/mmyysnd/CineSail/internal/activity"
	"github.com/mmyysnd/CineSail/internal/api"
	"github.com/mmyysnd/CineSail/internal/auth"
	"github.com/mmyysnd/CineSail/internal/config"
	"github.com/mmyysnd/CineSail/internal/db"
	"github.com/mmyysnd/CineSail/internal/httpx"
	"github.com/mmyysnd/CineSail/internal/images"
	"github.com/mmyysnd/CineSail/internal/library"
	"github.com/mmyysnd/CineSail/internal/playback"
	"github.com/mmyysnd/CineSail/internal/plugin"
	"github.com/mmyysnd/CineSail/internal/scanner"
	"github.com/mmyysnd/CineSail/internal/settings"
	"github.com/mmyysnd/CineSail/internal/setup"
	"github.com/mmyysnd/CineSail/internal/sysinfo"
	"github.com/mmyysnd/CineSail/internal/tasks"
	"github.com/mmyysnd/CineSail/internal/webui"
)

// ShutdownTimeout 是收到退出信号后留给收尾工作的总时限。
const ShutdownTimeout = 10 * time.Second

// Handler 返回完整的 HTTP 处理器：/api/* 走接口，其余路径交给前端页面。
func Handler(database *db.DB, store *settings.Store, cfg config.Config) http.Handler {
	return handler(database, store, cfg, newCatalog(database, cfg), nil)
}

// catalog 是片库服务、它用到的图片缓存，以及随程序启动的其他长期服务。
// 片库服务先于扫描器创建：扫描器写入条目后要通知它刷新搜索索引。
type catalog struct {
	libraries *library.Service
	images    *images.Service
	activity  *activity.Store
	// playback 为空时（测试里）由接口层自行创建。
	playback *playback.Service
	// tasks 是自动维护的调度器，system 是系统状态采样器；测试里可以为空。
	tasks  *tasks.Scheduler
	system *sysinfo.Sampler
	// plugins 是插件宿主；测试里可以为空。
	plugins *plugin.Manager
	// started 是程序启动的时间。
	started time.Time
}

func newCatalog(database *db.DB, cfg config.Config) catalog {
	imageService := images.New(filepath.Join(cfg.CacheDir, "images"))
	return catalog{images: imageService, activity: activity.New(database), libraries: &library.Service{Database: database, ProtectedDirs: []string{cfg.DataDir, cfg.CacheDir}, CacheDir: cfg.CacheDir, InvalidateImage: imageService.Invalidate}}
}

// scanOptions 是扫描器的配置：分类的内容一有变化就通知片库服务，搜索随之更新；
// 完全重新读取删掉插件下载的图片时，顺带清掉由它们生成的缩略图缓存。
func scanOptions(cfg config.Config, c catalog) scanner.Options {
	return scanner.Options{FFmpeg: cfg.FFmpeg, ProtectedDirs: []string{cfg.CacheDir}, Changed: c.libraries.RefreshSearch, InvalidateImages: c.images.InvalidateMany}
}

func handler(database *db.DB, store *settings.Store, cfg config.Config, c catalog, engine *scanner.Engine) http.Handler {
	accounts := auth.New(database, store)
	accounts.Activity = func(ctx context.Context, key string, params map[string]any) {
		level := "info"
		if key == "auth.locked" {
			level = "warn"
		}
		if err := c.activity.Record(ctx, level, key, params, 0); err != nil {
			slog.Warn("record account activity", "err", err)
		}
	}
	initialization := &setup.Service{Database: database, Settings: store, ProtectedDirs: []string{cfg.DataDir, cfg.CacheDir}}
	if engine != nil {
		c.libraries.Scanner = engine
		initialization.AfterComplete = func(ctx context.Context) {
			if err := engine.QueueAll(ctx); err != nil {
				slog.Warn("queue initial library scan", "err", err)
			}
		}
	}
	server := &api.Server{Database: database, Settings: store, Auth: accounts, Setup: initialization, Version: Version, Libraries: c.libraries, Images: c.images, Playback: c.playback,
		Tasks: c.tasks, System: c.system, Activity: c.activity, Started: c.started,
		Deploy: api.Deploy{Port: cfg.Port, DataDir: cfg.DataDir, CacheDir: cfg.CacheDir}, PluginAPI: PluginAPIVersion, Plugins: c.plugins}
	ui := webui.FS()
	mux := http.NewServeMux()
	mux.Handle("/api/", server.Router())
	// 浏览器端插件的文件：只读取数据目录（或开发目录）里该插件自己的 web/ 与图标。
	if c.plugins != nil {
		mux.Handle("/plugins/", c.plugins)
	}
	mux.Handle("/", httpx.SPA(ui))
	return httpx.Security(accounts.Middleware(mux), func() []string { return store.GetStrings("network.trusted_proxies") }, scriptHashes(ui))
}

var (
	scriptTagPattern = regexp.MustCompile(`(?s)<script([^>]*)>(.*?)</script>`)
	scriptSrcPattern = regexp.MustCompile(`(?i)\bsrc\s*=`)
)

// 首屏主题脚本只按内嵌文件的精确内容放行，不开放任意内联脚本。
func scriptHashes(files fs.FS) []string {
	index, err := fs.ReadFile(files, "index.html")
	if err != nil {
		return nil
	}
	hashes := []string{}
	for _, match := range scriptTagPattern.FindAllSubmatch(index, -1) {
		if scriptSrcPattern.Match(match[1]) {
			continue
		}
		hash := sha256.Sum256(match[2])
		hashes = append(hashes, base64.StdEncoding.EncodeToString(hash[:]))
	}
	return hashes
}

// Run 启动 HTTP 服务并阻塞，直到 ctx 被取消（收到退出信号）或服务出错。
// ctx 取消后停止接收新请求并等待模块退出。
func Run(ctx context.Context, cfg config.Config) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	lock, err := db.AcquireServiceLock(cfg.DataDir)
	if err != nil {
		return err
	}
	defer lock.Close()
	ln, err := net.Listen("tcp", cfg.Addr())
	if err != nil {
		return fmt.Errorf("cannot listen on %s; if the port is in use, choose a free port with --port or CINESAIL_PORT: %w", cfg.Addr(), err)
	}
	defer ln.Close()
	database, err := db.Open(ctx, cfg.DataDir)
	if err != nil {
		return err
	}
	defer database.Close()
	store, err := settings.New(ctx, database)
	if err != nil {
		return err
	}
	for _, name := range []string{"transcode", "images", "subtitles"} {
		if err := os.MkdirAll(filepath.Join(cfg.CacheDir, name), 0700); err != nil {
			return fmt.Errorf("create cache directory: %w", err)
		}
	}
	var stop []func()
	var background sync.WaitGroup
	defer func() {
		cancel()
		for _, closeService := range stop {
			background.Go(closeService)
		}
		background.Wait()
	}()
	shelf := newCatalog(database, cfg)
	shelf.started = time.Now()
	shelf.playback, err = playback.Open(shelf.libraries, store, cfg.FFmpeg)
	if err != nil {
		return err
	}
	stop = append(stop, shelf.playback.Close)
	options := scanOptions(cfg, shelf)
	options.Transcoding = shelf.playback.VideoActive
	options.ProbeBudget = shelf.playback.ProbeBudget
	engine := scanner.NewEngine(database, store, options)
	stop = append(stop, engine.Close)
	// 自动维护：按计划清理缓存、备份数据库、清理过期会话、检查失效媒体、整理数据库。
	shelf.tasks = tasks.New(tasks.Options{Database: database, Settings: store, Activity: shelf.activity, CacheDir: cfg.CacheDir, Playback: shelf.playback, Catalog: shelf.libraries})
	stop = append(stop, shelf.tasks.Close)
	if err = shelf.tasks.Start(ctx); err != nil {
		return err
	}
	// 插件宿主：扫描、播放与调度器都要用它，所以在扫描开始之前接好。
	shelf.plugins, err = plugin.Open(ctx, plugin.Options{Database: database, Settings: store, Activity: shelf.activity, Scheduler: shelf.tasks, Version: Version, DevDir: cfg.PluginDev})
	if err != nil {
		return err
	}
	stop = append(stop, shelf.plugins.Close)
	shelf.plugins.Refresh = engine.RefreshItem
	shelf.plugins.Changed = func(points []string) { engine.PluginsChanged(ctx, points) }
	engine.SetPlugins(shelf.plugins)
	shelf.playback.Plugins = shelf.plugins
	if err = engine.Start(ctx); err != nil {
		return err
	}
	// 系统状态只在有人查看后台概览时采样，平时不占用任何资源。
	shelf.system = sysinfo.NewSampler()
	stop = append(stop, shelf.system.Close)
	if err := shelf.activity.Record(ctx, "info", "system.started", map[string]any{"version": Version}, 0); err != nil {
		slog.Warn("record start", "err", err)
	}
	// 搜索索引在后台读进内存；读不成也不要紧，第一次搜索时会再读。
	background.Go(func() {
		if err := shelf.libraries.WarmSearch(ctx); err != nil && ctx.Err() == nil {
			slog.Warn("build search index", "err", err)
		}
	})
	return serve(ctx, ln, handler(database, store, cfg, shelf, engine))
}

func serve(ctx context.Context, ln net.Listener, handler http.Handler) error {
	var gate sync.Mutex
	var active sync.WaitGroup
	var closing bool
	srv := &http.Server{
		Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			gate.Lock()
			if closing {
				gate.Unlock()
				w.WriteHeader(http.StatusServiceUnavailable)
				return
			}
			active.Add(1)
			gate.Unlock()
			defer active.Done()
			handler.ServeHTTP(w, r)
		}),
		ReadHeaderTimeout: 10 * time.Second,
		BaseContext:       func(net.Listener) context.Context { return ctx },
	}
	defer func() {
		gate.Lock()
		closing = true
		gate.Unlock()
		_ = srv.Close()
		active.Wait()
	}()

	errc := make(chan error, 1)
	go func() { errc <- srv.Serve(ln) }()
	slog.Info("cinesail started", "version", Version, "addr", ln.Addr().String())

	select {
	case err := <-errc:
		return fmt.Errorf("http server: %w", err)
	case <-ctx.Done():
	}

	slog.Info("shutting down")
	// ctx 已经取消，收尾需要一个不受它影响的新时限。
	shutdownCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), ShutdownTimeout/4)
	defer cancel()
	if err := srv.Shutdown(shutdownCtx); err != nil {
		_ = srv.Close()
		if !errors.Is(err, context.DeadlineExceeded) {
			return fmt.Errorf("shutdown: %w", err)
		}
	}
	if err := <-errc; err != nil && !errors.Is(err, http.ErrServerClosed) {
		return fmt.Errorf("http server: %w", err)
	}
	return nil
}
