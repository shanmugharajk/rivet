package static

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"time"
)

func TestServesFiles(t *testing.T) {
	site, _ := newSite(t, map[string]string{
		"index.html":      "home",
		"docs/index.html": "docs",
		"css/site.css":    "body{}",
	})

	tests := []struct {
		path        string
		body        string
		contentType string
	}{
		{"/", "home", "text/html; charset=utf-8"},
		{"/index.html", "home", "text/html; charset=utf-8"},
		{"/docs/", "docs", "text/html; charset=utf-8"},
		{"/css/site.css", "body{}", "text/css; charset=utf-8"},
		{"/css/../index.html", "home", "text/html; charset=utf-8"},
	}

	for _, tt := range tests {
		t.Run(tt.path, func(t *testing.T) {
			rec := get(site, tt.path)

			if rec.Code != http.StatusOK || rec.Body.String() != tt.body {
				t.Errorf("got %d %q, want 200 %q", rec.Code, rec.Body, tt.body)
			}

			if got := rec.Header().Get("Content-Type"); got != tt.contentType {
				t.Errorf("Content-Type = %q, want %q", got, tt.contentType)
			}

			if got := rec.Header().Get("X-Content-Type-Options"); got != "nosniff" {
				t.Errorf("X-Content-Type-Options = %q, want nosniff", got)
			}
		})
	}
}

