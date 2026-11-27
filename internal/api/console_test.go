package api

import (
	"context"
	"encoding/json"
	"net/http"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/mmyysnd/CineSail/internal/library"
	"github.com/mmyysnd/CineSail/internal/sysinfo"
	"github.com/mmyysnd/CineSail/internal/tasks"
	"github.com/mmyysnd/CineSail/internal/transcode"
)

type overviewBody struct {
	Version   string               `json:"version"`
	StartedAt int64                `json:"startedAt"`
	Stats     library.Totals       `json:"stats"`
	Libraries []library.Library    `json:"libraries"`
	Tasks     []tasks.State        `json:"tasks"`
	Activity  []activityBody       `json:"activity"`
	Recent    []library.RecentItem `json:"recent"`
}

type activityBody struct {
	ID     int64          `json:"id"`
	At     int64          `json:"at"`
	Level  string         `json:"level"`
	Type   string         `json:"type"`
	Params map[string]any `json:"params"`
}

type liveBody struct {
	Sessions []struct {
		ID         string `json:"id"`
		ItemID     int64  `json:"itemId"`
		Title      string `json:"title"`
		Mode       string `json:"mode"`
		PositionMs int64  `json:"positionMs"`
		User       *struct {
			Username string `json:"username"`
		} `json:"user"`
	} `json:"sessions"`
	System    sysinfo.Status      `json:"system"`
	Transcode transcode.Stats     `json:"transcode"`
	Scans     []library.ScanState `json:"scans"`
	Tasks     []tasks.State       `json:"tasks"`
}

// 后台的每个接口：没登录的人 401，普通用户 403，而且拿不到任何内容。
func TestConsoleRoutesAreAdminOnly(t *testing.T) {
	w := playFixture(t)
	w.s.Tasks = tasks.New(tasks.Options{Database: w.s.Database, Settings: w.s.Settings, Activity: w.s.Activity, CacheDir: t.TempDir()})
	t.Cleanup(w.s.Tasks.Close)
	info := w.start(t, `{"itemId":101,"versionId":1002,`+playCaps+`}`, w.reader)
	routes := []struct{ method, path string }{
		{"GET", "/api/console/overview"},
		{"GET", "/api/console/overview/live"},
		{"GET", "/api/console/activity"},
		{"DELETE", "/api/console/playback/" + info.SessionID},
		{"POST", "/api/console/tasks/session_cleanup/run"},
	}
	for _, route := range routes {
		if rec := request(w.h, route.method, route.path, ""); rec.Code != 401 {
			t.Errorf("anonymous %s %s = %d", route.method, route.path, rec.Code)
		}
		rec := request(w.h, route.method, route.path, "", w.reader)
		if rec.Code != 403 || strings.Contains(rec.Body.String(), "Alpha") || strings.Contains(rec.Body.String(), mediaMarker) {
			t.Errorf("ordinary user %s %s = %d %s", route.method, route.path, rec.Code, rec.Body.String())
		}
	}
	// 被拒绝的请求什么都没做：会话还在，任务没有执行，采样也没有开始。
	if len(w.s.Playback.Sessions()) != 1 {
		t.Error("an ordinary user ended someone's playback")
	}
	for _, state := range w.s.Tasks.States() {
		if state.Running || state.LastStartedAt != 0 {
			t.Errorf("an ordinary user ran %s", state.Name)
		}
	}
	if w.s.System.Running() {
		t.Error("an ordinary user started system sampling")
	}
}

