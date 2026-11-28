package images

import (
	"context"
	"errors"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"github.com/mmyysnd/CineSail/internal/httpx"
)

func TestSaturatedResizeQueueIsBoundedAndCacheHitsBypassIt(t *testing.T) {
	service := New(t.TempDir())
	if service.limit != max(1, runtime.GOMAXPROCS(0)/2) || service.wait != 10*time.Second {
		t.Fatalf("resize limit=%d timeout=%v", service.limit, service.wait)
	}
	service.limit, service.wait = 1, 15*time.Millisecond
	service.active["held"] = make(chan struct{})
	for _, key := range []string{"other", "held"} {
		_, err := service.image(t.Context(), "unused", key, 160)
		var failure *httpx.APIError
		if !errors.As(err, &failure) || failure.Status != 503 || failure.Code != "busy" || len(service.active) != 1 {
			t.Fatalf("queue result=%v active=%d", err, len(service.active))
		}
	}
	path := filepath.Join(service.cacheDir, "hit.jpg")
	if err := os.WriteFile(path, []byte("already cached"), 0600); err != nil {
		t.Fatal(err)
	}
	cached, err := service.image(t.Context(), "unused", "hit", 160)
	if err != nil || cached == nil {
		t.Fatalf("cache hit waited: %v", err)
	}
	cached.Close()
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := service.image(ctx, "unused", "other", 160); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled request: %v", err)
	}
}

func TestServeResizeTransparencyAndCache(t *testing.T) {
	for _, transparent := range []bool{false, true} {
		t.Run(map[bool]string{false: "opaque", true: "transparent"}[transparent], func(t *testing.T) {
			source := filepath.Join(t.TempDir(), "poster.png")
			img := image.NewNRGBA(image.Rect(0, 0, 800, 400))
			for y := 0; y < 400; y++ {
				for x := 0; x < 800; x++ {
					a := uint8(255)
					if transparent && x < 100 {
						a = 64
					}
					img.SetNRGBA(x, y, color.NRGBA{R: 200, G: 80, B: 30, A: a})
				}
			}
			f, err := os.Create(source)
			if err != nil {
				t.Fatal(err)
			}
			if err = png.Encode(f, img); err != nil {
				t.Fatal(err)
			}
			if err = f.Close(); err != nil {
				t.Fatal(err)
			}
			cache := t.TempDir()
			s := New(cache)
			w := httptest.NewRecorder()
			r := httptest.NewRequest("GET", "/api/images/items/1/poster?w=161", nil)
			if err = s.Serve(context.Background(), w, r, source, 4, true); err != nil {
				t.Fatal(err)
			}
			cfg, format, err := image.DecodeConfig(w.Body)
			if err != nil {
				t.Fatal(err)
			}
			if cfg.Width != 320 || cfg.Height != 160 {
				t.Fatalf("size=%dx%d", cfg.Width, cfg.Height)
			}
			want := "jpeg"
			if transparent {
				want = "png"
			}
			if format != want {
				t.Fatalf("format=%s, want %s", format, want)
			}
			if w.Header().Get("Cache-Control") != "public, no-cache" {
				t.Fatalf("cache header=%s", w.Header().Get("Cache-Control"))
			}
			files, err := os.ReadDir(cache)
			if err != nil || len(files) != 1 {
				t.Fatalf("cache files %d: %v", len(files), err)
			}
			etag := w.Header().Get("ETag")
			w = httptest.NewRecorder()
			r = httptest.NewRequest("GET", "/image?w=161", nil)
			r.Header.Set("If-None-Match", etag)
			if err = s.Serve(context.Background(), w, r, source, 4, false); err != nil {
				t.Fatal(err)
			}
			if w.Code != 304 || w.Header().Get("Cache-Control") != "private, no-cache" {
				t.Fatalf("conditional response=%d %s", w.Code, w.Header().Get("Cache-Control"))
			}
			unrelated := filepath.Join(cache, "unrelated.jpg")
			if err := os.WriteFile(unrelated, []byte("another cached image"), 0600); err != nil {
				t.Fatal(err)
			}
			if err := s.Invalidate(context.Background(), source); err != nil {
				t.Fatal(err)
			}
			files, err = os.ReadDir(cache)
			if err != nil || len(files) != 1 || files[0].Name() != "unrelated.jpg" {
				t.Fatalf("invalidation touched unrelated files: %v %v", files, err)
			}
			if _, err := os.Stat(source); err != nil {
				t.Fatalf("invalidation touched media source: %v", err)
			}
		})
	}
}

