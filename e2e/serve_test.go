//go:build e2e

package e2e

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
)

func TestServesARouteAndASiteSideBySide(t *testing.T) {
	t.Parallel()

	backend := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		io.WriteString(w, "from the app")
	}))
	t.Cleanup(backend.Close)

	site := t.TempDir()
	writeFile(t, filepath.Join(site, "index.html"), "from the site")
	writeFile(t, filepath.Join(site, "404.html"), "not here")
	writeFile(t, filepath.Join(site, ".env"), "SECRET=1")

	path := filepath.Join(t.TempDir(), "rivet.json")
	writeFile(t, path, fmt.Sprintf(`{
		"http_address": "127.0.0.1:0",
		"routes": [{"host": "app.test", "upstream": %q}],
		"sites": [{"host": "site.test", "dir": %q}]
	}`, backend.URL, site))

	rivet := startRivet(t, path)

	tests := []struct {
		host, path string
		status     int
		body       string
	}{
		{"app.test", "/", http.StatusOK, "from the app"},
		{"site.test", "/", http.StatusOK, "from the site"},
		{"site.test", "/.env", http.StatusNotFound, "not here"}, // hidden files never leave the folder
	}

	for _, tt := range tests {
		status, body, err := get(rivet.addr, tt.host, tt.path)

		if err != nil || status != tt.status || body != tt.body {
			t.Errorf("%s%s: got %d %q, %v; want %d %q", tt.host, tt.path, status, body, err, tt.status, tt.body)
		}
	}
}
