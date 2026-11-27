package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/mmyysnd/CineSail/internal/sysinfo"
)

func TestRequestBodyBoundaries(t *testing.T) {
	w := playFixture(t)
	info := w.start(t, `{"itemId":101,"versionId":1002,`+playCaps+`}`, w.reader)
	for _, route := range []struct{ method, path, format, body string }{
		{"PATCH", "/api/console/settings", "application/json", `{"site.name":"CineSail"}`},
		{"POST", "/api/playback/" + info.SessionID + "/progress", "text/plain", `{}`},
	} {
		for _, chunked := range []bool{false, true} {
			for _, size := range []int{maxJSONBody, maxJSONBody + 1} {
				body := route.body + strings.Repeat(" ", size-len(route.body))
				req := httptest.NewRequest(route.method, route.path, strings.NewReader(body))
				if chunked {
					req.ContentLength = -1
				}
				req.Header.Set("Content-Type", route.format)
				req.Header.Set("X-Requested-With", "CineSail")
				if route.method == "PATCH" {
					req.AddCookie(w.admin)
				} else {
					req.AddCookie(w.reader)
				}
				rec := httptest.NewRecorder()
				w.h.ServeHTTP(rec, req)
				if size == maxJSONBody && rec.Code/100 != 2 || size > maxJSONBody && (rec.Code != 413 || !strings.Contains(rec.Body.String(), `"too_large"`)) {
					t.Errorf("%s, chunked=%t, %d bytes: %d %s", route.path, chunked, size, rec.Code, rec.Body.String())
				}
			}
		}
	}
	if rec := request(w.h, "POST", "/api/playback/"+info.SessionID+"/progress", `{} {}`, w.reader); rec.Code != 400 {
		t.Errorf("trailing JSON accepted: %d", rec.Code)
	}
}

func TestDiskWarningsFollowCurrentVolumes(t *testing.T) {
	w := playFixture(t)
	t.Cleanup(w.s.System.Close)
	w.s.Deploy.CacheDir = t.TempDir()
	var dataFree, cacheFree uint64
	var failure error
	w.s.diskFree = func(path string) (uint64, error) {
		if path == w.s.dataDir() {
			return dataFree, failure
		}
		if path != w.s.Deploy.CacheDir {
			t.Fatalf("unexpected volume: %s", path)
		}
		return cacheFree, failure
	}
	for _, want := range []struct{ data, cache, unknown bool }{{true, false, false}, {true, true, false}, {false, true, false}, {false, false, false}, {false, false, true}} {
		dataFree, cacheFree = sysinfo.MinDataFree, sysinfo.MinCacheFree
		if want.data {
			dataFree--
		}
		if want.cache {
			cacheFree--
		}
		if want.unknown {
			dataFree, cacheFree, failure = 0, 0, errors.New("not available")
		}
		body := fetch[struct {
			Data   bool  `json:"dataDiskLow"`
			Cache  bool  `json:"cacheDiskLow"`
			Latest int64 `json:"latestActivityId"`
		}](t, w.h, "/api/console/overview/live", w.admin)
		if body.Data != want.data || body.Cache != want.cache || body.Latest <= 0 {
			t.Errorf("live = %+v, want %+v", body, want)
		}
		if want.data {
			if rec := request(w.h, "POST", "/api/console/backups", "", w.admin); rec.Code != 507 {
				t.Fatalf("manual backup in low space = %d", rec.Code)
			}
		}
	}
}

func TestLocalSourceStatusDoesNotStartPlayback(t *testing.T) {
	w := playFixture(t)
	path := "/api/items/101/source-status?versionId=1002"
	if rec := request(w.h, "GET", path, ""); rec.Code != 401 {
		t.Fatalf("anonymous status = %d", rec.Code)
	}
	original := filepath.Join(w.dir, "alpha.mp4")
	for step, ready := range []bool{true, false, true} {
		switch step {
		case 1:
			if err := os.Rename(original, original+".offline"); err != nil {
				t.Fatal(err)
			}
		case 2:
			if err := os.Rename(original+".offline", original); err != nil {
				t.Fatal(err)
			}
		}
		rec := request(w.h, "GET", path, "", w.reader)
		var status map[string]bool
		if rec.Code != 200 || json.Unmarshal(rec.Body.Bytes(), &status) != nil || len(status) != 1 || status["ready"] != ready {
			t.Fatalf("status = %d %s", rec.Code, rec.Body.String())
		}
	}
	if sessions := w.s.Playback.Sessions(); len(sessions) != 0 {
		t.Fatalf("status opened %d sessions", len(sessions))
	}
	if rec := request(w.h, "GET", "/api/items/101/source-status?versionId=-3", "", w.reader); rec.Code != 400 {
		t.Fatalf("invalid version = %d", rec.Code)
	}
	if rec := request(w.h, "GET", "/api/items/102/source-status", "", w.admin); rec.Code != 404 {
		t.Fatalf("remote status = %d", rec.Code)
	}
}

func TestFFmpegMinimumIsAdvisory(t *testing.T) {
	for version, want := range map[string]bool{"5.1.8": true, "6.0-Jellyfin": true, "6.1": false, "8.0.1": false, "2026-11-20": false, "unknown": false} {
		if got := outdatedFFmpeg(version); got != want {
			t.Errorf("FFmpeg %q: outdated = %t, want %t", version, got, want)
		}
	}
}

func TestBlockedDatabaseReturnsRetryableBusy(t *testing.T) {
	w := playFixture(t)
	tx, err := w.s.Database.Write.BeginTx(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	rec := request(w.h, "PUT", "/api/me/favorites/101", "", w.reader)
	if rec.Code != http.StatusServiceUnavailable || !strings.Contains(rec.Body.String(), `"reason":"database_busy"`) || !strings.Contains(rec.Body.String(), `"code":"busy"`) {
		t.Fatalf("queued write = %d %s", rec.Code, rec.Body.String())
	}
}
