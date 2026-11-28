package httpx

import (
	"compress/gzip"
	"crypto/tls"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/andybalholm/brotli"
)

func TestClientIdentification(t *testing.T) {
	list := []string{"127.0.0.0/8", "172.16.0.0/12", "::1/128"}
	tests := []struct{ name, remote, xff, real, proto, forwarded, ip, wantProto string }{
		{"untrusted ignores all", "198.51.100.10:40", "203.0.113.2", "", "https", "for=203.0.113.3;proto=https", "198.51.100.10", "http"},
		{"trusted chain", "127.0.0.1:40", "203.0.113.2, 172.17.0.3, 127.0.0.2", "", "https", "", "203.0.113.2", "https"},
		{"nearest untrusted", "127.0.0.1:40", "192.0.2.9, 198.51.100.2, 172.17.0.2", "", "", "", "198.51.100.2", "http"},
		{"all trusted leftmost", "127.0.0.1:40", "172.17.0.4, 127.0.0.2", "", "", "", "172.17.0.4", "http"},
		{"real ip fallback", "127.0.0.1:40", "", "203.0.113.4", "https", "", "203.0.113.4", "https"},
		{"standard forwarded ipv6", "[::1]:40", "", "", "", `for="[2001:db8::2]:1234";proto=https,for=127.0.0.2`, "2001:db8::2", "https"},
		{"xff precedence", "127.0.0.1:40", "203.0.113.5", "203.0.113.6", "http", "for=203.0.113.7;proto=https", "203.0.113.5", "http"},
		{"malformed chain ignored", "127.0.0.1:40", "203.0.113.2, bad", "", "", "", "127.0.0.1", "http"},
		{"mapped ipv4", "[::ffff:127.0.0.1]:40", "203.0.113.8", "", "", "", "203.0.113.8", "http"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			r := httptest.NewRequest("GET", "http://internal/api/bootstrap", nil)
			r.RemoteAddr = test.remote
			r.Header.Set("X-Forwarded-For", test.xff)
			r.Header.Set("X-Real-IP", test.real)
			r.Header.Set("X-Forwarded-Proto", test.proto)
			r.Header.Set("Forwarded", test.forwarded)
			got := IdentifyClient(r, list)
			if got.IP != test.ip || got.Proto != test.wantProto {
				t.Fatalf("got %+v", got)
			}
		})
	}
	r := httptest.NewRequest("GET", "https://site/api/bootstrap", nil)
	r.TLS = &tls.ConnectionState{}
	if got := IdentifyClient(r, nil); got.Proto != "https" {
		t.Fatal(got)
	}
}

func TestCSRFAndHeaders(t *testing.T) {
	handler := Security(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { WriteJSON(w, 200, map[string]bool{"ok": true}) }), func() []string { return []string{"127.0.0.0/8"} }, []string{"abc="})
	tests := []struct {
		name, method, remote, origin, requested, xfh string
		status                                       int
	}{
		{"read", "GET", "198.51.100.1:20", "https://foreign", "", "", 200},
		{"missing custom header", "POST", "198.51.100.1:20", "http://site", "", "", 403},
		{"same host", "POST", "198.51.100.1:20", "http://site", "CineSail", "", 200},
		{"protocol differs", "POST", "198.51.100.1:20", "https://site", "CineSail", "", 403},
		{"foreign origin", "POST", "198.51.100.1:20", "http://other", "CineSail", "", 403},
		{"null origin", "POST", "198.51.100.1:20", "null", "CineSail", "", 403},
		{"trusted host", "POST", "127.0.0.1:20", "https://external", "CineSail", "external", 200},
		{"untrusted host", "POST", "198.51.100.1:20", "https://external", "CineSail", "external", 403},
		{"origin contains credentials", "POST", "198.51.100.1:20", "http://user@site", "CineSail", "", 403},
		{"no origin cli", "POST", "198.51.100.1:20", "", "CineSail", "", 200},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			r := httptest.NewRequest(test.method, "http://site/api/test", nil)
			r.RemoteAddr = test.remote
			r.Header.Set("Origin", test.origin)
			r.Header.Set("X-Requested-With", test.requested)
			r.Header.Set("X-Forwarded-Host", test.xfh)
			r.Header.Set("X-Forwarded-Proto", "https")
			w := httptest.NewRecorder()
			handler.ServeHTTP(w, r)
			if w.Code != test.status {
				t.Fatalf("status %d: %s", w.Code, w.Body.String())
			}
			for _, head := range []string{"Content-Security-Policy", "X-Content-Type-Options", "Referrer-Policy", "X-Frame-Options"} {
				if w.Header().Get(head) == "" {
					t.Fatal("missing", head)
				}
			}
			if !strings.Contains(w.Header().Get("Content-Security-Policy"), "'sha256-abc='") {
				t.Fatal("missing hash")
			}
			if strings.Contains(test.remote, "127.0.0.1") && w.Header().Get("Strict-Transport-Security") == "" {
				t.Fatal("missing hsts")
			}
		})
	}
}

