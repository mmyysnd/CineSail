package main

import (
	"context"
	"errors"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/mmyysnd/CineSail/internal/db"
)

func TestShutdownDeadlineIncludesDeferredCleanup(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	cleanup := make(chan struct{})
	done := make(chan struct{})
	defer func() { close(cleanup); <-done }()
	err := waitForShutdown(ctx, 40*time.Millisecond, func() error {
		defer close(done)
		defer func() { <-cleanup }()
		cancel()
		return nil
	})
	if err == nil || !strings.Contains(err.Error(), "shutdown exceeded") {
		t.Fatalf("cleanup bypassed process shutdown deadline: %v", err)
	}
}

func TestProcessCLI(t *testing.T) {
	if os.Getenv("CINESAIL_TEST_CHILD") == "1" {
		separator := slices.Index(os.Args, "--")
		if separator < 0 {
			t.Fatal("missing CLI arguments")
		}
		os.Exit(run(os.Args[separator+1:]))
	}
}

func TestCrashRestartBackupRestore(t *testing.T) {
	data, library := t.TempDir(), t.TempDir()
	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := strconv.Itoa(listener.Addr().(*net.TCPAddr).Port)
	listener.Close()
	url := "http://127.0.0.1:" + port + "/api/health"
	client := &http.Client{Timeout: time.Second}
	defer client.CloseIdleConnections()
	command := func(args ...string) *exec.Cmd {
		child := exec.CommandContext(t.Context(), os.Args[0], append([]string{"-test.run=^TestProcessCLI$", "--"}, args...)...)
		child.Env = append(os.Environ(), "CINESAIL_TEST_CHILD=1", "CINESAIL_DATA="+data, "CINESAIL_CACHE="+filepath.Join(data, "cache"), "CINESAIL_FFMPEG=", "PATH="+t.TempDir())
		return child
	}
	start := func() func(os.Signal) {
		t.Helper()
		child := command("serve", "--host", "127.0.0.1", "--port", port)
		log, err := os.CreateTemp(t.TempDir(), "server-*.log")
		if err != nil {
			t.Fatal(err)
		}
		child.Stdout, child.Stderr = log, log
		if err = child.Start(); err != nil {
			log.Close()
			t.Fatal(err)
		}
		done := make(chan struct{})
		go func() { _ = child.Wait(); close(done) }()
		t.Cleanup(func() { _ = child.Process.Kill(); <-done; log.Close() })
		deadline := time.Now().Add(20 * time.Second)
		for {
			select {
			case <-done:
				body, _ := os.ReadFile(log.Name())
				t.Fatalf("service exited before health: %s", body)
			default:
			}
			if response, err := client.Get(url); err == nil {
				response.Body.Close()
				if response.StatusCode == http.StatusOK {
					break
				}
			}
			if time.Now().After(deadline) {
				t.Fatal("service did not become healthy")
			}
			time.Sleep(25 * time.Millisecond)
		}
		return func(signal os.Signal) {
			t.Helper()
			if err := child.Process.Signal(signal); err != nil {
				t.Fatal(err)
			}
			select {
			case <-done:
				if signal != os.Kill && !child.ProcessState.Success() {
					t.Fatalf("graceful stop failed: %s", child.ProcessState)
				}
			case <-time.After(10 * time.Second):
				t.Fatalf("service did not stop after %v", signal)
			}
		}
	}
	open := func() *db.DB {
		t.Helper()
		database, err := db.Open(t.Context(), data)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = database.Close() })
		return database
	}
	database := open()
	if _, err = database.Write.Exec(`INSERT INTO settings VALUES('site.name','"before"',1);
		INSERT INTO libraries(id,name,kind,position,watch,created_at) VALUES(1,'Movies','movie',0,0,1);
		INSERT INTO library_folders(library_id,path) VALUES(1,?)`, library); err != nil {
		t.Fatal(err)
	}
	database.Close()
	crash := start()
	backup := filepath.Join(t.TempDir(), "snapshot.db")
	if result, err := command("backup", backup).CombinedOutput(); err != nil {
		t.Fatalf("online backup: %v: %s", err, result)
	}
	if result, err := command("restore", backup).CombinedOutput(); err == nil || !strings.Contains(string(result), "stop the service") {
		t.Fatalf("live restore was not refused: %v: %s", err, result)
	}
	database = open()
	if _, err = database.Write.Exec(`UPDATE settings SET value='"committed"' WHERE key='site.name';
		UPDATE libraries SET scan_state='scanning' WHERE id=1;
		UPDATE task_state SET next_run_at=1 WHERE name='session_cleanup'`); err != nil {
		t.Fatal(err)
	}
	database.Close()
	orphan := filepath.Join(data, "cache", "transcode", "abandoned")
	if err = os.Mkdir(orphan, 0700); err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(orphan, "segment.m4s"), []byte("partial"), 0600); err != nil {
		t.Fatal(err)
	}
	crash(os.Kill)
	if err = os.WriteFile(filepath.Join(library, "Return (2020).mp4"), make([]byte, 1024), 0600); err != nil {
		t.Fatal(err)
	}
	stop := start()
	database = open()
	var name, state string
	if err = database.Read.QueryRow(`SELECT s.value,l.scan_state FROM settings s,libraries l WHERE s.key='site.name' AND l.id=1`).Scan(&name, &state); err != nil || name != `"committed"` || state != "idle" {
		t.Fatalf("restart: name=%q scan=%q err=%v", name, state, err)
	}
	if _, err = os.Stat(orphan); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("abandoned transcode data remained: %v", err)
	}
	if os.Getenv("CINESAIL_RECOVERY_DRILL") == "1" {
		started := time.Now()
		for {
			var added, caughtUp int
			err = database.Read.QueryRow(`SELECT (SELECT count(*) FROM items WHERE title='Return'), (SELECT count(*) FROM task_state WHERE name='session_cleanup' AND last_status='ok' AND next_run_at>1)`).Scan(&added, &caughtUp)
			if err != nil {
				t.Fatal(err)
			}
			if added == 1 && caughtUp == 1 {
				t.Logf("restart scan and missed maintenance completed after %s", time.Since(started).Round(time.Second))
				break
			}
			if time.Since(started) > 6*time.Minute {
				t.Fatalf("catch-up did not finish: added=%d, task=%d", added, caughtUp)
			}
			time.Sleep(time.Second)
		}
	}
	database.Close()
	var signal os.Signal = syscall.SIGTERM
	if runtime.GOOS == "windows" {
		signal = os.Kill
	}
	stop(signal)
	if result, err := command("restore", backup).CombinedOutput(); err != nil {
		t.Fatalf("offline restore: %v: %s", err, result)
	}
	restored := start()
	database = open()
	if err = database.Read.QueryRow("SELECT value FROM settings WHERE key='site.name'").Scan(&name); err != nil || name != `"before"` {
		t.Fatalf("restored name=%q err=%v", name, err)
	}
	database.Close()
	restored(signal)
}
