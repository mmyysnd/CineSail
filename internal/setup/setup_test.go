package setup

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/mmyysnd/CineSail/internal/db"
	"github.com/mmyysnd/CineSail/internal/settings"
)

func TestDirectoryChecksAreReadOnly(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	folder := filepath.Join(root, "movies")
	if err := os.Mkdir(folder, 0700); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(root, "film.strm")
	contents := []byte("https://media.invalid/movie")
	if err := os.WriteFile(file, contents, 0600); err != nil {
		t.Fatal(err)
	}
	check, err := CheckPath(ctx, root)
	if err != nil || !check.Readable || check.Sample.Folders != 1 || check.Sample.Videos != 1 {
		t.Fatalf("check=%+v err=%v", check, err)
	}
	result, err := Browse(ctx, root)
	if err != nil || len(result.Dirs) != 1 || result.Dirs[0].Path != folder {
		t.Fatalf("browse=%+v err=%v", result, err)
	}
	data, err := os.ReadFile(file)
	if err != nil || string(data) != string(contents) {
		t.Fatal("directory check changed media")
	}
	entries, err := os.ReadDir(root)
	if err != nil || len(entries) != 2 {
		t.Fatal("directory check created files")
	}
	if _, err = CheckPath(ctx, "relative"); err == nil {
		t.Fatal("relative path accepted")
	}
	check, err = CheckPath(ctx, file)
	if err != nil || !check.Exists || check.IsDir || check.Readable {
		t.Fatal("file accepted as directory")
	}
}

func TestOptionalLibraryAndInvalidSetup(t *testing.T) {
	ctx := context.Background()
	database, err := db.Open(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()
	store, err := settings.New(ctx, database)
	if err != nil {
		t.Fatal(err)
	}
	s := &Service{Database: database, Settings: store, ProtectedDirs: []string{database.DataDir}}
	var req Request
	_ = json.Unmarshal([]byte(`{"language":"en","theme":"light","admin":{"username":"admin","password":"test-password"},"guest":true}`), &req)
	req.Library = &Library{Name: "Movies", Kind: "movie", Folders: []string{database.DataDir}}
	if _, err = s.Complete(ctx, req, "127.0.0.1", "test"); err == nil {
		t.Fatal("data directory accepted as media")
	}
	var count int
	if err = database.Read.QueryRow("SELECT COUNT(*) FROM users").Scan(&count); err != nil || count != 0 {
		t.Fatal("invalid setup left an account")
	}
	media := t.TempDir()
	req.Library.Folders = []string{media}
	if _, err = s.Complete(ctx, req, "127.0.0.1", "test"); err != nil {
		t.Fatal(err)
	}
	if !store.GetBool("access.guest") || store.GetString("site.language") != "en" || store.GetString("site.theme") != "light" {
		t.Fatal("setup settings not committed")
	}
	var path string
	want, err := filepath.EvalSymlinks(media)
	if err != nil {
		t.Fatal(err)
	}
	if err = database.Read.QueryRow("SELECT path FROM library_folders").Scan(&path); err != nil || path != want {
		t.Fatalf("folder=%s err=%v", path, err)
	}
	if _, err = s.Complete(ctx, req, "127.0.0.1", "test"); err == nil {
		t.Fatal("setup reopened")
	}
}