func TestRequestLogPathHidesPlaybackAndPosterKeys(t *testing.T) {
	for path, want := range map[string]string{
		"/api/playback/start":                "/api/playback/start",
		"/api/playback/session-id/progress":  "/api/playback/:id/progress",
		"/api/stream/session-id/hls/1/0.m4s": "/api/stream/:id/hls/1/0.m4s",
		"/api/console/playback/session-id":   "/api/console/playback/:id",
		"/api/wall/poster-key":               "/api/wall/:id",
		"/api/home":                          "/api/home",
	} {
		if got := requestLogPath(path); got != want {
			t.Errorf("requestLogPath(%q) = %q, want %q", path, got, want)
		}
	}
}

func TestCompression(t *testing.T) {
	body := strings.Repeat("CineSail 影帆 ", 100)
	tests := []struct {
		content, accept, want string
		status                int
	}{
		{"application/json", "gzip", "gzip", 200},
		{"text/html", "gzip;q=0.5, br;q=1", "br", 200},
		{"text/javascript", "br;q=0,gzip;q=1", "gzip", 200},
		{"text/css", "*;q=0.2", "br", 200},
		{"text/plain", "gzip;q=0,br;q=0", "", 200},
		{"video/mp4", "gzip,br", "", 200},
		{"image/svg+xml", "gzip,br", "", 200},
		{"image/jpeg", "gzip,br", "", 200},
		{"text/plain", "gzip,br", "", 206},
	}
	for _, test := range tests {
		t.Run(test.content+test.accept, func(t *testing.T) {
			handler := Security(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.Header().Set("Content-Type", test.content)
				w.Header().Set("Content-Length", "999")
				w.WriteHeader(test.status)
				_, _ = io.WriteString(w, body)
			}), nil, nil)
			r := httptest.NewRequest("GET", "http://site/test", nil)
			r.Header.Set("Accept-Encoding", test.accept)
			w := httptest.NewRecorder()
			handler.ServeHTTP(w, r)
			if got := w.Header().Get("Content-Encoding"); got != test.want {
				t.Fatalf("encoding %q want %q", got, test.want)
			}
			var reader io.Reader = w.Body
			if test.want == "gzip" {
				gz, err := gzip.NewReader(w.Body)
				if err != nil {
					t.Fatal(err)
				}
				defer gz.Close()
				reader = gz
			} else if test.want == "br" {
				reader = brotli.NewReader(w.Body)
			}
			data, err := io.ReadAll(reader)
			if err != nil || string(data) != body {
				t.Fatal("corrupt compressed response", err)
			}
			if test.want != "" && w.Header().Get("Content-Length") != "" {
				t.Fatal("stale length")
			}
		})
	}
}
func TestRecovery(t *testing.T) {
	w := httptest.NewRecorder()
	Security(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { panic("secret") }), nil, nil).ServeHTTP(w, httptest.NewRequest("GET", "http://site/test", nil))
	if w.Code != 500 || strings.Contains(w.Body.String(), "secret") {
		t.Fatalf("%d %s", w.Code, w.Body.String())
	}
}

func TestExplicitRoutesAndPermission(t *testing.T) {
	for _, test := range []struct {
		name, pattern string
		access        Access
	}{{"missing", "GET /api/a", 0}, {"console", "GET /api/console/a", User}} {
		t.Run(test.name, func(t *testing.T) {
			defer func() {
				if recover() == nil {
					t.Fatal("expected rejection")
				}
			}()
			NewRouter(nil).Handle(test.pattern, test.access, func(http.ResponseWriter, *http.Request) {})
		})
	}
	router := NewRouter(nil)
	router.Handle("GET /api/browse", Browse, func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(204) })
	router.Handle("GET /api/console/test", Admin, func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(204) })
	for _, route := range router.Routes() {
		if route.Access == 0 {
			t.Fatal("missing access")
		}
		if strings.Contains(route.Pattern, "/console/") && route.Access != Admin {
			t.Fatal("wrong console access")
		}
	}
	for _, test := range []struct {
		path     string
		identity Identity
		want     int
	}{{"/api/browse", Identity{}, 401}, {"/api/browse", Identity{CanBrowse: true}, 204}, {"/api/console/test", Identity{UserID: 1, Role: "user", CanBrowse: true}, 403}, {"/api/console/test", Identity{UserID: 1, Role: "admin", CanBrowse: true}, 204}, {"/api/browse", Identity{UserID: 1, MustChangePassword: true, CanBrowse: true}, 403}} {
		w := httptest.NewRecorder()
		router.ServeHTTP(w, WithIdentity(httptest.NewRequest("GET", "http://site"+test.path, nil), test.identity))
		if w.Code != test.want {
			t.Fatalf("%s got %d", test.path, w.Code)
		}
	}
}