func TestConsoleOverview(t *testing.T) {
	w := playFixture(t)
	ctx := context.Background()
	for _, params := range []map[string]any{{"libraryId": 1, "added": 2, "updated": 0, "removed": 0}, {"libraryId": 99, "added": 1, "updated": 0, "removed": 0}} {
		if err := w.s.Activity.Record(ctx, "info", "scan.done", params, 0); err != nil {
			t.Fatal(err)
		}
	}
	before := time.Now().Unix()
	body := fetch[overviewBody](t, w.h, "/api/console/overview", w.admin)
	if body.Version != "test" || body.StartedAt == 0 || body.StartedAt > before {
		t.Errorf("version %q started %d", body.Version, body.StartedAt)
	}
	// 片库统计：失效的条目（Gone）不算；两个账户都刚登录过。
	if want := (library.Totals{Movies: 6, Series: 1, Episodes: 3, Videos: 1, Users: 2, Online: 2}); body.Stats != want {
		t.Errorf("stats = %+v, want %+v", body.Stats, want)
	}
	if len(body.Libraries) != 4 || body.Libraries[0].Name != "电影" || body.Libraries[0].ItemCount != 5 {
		t.Errorf("libraries = %+v", body.Libraries)
	}
	if body.Tasks == nil || len(body.Tasks) != 0 {
		t.Errorf("tasks without a scheduler = %+v", body.Tasks)
	}
	// 最近入库：从新到旧，分集与失效条目不出现；有海报用海报，没有海报用缩略图。
	ids := []int64{}
	posters := map[int64]string{}
	for _, item := range body.Recent {
		ids = append(ids, item.ID)
		posters[item.ID] = item.Poster
	}
	if !sameIDs(ids, 301, 401, 201, 105, 104, 103, 102, 101) {
		t.Errorf("recent = %v", ids)
	}
	if posters[101] != "/api/images/items/101/poster?v=3" || posters[401] != "/api/images/items/401/thumb?v=2" || posters[102] != "" || body.Recent[0].LibraryName != "私藏" {
		t.Errorf("recent art = %v first = %+v", posters, body.Recent[0])
	}
	// 最近活动：从新到旧；分类还在的带上名称，已经不在的没有名称。
	if len(body.Activity) < 2 || body.Activity[0].Type != "scan.done" || body.Activity[1].Type != "scan.done" {
		t.Fatalf("activity = %+v", body.Activity)
	}
	if _, named := body.Activity[0].Params["libraryName"]; named {
		t.Errorf("a removed library got a name: %+v", body.Activity[0].Params)
	}
	if body.Activity[1].Params["libraryName"] != "电影" || body.Activity[1].Params["added"] != float64(2) {
		t.Errorf("activity params = %+v", body.Activity[1].Params)
	}
	if body.Activity[0].ID <= body.Activity[1].ID || body.Activity[0].At < before-5 {
		t.Errorf("activity order = %+v", body.Activity[:2])
	}

	// 活动日志分页。
	page := fetch[struct {
		Items []activityBody `json:"items"`
		Total int            `json:"total"`
	}](t, w.h, "/api/console/activity?offset=1&limit=1", w.admin)
	if len(page.Items) != 1 || page.Items[0].ID != body.Activity[1].ID || page.Total < 2 {
		t.Errorf("activity page = %+v", page)
	}
	if rec := request(w.h, "GET", "/api/console/activity?limit=0", "", w.admin); rec.Code != 400 {
		t.Errorf("bad paging = %d", rec.Code)
	}
}

