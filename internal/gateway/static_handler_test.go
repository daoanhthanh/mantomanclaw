package gateway

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/nextlevelbuilder/goclaw/internal/config"
)

const staticTestPassword = "static test password"
const staticTestUsername = "staticuser"

func newStaticFixture(t *testing.T) http.Handler {
	t.Helper()
	root := t.TempDir()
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
	// No username restriction — any username is accepted (backward-compatible).
	return staticSecureHandler("", staticTestPassword, root)
}

func TestStaticSecureHandler(t *testing.T) {
	h := newStaticFixture(t)
	cases := []struct {
		name, path string
		want       int
	}{
		{"html ok", "/s/diagrams/foo/bar.html", 200},
		{"dir listing", "/s/diagrams/foo/", 404},
		{"dir root", "/s/", 404},
		{"dir named .html", "/s/diagrams/foo/sub.html", 404},
		{"js blocked", "/s/diagrams/foo/evil.js", 404},
		{"symlink file", "/s/diagrams/foo/link.html", 404},
		{"symlink dir", "/s/diagrams/out/secret.html", 404},
		{"traversal", "/s/../../etc/passwd.html", 404},
		{"encoded traversal", "/s/diagrams/%2e%2e/%2e%2e/x.html", 404},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, "http://x"+tc.path, nil)
			req.SetBasicAuth("static", staticTestPassword)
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
	h := newStaticFixture(t)
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/s/diagrams/foo/bar.html", nil)
	req.SetBasicAuth("static", staticTestPassword)
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("got %d", rec.Code)
	}
}

func TestStaticSecureHandler_UsernameEnforced(t *testing.T) {
	// Reuse the fixture tree but with username checking enabled.
	root := t.TempDir()
	dir := filepath.Join(root, "diagrams", "foo")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "bar.html"), []byte("<h1>ok</h1>"), 0o644); err != nil {
		t.Fatal(err)
	}
	h := staticSecureHandler(staticTestUsername, staticTestPassword, root)

	cases := []struct {
		name, user, pwd string
		want            int
	}{
		{"correct user+pwd", staticTestUsername, staticTestPassword, 200},
		{"wrong user", "other", staticTestPassword, 401},
		{"empty user", "", staticTestPassword, 401},
		{"wrong pwd correct user", staticTestUsername, "wrong", 401},
		{"no auth", "", "", 401},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, "http://x/s/diagrams/foo/bar.html", nil)
			if tc.user != "" || tc.pwd != "" {
				req.SetBasicAuth(tc.user, tc.pwd)
			}
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, req)
			if rec.Code != tc.want {
				t.Fatalf("got %d want %d", rec.Code, tc.want)
			}
		})
	}
}

func TestStaticMuxPassword(t *testing.T) {
	t.Chdir(t.TempDir())
	t.Setenv(staticPasswordEnv, "")
	if err := os.Unsetenv(staticPasswordEnv); err != nil {
		t.Fatal(err)
	}

	dataDir := t.TempDir()
	for file, body := range map[string]string{
		"static/index.html":      "<h1>local</h1>",
		"static/docs/index.html": "<h1>docs</h1>",
		"static/docs/page.html":  "<h1>page</h1>",
		filepath.Join(dataDir, "static", "diagrams", "diagram.html"): "<h1>published</h1>",
	} {
		if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(file, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	newMux := func() *http.ServeMux {
		s := NewServer(config.Default(), nil, nil, nil)
		s.SetStaticDir(dataDir)
		return s.BuildMux()
	}
	request := func(t *testing.T, h http.Handler, method, path, user, password string, status int, body string) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequest(method, path, nil)
		if password != "" || user != "" {
			req.SetBasicAuth(user, password)
		}
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != status || (status == http.StatusOK && rec.Body.String() != body) {
			t.Fatalf("%s %s: got %d %q, want %d %q", method, path, rec.Code, rec.Body, status, body)
		}
		return rec
	}

	request(t, newMux(), http.MethodGet, "/s/", "static", staticTestPassword, http.StatusNotFound, "")
	if err := os.WriteFile(".env", []byte(
		staticUsernameEnv+`="`+staticTestUsername+`"`+"\n"+
			staticPasswordEnv+`="`+staticTestPassword+`"`+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	mux := newMux()
	cases := map[string]string{
		"/s/":                      "<h1>local</h1>",
		"/s/docs/":                 "<h1>docs</h1>",
		"/s/docs/page.html":        "<h1>page</h1>",
		"/s/diagrams/diagram.html": "<h1>published</h1>",
	}
	for path, body := range cases {
		rec := request(t, mux, http.MethodGet, path, "", "", http.StatusUnauthorized, "")
		if rec.Header().Get("WWW-Authenticate") == "" || rec.Header().Get("Cache-Control") != "no-store" {
			t.Fatalf("%s: missing authentication or cache headers: %v", path, rec.Header())
		}
		rec = request(t, mux, http.MethodGet, path, "wronguser", staticTestPassword, http.StatusUnauthorized, "")
		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("%s: wrong username accepted", path)
		}
		rec = request(t, mux, http.MethodGet, path, staticTestUsername, staticTestPassword, http.StatusOK, body)
		if rec.Header().Get("Cache-Control") != "no-store" {
			t.Fatalf("%s: protected content can be cached: %v", path, rec.Header())
		}
	}
	request(t, mux, http.MethodGet, "/s/docs/page.html", "wronguser", "wrong password", http.StatusUnauthorized, "")
	request(t, mux, http.MethodHead, "/s/docs/page.html", staticTestUsername, staticTestPassword, http.StatusOK, "")

	// Username unset (empty) — any username accepted, password still required.
	t.Setenv(staticUsernameEnv, "")
	mux = newMux()
	request(t, mux, http.MethodGet, "/s/", "static", staticTestPassword, http.StatusOK, "<h1>local</h1>")

	t.Setenv(staticPasswordEnv, "process password")
	t.Setenv(staticUsernameEnv, "process user")
	mux = newMux()
	request(t, mux, http.MethodGet, "/s/", "static", "process password", http.StatusUnauthorized, "")
	request(t, mux, http.MethodGet, "/s/", "process user", "wrong password", http.StatusUnauthorized, "")
	request(t, mux, http.MethodGet, "/s/", "process user", "process password", http.StatusOK, "<h1>local</h1>")
	t.Setenv(staticPasswordEnv, "")
	t.Setenv(staticUsernameEnv, "")
	request(t, newMux(), http.MethodGet, "/s/", "static", staticTestPassword, http.StatusNotFound, "")
}