func TestImageOriginalFallbackAndWidth(t *testing.T) {
	cache := t.TempDir()
	s := New(cache)
	source := filepath.Join(t.TempDir(), "image.jpg")
	f, err := os.Create(source)
	if err != nil {
		t.Fatal(err)
	}
	if err = jpeg.Encode(f, image.NewRGBA(image.Rect(0, 0, 100, 50)), nil); err != nil {
		t.Fatal(err)
	}
	_ = f.Close()
	w := httptest.NewRecorder()
	r := httptest.NewRequest("GET", "/image?w=1000", nil)
	if err = s.Serve(context.Background(), w, r, source, 0, false); err != nil {
		t.Fatal(err)
	}
	cfg, _, err := image.DecodeConfig(w.Body)
	if err != nil || cfg.Width != 100 {
		t.Fatalf("upscaled original: %v %+v", err, cfg)
	}
	for _, width := range []string{"0", "-1", "abc", "999999999999999999999"} {
		if err = s.Serve(context.Background(), httptest.NewRecorder(), httptest.NewRequest("GET", "/image?w="+width, nil), source, 0, false); err != ErrInvalidWidth {
			t.Fatalf("width %s accepted: %v", width, err)
		}
	}
	unknown := filepath.Join(t.TempDir(), "unknown.webp")
	raw := []byte("unrecognized bitmap")
	if err = os.WriteFile(unknown, raw, 0600); err != nil {
		t.Fatal(err)
	}
	w = httptest.NewRecorder()
	if err = s.Serve(context.Background(), w, httptest.NewRequest("GET", "/image?w=160", nil), unknown, 0, true); err != nil {
		t.Fatal(err)
	}
	if w.Body.String() != string(raw) {
		t.Fatal("unknown image was changed")
	}
	wall := httptest.NewRecorder()
	if err := s.ServeWallPoster(context.Background(), wall, r, unknown, 0); !os.IsNotExist(err) || wall.Body.Len() != 0 {
		t.Fatalf("public poster must not fall back to the original: %v", err)
	}
}

func TestOriginalSizePNGStillUsesOutputFormat(t *testing.T) {
	for _, transparent := range []bool{false, true} {
		for _, width := range []string{"", "?w=2000"} {
			t.Run(map[bool]string{false: "opaque", true: "transparent"}[transparent]+width, func(t *testing.T) {
				source := filepath.Join(t.TempDir(), "source.png")
				img := image.NewNRGBA(image.Rect(0, 0, 100, 50))
				for y := 0; y < 50; y++ {
					for x := 0; x < 100; x++ {
						alpha := uint8(255)
						if transparent && x == 0 {
							alpha = 80
						}
						img.SetNRGBA(x, y, color.NRGBA{R: 200, G: 100, B: 50, A: alpha})
					}
				}
				f, err := os.Create(source)
				if err != nil {
					t.Fatal(err)
				}
				if err = png.Encode(f, img); err != nil {
					t.Fatal(err)
				}
				if err = f.Close(); err != nil {
					t.Fatal(err)
				}
				w := httptest.NewRecorder()
				r := httptest.NewRequest("GET", "/image"+width, nil)
				if err = New(t.TempDir()).Serve(context.Background(), w, r, source, 1, true); err != nil {
					t.Fatal(err)
				}
				cfg, format, err := image.DecodeConfig(w.Body)
				if err != nil {
					t.Fatal(err)
				}
				want := "jpeg"
				if transparent {
					want = "png"
				}
				if format != want || cfg.Width != 100 || cfg.Height != 50 {
					t.Fatalf("format=%s size=%dx%d, want %s 100x50", format, cfg.Width, cfg.Height, want)
				}
			})
		}
	}
}
