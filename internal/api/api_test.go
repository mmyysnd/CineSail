package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/mmyysnd/CineSail/internal/auth"
	"github.com/mmyysnd/CineSail/internal/db"
	"github.com/mmyysnd/CineSail/internal/httpx"
	"github.com/mmyysnd/CineSail/internal/settings"
	"github.com/mmyysnd/CineSail/internal/setup"
)

func fixture(t *testing.T) (*Server, http.Handler) {
	t.Helper()
	ctx := context.Background()
	database, err := db.Open(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { database.Close() })
	store, err := settings.New(ctx, database)
	if err != nil {
		t.Fatal(err)
	}
	accounts := auth.New(database, store)
	s := &Server{Database: database, Settings: store, Auth: accounts, Setup: &setup.Service{Database: database, Settings: store}, Version: "test"}
	return s, httpx.Security(accounts.Middleware(s.Router()), func() []string { return store.GetStrings("network.trusted_proxies") }, nil)
}

func request(handler http.Handler, method, path, body string, cookies ...*http.Cookie) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	r := httptest.NewRequest(method, path, strings.NewReader(body))
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("X-Requested-With", "CineSail")
	for _, cookie := range cookies {
		r.AddCookie(cookie)
	}
	handler.ServeHTTP(rec, r)
	return rec
}

const setupBody = `{"language":"zh-CN","theme":"dark","admin":{"username":"admin","password":"test-password"},"guest":false}`

func setupAccount(t *testing.T, h http.Handler) *http.Cookie {
	t.Helper()
	rec := request(h, "POST", "/api/setup", setupBody)
	if rec.Code != 200 {
		t.Fatalf("setup: %d %s", rec.Code, rec.Body.String())
	}
	for _, cookie := range rec.Result().Cookies() {
		if cookie.Name == "cs_session" {
			return cookie
		}
	}
	t.Fatal("setup did not log in")
	return nil
}

func TestHealth(t *testing.T) {
	_, mux := fixture(t)

	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest("GET", "/api/health", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	var body struct{ Status string }
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if body.Status != "ok" {
		t.Errorf("status field = %q, want ok", body.Status)
	}
}

func TestUnknownAPIPathIsJSON404(t *testing.T) {
	_, mux := fixture(t)
	setupAccount(t, mux)

	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest("GET", "/api/nope", nil))
	if rec.Code != http.StatusNotFound {
		t.Fatalf("status = %d, want 404", rec.Code)
	}
	var body struct {
		Error struct{ Code string }
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if body.Error.Code != "not_found" {
		t.Errorf("error code = %q, want not_found", body.Error.Code)
	}
}

func TestSetupTraditionalChinese(t *testing.T) {
	s, h := fixture(t)
	setupLanguage := func(language string) *httptest.ResponseRecorder {
		return request(h, "POST", "/api/setup", strings.Replace(setupBody, "zh-CN", language, 1))
	}
	for _, tag := range []string{"zh-Hant", "zh-HK", "zh", "fr"} {
		if rec := setupLanguage(tag); rec.Code != 400 || !strings.Contains(rec.Body.String(), `"language"`) {
			t.Fatalf("unsupported language %q: %d %s", tag, rec.Code, rec.Body.String())
		}
	}
	if rec := setupLanguage("zh-TW"); rec.Code != 200 || s.Settings.GetString("site.language") != "zh-TW" {
		t.Fatalf("setup: %d %s", rec.Code, rec.Body.String())
	}
	if boot := request(h, "GET", "/api/bootstrap", ""); !strings.Contains(boot.Body.String(), `"language":"zh-TW"`) {
		t.Fatal(boot.Body.String())
	}
}

func TestSetupIsolationAndConcurrentCompletion(t *testing.T) {
	s, h := fixture(t)
	if rec := request(h, "POST", "/api/auth/login", `{}`); rec.Code != 403 {
		t.Fatalf("business open before setup: %d", rec.Code)
	}
	var wg sync.WaitGroup
	results := make(chan int, 2)
	for range 2 {
		wg.Go(func() { rec := request(h, "POST", "/api/setup", setupBody); results <- rec.Code })
	}
	wg.Wait()
	close(results)
	counts := map[int]int{}
	for status := range results {
		counts[status]++
	}
	if counts[200] != 1 || counts[403] != 1 {
		t.Fatalf("concurrent setup = %v", counts)
	}
	var users, sessions int
	if err := s.Database.Read.QueryRow("SELECT COUNT(*) FROM users").Scan(&users); err != nil {
		t.Fatal(err)
	}
	if err := s.Database.Read.QueryRow("SELECT COUNT(*) FROM sessions").Scan(&sessions); err != nil {
		t.Fatal(err)
	}
	if users != 1 || sessions != 1 {
		t.Fatalf("users=%d sessions=%d", users, sessions)
	}
	for _, path := range []string{"/api/setup", "/api/setup/browse", "/api/setup/check-path", "/api/setup/unknown"} {
		for _, method := range []string{"GET", "POST"} {
			rec := request(h, method, path, `{}`)
			if rec.Code != 403 || !strings.Contains(rec.Body.String(), "setup_closed") {
				t.Errorf("closed %s %s: %d %s", method, path, rec.Code, rec.Body.String())
			}
		}
	}
}

func TestAccountRoundTripAndSafeBootstrap(t *testing.T) {
	s, h := fixture(t)
	cookie := setupAccount(t, h)
	rec := request(h, "GET", "/api/bootstrap", "", cookie)
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), `"canBrowse":true`) {
		t.Fatalf("bootstrap: %s", rec.Body.String())
	}
	for _, secret := range []string{"passwordHash", "password_hash", "$argon2", "cs_session", "/console"} {
		if strings.Contains(rec.Body.String(), secret) {
			t.Errorf("bootstrap leaked %s", secret)
		}
	}
	rec = request(h, "POST", "/api/auth/logout", `{}`, cookie)
	if rec.Code != 204 {
		t.Fatalf("logout: %d", rec.Code)
	}
	rec = request(h, "GET", "/api/bootstrap", "", cookie)
	if strings.Contains(rec.Body.String(), `"canBrowse":true`) {
		t.Fatal("logged-out cookie still valid")
	}
	rec = request(h, "POST", "/api/auth/login", `{"username":"ADMIN","password":"test-password","remember":false}`)
	if rec.Code != 200 {
		t.Fatalf("login %d %s", rec.Code, rec.Body.String())
	}
	if rec = request(h, "POST", "/api/auth/register", `{"username":"member","displayName":"Member","password":"test-password"}`); rec.Code != 403 {
		t.Fatalf("closed registration: %d", rec.Code)
	}
	if err := s.Settings.Set(context.Background(), "access.registration", true); err != nil {
		t.Fatal(err)
	}
	rec = request(h, "POST", "/api/auth/register", `{"username":"member","displayName":"Member","password":"test-password"}`)
	if rec.Code != 200 {
		t.Fatalf("register %d %s", rec.Code, rec.Body.String())
	}
}

