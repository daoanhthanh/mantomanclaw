package gateway

import (
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strings"
)

// staticCSP lets archify's inline <script>/<style> run while the sandbox
// (without allow-same-origin) gives the page an opaque origin, so published
// HTML cannot read gateway cookies/localStorage or call the API as the user.
const staticCSP = "sandbox allow-scripts; default-src 'none'; script-src 'unsafe-inline'; " +
	"style-src 'unsafe-inline'; img-src data:; font-src data:"

// staticSecureHandler serves user-published HTML under /static/ (no auth; see S1).
//   - only *.html (case-insensitive) — everything else 404 (S3)
//   - directories never listed — 404 (S2)
//   - symlinks or paths resolving outside root — 404 (S5)
//   - restrictive security headers on every response
func staticSecureHandler(root string) http.Handler {
	if r, err := filepath.EvalSymlinks(root); err == nil {
		root = r
	}
	fsys := noListingFS{root: root}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Content-Security-Policy", staticCSP)
		h.Set("Referrer-Policy", "no-referrer")

		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		rel, ok := strings.CutPrefix(r.URL.Path, "/static/")
		if !ok || !strings.EqualFold(path.Ext(rel), ".html") {
			http.NotFound(w, r)
			return
		}
		f, err := fsys.Open(rel)
		if err != nil {
			http.NotFound(w, r)
			return
		}
		defer f.Close()
		info, err := f.Stat()
		if err != nil {
			http.NotFound(w, r)
			return
		}
		h.Set("Content-Type", "text/html; charset=utf-8")
		http.ServeContent(w, r, info.Name(), info.ModTime(), f)
	})
}

// noListingFS opens regular files under root only. Directories, symlinks
// (at any path component) and anything escaping root report os.ErrNotExist.
type noListingFS struct{ root string }

func (n noListingFS) Open(name string) (*os.File, error) {
	clean := path.Clean("/" + name)
	if clean == "/" || strings.Contains(name, "\\") {
		return nil, os.ErrNotExist
	}
	full := filepath.Join(n.root, filepath.FromSlash(clean))
	// EvalSymlinks equal to the lexical path ⇒ no symlink in any component.
	real, err := filepath.EvalSymlinks(full)
	if err != nil || real != full {
		return nil, os.ErrNotExist
	}
	if rel, err := filepath.Rel(n.root, real); err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return nil, os.ErrNotExist
	}
	info, err := os.Lstat(real)
	if err != nil || !info.Mode().IsRegular() {
		return nil, os.ErrNotExist
	}
	return os.Open(real)
}
