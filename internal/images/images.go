package images

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"io/fs"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"sync"
	"time"

	"github.com/mmyysnd/CineSail/internal/httpx"
)

// ErrInvalidWidth is mapped to a validation response by the API layer.
var ErrInvalidWidth = errors.New("image width must be a positive integer")

// Service renders images into the configured generated-image cache.
// Authorization is performed before calling Serve, including cached responses.
type Service struct {
	cacheDir string
	access   sync.RWMutex
	mu       sync.Mutex
	active   map[string]chan struct{}
	changed  chan struct{}
	limit    int
	wait     time.Duration
}

// New does not create directories until the first cacheable request.
func New(cacheDir string) *Service {
	return &Service{cacheDir: cacheDir, active: make(map[string]chan struct{}), changed: make(chan struct{}), limit: max(1, runtime.GOMAXPROCS(0)/2), wait: 10 * time.Second}
}

// Serve sends a known local image and never accepts source paths from requests.
func (s *Service) Serve(ctx context.Context, w http.ResponseWriter, r *http.Request, source string, version int64, public bool) error {
	width := 0
	if raw := r.URL.Query().Get("w"); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil || n <= 0 {
			return ErrInvalidWidth
		}
		width = bucket(n)
	}
	return s.serve(ctx, w, r, source, version, width, public, true)
}

func (s *Service) ServeWallPoster(ctx context.Context, w http.ResponseWriter, r *http.Request, source string, version int64) error {
	return s.serve(ctx, w, r, source, version, 320, true, false)
}

func (s *Service) serve(ctx context.Context, w http.ResponseWriter, r *http.Request, source string, version int64, width int, public, allowOriginal bool) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	fi, err := os.Stat(source)
	if err != nil {
		return err
	}
	if !fi.Mode().IsRegular() {
		return os.ErrNotExist
	}
	digest := sha256.Sum256([]byte(fmt.Sprintf("%s\x00%d\x00%d\x00%d\x00%d", source, fi.ModTime().UnixNano(), fi.Size(), version, width)))
	key := sourcePrefix(source) + hex.EncodeToString(digest[:])
	output, err := s.image(ctx, source, key, width)
	if err != nil {
		return err
	}
	if output == nil {
		if !allowOriginal {
			return os.ErrNotExist
		}
		output, err = os.Open(source)
		if err != nil {
			return err
		}
	}
	defer output.Close()
	etag := `"` + key + `"`
	privacy := "private"
	if public {
		privacy = "public"
	}
	w.Header().Set("Cache-Control", privacy+", no-cache")
	w.Header().Set("ETag", etag)
	w.Header().Set("Vary", "Cookie")
	if r.Header.Get("If-None-Match") == etag {
		w.WriteHeader(http.StatusNotModified)
		return nil
	}
	info, err := output.Stat()
	if err != nil {
		return err
	}
	http.ServeContent(w, r, filepath.Base(output.Name()), info.ModTime(), output)
	return nil
}

func bucket(n int) int {
	for _, b := range []int{160, 320, 480, 780, 1280, 1920} {
		if n <= b {
			return b
		}
	}
	return 1920
}

func sourcePrefix(source string) string {
	digest := sha256.Sum256([]byte(source))
	return hex.EncodeToString(digest[:16]) + "-"
}

// Invalidate removes derived images for one database-known source.
func (s *Service) Invalidate(ctx context.Context, source string) error {
	return s.InvalidateMany(ctx, []string{source})
}

// InvalidateMany removes derived images for several database-known sources
// while listing the cache directory only once.
func (s *Service) InvalidateMany(ctx context.Context, sources []string) error {
	if len(sources) == 0 {
		return nil
	}
	prefixes := make(map[string]bool, len(sources))
	width := 0
	for _, source := range sources {
		prefix := sourcePrefix(source)
		prefixes[prefix], width = true, len(prefix)
	}
	s.access.Lock()
	defer s.access.Unlock()
	cache, err := s.cacheRoot(false)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	defer cache.Close()
	entries, err := fs.ReadDir(cache.FS(), ".")
	if err != nil {
		return err
	}
	for _, entry := range entries {
		if err := ctx.Err(); err != nil {
			return err
		}
		name := entry.Name()
		if !entry.IsDir() && len(name) > width && prefixes[name[:width]] && (filepath.Ext(name) == ".jpg" || filepath.Ext(name) == ".png") {
			if err := cache.Remove(name); err != nil && !errors.Is(err, os.ErrNotExist) {
				return fmt.Errorf("remove derived image: %w", err)
			}
		}
	}
	return nil
}

