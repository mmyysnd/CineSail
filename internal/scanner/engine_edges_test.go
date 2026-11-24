package scanner

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestArtChangeIncrementsOnceAndNFORefreshesCreditsAndGenres(t *testing.T) {
	e, d, root, id := scanTest(t, "movie")
	ctx := context.Background()
	dir := filepath.Join(root, "Film (2020)")
	put(t, filepath.Join(dir, "Film (2020).mkv"), "video contents")
	nfo := filepath.Join(dir, "movie.nfo")
	poster := filepath.Join(dir, "poster.jpg")
	put(t, nfo, `<movie><title>Film</title><genre>Drama</genre><actor><name>Ada</name><role>Lead</role><order>1</order></actor></movie>`)
	put(t, poster, "first artwork")
	if _, err := e.Scan(ctx, id, false); err != nil {
		t.Fatal(err)
	}
	var itemID, initial int64
	if err := d.Read.QueryRowContext(ctx, "SELECT id,art_version FROM items WHERE type='movie'").Scan(&itemID, &initial); err != nil {
		t.Fatal(err)
	}
	put(t, poster, "replacement artwork")
	stamp := time.Now().Add(-time.Minute)
	if err := os.Chtimes(poster, stamp, stamp); err != nil {
		t.Fatal(err)
	}
	if _, err := e.Scan(ctx, id, false); err != nil {
		t.Fatal(err)
	}
	var changed int64
	if err := d.Read.QueryRowContext(ctx, "SELECT art_version FROM items WHERE id=?", itemID).Scan(&changed); err != nil {
		t.Fatal(err)
	}
	if changed != initial+1 {
		t.Fatalf("art version initial=%d changed=%d", initial, changed)
	}
	if _, err := e.Scan(ctx, id, false); err != nil {
		t.Fatal(err)
	}
	var stable int64
	if err := d.Read.QueryRowContext(ctx, "SELECT art_version FROM items WHERE id=?", itemID).Scan(&stable); err != nil {
		t.Fatal(err)
	}
	if stable != changed {
		t.Fatalf("unchanged scan incremented art version %d→%d", changed, stable)
	}
	put(t, nfo, `<movie><title>Updated Film</title><genre>Comedy / Adventure</genre><actor><name>Lin</name><role>Captain</role><order>2</order></actor><director>Director</director><credits>Writer</credits></movie>`)
	if _, err := e.Scan(ctx, id, false); err != nil {
		t.Fatal(err)
	}
	var title string
	var genres, credits, oldActors int
	if err := d.Read.QueryRowContext(ctx, "SELECT title FROM items WHERE id=?", itemID).Scan(&title); err != nil {
		t.Fatal(err)
	}
	if err := d.Read.QueryRowContext(ctx, "SELECT COUNT(*) FROM item_genres WHERE item_id=?", itemID).Scan(&genres); err != nil {
		t.Fatal(err)
	}
	if err := d.Read.QueryRowContext(ctx, "SELECT COUNT(*) FROM credits WHERE item_id=?", itemID).Scan(&credits); err != nil {
		t.Fatal(err)
	}
	if err := d.Read.QueryRowContext(ctx, "SELECT COUNT(*) FROM credits c JOIN people p ON p.id=c.person_id WHERE c.item_id=? AND p.name='Ada'", itemID).Scan(&oldActors); err != nil {
		t.Fatal(err)
	}
	if title != "Updated Film" || genres != 2 || credits != 3 || oldActors != 0 {
		t.Fatalf("NFO update title=%s genres=%d credits=%d oldActors=%d", title, genres, credits, oldActors)
	}
	var actorRole string
	if err := d.Read.QueryRowContext(ctx, "SELECT c.role FROM credits c JOIN people p ON p.id=c.person_id WHERE c.item_id=? AND p.name='Lin' AND c.kind='actor'", itemID).Scan(&actorRole); err != nil || actorRole != "Captain" {
		t.Fatalf("actor role=%s err=%v", actorRole, err)
	}
}

func TestEmptyRootProtectsRecordsAndNonEmptyRootMarksMissingThenRestores(t *testing.T) {
	e, d, root, id := scanTest(t, "movie")
	ctx := context.Background()
	media := filepath.Join(root, "Film (2020).mkv")
	put(t, media, "unique video contents")
	if _, err := e.Scan(ctx, id, false); err != nil {
		t.Fatal(err)
	}
	var itemID, fileID int64
	if err := d.Read.QueryRowContext(ctx, "SELECT i.id,m.id FROM items i JOIN media_files m ON m.item_id=i.id").Scan(&itemID, &fileID); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(media); err != nil {
		t.Fatal(err)
	}
	report, err := e.Scan(ctx, id, false)
	if err != nil {
		t.Fatal(err)
	}
	protected := false
	for _, warning := range report.Warnings {
		if warning.Code == "folder_unavailable" {
			protected = true
		}
	}
	if !protected {
		t.Fatal("empty root with records did not trigger mount protection")
	}
	var missing int
	if err = d.Read.QueryRowContext(ctx, "SELECT COUNT(*) FROM media_files WHERE missing_since IS NOT NULL").Scan(&missing); err != nil || missing != 0 {
		t.Fatalf("empty root hid records: %d %v", missing, err)
	}
	put(t, filepath.Join(root, "readme.txt"), "root remains mounted")
	report, err = e.Scan(ctx, id, false)
	if err != nil {
		t.Fatal(err)
	}
	if report.Removed != 1 {
		t.Fatalf("missing file report=%+v", report)
	}
	if err = d.Read.QueryRowContext(ctx, "SELECT COUNT(*) FROM items WHERE missing_since IS NOT NULL").Scan(&missing); err != nil || missing != 1 {
		t.Fatalf("missing item count=%d %v", missing, err)
	}
	put(t, media, "unique video contents")
	if _, err = e.Scan(ctx, id, false); err != nil {
		t.Fatal(err)
	}
	var restoredItem, restoredFile int64
	if err = d.Read.QueryRowContext(ctx, "SELECT i.id,m.id FROM items i JOIN media_files m ON m.item_id=i.id WHERE i.missing_since IS NULL AND m.missing_since IS NULL").Scan(&restoredItem, &restoredFile); err != nil {
		t.Fatal(err)
	}
	if restoredItem != itemID || restoredFile != fileID {
		t.Fatalf("restoration lost identities %d/%d→%d/%d", itemID, fileID, restoredItem, restoredFile)
	}
}
