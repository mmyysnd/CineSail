package activity

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/mmyysnd/CineSail/internal/db"
)

func TestEventSafetyAndRetention(t *testing.T) {
	ctx := context.Background()
	d, err := db.Open(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	s := New(d)
	for _, params := range []map[string]any{{"password": "private"}, {"nested": map[string]any{"sessionToken": "private"}}, {"items": []any{map[string]any{"api_key": "private"}}}} {
		if err = s.Record(ctx, "info", "auth.login", params, 0); err == nil {
			t.Fatal("sensitive parameters recorded")
		}
	}
	if err = s.Record(ctx, "info", "auth.login", map[string]any{"source": "https://user:password@example.com/video?token=private#secret", "username": "admin"}, 0); err != nil {
		t.Fatal(err)
	}
	var raw string
	if err = d.Read.QueryRowContext(ctx, "SELECT params FROM activity LIMIT 1").Scan(&raw); err != nil {
		t.Fatal(err)
	}
	var params map[string]string
	if err = json.Unmarshal([]byte(raw), &params); err != nil {
		t.Fatal(err)
	}
	if params["source"] != "https://example.com/video" {
		t.Fatalf("URL credentials retained: %s", raw)
	}
	for i := 0; i < 1005; i++ {
		if err = s.Record(ctx, "info", "system.started", map[string]any{"sequence": i}, 0); err != nil {
			t.Fatal(err)
		}
	}
	var count int
	if err = d.Read.QueryRowContext(ctx, "SELECT count(*) FROM activity").Scan(&count); err != nil || count != 1000 {
		t.Fatalf("retention %d: %v", count, err)
	}
}
