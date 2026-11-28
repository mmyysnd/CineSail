package images

import (
	"errors"
	"image"
	"image/jpeg"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"syscall"
	"testing"

	"github.com/mmyysnd/CineSail/internal/plaindir"
)

func testLink(t *testing.T, target, name string) {
	t.Helper()
	if err := os.Symlink(target, name); err != nil {
		const errorPrivilegeNotHeld = syscall.Errno(1314)
		if runtime.GOOS == "windows" && (errors.Is(err, os.ErrPermission) || errors.Is(err, errorPrivilegeNotHeld)) {
			t.Skipf("creating a symlink requires permission: %v", err)
		}
		t.Fatal(err)
	}
}

func TestCacheWithSymlinkedAncestor(t *testing.T) {
	base := t.TempDir()
	physical := filepath.Join(base, "physical")
	if err := os.Mkdir(physical, 0700); err != nil {
		t.Fatal(err)
	}
	alias := filepath.Join(base, "alias")
	testLink(t, physical, alias)
	service := New(filepath.Join(alias, "cache", "images"))
	source := filepath.Join(base, "poster.jpg")
	poster, err := os.Create(source)
	if err != nil {
		t.Fatal(err)
	}
	err = jpeg.Encode(poster, image.NewGray(image.Rect(0, 0, 8, 8)), nil)
	if closeErr := poster.Close(); err != nil || closeErr != nil {
		t.Fatalf("create poster: %v, %v", err, closeErr)
	}
	for range 2 {
		response := httptest.NewRecorder()
		if err := service.ServeWallPoster(t.Context(), response, httptest.NewRequest("GET", "/wall/poster", nil), source, 1); err != nil {
			t.Fatal(err)
		}
		if _, err := jpeg.Decode(response.Body); err != nil {
			t.Fatalf("invalid poster response: %v", err)
		}
	}
	cache := filepath.Join(physical, "cache", "images")
	if entries, err := os.ReadDir(cache); err != nil || len(entries) != 1 {
		t.Fatalf("derived images: %v, %v", entries, err)
	}
	if err := service.Invalidate(t.Context(), source); err != nil {
		t.Fatal(err)
	}
	if entries, err := os.ReadDir(cache); err != nil || len(entries) != 0 {
		t.Fatalf("after invalidation: %v, %v", entries, err)
	}
}

func TestCacheDirectoriesMustNotBeLinks(t *testing.T) {
	for _, component := range []string{"cache", "images"} {
		t.Run(component, func(t *testing.T) {
			base, target := t.TempDir(), t.TempDir()
			parent := filepath.Join(base, "cache")
			path := filepath.Join(parent, "images")
			if component == "cache" {
				testLink(t, target, parent)
			} else {
				if err := os.Mkdir(parent, 0700); err != nil {
					t.Fatal(err)
				}
				testLink(t, target, path)
			}
			service := New(path)
			for _, create := range []bool{false, true} {
				if root, err := service.cacheRoot(create); !errors.Is(err, plaindir.ErrNotDirectory) {
					if root != nil {
						root.Close()
					}
					t.Fatalf("cacheRoot(%t): %v", create, err)
				}
			}
			if err := service.Invalidate(t.Context(), "poster"); !errors.Is(err, plaindir.ErrNotDirectory) {
				t.Fatalf("invalidation: %v", err)
			}
			if entries, err := os.ReadDir(target); err != nil || len(entries) != 0 {
				t.Fatalf("link target changed: %v, %v", entries, err)
			}
		})
	}
}

func TestCachedImageMustBeARegularFile(t *testing.T) {
	cache := t.TempDir()
	if err := os.WriteFile(filepath.Join(cache, "existing.jpg"), nil, 0600); err != nil {
		t.Fatal(err)
	}
	testLink(t, "existing.jpg", filepath.Join(cache, "link.jpg"))
	if file, err := New(cache).lookup("link"); err == nil {
		file.Close()
		t.Fatal("expected a regular cached image")
	}
}
