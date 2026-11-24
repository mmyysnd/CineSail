// Package app 组装各模块、启动服务并负责有序退出。
package app

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"time"

	"github.com/mmyysnd/CineSail/internal/api"
	"github.com/mmyysnd/CineSail/internal/config"
	"github.com/mmyysnd/CineSail/internal/httpx"
	"github.com/mmyysnd/CineSail/internal/webui"
)

// shutdownTimeout 是收到退出信号后留给收尾工作的总时限。
const shutdownTimeout = 10 * time.Second

// Handler 返回完整的 HTTP 处理器：/api/* 走接口，其余路径交给前端页面。
func Handler() http.Handler {
	mux := http.NewServeMux()
	api.Register(mux)
	mux.Handle("/", httpx.SPA(webui.FS()))
	return mux
}

// Run 启动 HTTP 服务并阻塞，直到 ctx 被取消（收到退出信号）或服务出错。
// ctx 取消后停止接收新请求，等待进行中的请求结束，最长 shutdownTimeout。
func Run(ctx context.Context, cfg config.Config) error {
	ln, err := net.Listen("tcp", cfg.Addr())
	if err != nil {
		return fmt.Errorf("listen on %s: %w", cfg.Addr(), err)
	}
	return serve(ctx, ln, Handler())
}

func serve(ctx context.Context, ln net.Listener, handler http.Handler) error {
	srv := &http.Server{
		Handler:           handler,
		ReadHeaderTimeout: 10 * time.Second,
	}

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
	shutdownCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), shutdownTimeout)
	defer cancel()
	if err := srv.Shutdown(shutdownCtx); err != nil {
		_ = srv.Close()
		return fmt.Errorf("shutdown: %w", err)
	}
	if err := <-errc; err != nil && !errors.Is(err, http.ErrServerClosed) {
		return fmt.Errorf("http server: %w", err)
	}
	slog.Info("stopped")
	return nil
}