func TestConsoleLiveSessionsAndTermination(t *testing.T) {
	w := playFixture(t)
	t.Cleanup(w.s.System.Close)
	if w.s.System.Running() {
		t.Fatal("sampling before anyone opened the overview")
	}
	info := w.start(t, `{"itemId":101,"versionId":1002,`+playCaps+`}`, w.reader)
	if rec := request(w.h, "POST", "/api/playback/"+info.SessionID+"/progress", `{"positionMs":61000,"paused":false}`, w.reader); rec.Code != 204 {
		t.Fatalf("progress = %d %s", rec.Code, rec.Body.String())
	}

	rec := request(w.h, "GET", "/api/console/overview/live", "", w.admin)
	if rec.Code != 200 {
		t.Fatalf("live = %d %s", rec.Code, rec.Body.String())
	}
	// 管理员看得到谁在看什么，但看不到文件路径。
	if raw := rec.Body.String(); strings.Contains(raw, ".mp4") || strings.Contains(raw, mediaMarker) || strings.Contains(raw, filepath.ToSlash(w.dir)) {
		t.Fatalf("live response leaks a path: %s", raw)
	}
	var live liveBody
	if err := json.Unmarshal(rec.Body.Bytes(), &live); err != nil {
		t.Fatal(err)
	}
	if len(live.Sessions) != 1 {
		t.Fatalf("sessions = %+v", live.Sessions)
	}
	session := live.Sessions[0]
	if session.ID != info.SessionID || session.ItemID != 101 || session.Title != "Alpha" || session.Mode != "direct" || session.PositionMs != 61000 || session.User == nil || session.User.Username != "reader" {
		t.Errorf("session = %+v", session)
	}
	if !w.s.System.Running() || len(live.System.Samples) == 0 {
		t.Errorf("sampling did not start: %+v", live.System)
	}
	if live.Transcode.Hardware != "software" || len(live.Scans) != 4 || live.Scans[0].LibraryID != 1 || live.Scans[0].State != "idle" || live.Tasks == nil {
		t.Errorf("live = %+v", live)
	}

	// 终止：所有者的播放器得到明确的答复，别人照旧只知道"不存在"。
	path := "/api/console/playback/" + info.SessionID
	if rec = request(w.h, "DELETE", path, "", w.admin); rec.Code != 204 {
		t.Fatalf("terminate = %d %s", rec.Code, rec.Body.String())
	}
	if rec = request(w.h, "POST", "/api/playback/"+info.SessionID+"/progress", `{"positionMs":62000,"paused":false}`, w.reader); rec.Code != http.StatusGone || !strings.Contains(rec.Body.String(), "session_terminated") {
		t.Errorf("owner heartbeat after termination = %d %s", rec.Code, rec.Body.String())
	}
	if rec = request(w.h, "GET", info.Stream.URL, "", w.reader); rec.Code != http.StatusGone {
		t.Errorf("owner stream after termination = %d", rec.Code)
	}
	if rec = request(w.h, "POST", "/api/playback/"+info.SessionID+"/progress", `{"positionMs":1,"paused":false}`, w.admin); rec.Code != 404 {
		t.Errorf("someone else's heartbeat after termination = %d", rec.Code)
	}
	if rec = request(w.h, "DELETE", path, "", w.admin); rec.Code != 404 {
		t.Errorf("terminate twice = %d", rec.Code)
	}
	if rec = request(w.h, "DELETE", "/api/console/playback/"+strings.Repeat("0", 32), "", w.admin); rec.Code != 404 {
		t.Errorf("terminate unknown = %d", rec.Code)
	}
	if after := fetch[liveBody](t, w.h, "/api/console/overview/live", w.admin); len(after.Sessions) != 0 {
		t.Errorf("sessions after termination = %+v", after.Sessions)
	}
	// 终止时保存了进度；之后可以重新开始播放。
	if d := fetch[library.Detail](t, w.h, "/api/items/101", w.reader); d.Resume == nil || d.Resume.PositionMs != 61000 {
		t.Errorf("resume after termination = %+v", d.Resume)
	}
	if again := w.start(t, `{"itemId":101,"versionId":1002,`+playCaps+`}`, w.reader); again.SessionID == info.SessionID {
		t.Error("a new playback reused the terminated session")
	}
}

func TestConsoleRunsMaintenanceTasks(t *testing.T) {
	w := playFixture(t)
	if rec := request(w.h, "POST", "/api/console/tasks/session_cleanup/run", "", w.admin); rec.Code != 404 {
		t.Fatalf("without a scheduler = %d", rec.Code)
	}
	w.s.Tasks = tasks.New(tasks.Options{Database: w.s.Database, Settings: w.s.Settings, Activity: w.s.Activity, CacheDir: t.TempDir(), Playback: w.s.Playback, Catalog: w.s.catalog})
	t.Cleanup(w.s.Tasks.Close)
	if rec := request(w.h, "POST", "/api/console/tasks/no_such_task/run", "", w.admin); rec.Code != 404 {
		t.Errorf("unknown task = %d", rec.Code)
	}
	for _, name := range []string{tasks.CacheCleanup, tasks.DBBackup, tasks.SessionCleanup, tasks.MediaCheck, tasks.DBOptimize} {
		rec := request(w.h, "POST", "/api/console/tasks/"+name+"/run", "", w.admin)
		if rec.Code != 200 {
			t.Fatalf("run %s = %d %s", name, rec.Code, rec.Body.String())
		}
		var state tasks.State
		if err := json.Unmarshal(rec.Body.Bytes(), &state); err != nil || state.Name != name || !state.Running {
			t.Fatalf("run %s answered %s", name, rec.Body.String())
		}
		// 结果出现在概览里。
		deadline := time.Now().Add(20 * time.Second)
		for {
			var found tasks.State
			for _, candidate := range fetch[overviewBody](t, w.h, "/api/console/overview", w.admin).Tasks {
				if candidate.Name == name {
					found = candidate
				}
			}
			if !found.Running && found.LastFinishedAt > 0 {
				if found.LastStatus != "ok" || found.LastDetail == nil {
					t.Errorf("%s finished as %+v", name, found)
				}
				break
			}
			if time.Now().After(deadline) {
				t.Fatalf("%s never finished: %+v", name, found)
			}
			time.Sleep(20 * time.Millisecond)
		}
	}
	if overview := fetch[overviewBody](t, w.h, "/api/console/overview", w.admin); len(overview.Tasks) != 5 || overview.Tasks[1].Keep < 1 {
		t.Errorf("tasks = %+v", overview.Tasks)
	}
}
