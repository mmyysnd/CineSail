package db

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestWriteQueueTimesOutWithoutTruncatingTransactions(t *testing.T) {
	database := openTest(t)
	pool := database.Write
	if pool.wait != 5*time.Second {
		t.Fatalf("writer wait = %s", pool.wait)
	}
	pool.wait = 40 * time.Millisecond
	transaction, err := pool.BeginTx(t.Context(), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer transaction.Rollback()
	if _, err = pool.ExecContext(t.Context(), `INSERT INTO settings VALUES('queued','1',0)`); !IsBusy(fmt.Errorf("request: %w", err)) {
		t.Fatalf("queued write: %v", err)
	}
	if _, err = pool.BeginTx(t.Context(), nil); !IsBusy(err) {
		t.Fatalf("queued transaction: %v", err)
	}
	canceled, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err = pool.Conn(canceled); !errors.Is(err, context.Canceled) || IsBusy(err) {
		t.Fatalf("caller cancellation classified as busy: %v", err)
	}
	if _, err = transaction.ExecContext(t.Context(), `INSERT INTO settings VALUES('completed','1',0)`); err != nil {
		t.Fatalf("running transaction expired after a queue timeout: %v", err)
	}
	if err = transaction.Commit(); err != nil {
		t.Fatal(err)
	}
	var count int
	if err = database.Read.QueryRow("SELECT count(*) FROM settings WHERE key IN ('queued','completed')").Scan(&count); err != nil || count != 1 {
		t.Fatalf("queued write committed: count=%d err=%v", count, err)
	}
}

func TestExternalWriterLockIsBusy(t *testing.T) {
	database := openTest(t)
	other, err := sql.Open("sqlite", dsn(database.Path, false))
	if err != nil {
		t.Fatal(err)
	}
	defer other.Close()
	owner, err := other.BeginTx(t.Context(), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer owner.Rollback()
	if _, err = database.Write.Exec("PRAGMA busy_timeout(30)"); err != nil {
		t.Fatal(err)
	}
	if _, err = database.Write.Exec("INSERT INTO settings VALUES('test','1',0)"); !IsBusy(fmt.Errorf("write: %w", err)) {
		t.Fatalf("external lock: %v", err)
	}
	if err = owner.Rollback(); err != nil {
		t.Fatal(err)
	}
	if _, err = database.Write.Exec("INSERT INTO settings VALUES('test','1',0)"); err != nil {
		t.Fatalf("after external unlock: %v", err)
	}
	if _, err = database.Write.Exec("INSERT INTO settings VALUES('test','2',0)"); err == nil || IsBusy(err) {
		t.Fatalf("constraint error classified as busy: %v", err)
	}
}

func TestOnlineBackupDoesNotOccupyWriter(t *testing.T) {
	database := openTest(t)
	if _, err := database.Write.Exec("INSERT INTO settings VALUES('snapshot','1',0)"); err != nil {
		t.Fatal(err)
	}
	transaction, err := database.Write.BeginTx(t.Context(), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer transaction.Rollback()
	if _, err = transaction.Exec("UPDATE settings SET value='2' WHERE key='snapshot'"); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 4*time.Second)
	defer cancel()
	path, err := database.Backup(ctx, "", "manual")
	if err != nil {
		t.Fatal(err)
	}
	backup, err := sql.Open("sqlite", dsn(path, true)+"&immutable=1")
	if err != nil {
		t.Fatal(err)
	}
	defer backup.Close()
	var value string
	if err = backup.QueryRow("SELECT value FROM settings WHERE key='snapshot'").Scan(&value); err != nil || value != "1" {
		t.Fatalf("backup included an uncommitted write: %s %v", value, err)
	}
	if err = transaction.Commit(); err != nil {
		t.Fatal(err)
	}
}

func TestCorruptionRecommendsVerifiedBackupAndNeverStartsOver(t *testing.T) {
	database := openTest(t)
	backup, err := database.Backup(t.Context(), "", "manual")
	if err != nil {
		t.Fatal(err)
	}
	database.Close()
	invalid := filepath.Join(database.DataDir, "backups", "cinesail-20990101-010000.db")
	if err = os.WriteFile(invalid, nil, 0600); err != nil {
		t.Fatal(err)
	}
	for _, contents := range []string{"", "damaged database"} {
		if err = os.WriteFile(database.Path, []byte(contents), 0600); err != nil {
			t.Fatal(err)
		}
		if opened, err := Open(t.Context(), database.DataDir); err == nil {
			opened.Close()
			t.Fatal("corrupted database opened")
		} else if !strings.Contains(err.Error(), `cinesail restore "`+backup+`" --data "`+database.DataDir+`"`) || strings.Contains(err.Error(), invalid) {
			t.Fatalf("bad recovery instructions: %s", err)
		}
		if got, err := os.ReadFile(database.Path); err != nil || string(got) != contents {
			t.Fatalf("damaged file was changed: %s %v", got, err)
		}
	}
	if err := Restore(t.Context(), database.DataDir, invalid); err == nil {
		t.Fatal("empty backup replaced a database")
	}
	if err := os.Remove(backup); err != nil {
		t.Fatal(err)
	}
	if opened, err := Open(t.Context(), database.DataDir); err == nil {
		opened.Close()
		t.Fatal("corrupted database opened without a backup")
	} else if !strings.Contains(err.Error(), "no usable local backup") {
		t.Fatalf("missing external recovery guidance: %s", err)
	}
}

func TestInterruptedRestoreCannotReopenSetup(t *testing.T) {
	database := openTest(t)
	if _, err := database.Write.Exec("INSERT INTO settings VALUES('setup.completed_at','123',123)"); err != nil {
		t.Fatal(err)
	}
	backup, err := database.Backup(t.Context(), "", "manual")
	if err != nil {
		t.Fatal(err)
	}
	database.Close()
	archive := database.Path + ".replaced-20261128-120000"
	if err = os.Rename(database.Path, archive); err != nil {
		t.Fatal(err)
	}
	if got, err := Open(t.Context(), database.DataDir); err == nil {
		got.Close()
		t.Fatal("missing database replaced with a new site")
	} else if !strings.Contains(err.Error(), backup) {
		t.Fatalf("no recovery instructions: %v", err)
	}
	if _, err = os.Stat(database.Path); !os.IsNotExist(err) {
		t.Fatalf("empty database was created: %v", err)
	}
	if err = Restore(t.Context(), database.DataDir, backup); err != nil {
		t.Fatal(err)
	}
	restored, err := Open(t.Context(), database.DataDir)
	if err != nil {
		t.Fatal(err)
	}
	defer restored.Close()
	var marker string
	if err = restored.Read.QueryRow("SELECT value FROM settings WHERE key='setup.completed_at'").Scan(&marker); err != nil || marker != "123" {
		t.Fatalf("initialization marker lost: %s %v", marker, err)
	}
}
