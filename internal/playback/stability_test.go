package playback

import (
	"context"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

func TestFailedPreparationReleasesWaitersAndCanRetry(t *testing.T) {
	var work flights[int]
	_, err := work.run(t.Context(), "media", func(context.Context) (int, error) { panic("bad input") })
	wantError(t, err, 500, "transcode_failed")
	value, err := work.run(t.Context(), "media", func(context.Context) (int, error) { return 42, nil })
	if err != nil || value != 42 || len(work.active) != 0 {
		t.Fatalf("retry=%d, %v, active=%d", value, err, len(work.active))
	}
}

func TestMissingSourceAndReadOnlyRecovery(t *testing.T) {
	world := newWorld(t)
	ctx := t.Context()
	viewer := world.reader()
	session := world.mustStart(viewer, 101)
	ready := func(itemID, versionID int64, want bool) {
		t.Helper()
		got, err := world.svc.LocalSourceReady(ctx, viewer.Viewer, itemID, versionID)
		if err != nil || got != want {
			t.Fatalf("readiness %d/%d = %v, %v", itemID, versionID, got, err)
		}
	}
	ready(101, 0, true)
	path := filepath.Join(world.media, "feature.mp4")
	if err := os.Rename(path, path+".away"); err != nil {
		t.Fatal(err)
	}
	ready(101, 1, false)
	if _, err := world.db.Write.ExecContext(ctx, "UPDATE media_files SET target_kind='local',target=? WHERE id=10", path); err != nil {
		t.Fatal(err)
	}
	ready(110, 0, false)
	wantError(t, world.beat(viewer, session.SessionID, 12, Report{PositionMs: 100000}), 404, "source_missing")
	wantError(t, world.svc.ServeFile(httptest.NewRecorder(), httptest.NewRequest("GET", "/", nil), viewer.Owner, session.SessionID), 404, "source_missing")
	status, err := world.svc.Status(viewer.Owner, session.SessionID)
	if err != nil || status["error"] != "source_missing" || world.row(2, 101).position != 100000 {
		t.Fatalf("interrupted playback: %v, %v, progress %+v", status, err, world.row(2, 101))
	}
	for _, pair := range [][2]int64{{101, 2}, {104, 4}, {109, 0}, {301, 0}} {
		_, err := world.svc.LocalSourceReady(ctx, viewer.Viewer, pair[0], pair[1])
		wantError(t, err, 404, "not_found")
	}
	if err := os.Rename(path+".away", path); err != nil {
		t.Fatal(err)
	}
	ready(101, 0, true)
	ready(110, 10, true)
	status, err = world.svc.Status(viewer.Owner, session.SessionID)
	if err != nil || status["error"] != "" {
		t.Fatalf("reconnected source: %v, %v", status, err)
	}
	var count int
	var title, reason string
	err = world.db.Read.QueryRowContext(ctx, `SELECT count(*),json_extract(params,'$.title'),json_extract(params,'$.reason') FROM activity WHERE type='playback.failed'`).Scan(&count, &title, &reason)
	if err != nil || count != 1 || title != "Feature" || reason != "source_missing" || len(world.hits) != 0 || len(world.svc.sessions) != 1 {
		t.Fatalf("readiness side effects or duplicate events: %d %s %s %v; upstream=%d sessions=%d", count, title, reason, err, len(world.hits), len(world.svc.sessions))
	}
}

func TestCloseFlushesPendingPosition(t *testing.T) {
	world := newWorld(t)
	viewer := world.reader()
	session := world.mustStart(viewer, 101)
	if err := world.beat(viewer, session.SessionID, 1, Report{PositionMs: 135000}); err != nil {
		t.Fatal(err)
	}
	if saved := world.row(2, 101); saved.found {
		t.Fatalf("position already flushed before shutdown: %+v", saved)
	}
	world.svc.Close()
	if saved := world.row(2, 101); saved.position != 135000 || len(world.svc.sessions) != 0 {
		t.Fatalf("shutdown lost position or kept session: %+v", saved)
	}
}
