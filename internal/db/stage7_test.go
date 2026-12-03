package db

import (
	"database/sql"
	"encoding/json"
	"path/filepath"
	"reflect"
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

// 管理员的播放设置从迁移 0007 起生效：升级时把现有管理员写成"全部允许、不限制"，
// 保存着的可见分类不动；普通用户的设置一个字都不改。
func TestAdminPolicyMigrationKeepsWhatAdminsCouldDo(t *testing.T) {
	data := t.TempDir()
	old := oldSchema(t, data, 6)
	if _, err := old.Exec(`INSERT INTO users(id,username,display_name,password_hash,role,policy,created_at) VALUES
		(1,'owner','Owner','x','admin','{"remux":true,"audioTranscode":true,"videoTranscode":true,"proxy":true,"maxBitrateKbps":0,"maxStreams":0,"libraries":"all"}',0),
		(2,'promoted','Promoted','x','admin','{"remux":true,"audioTranscode":false,"videoTranscode":false,"proxy":false,"maxBitrateKbps":0,"maxStreams":2,"libraries":[3]}',0),
		(3,'broken','Broken','x','admin','not json',0),
		(4,'listed','Listed','x','admin','[1]',0),
		(5,'member','Member','x','user','{"remux":true,"audioTranscode":false,"videoTranscode":false,"proxy":false,"maxBitrateKbps":0,"maxStreams":1,"libraries":[3]}',0)`); err != nil {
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
	full := func(libraries string) string {
		return `{"remux":true,"audioTranscode":true,"videoTranscode":true,"proxy":true,"maxBitrateKbps":0,"maxStreams":0,"libraries":` + libraries + `}`
	}
	want := map[int]string{
		1: full(`"all"`),
		2: full(`[3]`),
		3: full(`"all"`),
		4: full(`"all"`),
		5: `{"remux":true,"audioTranscode":false,"videoTranscode":false,"proxy":false,"maxBitrateKbps":0,"maxStreams":1,"libraries":[3]}`,
	}
	for id, expected := range want {
		var stored string
		if err := database.Read.QueryRow("SELECT policy FROM users WHERE id=?", id).Scan(&stored); err != nil {
			t.Fatal(err)
		}
		var got, target map[string]any
		if err := json.Unmarshal([]byte(stored), &got); err != nil {
			t.Errorf("user %d policy is not readable: %s", id, stored)
			continue
		}
		if err := json.Unmarshal([]byte(expected), &target); err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(got, target) {
			t.Errorf("user %d policy = %s, want %s", id, stored, expected)
		}
	}
}
