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
	if err := e.probeFiles(ctx, id, []string{offlineDir}, &report); err != nil {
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
