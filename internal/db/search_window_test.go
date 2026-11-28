package db

import (
	"database/sql"
	"path/filepath"
	"testing"
)

func TestSearchWindowMigrationRetainsOnlyDatedClicksAndBacksUpTotals(t *testing.T) {
	dir := t.TempDir()
	old := oldSchema(t, dir, 5)
	if _, err := old.Exec(`INSERT INTO libraries(id,name,kind,position,created_at) VALUES(1,'Films','movie',0,0);
		INSERT INTO items(id,library_id,type,path,title,sort_title,added_at,updated_at) VALUES
		(1,1,'movie','/1','First','first',0,0),(2,1,'movie','/2','Second','second',0,0),(3,1,'movie','/3','Third','third',0,0);
		INSERT INTO search_hits(item_id,hits,last_hit_at) VALUES(1,75,unixepoch('now','-1 day')),(2,20,unixepoch('now','-31 days')),(3,0,unixepoch());`); err != nil {
		t.Fatal(err)
	}
	if err := old.Close(); err != nil {
		t.Fatal(err)
	}
	database, err := Open(t.Context(), dir)
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()
	var rows, hits, item int
	var stamp int64
	if err := database.Read.QueryRow("SELECT count(*),sum(hits),min(item_id),min(hit_at) FROM search_hits").Scan(&rows, &hits, &item, &stamp); err != nil || rows != 1 || hits != 1 || item != 1 {
		t.Fatalf("migrated rows=%d hits=%d item=%d: %v", rows, hits, item, err)
	}
	backups, err := filepath.Glob(filepath.Join(dir, "backups", "*-pre-migrate.db"))
	if err != nil || len(backups) != 1 {
		t.Fatalf("backups: %v %v", backups, err)
	}
	backup, err := sql.Open("sqlite", dsn(backups[0], true)+"&immutable=1")
	if err != nil {
		t.Fatal(err)
	}
	defer backup.Close()
	var originalStamp int64
	if err := backup.QueryRow("SELECT count(*),sum(hits),min(CASE WHEN item_id=1 THEN last_hit_at END) FROM search_hits").Scan(&rows, &hits, &originalStamp); err != nil || rows != 3 || hits != 95 || originalStamp != stamp {
		t.Fatalf("pre-migration rows=%d hits=%d stamp=%d; migrated timestamp=%d: %v", rows, hits, originalStamp, stamp, err)
	}
}
