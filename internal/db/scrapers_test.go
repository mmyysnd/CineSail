package db

import (
	"database/sql"
	"testing"
)

// 迁移 0008 给分类加上"选用哪些刮削插件"：升级前就有的分类保持"没有单独设置过"，
// 也就是继续使用全部刮削插件，其余内容一个字都不改。
func TestLibraryScrapersMigrationLeavesExistingLibrariesUnconfigured(t *testing.T) {
	data := t.TempDir()
	old := oldSchema(t, data, 7)
	if _, err := old.Exec(`INSERT INTO libraries(id,name,kind,position,watch,daily_scan,local_meta,created_at) VALUES
		(1,'Films','movie',0,1,0,1,5),
		(2,'Shows','series',1,0,1,0,6)`); err != nil {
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
	rows, err := database.Read.Query("SELECT id,name,kind,watch,daily_scan,local_meta,created_at,scrapers FROM libraries ORDER BY id")
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	type library struct {
		id, created         int64
		name, kind          string
		watch, daily, local bool
		scrapers            sql.NullString
	}
	got := []library{}
	for rows.Next() {
		var l library
		if err = rows.Scan(&l.id, &l.name, &l.kind, &l.watch, &l.daily, &l.local, &l.created, &l.scrapers); err != nil {
			t.Fatal(err)
		}
		got = append(got, l)
	}
	if err = rows.Err(); err != nil {
		t.Fatal(err)
	}
	want := []library{{id: 1, created: 5, name: "Films", kind: "movie", watch: true, local: true}, {id: 2, created: 6, name: "Shows", kind: "series", daily: true}}
	if len(got) != len(want) {
		t.Fatalf("libraries after upgrade: %+v", got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("library %d after upgrade = %+v, want %+v", want[i].id, got[i], want[i])
		}
	}
}