func TestBootstrapLibraryVisibility(t *testing.T) {
	s, h := fixture(t)
	cookie := setupAccount(t, h)
	_, err := s.Database.Write.Exec("INSERT INTO libraries(name,kind,position,created_at) VALUES ('A','movie',0,0),('B','video',1,0)")
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	if err = s.Settings.Set(ctx, "access.guest", true); err != nil {
		t.Fatal(err)
	}
	p := auth.DefaultPolicy()
	p.Libraries = json.RawMessage(`[1]`)
	if err = s.Settings.Set(ctx, "guest.policy", p); err != nil {
		t.Fatal(err)
	}
	rec := request(h, "GET", "/api/bootstrap", "")
	if !strings.Contains(rec.Body.String(), `"name":"A"`) || strings.Contains(rec.Body.String(), `"name":"B"`) {
		t.Fatalf("guest scope: %s", rec.Body.String())
	}
	rec = request(h, "GET", "/api/bootstrap", "", cookie)
	if !strings.Contains(rec.Body.String(), `"name":"B"`) {
		t.Fatal("admin did not see all libraries")
	}
	if err = s.Settings.Set(ctx, "access.guest", false); err != nil {
		t.Fatal(err)
	}
	rec = request(h, "GET", "/api/bootstrap", "")
	if !strings.Contains(rec.Body.String(), `"libraries":[]`) {
		t.Fatal("closed guest leaked libraries")
	}
}

func TestInputAndCSRF(t *testing.T) {
	_, h := fixture(t)
	for _, body := range []string{"null", "{} {}", strings.Repeat("x", 70<<10), `{"unknown":true}`} {
		rec := request(h, "POST", "/api/setup", body)
		if rec.Code == 200 {
			t.Errorf("accepted malformed input")
		}
	}
	r := httptest.NewRequest("POST", "/api/setup", strings.NewReader(setupBody))
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, r)
	if rec.Code != 403 || !strings.Contains(rec.Body.String(), "csrf") {
		t.Fatalf("missing csrf: %d", rec.Code)
	}
}

func TestRegisteredRouteLevels(t *testing.T) {
	s, _ := fixture(t)
	for _, route := range s.Router().Routes() {
		if route.Access < httpx.Public || route.Access > httpx.Admin {
			t.Errorf("missing access: %s", route.Pattern)
		}
		if strings.Contains(route.Pattern, "/api/console/") && route.Access != httpx.Admin {
			t.Errorf("console access: %s", route.Pattern)
		}
	}
}
