package scanner

import (
	"bytes"
	"context"
	"database/sql"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/mmyysnd/CineSail/internal/media"
)

func TestNFOSizeBoundary(t *testing.T) {
	root := t.TempDir()
	data := append([]byte("<movie><title>Film</title></movie>"), bytes.Repeat([]byte(" "), maxNFOBytes)...)
	for _, size := range []int{maxNFOBytes, maxNFOBytes + 1} {
		path := filepath.Join(root, "movie.nfo")
		if err := os.WriteFile(path, data[:size], 0600); err != nil {
			t.Fatal(err)
		}
		files, warnings, err := Inventory(context.Background(), root)
		if err != nil || len(files) != 1 {
			t.Fatalf("inventory: files=%d err=%v", len(files), err)
		}
		metadata, err := ParseNFO(data[:size])
		if size == maxNFOBytes && (err != nil || metadata.Title != "Film" || len(warnings) != 0 || len(files[0].Data) != size) {
			t.Fatal("valid 2 MiB NFO rejected")
		}
		if size > maxNFOBytes && (err == nil || len(warnings) != 1 || warnings[0].Code != "sidecar_too_large" || len(files[0].Data) != 0) {
			t.Fatal("oversized NFO retained or parsed")
		}
	}
}

func TestScopedInventoryUsesUnchangedSubtreeCacheAndAllowsLocalRemoval(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	a, b := filepath.Join(root, "A"), filepath.Join(root, "B")
	put(t, filepath.Join(a, "A.mkv"), "videoA")
	put(t, filepath.Join(b, "B.mkv"), "videoB")
	nfo := filepath.Join(b, "movie.nfo")
	put(t, nfo, "<movie><title>Old</title></movie>")
	initial := walkInventory(ctx, root, nil, false, nil)
	put(t, nfo, "<movie><title>New</title></movie>")
	put(t, filepath.Join(a, "new.mkv"), "new-video")
	scoped := scopedInventory(ctx, root, initial.Entries, false, nil, []string{a})
	if string(scoped.Entries[nfo].Data) != "<movie><title>Old</title></movie>" {
		t.Fatal("local scan reread an unrelated subtree")
	}
	if _, ok := scoped.Entries[filepath.Join(a, "new.mkv")]; !ok {
		t.Fatal("local scan missed new media")
	}
	if err := os.RemoveAll(a); err != nil {
		t.Fatal(err)
	}
	removed := scopedInventory(ctx, root, scoped.Entries, false, nil, []string{a})
	if removed.Unavailable {
		t.Fatal("removed child directory mistaken for root outage")
	}
	if _, ok := removed.Entries[filepath.Join(a, "A.mkv")]; ok {
		t.Fatal("removed child directory retained files")
	}
	full := scopedInventory(ctx, root, removed.Entries, true, nil, []string{a})
	if string(full.Entries[nfo].Data) != "<movie><title>New</title></movie>" {
		t.Fatal("full scan did not bypass subtree cache")
	}
}
func TestChangedSTRMLocalTargetInvalidatesProbeAndRestoresIdentity(t *testing.T) {
	e, d, root, id := scanTest(t, "video")
	ctx := context.Background()
	target := filepath.Join(t.TempDir(), "source.mp4")
	put(t, target, "original target")
	strm := filepath.Join(root, "Film.strm")
	put(t, strm, target)
	if _, err := e.Scan(ctx, id, false); err != nil {
		t.Fatal(err)
	}
	var fileID, itemID int64
	if err := d.Read.QueryRow("SELECT id,item_id FROM media_files").Scan(&fileID, &itemID); err != nil {
		t.Fatal(err)
	}
	_, err := d.Write.Exec("UPDATE media_files SET width=1920,duration_ms=50000,video_codec='h264',probed_at=1 WHERE id=?", fileID)
	if err != nil {
		t.Fatal(err)
	}
	put(t, target, "changed target contents")
	if _, err = e.Scan(ctx, id, false); err != nil {
		t.Fatal(err)
	}
	var width sql.NullInt64
	if err = d.Read.QueryRow("SELECT width FROM media_files WHERE id=?", fileID).Scan(&width); err != nil || width.Valid {
		t.Fatal("changed local target retained old technical information", width, err)
	}
	if err = os.Remove(target); err != nil {
		t.Fatal(err)
	}
	if _, err = e.Scan(ctx, id, false); err != nil {
		t.Fatal(err)
	}
	var missing sql.NullInt64
	if err = d.Read.QueryRow("SELECT missing_since FROM items WHERE id=?", itemID).Scan(&missing); err != nil || !missing.Valid {
		t.Fatal("missing target remained visible", err)
	}
	put(t, target, "restored target")
	if _, err = e.Scan(ctx, id, false); err != nil {
		t.Fatal(err)
	}
	var probeError sql.NullString
	if err = d.Read.QueryRow("SELECT probe_error FROM media_files WHERE id=?", fileID).Scan(&probeError); err != nil || probeError.Valid {
		t.Fatal("restored target retained unavailable error", err)
	}
	if err = d.Read.QueryRow("SELECT missing_since FROM items WHERE id=?", itemID).Scan(&missing); err != nil || missing.Valid {
		t.Fatal("restored target remained hidden", err)
	}
}
func TestDailyScanUsesLocalCalendarAndNextDay(t *testing.T) {
	zone := time.FixedZone("CST", 8*60*60)
	for _, tc := range []struct{ hour, minute, day int }{{2, 59, 25}, {3, 0, 26}, {23, 59, 26}} {
		now := time.Date(2026, 11, 25, tc.hour, tc.minute, 0, 0, zone)
		next := nextDaily(now, "03:00")
		if next.Day() != tc.day || next.Hour() != 3 || next.Minute() != 0 || next.Location() != zone {
			t.Fatalf("next scan for %s: %s", now, next)
		}
	}
}

