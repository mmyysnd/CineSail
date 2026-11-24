package scanner

import (
	"context"
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/mmyysnd/CineSail/internal/db"
	"github.com/mmyysnd/CineSail/internal/settings"
)

func scanTest(t *testing.T, kind string) (*Engine, *db.DB, string, int64) {
	t.Helper()
	ctx := context.Background()
	d, err := db.Open(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = d.Close() })
	store, err := settings.New(ctx, d)
	if err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	result, err := d.Write.ExecContext(ctx, "INSERT INTO libraries(name,kind,position,watch,created_at) VALUES('test',?,0,0,0)", kind)
	if err != nil {
		t.Fatal(err)
	}
	id, _ := result.LastInsertId()
	if _, err = d.Write.ExecContext(ctx, "INSERT INTO library_folders(library_id,path) VALUES(?,?)", id, root); err != nil {
		t.Fatal(err)
	}
	e := NewEngine(d, store, Options{DisableMedia: true, Debounce: 20 * time.Millisecond, StartupDelay: time.Hour})
	return e, d, root, id
}
func put(t *testing.T, path, contents string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(contents), 0600); err != nil {
		t.Fatal(err)
	}
}
func snapshot(t *testing.T, root string) map[string]string {
	t.Helper()
	out := map[string]string{}
	err := filepath.WalkDir(root, func(path string, entry os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		// DirEntry.Info may reuse Windows directory-enumeration metadata from
		// before a recently closed file handle updated the parent timestamp.
		// Query every entry directly so both snapshots use the same metadata source.
		info, err := os.Stat(path)
		if err != nil {
			return err
		}
		v := fmt.Sprintf("%d:%d:%v", info.Size(), info.ModTime().UnixNano(), info.Mode())
		if !entry.IsDir() {
			data, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			v += fmt.Sprintf(":%x", sha256.Sum256(data))
		}
		out[path] = v
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}
func TestScanReadOnlyIncrementalMoveAndMountProtection(t *testing.T) {
	e, d, root, id := scanTest(t, "movie")
	ctx := context.Background()
	original := filepath.Join(root, "Film (2020)", "Film (2020).mkv")
	put(t, original, "unique video contents")
	put(t, filepath.Join(filepath.Dir(original), "movie.nfo"), "<movie><title>A Film</title><genre>Drama</genre></movie>")
	put(t, filepath.Join(filepath.Dir(original), "Film (2020).zh.srt"), "subtitle")
	// NTFS publishes the parent directory's create timestamp shortly after the
	// last file handle closes. Establish the snapshot after those fixture writes.
	time.Sleep(20 * time.Millisecond)
	before := snapshot(t, root)
	report, err := e.Scan(ctx, id, false)
	if err != nil {
		t.Fatal(err)
	}
	if report.Added != 1 {
		t.Fatalf("report %+v", report)
	}
	after := snapshot(t, root)
	if fmt.Sprint(before) != fmt.Sprint(after) {
		for path, value := range before {
			if after[path] != value {
				t.Errorf("changed %s: before=%s after=%s", path, value, after[path])
			}
		}
		t.Fatal("media tree changed")
	}
	var itemID, fileID int64
	var title string
	if err = d.Read.QueryRowContext(ctx, "SELECT id,title FROM items WHERE type='movie'").Scan(&itemID, &title); err != nil || title != "A Film" {
		t.Fatalf("item %s %v", title, err)
	}
	if err = d.Read.QueryRowContext(ctx, "SELECT id FROM media_files").Scan(&fileID); err != nil {
		t.Fatal(err)
	}
	_, err = d.Write.ExecContext(ctx, `INSERT INTO users(username,display_name,password_hash,role,policy,created_at) VALUES('test','test','hash','user','{}',0); INSERT INTO user_data(user_id,item_id,position_ms,favorite,media_file_id) VALUES(1,?,12345,1,?)`, itemID, fileID)
	if err != nil {
		t.Fatal(err)
	}
	report, err = e.Scan(ctx, id, false)
	if err != nil || report.Updated != 0 {
		t.Fatalf("unchanged %+v %v", report, err)
	}
	moved := filepath.Join(root, "Renamed (2020)")
	if err = os.Rename(filepath.Dir(original), moved); err != nil {
		t.Fatal(err)
	}
	if _, err = e.Scan(ctx, id, false); err != nil {
		t.Fatal(err)
	}
	var preserved int64
	if err = d.Read.QueryRowContext(ctx, "SELECT position_ms FROM user_data WHERE item_id=?", itemID).Scan(&preserved); err != nil || preserved != 12345 {
		t.Fatalf("move lost progress %d %v", preserved, err)
	}
	var newFileID int64
	if err = d.Read.QueryRowContext(ctx, "SELECT id FROM media_files WHERE missing_since IS NULL").Scan(&newFileID); err != nil || newFileID != fileID {
		t.Fatal("file identity lost", err)
	}
	unavailable := root + "-offline"
	if err = os.Rename(root, unavailable); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Rename(unavailable, root) })
	report, err = e.Scan(ctx, id, false)
	if err != nil || len(report.Warnings) == 0 {
		t.Fatalf("mount %+v %v", report, err)
	}
	var missing int
	_ = d.Read.QueryRowContext(ctx, "SELECT count(*) FROM items WHERE missing_since IS NOT NULL").Scan(&missing)
	if missing != 0 {
		t.Fatal("unavailable root hid records")
	}
}
func TestWatcherAutomaticallyScansAndStops(t *testing.T) {
	e, d, root, id := scanTest(t, "video")
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	_, _ = d.Write.ExecContext(ctx, "UPDATE libraries SET watch=1 WHERE id=?", id)
	if err := e.Start(ctx); err != nil {
		t.Fatal(err)
	}
	defer e.Close()
	put(t, filepath.Join(root, "new.mp4"), "video contents")
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		var n int
		_ = d.Read.QueryRowContext(ctx, "SELECT count(*) FROM media_files").Scan(&n)
		if n == 1 {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatal("watcher did not import new file")
}
