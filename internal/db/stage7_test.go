package db

import (
	"database/sql"
	"path/filepath"
	"strconv"
	"testing"
)

func oldSchema(t *testing.T, data string, version int) *sql.DB {
	t.Helper()
	files, err := migrations.ReadDir("migrations")
	if err != nil {
		t.Fatal(err)
	}
	old, err := sql.Open("sqlite", dsn(filepath.Join(data, "cinesail.db"), false))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = old.Close() })
	if _, err := old.Exec("CREATE TABLE schema_migrations(version INTEGER PRIMARY KEY, applied_at INTEGER NOT NULL)"); err != nil {
		t.Fatal(err)
	}
	for index, file := range files[:version] {
		source, err := migrations.ReadFile("migrations/" + file.Name())
		if err != nil {
			t.Fatal(err)
		}
		if _, err := old.Exec(string(source)); err != nil {
			t.Fatal(err)
		}
		if _, err := old.Exec(`INSERT INTO schema_migrations VALUES(?, 0)`, index+1); err != nil {
			t.Fatal(err)
		}
	}
	return old
}

func TestPlaybackIndexMigrationFromExistingLibraries(t *testing.T) {
	for _, version := range []int{2, 3} {
		t.Run(strconv.Itoa(version), func(t *testing.T) {
			data := t.TempDir()
			old := oldSchema(t, data, version)
			if _, err := old.Exec(`INSERT INTO libraries(id,name,kind,position,created_at) VALUES(1,'Films','movie',0,0);
				INSERT INTO items(id,library_id,type,path,title,sort_title,added_at,updated_at) VALUES(2,1,'movie','/film','Movie','movie',0,0);
				INSERT INTO media_files(id,item_id,path,size,mtime,fingerprint,added_at) VALUES(3,2,'/film/movie.mkv',1000,10,'unchanged',0);`); err != nil {
				t.Fatal(err)
			}
			if err := old.Close(); err != nil {
				t.Fatal(err)
			}
			database, err := Open(t.Context(), data)
			if err != nil {
				t.Fatal(err)
			}
			defer database.Close()
			var fingerprint string
			var cached sql.NullString
			if err := database.Read.QueryRow("SELECT fingerprint,keyframes FROM media_files WHERE id=3").Scan(&fingerprint, &cached); err != nil || fingerprint != "unchanged" || cached.Valid {
				t.Fatalf("initial keyframe cache: %q %v %v", fingerprint, cached, err)
			}
		})
	}
}
