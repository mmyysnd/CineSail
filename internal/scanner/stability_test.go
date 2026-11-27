package scanner

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/mmyysnd/CineSail/internal/media"
	"github.com/mmyysnd/CineSail/internal/sysinfo"
)

func TestDataPressurePausesAndResumesScans(t *testing.T) {
	engine, database, root, id := scanTest(t, "video")
	var available atomic.Uint64
	available.Store(sysinfo.MinDataFree - 1)
	engine.free = func(string) (uint64, error) { return available.Load(), nil }
	engine.spaceRetry = 10 * time.Millisecond
	put(t, filepath.Join(root, "First.mp4"), "movie one")
	put(t, filepath.Join(root, "Second.mp4"), "movie two")
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	finished := make(chan error, 1)
	go func() { _, err := engine.Scan(ctx, id, false); finished <- err }()
	waitUntil(t, func() bool { return engine.Status(id).(Progress).Phase == "disk_low" })
	count := func(query string) int {
		t.Helper()
		var value int
		if err := database.Read.QueryRowContext(ctx, query).Scan(&value); err != nil {
			t.Fatal(err)
		}
		return value
	}
	if _, err := database.Write.ExecContext(ctx, "UPDATE libraries SET position=1 WHERE id=?", id); err != nil || count("SELECT count(*) FROM items") != 0 {
		t.Fatalf("paused scan held write connection or imported media: %v", err)
	}
	available.Store(sysinfo.MinDataFree)
	select {
	case err := <-finished:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("scan did not resume after space recovered")
	}
	if count(`SELECT count(*) FROM activity WHERE type='disk.low' AND level='error'`) != 1 || count(`SELECT count(*) FROM activity WHERE type='item.added' AND json_extract(params,'$.count')=2 AND json_extract(params,'$.title') IS NULL`) != 1 {
		t.Fatal("disk pressure or grouped additions not recorded exactly once")
	}
	put(t, filepath.Join(root, "Third.mp4"), "movie three")
	for range 2 {
		if _, err := engine.Scan(ctx, id, false); err != nil {
			t.Fatal(err)
		}
	}
	if count(`SELECT count(*) FROM activity WHERE type='item.added' AND json_extract(params,'$.count')=1 AND json_extract(params,'$.title')='Third'`) != 1 {
		t.Fatal("single addition missing title or unchanged scan recorded additions")
	}
}

func TestPausedScanStopsAndWatchWarningRecovers(t *testing.T) {
	engine, database, root, id := scanTest(t, "video")
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	if _, err := database.Write.ExecContext(ctx, "UPDATE libraries SET watch=1 WHERE id=?", id); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if err := engine.Reconfigure(ctx, id); err != nil || !engine.Status(id).(Progress).WatchUnavailable {
			t.Fatalf("nonfunctional watcher not reported: %v", err)
		}
	}
	var warnings int
	if err := database.Read.QueryRowContext(ctx, "SELECT count(*) FROM activity WHERE type='scan.watch_unavailable'").Scan(&warnings); err != nil || warnings != 1 {
		t.Fatalf("watch warnings=%d, %v", warnings, err)
	}
	put(t, filepath.Join(root, "Still available.mp4"), "video")
	if report, err := engine.Scan(ctx, id, false); err != nil || report.Added != 1 || !engine.Status(id).(Progress).WatchUnavailable {
		t.Fatalf("manual fallback: %+v %v", report, err)
	}
	engine.spaceNext = time.Time{}
	engine.free = func(string) (uint64, error) { return 0, nil }
	if err := engine.Start(ctx); err != nil {
		t.Fatal(err)
	}
	defer engine.Close()
	if engine.Status(id).(Progress).WatchUnavailable {
		t.Fatal("reinstalled watches still show a warning")
	}
	if err := engine.Queue(ctx, id, false); err != nil {
		t.Fatal(err)
	}
	waitUntil(t, func() bool { return engine.Status(id).(Progress).Phase == "disk_low" })
	if err := engine.Cancel(ctx, id); err != nil {
		t.Fatal(err)
	}
	engine.Forget(id)
	engine.mu.Lock()
	defer engine.mu.Unlock()
	if len(engine.suspended) > 0 || len(engine.progress) > 0 || len(engine.active) > 0 || len(engine.watched) > 0 {
		t.Fatal("removed category kept scanner state")
	}
}

func TestMissingToolsAndUnfinishedProbeRecovery(t *testing.T) {
	engine, database, root, id := scanTest(t, "video")
	put(t, filepath.Join(root, "Unprobed.mp4"), "not a video")
	engine.options.DisableMedia = false
	available := engine.prober
	engine.prober = &media.Prober{FFprobe: "not-a-command"}
	if _, err := engine.Scan(t.Context(), id, false); err != nil {
		t.Fatal(err)
	}
	var pending bool
	if err := database.Read.QueryRow("SELECT probed_at IS NULL FROM media_files").Scan(&pending); err != nil || !pending {
		t.Fatalf("scan without FFmpeg ran a probe: %v, pending=%v", err, pending)
	}
	if !available.Available() || available.FFmpeg == "" {
		t.Skip("ffmpeg not installed")
	}
	engine.prober = available
	if _, err := engine.Scan(t.Context(), id, false); err != nil {
		t.Fatal(err)
	}
	var code string
	if err := database.Read.QueryRow("SELECT probe_error FROM media_files").Scan(&code); err != nil || code != "probe_failed" {
		t.Fatalf("incremental scan failed to finish pending probe: %s, %v", code, err)
	}
}

func TestUnexpectedProbeFailureDoesNotStopNextScan(t *testing.T) {
	engine, database, root, id := scanTest(t, "video")
	put(t, filepath.Join(root, "Retry.mp4"), "video")
	engine.options.DisableMedia = false
	engine.prober = &media.Prober{FFmpeg: "unused", FFprobe: "unused"}
	engine.options.ProbeBudget = &media.WorkBudget{VideoActive: func() bool { panic("broken probe") }}
	if err := engine.Start(t.Context()); err != nil {
		t.Fatal(err)
	}
	defer engine.Close()
	run := func(event string) {
		t.Helper()
		if err := engine.Queue(t.Context(), id, false); err != nil {
			t.Fatal(err)
		}
		waitUntil(t, func() bool {
			var count int
			_ = database.Read.QueryRow("SELECT count(*) FROM activity WHERE type=?", event).Scan(&count)
			engine.mu.Lock()
			defer engine.mu.Unlock()
			return count == 1 && len(engine.active) == 0
		})
	}
	run("scan.failed")
	engine.options.ProbeBudget = nil
	run("scan.done")
}

func TestUnavailableMountWithLocalSTRMPreservesMedia(t *testing.T) {
	engine, database, root, id := scanTest(t, "movie")
	target := filepath.Join(root, "source.bin")
	put(t, target, "local video")
	put(t, filepath.Join(root, "Linked.strm"), target)
	if _, err := engine.Scan(t.Context(), id, false); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(root, root+".disconnected"); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Rename(root+".disconnected", root) })
	if _, err := engine.Scan(t.Context(), id, false); err != nil {
		t.Fatal(err)
	}
	var visible bool
	if err := database.Read.QueryRow(`SELECT f.missing_since IS NULL AND i.missing_since IS NULL FROM media_files f JOIN items i ON f.item_id=i.id`).Scan(&visible); err != nil || !visible {
		t.Fatalf("disconnected mount hid its local link: %v, %v", visible, err)
	}
	if _, err := os.Stat(root); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("scanner wrote to missing mount")
	}
}
