package cmd

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestRouteNormalizeSlug(t *testing.T) {
	for in, want := range map[string]string{
		"My Diagram.html":    "my-diagram",
		"archify-skill.HTML": "archify-skill",
		"__x__.html":         "x",
		"../../etc.html":     "etc",
	} {
		if got := normalizeRouteSlug(in); got != want {
			t.Errorf("normalizeRouteSlug(%q)=%q want %q", in, got, want)
		}
	}
}

func TestRoutePublishHTML(t *testing.T) {
	srcDir, dataDir := t.TempDir(), t.TempDir()
	src := filepath.Join(srcDir, "My Diagram.html")
	if err := os.WriteFile(src, []byte("<p>x</p>"), 0o644); err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 11, 28, 6, 36, 0, 0, time.UTC)

	name, err := publishHTML(src, dataDir, "foo", "", now)
	if err != nil {
		t.Fatal(err)
	}
	if name != "my-diagram-20261128-063600.html" {
		t.Fatalf("name %q", name)
	}
	got, err := os.ReadFile(filepath.Join(dataDir, "static", "diagrams", "foo", name))
	if err != nil || string(got) != "<p>x</p>" {
		t.Fatalf("copy: %v %q", err, got)
	}
	// O_EXCL: same slug+second must not clobber.
	if _, err := publishHTML(src, dataDir, "foo", "", now); err == nil || !strings.Contains(err.Error(), "already exists") {
		t.Fatalf("expected exists error, got %v", err)
	}
}

func TestRoutePublishHTML_Rejects(t *testing.T) {
	srcDir, dataDir := t.TempDir(), t.TempDir()
	html := filepath.Join(srcDir, "a.html")
	txt := filepath.Join(srcDir, "a.txt")
	for _, p := range []string{html, txt} {
		if err := os.WriteFile(p, []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	linkToTxt := filepath.Join(srcDir, "disguised.html")
	if err := os.Symlink(txt, linkToTxt); err != nil {
		t.Fatal(err)
	}
	dirHTML := filepath.Join(srcDir, "d.html")
	if err := os.Mkdir(dirHTML, 0o755); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	cases := []struct{ name, src, project, slug string }{
		{"txt ext", txt, "foo", ""},
		{"symlink to txt", linkToTxt, "foo", ""},
		{"directory", dirHTML, "foo", ""},
		{"missing", filepath.Join(srcDir, "nope.html"), "foo", ""},
		{"slug traversal", html, "foo", "../x"},
		{"slug upper", html, "foo", "Bad"},
		{"project traversal", html, "../../etc", ""},
		{"project slash", html, "a/b", ""},
		{"project empty", html, "", ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := publishHTML(tc.src, dataDir, tc.project, tc.slug, now); err == nil {
				t.Fatal("expected error")
			}
		})
	}
	if _, err := os.Stat(filepath.Join(dataDir, "static")); !os.IsNotExist(err) {
		t.Fatalf("rejected inputs must not create dest: %v", err)
	}
}
