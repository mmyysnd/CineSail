package settings

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sync"
	"testing"

	"github.com/mmyysnd/CineSail/internal/db"
)

func testStore(t *testing.T) (*Store, *db.DB) {
	t.Helper()
	ctx := context.Background()
	d, err := db.Open(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = d.Close() })
	s, err := New(ctx, d)
	if err != nil {
		t.Fatal(err)
	}
	return s, d
}

func TestSiteLanguage(t *testing.T) {
	s, _ := testStore(t)
	ctx := context.Background()
	if s.GetString("site.language") != "zh-CN" {
		t.Fatal("unexpected default language")
	}
	for _, tag := range []string{"en", "zh-CN", "zh-TW"} {
		if err := s.Set(ctx, "site.language", tag); err != nil {
			t.Fatal(err)
		}
		if err := s.Reload(ctx); err != nil || s.GetString("site.language") != tag {
			t.Fatalf("reload %s: %v", tag, err)
		}
	}
	for _, tag := range []string{"zh", "zh-Hant", "zh-HK", "zh-tw", ""} {
		if err := s.Set(ctx, "site.language", tag); err == nil || s.GetString("site.language") != "zh-TW" {
			t.Fatalf("unsupported language %q", tag)
		}
	}
}

func TestDefaultsValidationAndNormalization(t *testing.T) {
	s, _ := testStore(t)
	if s.Has("setup.completed_at") || s.GetBool("access.guest") || s.GetBool("access.registration") {
		t.Fatal("unsafe default access")
	}
	if s.GetString("site.name") != "CineSail" || s.GetString("site.theme") != "dark" || s.GetInt("access.session_days") != 30 {
		t.Fatal("incorrect defaults")
	}
	tests := []struct {
		key   string
		value any
	}{
		{"unknown", true}, {"access.guest", "true"}, {"access.guest", nil}, {"site.language", "fr"}, {"site.theme", "sepia"}, {"site.name", " "}, {"access.session_days", -1}, {"access.session_days", 366}, {"access.session_days", 7.5}, {"backup.keep", 0}, {"backup.keep", 366}, {"history.retention_days", -1}, {"history.retention_days", 3651}, {"transcode.max_video", 129}, {"transcode.cache_limit_gb", 0}, {"network.proxy_concurrency", 0}, {"network.proxy_concurrency", 1025}, {"scan.daily_time", "24:00"}, {"network.trusted_proxies", []string{"not an address"}}, {"guest.policy", json.RawMessage(`{"libraries":"hidden"}`)}, {"guest.policy", json.RawMessage(`{"libraries":[-1]}`)}, {"guest.policy", json.RawMessage(`{"maxStreams":1025,"libraries":"all"}`)},
	}
	for _, tt := range tests {
		t.Run(fmt.Sprintf("%s=%v", tt.key, tt.value), func(t *testing.T) {
			if err := s.Set(context.Background(), tt.key, tt.value); err == nil {
				t.Fatalf("accepted %#v", tt.value)
			}
		})
	}
	// 数值设置可以自由填写：范围两端的值都能保存，"自动""永久"这类特殊值（0）照旧。
	for key, values := range map[string][]int{
		"access.session_days":       {0, 1, 45, 365},
		"backup.keep":               {1, 3, 365},
		"history.retention_days":    {0, 1, 400, 3650},
		"transcode.max_video":       {0, 1, 5, 128},
		"transcode.cache_limit_gb":  {1, 37, 1048576},
		"network.proxy_concurrency": {1, 12, 1024},
	} {
		for _, value := range values {
			if err := s.Set(context.Background(), key, value); err != nil {
				t.Errorf("%s=%d rejected: %v", key, value, err)
			} else if s.GetInt(key) != value {
				t.Errorf("%s = %d, want %d", key, s.GetInt(key), value)
			}
		}
	}
	if err := s.Set(context.Background(), "site.name", "  影帆  "); err != nil {
		t.Fatal(err)
	}
	if s.GetString("site.name") != "影帆" {
		t.Fatal("name not trimmed")
	}
	if err := s.Set(context.Background(), "guest.policy", json.RawMessage(`{"videoTranscode":true,"libraries":[2,2,3]}`)); err != nil {
		t.Fatal(err)
	}
	var p playbackPolicy
	if err := json.Unmarshal(s.Get("guest.policy"), &p); err != nil {
		t.Fatal(err)
	}
	if !p.Remux || !p.AudioTranscode || string(p.Libraries) != "[2,3]" {
		t.Fatalf("policy dependency normalization: %+v", p)
	}
	raw := s.Get("site.name")
	raw[0] = 'x'
	if s.GetString("site.name") != "影帆" {
		t.Fatal("cache exposed to mutation")
	}
}

func TestNotificationsReloadAndPermanentMarker(t *testing.T) {
	s, d := testStore(t)
	ctx := context.Background()
	var keys []string
	unsubscribe := s.Subscribe(func(key string) { keys = append(keys, key); _ = s.Get(key) })
	if err := s.Set(ctx, "access.guest", true); err != nil {
		t.Fatal(err)
	}
	if len(keys) != 1 || keys[0] != "access.guest" {
		t.Fatalf("notifications %v", keys)
	}
	unsubscribe()
	if err := s.Set(ctx, "access.guest", false); err != nil {
		t.Fatal(err)
	}
	if len(keys) != 1 {
		t.Fatal("subscriber remained")
	}
	if _, err := d.Write.ExecContext(ctx, "INSERT INTO settings VALUES ('setup.completed_at','1234',0)"); err != nil {
		t.Fatal(err)
	}
	if err := s.Reload(ctx); err != nil {
		t.Fatal(err)
	}
	if !s.Has("setup.completed_at") {
		t.Fatal("transaction change not reloaded")
	}
	if err := s.Set(ctx, "setup.completed_at", 4567); !errors.Is(err, ErrImmutable) {
		t.Fatalf("marker mutable: %v", err)
	}
}

func TestConcurrentWritesCacheMatchesDatabase(t *testing.T) {
	s, d := testStore(t)
	var wg sync.WaitGroup
	for _, name := range []string{"first", "second", "third", "fourth"} {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if err := s.Set(context.Background(), "site.name", name); err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	var stored string
	if err := d.Read.QueryRow("SELECT value FROM settings WHERE key='site.name'").Scan(&stored); err != nil {
		t.Fatal(err)
	}
	if stored != string(s.Get("site.name")) {
		t.Fatalf("cached %s differs from db %s", s.Get("site.name"), stored)
	}
}
