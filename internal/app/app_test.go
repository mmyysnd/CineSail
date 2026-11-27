package app

import (
	"context"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/mmyysnd/CineSail/internal/config"
	"github.com/mmyysnd/CineSail/internal/db"
	"github.com/mmyysnd/CineSail/internal/settings"
)

// 启动 → 健康检查可用 → 取消后在时限内干净退出。
func TestServeAndGracefulShutdown(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	database, err := db.Open(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()
	store, err := settings.New(ctx, database)
	if err != nil {
		t.Fatal(err)
	}
	go func() {
		done <- serve(ctx, ln, Handler(database, store, config.Config{DataDir: database.DataDir, CacheDir: database.DataDir + "/cache"}))
	}()

	resp, err := http.Get("http://" + ln.Addr().String() + "/api/health")
	if err != nil {
		cancel()
		t.Fatalf("health request: %v", err)
	}
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Errorf("health status = %d, body = %s", resp.StatusCode, body)
	}

	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Errorf("serve returned %v, want nil", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("server did not stop after cancellation")
	}
}

func TestStartupFailureIsActionable(t *testing.T) {
	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	data := t.TempDir()
	cfg := config.Config{Host: "127.0.0.1", Port: listener.Addr().(*net.TCPAddr).Port, DataDir: data, CacheDir: filepath.Join(data, "cache")}
	if err = Run(t.Context(), cfg); err == nil || !strings.Contains(err.Error(), listener.Addr().String()) || !strings.Contains(err.Error(), "--port") {
		t.Fatalf("no remedy for occupied port: %v", err)
	}
	if _, err = os.Stat(filepath.Join(data, "cinesail.db")); !os.IsNotExist(err) {
		t.Fatalf("occupied port changed the database: %v", err)
	}
	cfg.DataDir = filepath.Join(data, "occupied")
	if err = os.WriteFile(cfg.DataDir, []byte("not a directory"), 0600); err != nil {
		t.Fatal(err)
	}
	if err = Run(t.Context(), cfg); err == nil || !strings.Contains(err.Error(), cfg.DataDir) || !strings.Contains(err.Error(), "read/write permission") {
		t.Fatalf("no remedy for unavailable data directory: %v", err)
	}
}
