package app

import (
	"context"
	"encoding/json"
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

func TestSetupFirstLibraryAutomaticallyScans(t *testing.T) {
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
	engine := scanner.NewEngine(d, store, scanner.Options{DisableMedia: true, StartupDelay: time.Hour})
	if err = engine.Start(ctx); err != nil {
		t.Fatal(err)
	}
	defer engine.Close()
	root := t.TempDir()
	if err = os.WriteFile(filepath.Join(root, "Film (2020).mkv"), []byte("test media"), 0600); err != nil {
		t.Fatal(err)
	}
	cfg := config.Config{DataDir: d.DataDir, CacheDir: filepath.Join(d.DataDir, "cache")}
	h := handler(d, store, cfg, newCatalog(d, cfg), engine)
	body, _ := json.Marshal(map[string]any{"language": "zh-CN", "theme": "dark", "admin": map[string]string{"username": "admin", "password": "test-password"}, "guest": false, "library": map[string]any{"name": "电影", "kind": "movie", "folders": []string{root}}})
	req := httptest.NewRequest("POST", "/api/setup", strings.NewReader(string(body)))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Requested-With", "CineSail")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != 200 {
		t.Fatal(rec.Code, rec.Body.String())
	}
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		var count int
		_ = d.Read.QueryRowContext(ctx, "SELECT count(*) FROM items WHERE title='Film'").Scan(&count)
		if count == 1 {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("initial library was not automatically scanned")
}