func (s *Service) image(ctx context.Context, source, key string, width int) (*os.File, error) {
	queued, cancel := context.WithTimeout(ctx, s.wait)
	defer cancel()
	for {
		if cached, err := s.lookup(key); cached != nil || err != nil {
			return cached, err
		}
		s.mu.Lock()
		changed := s.active[key]
		if changed == nil && len(s.active) < s.limit {
			s.active[key] = make(chan struct{})
			s.mu.Unlock()
			defer func() {
				s.mu.Lock()
				close(s.active[key])
				delete(s.active, key)
				close(s.changed)
				s.changed = make(chan struct{})
				s.mu.Unlock()
			}()
			s.access.RLock()
			defer s.access.RUnlock()
			if cached, err := s.lookup(key); cached != nil || err != nil {
				return cached, err
			}
			return s.render(ctx, source, key, width)
		}
		if changed == nil {
			changed = s.changed
		}
		s.mu.Unlock()
		select {
		case <-changed:
		case <-queued.Done():
			if err := ctx.Err(); err != nil {
				return nil, err
			}
			return nil, &httpx.APIError{Status: 503, Code: "busy", Message: "image processing is busy", RetryAfter: 1}
		}
	}
}

func (s *Service) render(ctx context.Context, source, key string, width int) (*os.File, error) {
	f, err := os.Open(source)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	cfg, _, err := image.DecodeConfig(f)
	if err != nil {
		return nil, nil
	}
	if cfg.Width <= 0 || cfg.Height <= 0 || cfg.Width > 12000 || cfg.Height > 12000 || int64(cfg.Width)*int64(cfg.Height) > 64_000_000 {
		return nil, nil
	}
	if _, err = f.Seek(0, 0); err != nil {
		return nil, err
	}
	img, _, err := image.Decode(f)
	if err != nil {
		return nil, nil
	}
	if width == 0 || width > cfg.Width {
		width = cfg.Width
	}
	if err = ctx.Err(); err != nil {
		return nil, err
	}
	alpha := false
	if opaque, ok := img.(interface{ Opaque() bool }); ok {
		alpha = !opaque.Opaque()
	} else {
		bounds := img.Bounds()
		for y := bounds.Min.Y; y < bounds.Max.Y && !alpha; y++ {
			for x := bounds.Min.X; x < bounds.Max.X; x++ {
				_, _, _, a := img.At(x, y).RGBA()
				if a != 65535 {
					alpha = true
					break
				}
			}
		}
	}
	output := img
	if width < cfg.Width {
		output = resize(img, width)
	}
	ext := ".jpg"
	if alpha {
		ext = ".png"
	}
	cache, err := s.cacheRoot(true)
	if err != nil {
		return nil, err
	}
	defer cache.Close()
	name := ".image-" + rand.Text()
	temp, err := cache.OpenFile(name, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return nil, err
	}
	defer cache.Remove(name)
	if alpha {
		err = png.Encode(temp, output)
	} else {
		err = jpeg.Encode(temp, output, &jpeg.Options{Quality: 82})
	}
	closeErr := temp.Close()
	if err != nil {
		return nil, err
	}
	if closeErr != nil {
		return nil, closeErr
	}
	if err = cache.Rename(name, key+ext); err != nil {
		return nil, err
	}
	return cache.Open(key + ext)
}

// Bilinear sampling preserves alpha and provides smooth poster edges without a dependency.
func resize(src image.Image, width int) *image.NRGBA {
	b := src.Bounds()
	height := max(1, int(math.Round(float64(b.Dy())*float64(width)/float64(b.Dx()))))
	dst := image.NewNRGBA(image.Rect(0, 0, width, height))
	for y := 0; y < height; y++ {
		sy := (float64(y)+0.5)*float64(b.Dy())/float64(height) - 0.5
		y0 := max(0, int(math.Floor(sy)))
		y1 := min(b.Dy()-1, y0+1)
		dy := math.Max(0, sy-float64(y0))
		for x := 0; x < width; x++ {
			sx := (float64(x)+0.5)*float64(b.Dx())/float64(width) - 0.5
			x0 := max(0, int(math.Floor(sx)))
			x1 := min(b.Dx()-1, x0+1)
			dx := math.Max(0, sx-float64(x0))
			c00 := color.NRGBAModel.Convert(src.At(b.Min.X+x0, b.Min.Y+y0)).(color.NRGBA)
			c10 := color.NRGBAModel.Convert(src.At(b.Min.X+x1, b.Min.Y+y0)).(color.NRGBA)
			c01 := color.NRGBAModel.Convert(src.At(b.Min.X+x0, b.Min.Y+y1)).(color.NRGBA)
			c11 := color.NRGBAModel.Convert(src.At(b.Min.X+x1, b.Min.Y+y1)).(color.NRGBA)
			blend := func(a, b, c, d uint8) uint8 {
				return uint8(math.Round((1-dy)*((1-dx)*float64(a)+dx*float64(b)) + dy*((1-dx)*float64(c)+dx*float64(d))))
			}
			dst.SetNRGBA(x, y, color.NRGBA{R: blend(c00.R, c10.R, c01.R, c11.R), G: blend(c00.G, c10.G, c01.G, c11.G), B: blend(c00.B, c10.B, c01.B, c11.B), A: blend(c00.A, c10.A, c01.A, c11.A)})
		}
	}
	return dst
}
