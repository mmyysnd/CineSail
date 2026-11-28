package scanner

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestQueueWriteFailureDoesNotPublishPendingWork(t *testing.T) {
	e, d, _, id := scanTest(t, "video")
	tx, err := d.Write.BeginTx(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	err = e.Queue(ctx, id, false)
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("queue should be cancelled while write pool occupied: %v", err)
	}
	e.mu.Lock()
	_, pending := e.pending[id]
	e.mu.Unlock()
	if pending {
		t.Fatal("failed queue published work before its state was saved")
	}
	if err = tx.Rollback(); err != nil {
		t.Fatal(err)
	}
	var state string
	if err = d.Read.QueryRow("SELECT scan_state FROM libraries WHERE id=?", id).Scan(&state); err != nil || state != "idle" {
		t.Fatalf("failed queue state=%s %v", state, err)
	}
}

func TestDirectoryTriggersCoalesceAndManualScanKeepsWholeLibrary(t *testing.T) {
	e, _, root, id := scanTest(t, "video")
	ctx := context.Background()
	a, b := filepath.Join(root, "A"), filepath.Join(root, "B")
	if err := e.queueDirectories(ctx, id, []string{a}); err != nil {
		t.Fatal(err)
	}
	if err := e.queueDirectories(ctx, id, []string{b}); err != nil {
		t.Fatal(err)
	}
	e.mu.Lock()
	both := e.dirty[id][a] && e.dirty[id][b]
	e.mu.Unlock()
	if !both {
		t.Fatal("directory events did not coalesce")
	}
	if err := e.Queue(ctx, id, false); err != nil {
		t.Fatal(err)
	}
	if err := e.queueDirectories(ctx, id, []string{a}); err != nil {
		t.Fatal(err)
	}
	e.mu.Lock()
	scoped := len(e.dirty[id]) > 0
	e.mu.Unlock()
	if scoped {
		t.Fatal("a later event narrowed an already requested whole-library scan")
	}
	if err := e.Queue(ctx, id, true); err != nil {
		t.Fatal(err)
	}
	if err := e.queueDirectories(ctx, id, []string{b}); err != nil {
		t.Fatal(err)
	}
	e.mu.Lock()
	full := e.pending[id]
	scoped = len(e.dirty[id]) > 0
	e.mu.Unlock()
	if !full || scoped {
		t.Fatal("directory event overwrote full rescan request")
	}
	if err := e.Cancel(ctx, id); err != nil {
		t.Fatal(err)
	}
	e.mu.Lock()
	left := len(e.dirty[id])
	e.mu.Unlock()
	if left != 0 {
		t.Fatal("cancel left scoped work behind")
	}
}

func TestCancelSuspendsWatchAndQueueUntilExplicitReconfiguration(t *testing.T) {
	e, d, root, id := scanTest(t, "video")
	ctx := context.Background()
	if _, err := d.Write.ExecContext(ctx, "UPDATE libraries SET watch=1 WHERE id=?", id); err != nil {
		t.Fatal(err)
	}
	if err := e.Start(ctx); err != nil {
		t.Fatal(err)
	}
	defer e.Close()
	e.workMu.Lock()
	if err := e.Queue(ctx, id, false); err != nil {
		e.workMu.Unlock()
		t.Fatal(err)
	}
	waitUntil(t, func() bool { e.mu.Lock(); defer e.mu.Unlock(); _, active := e.active[id]; return active })
	finished := make(chan error, 1)
	go func() { finished <- e.Cancel(ctx, id) }()
	waitUntil(t, func() bool { e.mu.Lock(); defer e.mu.Unlock(); return e.suspended[id] })
	e.workMu.Unlock()
	select {
	case err := <-finished:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("cancel did not finish")
	}
	if err := e.reconfigure(ctx, id, false); err != nil {
		t.Fatal(err)
	}
	if err := e.Queue(ctx, id, false); err != nil {
		t.Fatal(err)
	}
	e.mu.Lock()
	watched := len(e.watched)
	_, pending := e.pending[id]
	_, active := e.active[id]
	e.mu.Unlock()
	if watched != 0 || pending || active {
		t.Fatalf("cancelled library restarted: watched=%d pending=%v active=%v", watched, pending, active)
	}
	if err := e.Reconfigure(ctx, id); err != nil {
		t.Fatal(err)
	}
	e.mu.Lock()
	restored := e.watched[root][id]
	suspended := e.suspended[id]
	e.mu.Unlock()
	if !restored || suspended {
		t.Fatal("explicit configuration failed to restore library watcher")
	}
	if err := e.Queue(ctx, id, false); err != nil {
		t.Fatal(err)
	}
	waitUntil(t, func() bool {
		e.mu.Lock()
		defer e.mu.Unlock()
		_, p := e.pending[id]
		_, a := e.active[id]
		return !p && !a
	})
	var state string
	if err := d.Read.QueryRow("SELECT scan_state FROM libraries WHERE id=?", id).Scan(&state); err != nil || state != "idle" {
		t.Fatalf("completed scan state=%s %v", state, err)
	}
}

func waitUntil(t *testing.T, condition func() bool) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if condition() {
			return
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatal("condition did not complete")
}

func TestWatchDirectoryTraversalRespectsBoundariesWithoutReadingMedia(t *testing.T) {
	root := t.TempDir()
	kept := filepath.Join(root, "Season 1")
	hidden := filepath.Join(root, ".hidden")
	extras := filepath.Join(root, "extras")
	ignored := filepath.Join(root, "Ignored")
	protected := filepath.Join(root, "Data")
	for _, dir := range []string{kept, hidden, extras, ignored, protected} {
		if err := os.MkdirAll(dir, 0700); err != nil {
			t.Fatal(err)
		}
	}
	put(t, filepath.Join(kept, "Episode.strm"), "this is deliberately an invalid stream pointer")
	put(t, filepath.Join(ignored, ".nomedia"), "")
	dirs, err := watchDirectories(context.Background(), root, []string{protected})
	if err != nil {
		t.Fatal(err)
	}
	if len(dirs) != 2 || dirs[0] != root || dirs[1] != kept {
		t.Fatalf("watched directories=%v", dirs)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err = watchDirectories(ctx, root, nil); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled traversal=%v", err)
	}
}

func TestScanAndWatchRespectAliasedProtectedRoot(t *testing.T) {
	root := t.TempDir()
	protected := filepath.Join(root, "Generated")
	if err := os.Mkdir(protected, 0700); err != nil {
		t.Fatal(err)
	}
	alias := filepath.Join(t.TempDir(), "storage")
	if err := os.Symlink(root, alias); err != nil {
		t.Skipf("directory links unavailable: %v", err)
	}
	t.Chdir(filepath.Dir(alias))
	put(t, filepath.Join(protected, "preview.mp4"), "generated preview")
	excluded := []string{filepath.Join("storage", "Generated")}
	dirs, err := watchDirectories(t.Context(), root, excluded)
	if err != nil || len(dirs) != 1 || dirs[0] != root {
		t.Fatalf("unexpected watch list %v: %v", dirs, err)
	}
	result := walkInventory(t.Context(), root, nil, false, excluded)
	if len(result.Files) != 0 || len(result.Warnings) != 1 || result.Warnings[0].Code != "generated_directory" {
		t.Fatalf("unexpected scan result: %+v", result)
	}
}
