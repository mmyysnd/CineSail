package app

import (
	"context"
	"encoding/json"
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

// 搜索随扫描更新：新文件扫描进来后立刻能搜到，文件不在了之后立刻搜不到，不需要重启。
func TestSearchFollowsLibraryScans(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	d, err := db.Open(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	store, err := settings.New(ctx, d)
	if err != nil {
		t.Fatal(err)
	}
	cfg := config.Config{DataDir: d.DataDir, CacheDir: filepath.Join(d.DataDir, "cache")}
	shelf := newCatalog(d, cfg)
	options := scanOptions(cfg, shelf)
	options.DisableMedia, options.StartupDelay = true, time.Hour
	engine := scanner.NewEngine(d, store, options)
	if err = engine.Start(ctx); err != nil {
		t.Fatal(err)
	}
	defer engine.Close()
	root := t.TempDir()
	write := func(name string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(root, name), []byte("test media"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	write("Film (2020).mkv")
	h := handler(d, store, cfg, shelf, engine)
	body, _ := json.Marshal(map[string]any{"language": "zh-CN", "theme": "dark", "admin": map[string]string{"username": "admin", "password": "test-password"}, "guest": false, "library": map[string]any{"name": "电影", "kind": "movie", "folders": []string{root}}})
	req := httptest.NewRequest("POST", "/api/setup", strings.NewReader(string(body)))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Requested-With", "CineSail")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != 200 {
		t.Fatal(rec.Code, rec.Body.String())
	}
	var session *http.Cookie
	for _, cookie := range rec.Result().Cookies() {
		if cookie.Name == "cs_session" {
			session = cookie
		}
	}
	if session == nil {
		t.Fatal("setup did not log in")
	}
	found := func(q string) int {
		t.Helper()
		r := httptest.NewRequest("GET", "/api/search/suggest?q="+q, nil)
		r.AddCookie(session)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		var result struct {
			Total int `json:"total"`
		}
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &result) != nil {
			t.Fatalf("suggest %s = %d %s", q, w.Code, w.Body.String())
		}
		return result.Total
	}
	wait := func(q string, want int) {
		t.Helper()
		deadline := time.Now().Add(10 * time.Second)
		for time.Now().Before(deadline) {
			if found(q) == want {
				return
			}
			time.Sleep(10 * time.Millisecond)
		}
		t.Fatalf("search for %q never returned %d result(s)", q, want)
	}
	wait("film", 1)
	// 索引已经建好；之后的变化只能靠扫描器的通知进到索引里。
	if found("another") != 0 {
		t.Fatal("found an item that does not exist yet")
	}
	write("Another (2021).mkv")
	if err = engine.Queue(ctx, 1, false); err != nil {
		t.Fatal(err)
	}
	wait("another", 1)
	if err = os.Remove(filepath.Join(root, "Film (2020).mkv")); err != nil {
		t.Fatal(err)
	}
	if err = engine.Queue(ctx, 1, false); err != nil {
		t.Fatal(err)
	}
	wait("film", 0)
	if found("another") != 1 {
		t.Fatal("the remaining item disappeared from search")
	}
}
