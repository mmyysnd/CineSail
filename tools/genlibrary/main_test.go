package main

import (
	"io/fs"
	"os"
	"path/filepath"
	"testing"
)

func TestGenerate(t *testing.T) {
	root := filepath.Join(t.TempDir(), "scale")
	if err := generate(root, 3, 41); err != nil {
		t.Fatal(err)
	}
	count := 0
	if err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return err
		}
		info, err := entry.Info()
		if err == nil && info.Size() != 1024 {
			t.Errorf("%s: %d bytes", path, info.Size())
		}
		count++
		return err
	}); err != nil || count != 44 {
		t.Fatalf("files=%d err=%v", count, err)
	}
	if _, err := os.Stat(filepath.Join(root, "series", "航程 S00002", "Season 01", "航程 S00002 S01E01.mkv")); err != nil {
		t.Fatal(err)
	}
	if err := generate(root, 1, 1); err == nil {
		t.Fatal("accepted an existing directory")
	}
}