func TestProbeQueueFromDBStateHandlesSTRMAndProtectedRoots(t *testing.T) {
	e, d, root, id := scanTest(t, "video")
	ctx := context.Background()
	target := filepath.Join(t.TempDir(), "source.mp4")
	put(t, target, "local target")
	strmPath := filepath.Join(root, "Film.strm")
	put(t, strmPath, target)
	put(t, filepath.Join(root, "Missing.strm"), filepath.Join(t.TempDir(), "gone.mp4"))
	put(t, filepath.Join(root, "Remote.strm"), "https://example.invalid/video.mp4\n")
	offlineDir := filepath.Join(root, "Offline")
	put(t, filepath.Join(offlineDir, "KeepUnprobed.mp4"), "offline media")
	if _, err := e.Scan(ctx, id, false); err != nil {
		t.Fatal(err)
	}
	e.options.DisableMedia = false
	e.prober = &media.Prober{FFmpeg: "unused", FFprobe: "not-a-real-ffprobe"}
	report := Report{}
	if err := e.probeFiles(ctx, id, nil, []string{offlineDir}, &report); err != nil {
		t.Fatal(err)
	}
	progress := e.Status(id).(Progress)
	if progress.Phase != "probe" || progress.Completed != 1 || progress.Total != 1 {
		t.Fatalf("probe progress = %+v, want completed=1 total=1", progress)
	}
	var offlineUnprobed bool
	if err := d.Read.QueryRow("SELECT probed_at IS NULL FROM media_files WHERE path LIKE '%KeepUnprobed.mp4'").Scan(&offlineUnprobed); err != nil || !offlineUnprobed {
		t.Fatalf("protected offline file was probed: %v %v", offlineUnprobed, err)
	}

	// Deleting a local .strm file while its target still exists must keep it marked missing, never resurrect it.
	if err := os.Remove(strmPath); err != nil {
		t.Fatal(err)
	}
	if _, err := e.Scan(ctx, id, false); err != nil {
		t.Fatal(err)
	}
	var missing bool
	if err := d.Read.QueryRow("SELECT missing_since IS NOT NULL FROM media_files WHERE path=?", strmPath).Scan(&missing); err != nil || !missing {
		t.Fatalf("deleted local STRM was resurrected: missing=%v err=%v", missing, err)
	}
}

