package api

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/mmyysnd/CineSail/internal/httpx"
	"github.com/mmyysnd/CineSail/internal/library"
)

type libraryScanStub struct {
	count    int
	full     bool
	cancelID int64
}

func (s *libraryScanStub) Queue(_ context.Context, _ int64, full bool) error {
	s.count++
	s.full = full
	return nil
}
func (s *libraryScanStub) Cancel(_ context.Context, id int64) error { s.cancelID = id; return nil }
func (s *libraryScanStub) Status(_ int64) any                       { return map[string]any{"phase": "idle"} }

func TestLibraryManagementAPIAndIsolation(t *testing.T) {
	s, h := fixture(t)
	cookie := setupAccount(t, h)
	scan := &libraryScanStub{}
	s.Libraries = &library.Service{Database: s.Database, ProtectedDirs: []string{s.Database.DataDir}, Scanner: scan}
	router := httpx.NewRouter(nil)
	s.registerLibraries(router)
	h = httpx.Security(s.Auth.Middleware(router), nil, nil)
	root := t.TempDir()
	raw, _ := json.Marshal(map[string]any{"name": "电影", "kind": "movie", "folders": []string{root}, "watch": false})
	rec := request(h, "POST", "/api/console/libraries", string(raw), cookie)
	if rec.Code != 200 {
		t.Fatalf("create %d %s", rec.Code, rec.Body.String())
	}
	var l library.Library
	if err := json.Unmarshal(rec.Body.Bytes(), &l); err != nil {
		t.Fatal(err)
	}
	if l.ID < 1 || l.Watch || scan.count != 1 {
		t.Fatalf("created %+v count=%d", l, scan.count)
	}
	idPath := fmt.Sprintf("/api/console/libraries/%d", l.ID)
	for _, path := range []string{"/api/console/libraries", idPath, idPath + "/scan", "/api/console/fs?path="} {
		rec = request(h, "GET", path, "")
		if rec.Code != 401 {
			t.Fatalf("anonymous %s %d", path, rec.Code)
		}
		r := httptest.NewRequest("GET", path, nil)
		r = httpx.WithIdentity(r, httpx.Identity{UserID: 999, Role: "user", CanBrowse: true})
		out := httptest.NewRecorder()
		router.ServeHTTP(out, r)
		if out.Code != 403 || strings.Contains(out.Body.String(), root) {
			t.Fatalf("ordinary user %s %d %s", path, out.Code, out.Body.String())
		}
	}
	rec = request(h, "GET", "/api/console/libraries", "", cookie)
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), `"total":1`) {
		t.Fatalf("list %d %s", rec.Code, rec.Body.String())
	}
	if rec = request(h, "PUT", "/api/console/libraries/order", fmt.Sprintf(`{"ids":[%d]}`, l.ID), cookie); rec.Code != 204 {
		t.Fatalf("order %d %s", rec.Code, rec.Body.String())
	}
	if rec = request(h, "POST", idPath+"/scan", `{"full":true}`, cookie); rec.Code != 200 || !scan.full {
		t.Fatalf("scan %d %s", rec.Code, rec.Body.String())
	}
	if rec = request(h, "GET", idPath+"/scan", "", cookie); rec.Code != 200 || !strings.Contains(rec.Body.String(), `"progress":{"phase":"idle"}`) {
		t.Fatalf("state %d %s", rec.Code, rec.Body.String())
	}
	if rec = request(h, "POST", "/api/console/scan", `{}`, cookie); rec.Code != 204 {
		t.Fatalf("scan all %d %s", rec.Code, rec.Body.String())
	}
	if rec = request(h, "GET", "/api/console/libraries/not-an-id", "", cookie); rec.Code != 400 {
		t.Fatalf("bad id %d", rec.Code)
	}
	if rec = request(h, "POST", "/api/console/libraries", `{"name":"bad","kind":"movie","folders":[],"other":true}`, cookie); rec.Code != 400 {
		t.Fatalf("unknown fields %d", rec.Code)
	}
	if rec = request(h, "DELETE", idPath, "", cookie); rec.Code != 204 || scan.cancelID != l.ID {
		t.Fatalf("delete %d %s", rec.Code, rec.Body.String())
	}
	if rec = request(h, "GET", idPath, "", cookie); rec.Code != 404 {
		t.Fatalf("deleted %d", rec.Code)
	}
	for _, route := range router.Routes() {
		if route.Access != httpx.Admin {
			t.Fatalf("unprotected management route %s", route.Pattern)
		}
	}
}
