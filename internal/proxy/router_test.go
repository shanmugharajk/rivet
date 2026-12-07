package proxy

import (
	"io"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
)

// == router tests ==

func TestRouterRoutesByHost(t *testing.T) {
	router := NewRouter(map[string]http.Handler{
		"app.example.com":   answer("app"),
		"blog.example.com":  answer("blog"),
		"MiXeD.Example.com": answer("mixed"),
		"[::1]":             answer("ipv6"),
	})

	tests := []struct {
		host string
		want string
	}{
		{"app.example.com", "app"},
		{"blog.example.com", "blog"},
		{"APP.Example.COM", "app"},
		{"app.example.com:8080", "app"},
		{"app.example.com.", "app"},
		{"App.Example.com.:443", "app"},
		{"mixed.example.com", "mixed"},
		{"[::1]", "ipv6"},
		{"[::1]:8080", "ipv6"},
	}
	for _, tt := range tests {
		t.Run(tt.host, func(t *testing.T) {
			status, body := serve(router, tt.host)

			if status != http.StatusOK || body != tt.want {
				t.Errorf("got %d %q, want 200 %q", status, body, tt.want)
			}
		})
	}
}

func TestRouterUnknownHostIsNotFound(t *testing.T) {
	router := NewRouter(map[string]http.Handler{"app.example.com": answer("app")})

	for _, host := range []string{"other.example.com", "example.com", "app.example.com.evil.com"} {
		t.Run(host, func(t *testing.T) {
			status, _ := serve(router, host)

			if status != http.StatusNotFound {
				t.Errorf("status = %d, want 404", status)
			}
		})
	}
}

func TestRouterMissingHostIsBadRequest(t *testing.T) {
	router := NewRouter(map[string]http.Handler{"app.example.com": answer("app")})

	for _, host := range []string{"", ":8080", "."} {
		t.Run(host, func(t *testing.T) {
			status, _ := serve(router, host)

			if status != http.StatusBadRequest {
				t.Errorf("status = %d, want 400", status)
			}
		})
	}
}

// == swap tests ==

func TestSwapReplacesEveryRoute(t *testing.T) {
	router := NewRouter(map[string]http.Handler{"old.example.com": answer("old")})

	router.Swap(map[string]http.Handler{"New.Example.com": answer("new")})

	if status, _ := serve(router, "old.example.com"); status != http.StatusNotFound {
		t.Errorf("old host: status = %d, want 404", status)
	}

	if status, body := serve(router, "new.example.com"); status != http.StatusOK || body != "new" {
		t.Errorf("new host: got %d %q, want 200 %q", status, body, "new")
	}
}

// Run with -race: readers and a writer share the table with no lock.
func TestSwapWhileServing(t *testing.T) {
	tables := []map[string]http.Handler{
		{"app.example.com": answer("one")},
		{"app.example.com": answer("two")},
	}
	router := NewRouter(tables[0])

	var readers sync.WaitGroup

	for range 8 {
		readers.Go(func() {
			for range 2000 {
				status, body := serve(router, "app.example.com")

				if status != http.StatusOK || (body != "one" && body != "two") {
					t.Errorf("got %d %q, want 200 and one or two", status, body)
					return
				}
			}
		})
	}

	for i := range 2000 {
		router.Swap(tables[i%2])
	}

	readers.Wait()
}

// == helpers ==

// answer returns a handler that writes body, so a test can tell which route ran.
func answer(body string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		io.WriteString(w, body)
	})
}

// serve fakes one browser visit to host, with no network:
//
//	real: browser ──req──▶ router ──▶ proxy ──▶ app
//	      browser ◀───w─── router ◀── proxy ◀── app
//
//	test:     req ───────▶ router ──▶ answer("app")
//	          rec ◀─"app"─ router ◀── answer("app")
func serve(h http.Handler, host string) (int, string) {
	// faking the actual incoming request
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.Host = host

	// to catch the response the (fake) upstream writes
	rec := httptest.NewRecorder()

	// rec - instead writer to browser in reality
	// req - actual client request
	h.ServeHTTP(rec, req)

	return rec.Code, rec.Body.String()
}
