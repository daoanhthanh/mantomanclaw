package gateway

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

func newStaticFixture(t *testing.T) (root string, h http.Handler) {
	t.Helper()
	root = t.TempDir()
	dir := filepath.Join(root, "diagrams", "foo")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	for name, body := range map[string]string{"bar.html": "<h1>ok</h1>", "evil.js": "alert(1)"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	outside := filepath.Join(t.TempDir(), "secret.html")
	if err := os.WriteFile(outside, []byte("secret"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(dir, "link.html")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Dir(outside), filepath.Join(root, "diagrams", "out")); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(dir, "sub.html"), 0o755); err != nil {
		t.Fatal(err)
	}
	return root, staticSecureHandler(root)
}

func TestStaticSecureHandler(t *testing.T) {
	_, h := newStaticFixture(t)
	cases := []struct {
		name, path string
		want       int
	}{
		{"html ok", "/static/diagrams/foo/bar.html", 200},
		{"dir listing", "/static/diagrams/foo/", 404},
		{"dir root", "/static/", 404},
		{"dir named .html", "/static/diagrams/foo/sub.html", 404},
		{"js blocked", "/static/diagrams/foo/evil.js", 404},
		{"symlink file", "/static/diagrams/foo/link.html", 404},
		{"symlink dir", "/static/diagrams/out/secret.html", 404},
		{"traversal", "/static/../../etc/passwd.html", 404},
		{"encoded traversal", "/static/diagrams/%2e%2e/%2e%2e/x.html", 404},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, "http://x"+tc.path, nil)
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, req)
			if rec.Code != tc.want {
				t.Fatalf("%s: got %d want %d", tc.path, rec.Code, tc.want)
			}
			if rec.Header().Get("X-Content-Type-Options") != "nosniff" ||
				rec.Header().Get("Content-Security-Policy") != staticCSP ||
				rec.Header().Get("Referrer-Policy") != "no-referrer" {
				t.Fatalf("missing security headers: %v", rec.Header())
			}
			if tc.want == 200 {
				if ct := rec.Header().Get("Content-Type"); ct != "text/html; charset=utf-8" {
					t.Fatalf("content-type %q", ct)
				}
				if rec.Body.String() != "<h1>ok</h1>" {
					t.Fatalf("body %q", rec.Body.String())
				}
			}
		})
	}
}

func TestStaticSecureHandler_RejectsPost(t *testing.T) {
	_, h := newStaticFixture(t)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/static/diagrams/foo/bar.html", nil))
	if rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("got %d", rec.Code)
	}
}
