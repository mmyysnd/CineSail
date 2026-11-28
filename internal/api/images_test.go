package api

import (
	"context"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/mmyysnd/CineSail/internal/auth"
	"github.com/mmyysnd/CineSail/internal/httpx"
	"github.com/mmyysnd/CineSail/internal/images"
)

func TestImageAPIScopeCachePeopleAndEpisodeFallback(t *testing.T) {
	s, h := fixture(t)
	admin := setupAccount(t, h)
	ctx := context.Background()
	s.Images = images.New(t.TempDir())
	h = httpx.Security(s.Auth.Middleware(s.Router()), nil, nil)
	root := t.TempDir()
	poster := filepath.Join(root, "poster.jpg")
	backdrop := filepath.Join(root, "backdrop.jpg")
	for _, path := range []string{poster, backdrop} {
		f, err := os.Create(path)
		if err != nil {
			t.Fatal(err)
		}
		img := image.NewRGBA(image.Rect(0, 0, 640, 320))
		for y := 0; y < 320; y++ {
			for x := 0; x < 640; x++ {
				img.Set(x, y, color.RGBA{R: 100, G: 150, B: 200, A: 255})
			}
		}
		err = jpeg.Encode(f, img, nil)
		closeErr := f.Close()
		if err != nil || closeErr != nil {
			t.Fatal(err, closeErr)
		}
	}
	_, err := s.Database.Write.ExecContext(ctx, `INSERT INTO libraries(id,name,kind,position,created_at) VALUES(1,'A','series',0,0),(2,'B','movie',1,0);
INSERT INTO items(id,library_id,type,path,title,sort_title,poster,backdrop,art_version,added_at,updated_at,missing_since,parent_id,series_id) VALUES
(1,1,'movie','a','A','a',?,NULL,1,0,0,NULL,NULL,NULL),
(2,2,'movie','b','B','b',?,NULL,1,0,0,NULL,NULL,NULL),
(3,1,'series','show','Show','show',NULL,?,4,0,0,NULL,NULL,NULL),
(4,1,'season','season','Season','season',NULL,NULL,0,0,0,NULL,3,3),
(5,1,'episode','episode','Episode','episode',NULL,NULL,0,0,0,NULL,4,3),
(6,1,'movie','missing','Missing','missing',?,NULL,1,0,0,1,NULL,NULL);
INSERT INTO people(id,name,image) VALUES(1,'Shared person',?),(2,'Hidden person',?),(3,'Missing works',?);
INSERT INTO credits(item_id,person_id,kind) VALUES(1,1,'actor'),(2,1,'actor'),(2,2,'actor'),(6,3,'actor');`, poster, poster, backdrop, poster, poster, poster, poster)
	if err != nil {
		t.Fatal(err)
	}
	policy := auth.DefaultPolicy()
	policy.Libraries = json.RawMessage(`[1]`)
	if err = s.Settings.Set(ctx, "guest.policy", policy); err != nil {
		t.Fatal(err)
	}
	if err = s.Settings.Set(ctx, "access.registration", true); err != nil {
		t.Fatal(err)
	}
	rec := request(h, "POST", "/api/auth/register", `{"username":"reader","displayName":"Reader","password":"reader-password"}`)
	if rec.Code != 200 {
		t.Fatalf("register %d %s", rec.Code, rec.Body.String())
	}
	var reader *http.Cookie
	for _, cookie := range rec.Result().Cookies() {
		if cookie.Name == "cs_session" {
			reader = cookie
		}
	}
	if reader == nil {
		t.Fatal("registered account has no session")
	}
	// A warmed cache must still pass item authorization for every request.
	if rec = request(h, "GET", "/api/images/items/2/poster?w=160", "", admin); rec.Code != 200 {
		t.Fatalf("warm cache %d", rec.Code)
	}
	for _, tc := range []struct {
		path   string
		status int
	}{
		{"/api/images/items/1/poster?w=161", 200}, {"/api/images/items/2/poster?w=160", 404},
		{"/api/images/items/5/thumb?w=320", 200}, {"/api/images/items/6/poster", 404},
		{"/api/images/people/1?w=160", 200}, {"/api/images/people/2?w=160", 404}, {"/api/images/people/3", 404},
		{"/api/images/items/999/poster", 404}, {"/api/images/items/1/logo", 404}, {"/api/images/items/1/poster?w=wrong", 400},
	} {
		rec = request(h, "GET", tc.path, "", reader)
		if rec.Code != tc.status {
			t.Errorf("reader %s = %d %s, want %d", tc.path, rec.Code, rec.Body.String(), tc.status)
		}
		if tc.status != 200 && strings.Contains(rec.Body.String(), root) {
			t.Error("denied response leaked a media path")
		}
	}
	rec = request(h, "GET", "/api/images/items/5/thumb?w=320", "", reader)
	cfg, _, err := image.DecodeConfig(rec.Body)
	if err != nil || cfg.Width != 320 || cfg.Height != 160 {
		t.Fatalf("episode backdrop fallback: %+v %v", cfg, err)
	}
	if !strings.HasPrefix(rec.Header().Get("Cache-Control"), "private,") {
		t.Fatal("closed guest image cache should be private")
	}
	if rec = request(h, "GET", "/api/images/items/1/poster?w=160", ""); rec.Code != 401 {
		t.Fatalf("guest disabled %d", rec.Code)
	}
	if err = s.Settings.Set(ctx, "access.guest", true); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{"/api/images/items/2/poster", "/api/images/people/2"} {
		rec = request(h, "GET", path, "", admin)
		if rec.Code != 200 || rec.Header().Get("Cache-Control") != "private, no-cache" || rec.Header().Get("Vary") != "Cookie" {
			t.Fatalf("signed-in image %s: %d %v", path, rec.Code, rec.Header())
		}
	}
	for _, tc := range []struct{ id, status int }{{1, 200}, {2, 404}} {
		rec = request(h, "GET", fmt.Sprintf("/api/images/items/%d/poster?w=160", tc.id), "")
		if rec.Code != tc.status {
			t.Fatalf("guest scope %d = %d", tc.id, rec.Code)
		}
		if tc.status == 200 && rec.Header().Get("Cache-Control") != "public, no-cache" {
			t.Fatalf("anonymous response must revalidate: %v", rec.Header())
		}
	}
	if err = s.Settings.Set(ctx, "access.guest", false); err != nil {
		t.Fatal(err)
	}
	if rec = request(h, "GET", "/api/images/items/1/poster?w=160", ""); rec.Code != 401 {
		t.Fatalf("closed guest accessed cached image %d", rec.Code)
	}
	for _, route := range s.Router().Routes() {
		if strings.Contains(route.Pattern, "/api/images/") && route.Access != httpx.Browse {
			t.Fatalf("image route level %s", route.Pattern)
		}
	}
}
