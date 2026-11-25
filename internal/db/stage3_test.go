package db

import (
	"context"
	"database/sql"
	"path/filepath"
	"testing"
)

func TestStage3MigrationPreservesVersionOneLibraryAndUserData(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	path := filepath.Join(dir, "cinesail.db")
	v1, err := sql.Open("sqlite", dsn(path, false))
	if err != nil {
		t.Fatal(err)
	}
	source, err := migrations.ReadFile("migrations/0001_init.sql")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = v1.ExecContext(ctx, string(source)); err != nil {
		t.Fatal(err)
	}
	if _, err = v1.ExecContext(ctx, `CREATE TABLE schema_migrations(version INTEGER PRIMARY KEY,applied_at INTEGER NOT NULL);
INSERT INTO schema_migrations VALUES(1,100);
INSERT INTO settings VALUES('setup.completed_at','100',100);
INSERT INTO users(id,username,display_name,password_hash,role,policy,created_at) VALUES(4,'member','Member','hashed','user','{}',100);
INSERT INTO libraries(id,name,kind,position,created_at) VALUES(10,'Movies','movie',0,100);
INSERT INTO library_folders(library_id,path) VALUES(10,'/media');
INSERT INTO items(id,library_id,type,path,title,sort_title,poster,art_version,added_at,updated_at) VALUES(20,10,'movie','/media/Movie (2010)','Movie','movie','/media/Movie (2010)/poster.jpg',5,100,100);
INSERT INTO media_files(id,item_id,path,size,mtime,fingerprint,version_label,is_default,container,duration_ms,width,height,video_codec,hdr,streams,added_at) VALUES(30,20,'/media/Movie (2010)/Movie.mkv',12345,100,'known-fingerprint','4K HDR',1,'mkv',20000,3840,2160,'hevc','hdr10','[{"index":0,"type":"video","codec":"hevc"}]',100);
INSERT INTO subtitles(id,media_file_id,path,format,language,title,is_default) VALUES(40,30,'/media/Movie (2010)/Movie.zh.srt','srt','zh-Hans','Chinese',1);
INSERT INTO genres(id,name) VALUES(50,'Drama');
INSERT INTO item_genres(item_id,genre_id) VALUES(20,50);
INSERT INTO user_data(user_id,item_id,position_ms,duration_ms,media_file_id,subtitle_ref,favorite,favorited_at) VALUES(4,20,9000,20000,30,'x:40',1,105);`); err != nil {
		t.Fatal(err)
	}
	if err = v1.Close(); err != nil {
		t.Fatal(err)
	}
	d, err := Open(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = d.Close() })
	var version int
	if err = d.Read.QueryRowContext(ctx, "SELECT max(version) FROM schema_migrations").Scan(&version); err != nil || version != 3 {
		t.Fatalf("version=%d %v", version, err)
	}
	var itemID, fileID, subID, userID, position, duration, versionID, artVersion int64
	var title, label, language, subtitleRef, fingerprint, hdr string
	var favorite bool
	err = d.Read.QueryRowContext(ctx, `SELECT i.id,m.id,s.id,u.user_id,i.title,m.version_label,s.language,u.position_ms,u.duration_ms,u.media_file_id,u.subtitle_ref,u.favorite,i.art_version,m.fingerprint,m.hdr FROM items i JOIN media_files m ON m.item_id=i.id JOIN subtitles s ON s.media_file_id=m.id JOIN user_data u ON u.item_id=i.id WHERE i.id=20`).Scan(&itemID, &fileID, &subID, &userID, &title, &label, &language, &position, &duration, &versionID, &subtitleRef, &favorite, &artVersion, &fingerprint, &hdr)
	if err != nil {
		t.Fatal(err)
	}
	if itemID != 20 || fileID != 30 || subID != 40 || userID != 4 || position != 9000 || duration != 20000 || versionID != 30 || subtitleRef != "x:40" || !favorite || artVersion != 5 || title != "Movie" || label != "4K HDR" || language != "zh-Hans" || fingerprint != "known-fingerprint" || hdr != "hdr10" {
		t.Fatalf("migration changed existing records: ids=%d,%d,%d,%d progress=%d/%d version=%d ref=%s favorite=%v art=%d title=%s label=%s language=%s", itemID, fileID, subID, userID, position, duration, versionID, subtitleRef, favorite, artVersion, title, label, language)
	}
	// 0003 给类型关联加上先后顺序；已有的关联保留，顺序从 0 起。
	var genre string
	var genrePosition int
	if err = d.Read.QueryRowContext(ctx, "SELECT g.name,ig.position FROM item_genres ig JOIN genres g ON g.id=ig.genre_id WHERE ig.item_id=20").Scan(&genre, &genrePosition); err != nil || genre != "Drama" || genrePosition != 0 {
		t.Fatalf("genre link=%s position=%d %v", genre, genrePosition, err)
	}
	var mtimeNS int64
	var signature string
	if err = d.Read.QueryRowContext(ctx, "SELECT mtime_ns FROM media_files WHERE id=30").Scan(&mtimeNS); err != nil || mtimeNS != 0 {
		t.Fatalf("initial inventory time=%d %v", mtimeNS, err)
	}
	if err = d.Read.QueryRowContext(ctx, "SELECT scan_signature FROM items WHERE id=20").Scan(&signature); err != nil || signature != "" {
		t.Fatalf("initial signature=%s %v", signature, err)
	}
	// One media path can belong to distinct classifications; each owns its own
	// records and subtitles while a duplicate version within one item is rejected.
	if _, err = d.Write.ExecContext(ctx, `INSERT INTO libraries(id,name,kind,position,created_at) VALUES(11,'Copies','movie',1,100);
INSERT INTO items(id,library_id,type,path,title,sort_title,added_at,updated_at) VALUES(21,11,'movie','/media/Movie (2010)','Movie','movie',100,100);
INSERT INTO media_files(id,item_id,path,size,mtime,fingerprint,added_at) VALUES(31,21,'/media/Movie (2010)/Movie.mkv',12345,100,'known-fingerprint',100);
INSERT INTO subtitles(id,media_file_id,path,format) VALUES(41,31,'/media/Movie (2010)/Movie.zh.srt','srt');`); err != nil {
		t.Fatalf("same path in separate classifications rejected: %v", err)
	}
	if _, err = d.Write.ExecContext(ctx, "INSERT INTO media_files(item_id,path,size,mtime,fingerprint,added_at) VALUES(21,'/media/Movie (2010)/Movie.mkv',12345,100,'known-fingerprint',100)"); err == nil {
		t.Fatal("duplicate path within same item accepted")
	}
	rows, err := d.Read.QueryContext(ctx, "PRAGMA foreign_key_check")
	if err != nil {
		t.Fatal(err)
	}
	if rows.Next() {
		rows.Close()
		t.Fatal("foreign key violation after migration")
	}
	if err = rows.Err(); err != nil {
		t.Fatal(err)
	}
	rows.Close()
	if _, err = d.Write.ExecContext(ctx, "INSERT INTO subtitles(media_file_id,path,format) VALUES(9999,'missing.srt','srt')"); err == nil {
		t.Fatal("subtitles foreign key no longer enforced")
	}
	if _, err = d.Write.ExecContext(ctx, "DELETE FROM libraries WHERE id=10"); err != nil {
		t.Fatal(err)
	}
	for _, query := range []string{"SELECT COUNT(*) FROM items WHERE id=20", "SELECT COUNT(*) FROM media_files WHERE id=30", "SELECT COUNT(*) FROM subtitles WHERE id=40", "SELECT COUNT(*) FROM user_data WHERE item_id=20"} {
		var count int
		if err = d.Read.QueryRowContext(ctx, query).Scan(&count); err != nil || count != 0 {
			t.Fatalf("cascade failed: %s %d %v", query, count, err)
		}
	}
	var count int
	if err = d.Read.QueryRowContext(ctx, "SELECT COUNT(*) FROM media_files WHERE id=31").Scan(&count); err != nil || count != 1 {
		t.Fatalf("separate classification lost: %d %v", count, err)
	}
	backups, err := filepath.Glob(filepath.Join(dir, "backups", "*-pre-migrate.db"))
	if err != nil || len(backups) != 1 {
		t.Fatalf("pre-migration backup: %v %v", backups, err)
	}
	backup, err := sql.Open("sqlite", dsn(backups[0], true)+"&immutable=1")
	if err != nil {
		t.Fatal(err)
	}
	defer backup.Close()
	if err = backup.QueryRowContext(ctx, "SELECT MAX(version) FROM schema_migrations").Scan(&version); err != nil || version != 1 {
		t.Fatalf("backup version=%d %v", version, err)
	}
	if err = backup.QueryRowContext(ctx, "SELECT position_ms FROM user_data WHERE user_id=4 AND item_id=20").Scan(&position); err != nil || position != 9000 {
		t.Fatalf("backup missing progress %d %v", position, err)
	}
}