func TestOfflineLocalSTRMPreservesMissingSinceAcrossScansAndRecovers(t *testing.T) {
	e, d, root, id := scanTest(t, "movie")
	ctx := context.Background()
	dir := filepath.Join(root, "Film (2020)")
	targetDir := t.TempDir()
	target := filepath.Join(targetDir, "Film (2020).mp4")
	put(t, target, "local target video")
	strm := filepath.Join(dir, "Film (2020).strm")
	put(t, strm, target)
	nfo := filepath.Join(dir, "movie.nfo")
	put(t, nfo, "<movie><title>Film</title></movie>")
	if _, err := e.Scan(ctx, id, false); err != nil {
		t.Fatal(err)
	}
	var itemID, fileID int64
	if err := d.Read.QueryRow("SELECT item_id,id FROM media_files WHERE path=?", strm).Scan(&itemID, &fileID); err != nil {
		t.Fatal(err)
	}

	// Target disk goes offline while the .strm file stays in the library.
	if err := os.Remove(target); err != nil {
		t.Fatal(err)
	}
	if _, err := e.Scan(ctx, id, false); err != nil {
		t.Fatal(err)
	}
	var fileMissing, itemMissing sql.NullInt64
	if err := d.Read.QueryRow("SELECT f.missing_since,i.missing_since FROM media_files f JOIN items i ON i.id=f.item_id WHERE f.id=?", fileID).Scan(&fileMissing, &itemMissing); err != nil || !fileMissing.Valid || !itemMissing.Valid {
		t.Fatalf("offline target not marked missing: file=%v item=%v err=%v", fileMissing, itemMissing, err)
	}

	// Backdate missing_since past 30 days ago to verify repeated scans never refresh the countdown.
	firstMissing := time.Now().Add(-31 * 24 * time.Hour).UTC().Unix()
	if _, err := d.Write.Exec("UPDATE media_files SET missing_since=? WHERE id=?", firstMissing, fileID); err != nil {
		t.Fatal(err)
	}
	if _, err := d.Write.Exec("UPDATE items SET missing_since=? WHERE id=?", firstMissing, itemID); err != nil {
		t.Fatal(err)
	}

	// 1. Repeated incremental scan while target is still offline.
	report, err := e.Scan(ctx, id, false)
	if err != nil {
		t.Fatal(err)
	}
	hasUnavailable := false
	for _, w := range report.Warnings {
		if w.Code == "local_target_unavailable" && w.Path == strm {
			hasUnavailable = true
		}
	}
	if !hasUnavailable {
		t.Fatalf("expected local_target_unavailable warning, got %+v", report.Warnings)
	}
	assertPreserved := func(step string) {
		t.Helper()
		var fm, im sql.NullInt64
		var probeErr sql.NullString
		if err := d.Read.QueryRow("SELECT f.missing_since,i.missing_since,f.probe_error FROM media_files f JOIN items i ON i.id=f.item_id WHERE f.id=?", fileID).Scan(&fm, &im, &probeErr); err != nil {
			t.Fatalf("%s: %v", step, err)
		}
		if !fm.Valid || fm.Int64 != firstMissing || !im.Valid || im.Int64 != firstMissing {
			t.Fatalf("%s reset missing_since: file=%v item=%v want=%d", step, fm, im, firstMissing)
		}
		if !probeErr.Valid || probeErr.String != "file_unavailable" {
			t.Fatalf("%s lost probe_error: %v", step, probeErr)
		}
	}
	assertPreserved("incremental scan")

	// 2. Sidecar metadata change (signature change) while target is still offline:
	// preserve both missing_since and previously saved plugin metadata.
	if _, err := d.Write.Exec(`UPDATE items SET overview='Plugin overview',plugin_meta='{"by":"demo","meta":{"overview":"Plugin overview"}}' WHERE id=?`, itemID); err != nil {
		t.Fatal(err)
	}
	put(t, nfo, "<movie><title>Film Updated</title></movie>")
	if _, err := e.Scan(ctx, id, false); err != nil {
		t.Fatal(err)
	}
	assertPreserved("metadata update scan")
	var overview sql.NullString
	if err := d.Read.QueryRow("SELECT overview FROM items WHERE id=?", itemID).Scan(&overview); err != nil || !overview.Valid || overview.String != "Plugin overview" {
		t.Fatalf("offline metadata update lost plugin overview: %v %v", overview, err)
	}

	// 3. Full rescan while target is still offline.
	if _, err := e.Scan(ctx, id, true); err != nil {
		t.Fatal(err)
	}
	assertPreserved("full rescan")

	// 4. Target comes back online within the grace window: both file and item restore with same IDs.
	put(t, target, "restored local target video")
	if _, err := e.Scan(ctx, id, false); err != nil {
		t.Fatal(err)
	}
	var restoredFile, restoredItem int64
	var probeErr sql.NullString
	if err := d.Read.QueryRow("SELECT f.id,i.id,f.probe_error FROM media_files f JOIN items i ON i.id=f.item_id WHERE f.path=? AND f.missing_since IS NULL AND i.missing_since IS NULL", strm).Scan(&restoredFile, &restoredItem, &probeErr); err != nil {
		t.Fatalf("recovered local target did not restore item/file: %v", err)
	}
	if restoredFile != fileID || restoredItem != itemID || probeErr.Valid {
		t.Fatalf("restored identity/error mismatch: file=%d/%d item=%d/%d probeErr=%v", restoredFile, fileID, restoredItem, itemID, probeErr)
	}
}

