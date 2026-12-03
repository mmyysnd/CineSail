package images

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func TestInvalidateManyRemovesOnlyDerivedImagesOfTheGivenSources(t *testing.T) {
	cache := t.TempDir()
	s := New(cache)
	sources := filepath.Join(t.TempDir(), "items")
	poster, backdrop, kept := filepath.Join(sources, "1", "plugin-poster.jpg"), filepath.Join(sources, "1", "plugin-backdrop.png"), filepath.Join(sources, "2", "plugin-poster.jpg")
	write := func(name string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(cache, name), []byte("cached"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	for _, name := range []string{
		sourcePrefix(poster) + "3-320.jpg", sourcePrefix(poster) + "3-780.jpg", sourcePrefix(backdrop) + "1-1280.png",
		// 别的图片的缩略图、与缓存无关的文件、还没写完的临时文件都不动。
		sourcePrefix(kept) + "1-320.jpg", "unrelated.jpg", sourcePrefix(poster) + "3-320.tmp",
	} {
		write(name)
	}
	if err := os.Mkdir(filepath.Join(cache, sourcePrefix(poster)+"dir.jpg"), 0700); err != nil {
		t.Fatal(err)
	}
	names := func() []string {
		t.Helper()
		entries, err := os.ReadDir(cache)
		if err != nil {
			t.Fatal(err)
		}
		list := []string{}
		for _, entry := range entries {
			list = append(list, entry.Name())
		}
		slices.Sort(list)
		return list
	}
	before := names()
	// 没有要清的图片：什么都不做，也不去读缓存文件夹。
	cancelled, cancel := context.WithCancel(t.Context())
	cancel()
	if err := s.InvalidateMany(cancelled, nil); err != nil || !slices.Equal(names(), before) {
		t.Fatalf("empty invalidation: %v %v", err, names())
	}
	if err := s.InvalidateMany(t.Context(), []string{poster, backdrop, filepath.Join(sources, "9", "plugin-thumb.jpg")}); err != nil {
		t.Fatal(err)
	}
	want := []string{sourcePrefix(kept) + "1-320.jpg", "unrelated.jpg", sourcePrefix(poster) + "3-320.tmp", sourcePrefix(poster) + "dir.jpg"}
	slices.Sort(want)
	if got := names(); !slices.Equal(got, want) {
		t.Fatalf("left in cache: %v, want %v", got, want)
	}
	// 缓存文件夹还不存在时没有可清的东西。
	if err := New(filepath.Join(cache, "missing")).InvalidateMany(t.Context(), []string{poster}); err != nil {
		t.Fatal(err)
	}
}