func TestFolderWithoutSlashRedirects(t *testing.T) {
	site, _ := newSite(t, map[string]string{
		"docs/index.html":     "docs",
		"evil.com/index.html": "not a host",
		"a?b/index.html":      "odd name",
	})

	tests := []struct {
		path string
		want string
	}{
		{"/docs", "/docs/"},
		{"/docs?v=1", "/docs/?v=1"},
		{"//evil.com", "/evil.com/"}, // never "//evil.com/": another site to a browser
		{"/a%3Fb", "/a%3Fb/"},        // never "/a?b/": a query, not the folder
	}

	for _, tt := range tests {
		t.Run(tt.path, func(t *testing.T) {
			rec := get(site, tt.path)

			if rec.Code != http.StatusMovedPermanently {
				t.Fatalf("status = %d, want 301", rec.Code)
			}

			if got := rec.Header().Get("Location"); got != tt.want {
				t.Errorf("Location = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestMissingIsNotFound(t *testing.T) {
	outside := t.TempDir()
	writeFiles(t, outside, map[string]string{"secret": "outside"})

	site, dir := newSite(t, map[string]string{
		"index.html":      "home",
		"empty/.keep":     "",
		".env":            "TOKEN=1",
		".git/config":     "[core]",
		"docs/.hidden.md": "x",
	})

	if err := os.Symlink(filepath.Join(outside, "secret"), filepath.Join(dir, "escape")); err != nil {
		t.Fatal(err)
	}

	if err := os.Symlink(outside, filepath.Join(dir, "escape-dir")); err != nil {
		t.Fatal(err)
	}

	if err := syscall.Mkfifo(filepath.Join(dir, "pipe"), 0o600); err != nil {
		t.Fatal(err)
	}

	for _, path := range []string{
		"/nope",
		"/nope/",
		"/empty/",            // a folder is never listed
		"/../../etc/passwd",  // climbs out
		"/escape",            // symlink to a file outside
		"/escape-dir/secret", // symlink to a folder outside
		"/.env",
		"/.git/config",
		"/docs/.hidden.md",
		"/pipe", // not a regular file: opening it would block
	} {
		t.Run(path, func(t *testing.T) {
			rec := get(site, path)

			if rec.Code != http.StatusNotFound {
				t.Errorf("status = %d, want 404", rec.Code)
			}

			if rec.Body.String() == "outside" || rec.Body.String() == "TOKEN=1" {
				t.Errorf("leaked %q", rec.Body)
			}
		})
	}
}

func TestSiteNotFoundPage(t *testing.T) {
	site, _ := newSite(t, map[string]string{"404.html": "<h1>lost</h1>"})

	rec := get(site, "/nope")

	if rec.Code != http.StatusNotFound || rec.Body.String() != "<h1>lost</h1>" {
		t.Errorf("got %d %q, want 404 with the site's 404.html", rec.Code, rec.Body)
	}

	if got := rec.Header().Get("Content-Type"); got != "text/html; charset=utf-8" {
		t.Errorf("Content-Type = %q, want text/html", got)
	}
}

func TestSymlinkInsideIsServed(t *testing.T) {
	site, dir := newSite(t, map[string]string{"v2/app.js": "app"})

	if err := os.Symlink("v2/app.js", filepath.Join(dir, "app.js")); err != nil {
		t.Fatal(err)
	}

	if rec := get(site, "/app.js"); rec.Code != http.StatusOK || rec.Body.String() != "app" {
		t.Errorf("got %d %q, want 200 %q", rec.Code, rec.Body, "app")
	}
}

func TestWellKnownIsNotHidden(t *testing.T) {
	site, _ := newSite(t, map[string]string{".well-known/security.txt": "Contact: x"})

	if rec := get(site, "/.well-known/security.txt"); rec.Code != http.StatusOK {
		t.Errorf("status = %d, want 200", rec.Code)
	}
}

func TestOnlyGetAndHead(t *testing.T) {
	site, _ := newSite(t, map[string]string{"index.html": "home"})

	head := record(site, httptest.NewRequest(http.MethodHead, "/", nil))

	if head.Code != http.StatusOK || head.Body.Len() != 0 {
		t.Errorf("HEAD: got %d with %d body bytes, want 200 and none", head.Code, head.Body.Len())
	}

	post := record(site, httptest.NewRequest(http.MethodPost, "/", nil))

	if post.Code != http.StatusMethodNotAllowed {
		t.Errorf("POST: status = %d, want 405", post.Code)
	}

	if got := post.Header().Get("Allow"); got != "GET, HEAD" {
		t.Errorf("Allow = %q, want %q", got, "GET, HEAD")
	}
}

func TestCacheControl(t *testing.T) {
	site, _ := newSite(t, map[string]string{
		"index.html":   "home",
		"docs/a.html":  "a",
		"css/site.css": "body{}",
		"logo.png":     "png",
	})

	tests := []struct {
		path string
		want string
	}{
		{"/", "no-cache"},
		{"/docs/a.html", "no-cache"},
		{"/css/site.css", "public, max-age=300"},
		{"/logo.png", "public, max-age=300"},
	}

	for _, tt := range tests {
		t.Run(tt.path, func(t *testing.T) {
			if got := get(site, tt.path).Header().Get("Cache-Control"); got != tt.want {
				t.Errorf("Cache-Control = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestUnchangedFileIsNotModified(t *testing.T) {
	site, _ := newSite(t, map[string]string{"index.html": "home"})

	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.Header.Set("If-Modified-Since", time.Now().Add(time.Hour).UTC().Format(http.TimeFormat))

	if rec := record(site, req); rec.Code != http.StatusNotModified {
		t.Errorf("status = %d, want 304", rec.Code)
	}
}

func TestFolderReplacedOnDiskIsServedAtOnce(t *testing.T) {
	site, dir := newSite(t, map[string]string{"index.html": "v1"})

	next := t.TempDir()
	writeFiles(t, next, map[string]string{"index.html": "v2"})

	if err := os.Rename(dir, dir+".old"); err != nil {
		t.Fatal(err)
	}

	if err := os.Rename(next, dir); err != nil {
		t.Fatal(err)
	}

	if rec := get(site, "/"); rec.Body.String() != "v2" {
		t.Errorf("got %q, want the new folder's %q", rec.Body, "v2")
	}
}

func TestFolderGoneIsUnavailable(t *testing.T) {
	site, dir := newSite(t, map[string]string{"index.html": "home"})

	if err := os.RemoveAll(dir); err != nil {
		t.Fatal(err)
	}

	if rec := get(site, "/"); rec.Code != http.StatusServiceUnavailable {
		t.Errorf("status = %d, want 503 once the folder is gone", rec.Code)
	}
}

func TestNewSiteNeedsAFolder(t *testing.T) {
	dir := t.TempDir()
	writeFiles(t, dir, map[string]string{"file": "x"})

	for _, path := range []string{filepath.Join(dir, "missing"), filepath.Join(dir, "file")} {
		if _, err := NewSite(path); err == nil {
			t.Errorf("NewSite(%q) error = nil, want an error", path)
		}
	}
}

// == helpers ==

// newSite writes files into a fresh folder and serves it.
func newSite(t *testing.T, files map[string]string) (*Site, string) {
	t.Helper()

	dir := t.TempDir()
	writeFiles(t, dir, files)

	site, err := NewSite(dir)
	if err != nil {
		t.Fatal(err)
	}

	return site, dir
}

func writeFiles(t *testing.T, dir string, files map[string]string) {
	t.Helper()

	for name, content := range files {
		path := filepath.Join(dir, name)

		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}

		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

func get(site *Site, path string) *httptest.ResponseRecorder {
	return record(site, httptest.NewRequest(http.MethodGet, path, nil))
}

func record(h http.Handler, req *http.Request) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)

	return rec
}
