package gateway

import (
	"crypto/sha256"
	"crypto/subtle"
	"errors"
	"io/fs"
	"log/slog"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strings"

	"github.com/joho/godotenv"
)

// staticCSP lets archify's inline <script>/<style> run while the sandbox
// (without allow-same-origin) gives the page an opaque origin, so published
// HTML cannot read gateway cookies/localStorage or call the API as the user.
const staticCSP = "sandbox allow-scripts; default-src 'none'; script-src 'unsafe-inline'; " +
	"style-src 'unsafe-inline'; img-src data:; font-src data:"

const staticPasswordEnv = "MANTOMANAGENT_STATIC_RESOURCE_PWD"
const staticUsernameEnv = "MANTOMANAGENT_STATIC_RESOURCE_USR"

func loadStaticPassword() string {
	if password, ok := os.LookupEnv(staticPasswordEnv); ok {
		return password
	}
	values, err := godotenv.Read(".env")
	if err != nil {
		if !errors.Is(err, fs.ErrNotExist) {
			// Dotenv parse errors may contain secret values.
			slog.Warn("security.static: could not read .env; /s/ disabled")
		}
		return ""
	}
	return values[staticPasswordEnv]
}

func loadStaticUsername() string {
	if username, ok := os.LookupEnv(staticUsernameEnv); ok {
		return username
	}
	values, err := godotenv.Read(".env")
	if err != nil {
		return ""
	}
	return values[staticUsernameEnv]
}

// staticSecureHandler serves only HTML, with no directory listings or symlinks.
// When username is non-empty, Basic Auth must supply that exact username in
// addition to the password. When username is empty, any username is accepted
// (backward-compatible behaviour).
func staticSecureHandler(username, password string, roots ...string) http.Handler {
	if password == "" {
		return http.NotFoundHandler()
	}
	wantPwd := sha256.Sum256([]byte(password))
	var wantUsr [sha256.Size]byte
	checkUsr := username != ""
	if checkUsr {
		wantUsr = sha256.Sum256([]byte(username))
	}
	filesystems := make([]noListingFS, 0, len(roots))
	for _, root := range roots {
		root, err := filepath.Abs(root)
		if err != nil {
			continue
		}
		if r, err := filepath.EvalSymlinks(root); err == nil {
			root = r
		}
		filesystems = append(filesystems, noListingFS{root: root})
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Content-Security-Policy", staticCSP)
		h.Set("Referrer-Policy", "no-referrer")
		h.Set("Cache-Control", "no-store")

		gotUsr, gotPwd, ok := r.BasicAuth()
		if ok {
			gotPwdHash := sha256.Sum256([]byte(gotPwd))
			ok = subtle.ConstantTimeCompare(gotPwdHash[:], wantPwd[:]) == 1
			if ok && checkUsr {
				gotUsrHash := sha256.Sum256([]byte(gotUsr))
				ok = subtle.ConstantTimeCompare(gotUsrHash[:], wantUsr[:]) == 1
			}
		}
		if !ok {
			h.Set("WWW-Authenticate", `Basic realm="Static resources", charset="UTF-8"`)
			http.Error(w, "Unauthorized", http.StatusUnauthorized)
			return
		}

		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			h.Set("Allow", "GET, HEAD")
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		rel, ok := strings.CutPrefix(r.URL.Path, "/s/")
		if !ok {
			http.NotFound(w, r)
			return
		}
		if rel == "" || strings.HasSuffix(rel, "/") {
			rel += "index.html"
		}
		if !fs.ValidPath(rel) || strings.Contains(rel, "\\") || !strings.EqualFold(path.Ext(rel), ".html") {
			http.NotFound(w, r)
			return
		}
		for _, fsys := range filesystems {
			f, err := fsys.Open(rel)
			if err != nil {
				continue
			}
			defer f.Close()
			info, err := f.Stat()
			if err != nil {
				http.NotFound(w, r)
				return
			}
			h.Set("Content-Type", "text/html; charset=utf-8")
			http.ServeContent(w, r, info.Name(), info.ModTime(), f)
			return
		}
		http.NotFound(w, r)
	})
}

// noListingFS opens regular files under root only. Directories, symlinks
// (at any path component) and anything escaping root report os.ErrNotExist.
type noListingFS struct{ root string }

func (n noListingFS) Open(name string) (*os.File, error) {
	full := filepath.Join(n.root, filepath.FromSlash(name))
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
