package db

import "testing"

// 迁移 0009 给 media_files 加上 version_explicit：升级前已入库的记录默认为 0，
// 其余列与已有数据保持不变。
func TestVersionExplicitMigrationDefaultsExistingRowsToZero(t *testing.T) {
	data := t.TempDir()
	old := oldSchema(t, data, 8)
	if _, err := old.Exec(`
		INSERT INTO libraries(id,name,kind,position,watch,daily_scan,local_meta,created_at) VALUES(1,'Films','movie',0,1,0,1,5);
		INSERT INTO items(id,library_id,type,path,title,sort_title,added_at,updated_at) VALUES(10,1,'movie','/media/Film','Film','film',5,5);
		INSERT INTO media_files(id,item_id,path,size,mtime,fingerprint,version_label,is_default,added_at) VALUES(20,10,'/media/Film/Film - [1080p].mp4',100,5,'fp','1080p',1,5);
	`); err != nil {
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
	var label string
	var explicit int
	if err := database.Read.QueryRow("SELECT version_label,version_explicit FROM media_files WHERE id=20").Scan(&label, &explicit); err != nil {
		t.Fatal(err)
	}
	if label != "1080p" || explicit != 0 {
		t.Fatalf("after migration: label=%q explicit=%d, want 1080p / 0", label, explicit)
	}
}
