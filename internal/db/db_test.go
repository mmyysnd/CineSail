package db

import (
	"context"
	"database/sql"
	"os"
	"path/filepath"
	"testing"
)

func openTest(t *testing.T) *DB {
	t.Helper()
	d, err := Open(context.Background(), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := d.Close(); err != nil {
			t.Error(err)
		}
	})
	return d
}

func TestFreshSchemaAndPools(t *testing.T) {
	d := openTest(t)
	ctx := context.Background()
	if d.Write.Stats().MaxOpenConnections != 1 || d.Read.Stats().MaxOpenConnections != 4 {
		t.Fatal("pool limits differ")
	}
	for _, table := range []string{"schema_migrations", "settings", "users", "sessions", "libraries", "library_folders", "items", "genres", "item_genres", "people", "credits", "media_files", "subtitles", "user_data", "search_hits", "activity", "task_state", "plugins", "plugin_storage"} {
		var n int
		if err := d.Read.QueryRowContext(ctx, "SELECT count(*) FROM sqlite_master WHERE type='table' AND name=?", table).Scan(&n); err != nil || n != 1 {
			t.Fatalf("table %s: %d %v", table, n, err)
		}
	}
	for _, pool := range []*sql.DB{d.Read, d.Write.DB} {
		var fk, timeout int
		if err := pool.QueryRowContext(ctx, "PRAGMA foreign_keys").Scan(&fk); err != nil || fk != 1 {
			t.Fatalf("foreign keys: %v %d", err, fk)
		}
		if err := pool.QueryRowContext(ctx, "PRAGMA busy_timeout").Scan(&timeout); err != nil || timeout != 5000 {
			t.Fatalf("busy timeout: %v %d", err, timeout)
		}
	}
	if _, err := d.Read.ExecContext(ctx, "INSERT INTO settings VALUES ('test','true',0)"); err == nil {
		t.Fatal("read pool allowed a write")
	}
	var version int
	if err := d.Read.QueryRowContext(ctx, "SELECT max(version) FROM schema_migrations").Scan(&version); err != nil || version != 9 {
		t.Fatalf("migration record: %d %v", version, err)
	}
	if _, err := d.Write.ExecContext(ctx, "INSERT INTO sessions VALUES ('unknown',1234,0,0,0,0,'','')"); err == nil {
		t.Fatal("foreign key allowed missing user")
	}
}

