package app

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// 搜索随扫描更新：新文件扫描进来后立刻能搜到，文件不在了之后立刻搜不到，不需要重启。
func TestSearchFollowsLibraryScans(t *testing.T) {
	env := newScanTestEnv(t)
	env.writeMedia(t, "Film (2020).mkv")
	session := env.completeSetup(t)

	found := func(q string) int {
		t.Helper()
		r := httptest.NewRequest("GET", "/api/search/suggest?q="+q, nil)
		r.AddCookie(session)
		w := httptest.NewRecorder()
		env.handler.ServeHTTP(w, r)
		var result struct {
			Total int `json:"total"`
		}
		if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &result) != nil {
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

	env.writeMedia(t, "Another (2021).mkv")
	if err := env.engine.Queue(env.ctx, 1, false); err != nil {
		t.Fatal(err)
	}
	wait("another", 1)

	if err := os.Remove(filepath.Join(env.mediaDir, "Film (2020).mkv")); err != nil {
		t.Fatal(err)
	}
	if err := env.engine.Queue(env.ctx, 1, false); err != nil {
		t.Fatal(err)
	}
	wait("film", 0)
	if found("another") != 1 {
		t.Fatal("the remaining item disappeared from search")
	}
}
