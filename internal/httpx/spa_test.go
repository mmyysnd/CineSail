package httpx

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"
)

func TestSPA(t *testing.T) {
	root := fstest.MapFS{
		"index.html":        {Data: []byte("<html>app</html>")},
		"assets/app-abc.js": {Data: []byte("console.log(1)")},
		"favicon.svg":       {Data: []byte("<svg/>")},
		".gitkeep":          {Data: []byte("keep")},
	}
	h := SPA(root)

	tests := []struct {
		name, method, path string
		status             int
		body, cache        string
	}{
		{"root serves index", "GET", "/", 200, "<html>app</html>", "no-cache"},
		{"index.html directly", "GET", "/index.html", 200, "<html>app</html>", "no-cache"},
		{"unknown path falls back to index", "GET", "/library/3", 200, "<html>app</html>", "no-cache"},
		{"hashed asset is immutable", "GET", "/assets/app-abc.js", 200, "console.log(1)", "public, max-age=31536000, immutable"},
		{"other file revalidates", "GET", "/favicon.svg", 200, "<svg/>", "no-cache"},
		{"missing asset is 404", "GET", "/assets/missing.js", 404, "", ""},
		{"directory falls back to index", "GET", "/assets", 200, "<html>app</html>", "no-cache"},
		{"path traversal stays inside", "GET", "/../../etc/passwd", 200, "<html>app</html>", "no-cache"},
		{"dotfile is not served", "GET", "/.gitkeep", 200, "<html>app</html>", "no-cache"},
		{"post rejected", "POST", "/", 405, "", ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, httptest.NewRequest(tt.method, tt.path, nil))
			if rec.Code != tt.status {
				t.Fatalf("status = %d, want %d", rec.Code, tt.status)
			}
			if tt.body != "" && !strings.Contains(rec.Body.String(), tt.body) {
				t.Errorf("body = %q, want it to contain %q", rec.Body.String(), tt.body)
			}
			if tt.cache != "" && rec.Header().Get("Cache-Control") != tt.cache {
				t.Errorf("Cache-Control = %q, want %q", rec.Header().Get("Cache-Control"), tt.cache)
			}
		})
	}
}

func TestSPAWithoutBuild(t *testing.T) {
	rec := httptest.NewRecorder()
	SPA(fstest.MapFS{}).ServeHTTP(rec, httptest.NewRequest("GET", "/", nil))
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("status = %d, want 503", rec.Code)
	}
}