func TestExistingVersionZeroMigratesWithBackup(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	path := filepath.Join(dir, "cinesail.db")
	old, err := sql.Open("sqlite", dsn(path, false))
	if err != nil {
		t.Fatal(err)
	}
	if _, err = old.ExecContext(ctx, "CREATE TABLE retained (value TEXT); INSERT INTO retained VALUES ('existing')"); err != nil {
		t.Fatal(err)
	}
	if err = old.Close(); err != nil {
		t.Fatal(err)
	}
	d, err := Open(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	files, err := filepath.Glob(filepath.Join(dir, "backups", "*-pre-migrate.db"))
	if err != nil || len(files) != 1 {
		t.Fatalf("backup: %v %v", files, err)
	}
	var retained string
	if err = d.Read.QueryRowContext(ctx, "SELECT value FROM retained").Scan(&retained); err != nil || retained != "existing" {
		t.Fatalf("data: %q %v", retained, err)
	}
	backup, err := sql.Open("sqlite", dsn(files[0], true)+"&immutable=1")
	if err != nil {
		t.Fatal(err)
	}
	defer backup.Close()
	var count int
	if err = backup.QueryRowContext(ctx, "SELECT count(*) FROM sqlite_master WHERE name='users'").Scan(&count); err != nil || count != 0 {
		t.Fatalf("backup must predate migration: %d %v", count, err)
	}
}

func TestBackupRestoreAndServiceLock(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	d, err := Open(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = d.Write.ExecContext(ctx, "INSERT INTO settings VALUES ('site.name','\"saved\"',0)"); err != nil {
		t.Fatal(err)
	}
	backup, err := d.Backup(ctx, "", "manual")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = d.Backup(ctx, backup, "manual"); err == nil {
		t.Fatal("backup overwrote existing file")
	}
	lock, err := AcquireServiceLock(dir)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = AcquireServiceLock(dir); err == nil {
		t.Fatal("service lock shared")
	}
	if err = Restore(ctx, dir, backup); err == nil {
		t.Fatal("restore permitted during service")
	}
	if err = lock.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err = d.Write.ExecContext(ctx, "UPDATE settings SET value='\"changed\"' WHERE key='site.name'"); err != nil {
		t.Fatal(err)
	}
	if err = d.Close(); err != nil {
		t.Fatal(err)
	}
	if err = Restore(ctx, dir, backup); err != nil {
		t.Fatal(err)
	}
	d, err = Open(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	var name string
	if err = d.Read.QueryRowContext(ctx, "SELECT value FROM settings WHERE key='site.name'").Scan(&name); err != nil || name != `"saved"` {
		t.Fatalf("restored %q: %v", name, err)
	}
	archives, _ := filepath.Glob(filepath.Join(dir, "cinesail.db.replaced-*"))
	if len(archives) == 0 {
		t.Fatal("old database not retained")
	}
}

func TestCorruptionAndFutureSchemaAreRejected(t *testing.T) {
	ctx := context.Background()
	t.Run("corrupt", func(t *testing.T) {
		dir := t.TempDir()
		if err := os.WriteFile(filepath.Join(dir, "cinesail.db"), []byte("invalid sqlite file"), 0600); err != nil {
			t.Fatal(err)
		}
		if d, err := Open(ctx, dir); err == nil {
			_ = d.Close()
			t.Fatal("corrupt database accepted")
		}
	})
	t.Run("newer", func(t *testing.T) {
		dir := t.TempDir()
		d, err := Open(ctx, dir)
		if err != nil {
			t.Fatal(err)
		}
		if _, err = d.Write.ExecContext(ctx, "INSERT INTO schema_migrations VALUES (999,0)"); err != nil {
			t.Fatal(err)
		}
		_ = d.Close()
		before, _ := os.ReadFile(filepath.Join(dir, "cinesail.db"))
		if d, err = Open(ctx, dir); err == nil {
			_ = d.Close()
			t.Fatal("newer database accepted")
		}
		after, _ := os.ReadFile(filepath.Join(dir, "cinesail.db"))
		if string(before) != string(after) {
			t.Fatal("newer database modified")
		}
	})
}

func TestSetupMarkerCannotBeChangedOrDeleted(t *testing.T) {
	d := openTest(t)
	ctx := context.Background()
	if _, err := d.Write.ExecContext(ctx, "INSERT INTO settings VALUES ('setup.completed_at','1234',0)"); err != nil {
		t.Fatal(err)
	}
	for _, query := range []string{"UPDATE settings SET value='0' WHERE key='setup.completed_at'", "DELETE FROM settings WHERE key='setup.completed_at'", "INSERT OR REPLACE INTO settings VALUES ('setup.completed_at','0',0)"} {
		if _, err := d.Write.ExecContext(ctx, query); err == nil {
			t.Fatalf("marker changed: %s", query)
		}
	}
}

func TestMigrationFailureRollsBackAndKeepsBackup(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	path := filepath.Join(dir, "cinesail.db")
	old, err := sql.Open("sqlite", dsn(path, false))
	if err != nil {
		t.Fatal(err)
	}
	if _, err = old.ExecContext(ctx, "CREATE TABLE users (old TEXT); INSERT INTO users VALUES ('kept')"); err != nil {
		t.Fatal(err)
	}
	_ = old.Close()
	if d, err := Open(ctx, dir); err == nil {
		_ = d.Close()
		t.Fatal("colliding schema migration succeeded")
	}
	files, _ := filepath.Glob(filepath.Join(dir, "backups", "*-pre-migrate.db"))
	if len(files) != 1 {
		t.Fatal("failed migration did not retain backup")
	}
	old, err = sql.Open("sqlite", dsn(path, true))
	if err != nil {
		t.Fatal(err)
	}
	defer old.Close()
	var count int
	if err = old.QueryRowContext(ctx, "SELECT count(*) FROM sqlite_master WHERE name='settings' OR name='schema_migrations'").Scan(&count); err != nil || count != 0 {
		t.Fatalf("partial migration remained: %d %v", count, err)
	}
	var value string
	if err = old.QueryRowContext(ctx, "SELECT old FROM users").Scan(&value); err != nil || value != "kept" {
		t.Fatalf("old data lost: %s %v", value, err)
	}
}

func TestManualBackupsKeepFiveAndInvalidRestoreKeepsData(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	d, err := Open(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = d.Close() })
	var backups []string
	for i := 0; i < 7; i++ {
		path, backupErr := d.Backup(ctx, "", "manual")
		if backupErr != nil {
			t.Fatal(backupErr)
		}
		backups = append(backups, path)
	}
	for i, path := range backups {
		_, err = os.Stat(path)
		if i < 2 && !os.IsNotExist(err) {
			t.Fatalf("old backup retained: %s", path)
		}
		if i >= 2 && err != nil {
			t.Fatalf("new backup deleted: %s", path)
		}
	}
	if _, err = d.Write.ExecContext(ctx, "INSERT INTO settings VALUES ('site.name','\"intact\"',0)"); err != nil {
		t.Fatal(err)
	}
	_ = d.Close()
	invalid := filepath.Join(t.TempDir(), "invalid.db")
	if err = os.WriteFile(invalid, []byte("not a database"), 0600); err != nil {
		t.Fatal(err)
	}
	if err = Restore(ctx, dir, invalid); err == nil {
		t.Fatal("invalid backup restored")
	}
	d, err = Open(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	var value string
	if err = d.Read.QueryRowContext(ctx, "SELECT value FROM settings WHERE key='site.name'").Scan(&value); err != nil || value != `"intact"` {
		t.Fatalf("failed restore changed data: %s %v", value, err)
	}
}

func TestMaintenanceLocksProtectOfflineRestore(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	d, err := Open(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = d.Write.ExecContext(ctx, "INSERT INTO settings VALUES ('site.name','\"original\"',0)"); err != nil {
		t.Fatal(err)
	}
	backup, err := d.Backup(ctx, "", "manual")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = d.Write.ExecContext(ctx, "UPDATE settings SET value='\"changed\"' WHERE key='site.name'"); err != nil {
		t.Fatal(err)
	}
	if err = d.Close(); err != nil {
		t.Fatal(err)
	}
	first, err := AcquireMaintenanceLock(dir, false)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = first.Close() })
	second, err := AcquireMaintenanceLock(dir, false)
	if err != nil {
		t.Fatal("shared jobs cannot coexist:", err)
	}
	t.Cleanup(func() { _ = second.Close() })
	if lock, err := AcquireMaintenanceLock(dir, true); err == nil {
		_ = lock.Close()
		t.Fatal("exclusive job permitted during shared maintenance")
	}
	if err = Restore(ctx, dir, backup); err == nil {
		t.Fatal("restore permitted during offline maintenance")
	}
	if err = first.Close(); err != nil {
		t.Fatal(err)
	}
	if lock, err := AcquireMaintenanceLock(dir, true); err == nil {
		_ = lock.Close()
		t.Fatal("exclusive lock permitted while second reader remains")
	}
	if err = second.Close(); err != nil {
		t.Fatal(err)
	}
	exclusive, err := AcquireMaintenanceLock(dir, true)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = exclusive.Close() })
	if lock, err := AcquireMaintenanceLock(dir, false); err == nil {
		_ = lock.Close()
		t.Fatal("shared maintenance permitted during restore lock")
	}
	if err = exclusive.Close(); err != nil {
		t.Fatal(err)
	}
	service, err := AcquireServiceLock(dir)
	if err != nil {
		t.Fatal(err)
	}
	maintenance, err := AcquireMaintenanceLock(dir, false)
	if err != nil {
		t.Fatal("live service blocked maintenance:", err)
	}
	_ = maintenance.Close()
	_ = service.Close()
	if err = Restore(ctx, dir, backup); err != nil {
		t.Fatal("restore remains blocked after job ended:", err)
	}
	d, err = Open(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	var value string
	if err = d.Read.QueryRowContext(ctx, "SELECT value FROM settings WHERE key='site.name'").Scan(&value); err != nil || value != `"original"` {
		t.Fatalf("restore failed: %s %v", value, err)
	}
}
