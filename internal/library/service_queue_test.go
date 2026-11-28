package library

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/mmyysnd/CineSail/internal/db"
	"github.com/mmyysnd/CineSail/internal/scanner"
	"github.com/mmyysnd/CineSail/internal/settings"
)

type scanAfterCommit struct {
	*scanner.Engine
	hook func(context.Context) error
}

func (scan *scanAfterCommit) Reconfigure(ctx context.Context, id int64) error {
	if scan.hook != nil {
		return scan.hook(ctx)
	}
	return scan.Engine.Reconfigure(ctx, id)
}

func queueFixture(t *testing.T) (*Service, *scanAfterCommit, string) {
	t.Helper()
	service, _, root := serviceFixture(t)
	store, err := settings.New(t.Context(), service.Database)
	if err != nil {
		t.Fatal(err)
	}
	scan := &scanAfterCommit{Engine: scanner.NewEngine(service.Database, store, scanner.Options{DisableMedia: true, StartupDelay: time.Hour})}
	service.Scanner = scan
	return service, scan, root
}

func awaitQueue(t *testing.T, check func() bool) {
	t.Helper()
	until := time.Now().Add(10 * time.Second)
	for time.Now().Before(until) {
		if check() {
			return
		}
		time.Sleep(15 * time.Millisecond)
	}
	t.Fatal("timed out waiting for library work")
}

func waitForFile(t *testing.T, database *db.DB, id int64, path string) {
	t.Helper()
	path = physicalTestPath(t, path)
	awaitQueue(t, func() bool {
		var ready bool
		return database.Read.QueryRow(`SELECT scan_state='idle' AND EXISTS(SELECT 1 FROM media_files f JOIN items i ON i.id=f.item_id WHERE i.library_id=? AND f.path=? AND f.missing_since IS NULL) FROM libraries WHERE id=?`, id, path, id).Scan(&ready) == nil && ready
	})
}

func TestCommittedLibraryScanSurvivesBusyWriterAndRollback(t *testing.T) {
	service, scan, first := queueFixture(t)
	if err := scan.Start(t.Context()); err != nil {
		t.Fatal(err)
	}
	defer scan.Close()
	second := t.TempDir()
	write := func(root, name string) string {
		t.Helper()
		path := filepath.Join(root, name)
		if err := os.WriteFile(path, []byte(name), 0600); err != nil {
			t.Fatal(err)
		}
		return path
	}
	firstFile := write(first, "First.mp4")
	secondFile := write(second, "Second.mp4")
	var writer *db.WriteTx
	defer func() {
		if writer != nil {
			_ = writer.Rollback()
		}
	}()
	scan.hook = func(context.Context) error {
		var err error
		writer, err = service.Database.Write.BeginTx(t.Context(), nil)
		if err != nil {
			t.Fatal(err)
		}
		return errors.New("watch setup interrupted")
	}
	watch := false
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
	lib, err := service.Create(ctx, Input{Name: "Video", Kind: "video", Folders: []string{first}, Watch: &watch})
	cancel()
	if err != nil || lib.ScanState != "queued" {
		t.Fatalf("create did not publish committed scan: %+v, %v", lib, err)
	}
	if err := writer.Rollback(); err != nil {
		t.Fatal(err)
	}
	waitForFile(t, service.Database, lib.ID, firstFile)
	baseline := service.Database.Write.Stats().WaitDuration
	ctx, cancel = context.WithTimeout(t.Context(), 2*time.Second)
	updated, err := service.Update(ctx, lib.ID, Input{Name: "Video", Folders: []string{second}})
	cancel()
	if err != nil || updated.ScanState != "queued" || len(updated.Folders) != 1 || updated.Folders[0] != physicalTestPath(t, second) {
		t.Fatalf("update did not publish committed scan: %+v, %v", updated, err)
	}
	awaitQueue(t, func() bool { return service.Database.Write.Stats().WaitDuration-baseline >= 5*time.Second })
	if err := writer.Rollback(); err != nil {
		t.Fatal(err)
	}
	waitForFile(t, service.Database, lib.ID, secondFile)
	scan.hook = nil
	for _, operation := range []string{"update", "delete"} {
		newFile := write(second, operation+".mp4")
		action := "UPDATE OF name"
		if operation == "delete" {
			action = "DELETE"
		}
		if _, err := service.Database.Write.Exec(`CREATE TRIGGER fail_mutation BEFORE ` + action + ` ON libraries BEGIN SELECT RAISE(ABORT,'injected failure'); END`); err != nil {
			t.Fatal(err)
		}
		if operation == "delete" {
			err = service.Delete(t.Context(), lib.ID)
		} else {
			_, err = service.Update(t.Context(), lib.ID, Input{Name: "Changed", Folders: []string{first}})
		}
		if err == nil {
			t.Fatal("mutation unexpectedly committed")
		}
		waitForFile(t, service.Database, lib.ID, newFile)
		if _, err := service.Database.Write.Exec("DROP TRIGGER fail_mutation"); err != nil {
			t.Fatal(err)
		}
	}
	if err := service.Delete(t.Context(), lib.ID); err != nil {
		t.Fatal(err)
	}
	if err := scan.Queue(t.Context(), lib.ID, false); !errors.Is(err, sql.ErrNoRows) {
		t.Fatalf("deleted library still accepts scans: %v", err)
	}
}

func TestCommittedQueuedLibraryResumesOnRestart(t *testing.T) {
	service, scan, root := queueFixture(t)
	service.Scanner = nil
	path := filepath.Join(root, "Restart.mp4")
	if err := os.WriteFile(path, []byte("movie"), 0600); err != nil {
		t.Fatal(err)
	}
	lib, err := service.Create(t.Context(), Input{Name: "Restart", Kind: "video", Folders: []string{root}})
	if err != nil || lib.ScanState != "queued" {
		t.Fatalf("committed queue: %+v %v", lib, err)
	}
	if err := scan.Start(t.Context()); err != nil {
		t.Fatal(err)
	}
	defer scan.Close()
	waitForFile(t, service.Database, lib.ID, path)
}
