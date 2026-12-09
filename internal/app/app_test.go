package app

import (
	"context"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/mmyysnd/CineSail/internal/config"
	"github.com/mmyysnd/CineSail/internal/db"
	"github.com/mmyysnd/CineSail/internal/scanner"
	"github.com/mmyysnd/CineSail/internal/settings"
)

type scanTestEnv struct {
	ctx      context.Context
	database *db.DB
	engine   *scanner.Engine
	handler  http.Handler
	mediaDir string
}

func newScanTestEnv(t *testing.T) *scanTestEnv {
	t.Helper()
	ctx, cancel := context.WithCancel(t.Context())
	t.Cleanup(cancel)
	database, err := db.Open(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { database.Close() })
	store, err := settings.New(ctx, database)
	if err != nil {
		t.Fatal(err)
	}
	cfg := config.Config{DataDir: database.DataDir, CacheDir: filepath.Join(database.DataDir, "cache")}
	shelf := newCatalog(database, cfg)
	options := scanOptions(cfg, shelf)
	options.DisableMedia, options.StartupDelay = true, time.Hour
	engine := scanner.NewEngine(database, store, options)
	if err = engine.Start(ctx); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(engine.Close)
	return &scanTestEnv{ctx: ctx, database: database, engine: engine, handler: handler(database, store, cfg, shelf, engine), mediaDir: t.TempDir()}
}

func (e *scanTestEnv) writeMedia(t *testing.T, name string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(e.mediaDir, name), []byte("test media"), 0600); err != nil {
		t.Fatal(err)
	}
}

func (e *scanTestEnv) completeSetup(t *testing.T) *http.Cookie {
	t.Helper()
	body, _ := json.Marshal(map[string]any{"language": "zh-CN", "theme": "dark", "admin": map[string]string{"username": "admin", "password": "test-password"}, "guest": false, "library": map[string]any{"name": "电影", "kind": "movie", "folders": []string{e.mediaDir}}})
	req := httptest.NewRequest("POST", "/api/setup", strings.NewReader(string(body)))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Requested-With", "CineSail")
	rec := httptest.NewRecorder()
	e.handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatal(rec.Code, rec.Body.String())
	}
	for _, cookie := range rec.Result().Cookies() {
		if cookie.Name == "cs_session" {
			return cookie
		}
	}
	t.Fatal("setup did not log in")
	return nil
}

// 启动 → 健康检查可用 → 取消后在时限内干净退出。
func TestServeAndGracefulShutdown(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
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
		cfg := config.Config{DataDir: database.DataDir, CacheDir: filepath.Join(database.DataDir, "cache")}
		done <- serve(ctx, ln, Handler(database, store, cfg))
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