func TestOfflineLocalSTRMEdgeCases(t *testing.T) {
	e, d, root, id := scanTest(t, "movie")
	ctx := context.Background()
	dir := filepath.Join(root, "Dual (2020)")
	targetDir := t.TempDir()
	target1080 := filepath.Join(targetDir, "Dual-1080p.mp4")
	target4K := filepath.Join(targetDir, "Dual-4K.mp4")
	put(t, target1080, "1080p video")
	put(t, target4K, "4k video")
	strm1080 := filepath.Join(dir, "Dual (2020) - 1080p.strm")
	strm4K := filepath.Join(dir, "Dual (2020) - 4K.strm")
	put(t, strm1080, target1080)
	put(t, strm4K, target4K)

	// Separate single-version movie to test deleting .strm while target is offline,
	// and another to test editing an offline local .strm into a remote URL.
	deletedTarget := filepath.Join(targetDir, "Deleted.mp4")
	put(t, deletedTarget, "deleted video")
	deletedStrm := filepath.Join(root, "Deleted (2020).strm")
	put(t, deletedStrm, deletedTarget)

	remoteTarget := filepath.Join(targetDir, "Switch.mp4")
	put(t, remoteTarget, "switch video")
	remoteStrm := filepath.Join(root, "Switch (2020).strm")
	put(t, remoteStrm, remoteTarget)

	if _, err := e.Scan(ctx, id, false); err != nil {
		t.Fatal(err)
	}

	// Take all four targets offline.
	for _, p := range []string{target1080, target4K, deletedTarget, remoteTarget} {
		if err := os.Remove(p); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := e.Scan(ctx, id, false); err != nil {
		t.Fatal(err)
	}
	const firstMissing int64 = 1_700_000_000
	if _, err := d.Write.Exec("UPDATE media_files SET missing_since=?", firstMissing); err != nil {
		t.Fatal(err)
	}
	if _, err := d.Write.Exec("UPDATE items SET missing_since=?", firstMissing); err != nil {
		t.Fatal(err)
	}

	// 1. Multi-version: restore only 1080p target while 4K target stays offline.
	put(t, target1080, "1080p video restored")
	// 2. Deleted .strm: remove the .strm file itself, then bring its target back online.
	if err := os.Remove(deletedStrm); err != nil {
		t.Fatal(err)
	}
	put(t, deletedTarget, "deleted target came back")
	// 3. Offline local .strm edited to point to a remote HTTP URL.
	put(t, remoteStrm, "https://example.invalid/switch.mp4\n")
	future := time.Now().Add(time.Minute)
	if err := os.Chtimes(remoteStrm, future, future); err != nil {
		t.Fatal(err)
	}

	if _, err := e.Scan(ctx, id, false); err != nil {
		t.Fatal(err)
	}

	// Dual item and 1080p version are visible; 4K version keeps original firstMissing.
	var itemMissing, m1080, m4K sql.NullInt64
	if err := d.Read.QueryRow("SELECT i.missing_since,f.missing_since FROM media_files f JOIN items i ON i.id=f.item_id WHERE f.path=?", strm1080).Scan(&itemMissing, &m1080); err != nil || itemMissing.Valid || m1080.Valid {
		t.Fatalf("1080p recovery failed: item=%v file=%v err=%v", itemMissing, m1080, err)
	}
	if err := d.Read.QueryRow("SELECT missing_since FROM media_files WHERE path=?", strm4K).Scan(&m4K); err != nil || !m4K.Valid || m4K.Int64 != firstMissing {
		t.Fatalf("still-offline 4K version reset missing_since: got=%v want=%d err=%v", m4K, firstMissing, err)
	}

	// Deleted .strm must stay missing with firstMissing even though its target returned.
	var delItem, delFile sql.NullInt64
	if err := d.Read.QueryRow("SELECT i.missing_since,f.missing_since FROM media_files f JOIN items i ON i.id=f.item_id WHERE f.path=?", deletedStrm).Scan(&delItem, &delFile); err != nil || !delItem.Valid || delItem.Int64 != firstMissing || !delFile.Valid || delFile.Int64 != firstMissing {
		t.Fatalf("deleted .strm was resurrected or reset: item=%v file=%v err=%v", delItem, delFile, err)
	}

	// Local .strm switched to HTTP must be immediately restored and cleared of file_unavailable.
	var swItem, swFile sql.NullInt64
	var swKind, swErr sql.NullString
	if err := d.Read.QueryRow("SELECT i.missing_since,f.missing_since,f.target_kind,f.probe_error FROM media_files f JOIN items i ON i.id=f.item_id WHERE f.path=?", remoteStrm).Scan(&swItem, &swFile, &swKind, &swErr); err != nil || swItem.Valid || swFile.Valid || swKind.String != "http" || swErr.Valid {
		t.Fatalf("switched remote .strm did not recover: item=%v file=%v kind=%v probeErr=%v err=%v", swItem, swFile, swKind, swErr, err)
	}
}
