package server_test

import (
	"context"
	"io"
	"log"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/shanmugharajk/rivet/internal/config"
	"github.com/shanmugharajk/rivet/internal/server"
)

// noLog drops what the server logs; the proxy's tests check the lines.
var noLog = log.New(io.Discard, "", 0)

func TestShutdownFinishesRequestsInFlight(t *testing.T) {
	entered := make(chan struct{})
	release := make(chan struct{})

	slow := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		close(entered)
		<-release
		io.WriteString(w, "done")
	})

	cfg := configOf(route("app.test", upstream(t, slow)))

	srv, err := server.New(cfg, testLimits(), noLog)
	if err != nil {
		t.Fatal(err)
	}

	ctx, stop := context.WithCancel(t.Context())
	served := make(chan error, 1)
	go func() { served <- srv.Serve(ctx) }()

	type reply struct {
		status int
		body   string
	}
	replied := make(chan reply, 1)
	go func() {
		status, body := get(t, srv, "app.test")
		replied <- reply{status, body}
	}()

	<-entered
	stop()

	select {
	case err := <-served:
		close(release) // or the backend's Close waits on the handler forever
		t.Fatalf("Serve returned (%v) while a request was still in flight", err)
	case <-time.After(100 * time.Millisecond):
	}

	close(release)

	if got := <-replied; got.status != http.StatusOK || got.body != "done" {
		t.Errorf("in-flight request got %d %q, want 200 %q", got.status, got.body, "done")
	}

	if err := <-served; err != nil {
		t.Errorf("Serve() error = %v, want nil after a clean shutdown", err)
	}

	if _, err := net.Dial("tcp", srv.Addr()); err == nil {
		t.Error("server still accepts connections after shutdown")
	}
}

func TestServeRoutesByHost(t *testing.T) {
	srv := start(t, testLimits(),
		route("app.test", upstream(t, answer("app"))),
		route("blog.test", upstream(t, answer("blog"))),
	)

	for _, host := range []string{"app", "blog"} {
		if status, body := get(t, srv, host+".test"); status != http.StatusOK || body != host {
			t.Errorf("%s.test: got %d %q, want 200 %q", host, status, body, host)
		}
	}

	if status, _ := get(t, srv, "other.test"); status != http.StatusNotFound {
		t.Errorf("unknown host: status = %d, want 404", status)
	}
}

func TestDeadUpstreamIsBadGateway(t *testing.T) {
	dead := httptest.NewServer(http.NotFoundHandler())
	dead.Close() // nothing listens on its port any more

	srv := start(t, testLimits(), route("app.test", urlOf(dead)))

	if status, _ := get(t, srv, "app.test"); status != http.StatusBadGateway {
		t.Errorf("status = %d, want 502", status)
	}
}

func TestReloadReplacesRoutes(t *testing.T) {
	srv := start(t, testLimits(), route("app.test", upstream(t, answer("one"))))

	if err := srv.Reload(configOf(route("app.test", upstream(t, answer("two"))))); err != nil {
		t.Fatalf("Reload() error = %v", err)
	}

	if _, body := get(t, srv, "app.test"); body != "two" {
		t.Errorf("after Reload got %q, want %q", body, "two")
	}
}

func TestServeSitesNextToRoutes(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "index.html"), []byte("site"), 0o644); err != nil {
		t.Fatal(err)
	}

	cfg := configOf(route("app.test", upstream(t, answer("app"))))
	cfg.Sites = []config.Site{{Host: "site.test", Dir: dir}}

	srv := startConfig(t, cfg, testLimits())

	if status, body := get(t, srv, "site.test"); status != http.StatusOK || body != "site" {
		t.Errorf("site: got %d %q, want 200 %q", status, body, "site")
	}

	if status, body := get(t, srv, "app.test"); status != http.StatusOK || body != "app" {
		t.Errorf("route: got %d %q, want 200 %q", status, body, "app")
	}
}

func TestReloadWithMissingSiteFolderKeepsOldRoutes(t *testing.T) {
	srv := start(t, testLimits(), route("app.test", upstream(t, answer("app"))))

	broken := configOf()
	broken.Sites = []config.Site{{Host: "site.test", Dir: filepath.Join(t.TempDir(), "missing")}}

	if err := srv.Reload(broken); err == nil {
		t.Error("Reload() error = nil, want an error for the missing folder")
	}

	if status, body := get(t, srv, "app.test"); status != http.StatusOK || body != "app" {
		t.Errorf("got %d %q, want the old route: 200 %q", status, body, "app")
	}
}

func TestReloadUnderLoadDropsNoRequest(t *testing.T) {
	one := configOf(route("app.test", upstream(t, answer("one"))))
	two := configOf(route("app.test", upstream(t, answer("two"))))
	srv := start(t, testLimits(), one.Routes...)

	var clients sync.WaitGroup

	for range 4 {
		clients.Go(func() {
			for range 200 {
				status, body := get(t, srv, "app.test")

				if status != http.StatusOK || (body != "one" && body != "two") {
					t.Errorf("got %d %q, want 200 and one or two", status, body)
					return
				}
			}
		})
	}

	for i := range 200 {
		cfg := one
		if i%2 == 1 {
			cfg = two
		}

		if err := srv.Reload(cfg); err != nil {
			t.Fatalf("Reload() error = %v", err)
		}
	}

	clients.Wait()
}

func TestBodyOverTheLimitIsRefused(t *testing.T) {
	limits := testLimits()
	limits.MaxBodyBytes = 10

	srv := start(t, limits, route("app.test", upstream(t, readBody())))
	big := strings.Repeat("x", 11)

	tests := []struct {
		name string
		body io.Reader
		want int
	}{
		{"within the limit", strings.NewReader("0123456789"), http.StatusOK},
		{"declared length too big", strings.NewReader(big), http.StatusRequestEntityTooLarge},
		{"unknown length too big", io.NopCloser(strings.NewReader(big)), http.StatusRequestEntityTooLarge},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			req, err := http.NewRequest(http.MethodPost, "http://"+srv.Addr(), tt.body)
			if err != nil {
				t.Fatal(err)
			}
			req.Host = "app.test"

			if status, _ := do(t, req); status != tt.want {
				t.Errorf("status = %d, want %d", status, tt.want)
			}
		})
	}
}

func TestHeadersOverTheLimitAreRefused(t *testing.T) {
	limits := testLimits()
	limits.MaxHeaderBytes = 1 << 10

	srv := start(t, limits, route("app.test", upstream(t, answer("app"))))

	req, err := http.NewRequest(http.MethodGet, "http://"+srv.Addr(), nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Host = "app.test"
	req.Header.Set("X-Big", strings.Repeat("x", 64<<10))

	if status, _ := do(t, req); status != http.StatusRequestHeaderFieldsTooLarge {
		t.Errorf("status = %d, want 431", status)
	}
}

func TestQuietClientIsCutOff(t *testing.T) {
	tests := []struct {
		name  string
		limit func(*server.Limits)
		send  string
	}{
		{"silent before a request", func(l *server.Limits) { l.ReadHeaderTimeout = 100 * time.Millisecond }, ""},
		{"idle after a request", func(l *server.Limits) { l.IdleTimeout = 100 * time.Millisecond }, "GET / HTTP/1.1\r\nHost: other.test\r\n\r\n"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			limits := testLimits()
			tt.limit(&limits)

			srv := start(t, limits)

			conn, err := net.Dial("tcp", srv.Addr())
			if err != nil {
				t.Fatal(err)
			}
			defer conn.Close()

			if _, err := io.WriteString(conn, tt.send); err != nil {
				t.Fatal(err)
			}

			// The server must hang up; our own deadline is the failure case.
			conn.SetReadDeadline(time.Now().Add(3 * time.Second))

			if _, err := io.ReadAll(conn); err != nil {
				t.Errorf("server kept a quiet connection open: %v", err)
			}
		})
	}
}

// == helpers ==

func answer(body string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		io.WriteString(w, body)
	})
}

// readBody answers 200 after reading the whole request body.
func readBody() http.Handler {
	return http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		io.Copy(io.Discard, r.Body)
	})
}

func testLimits() server.Limits {
	limits := server.DefaultLimits()
	limits.ShutdownGrace = 5 * time.Second

	return limits
}

func configOf(routes ...config.Route) config.Config {
	return config.Config{HTTPAddress: "127.0.0.1:0", Routes: routes}
}

// route sends host to upstream, as config.Parse leaves it.
func route(host string, upstream *url.URL) config.Route {
	return config.Route{Host: host, Upstream: upstream.String(), UpstreamURL: upstream}
}

// upstream starts a backend and returns its URL.
func upstream(t *testing.T, handler http.Handler) *url.URL {
	t.Helper()

	backend := httptest.NewServer(handler)
	t.Cleanup(backend.Close)

	return urlOf(backend)
}

// urlOf is the URL backend answers on.
func urlOf(backend *httptest.Server) *url.URL {
	return &url.URL{Scheme: "http", Host: backend.Listener.Addr().String()}
}

// get sends a GET for host to srv and returns the status and body.
// get sends a GET for host to srv.
func get(t *testing.T, srv *server.Server, host string) (int, string) {
	t.Helper()

	req, err := http.NewRequest(http.MethodGet, "http://"+srv.Addr(), nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Host = host

	return do(t, req)
}

func do(t *testing.T, req *http.Request) (int, string) {
	t.Helper()

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Error(err)
		return 0, ""
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Error(err)
		return 0, ""
	}

	return resp.StatusCode, string(body)
}

// start runs a server with routes on a free port until the test ends.
func start(t *testing.T, limits server.Limits, routes ...config.Route) *server.Server {
	t.Helper()

	return startConfig(t, configOf(routes...), limits)
}

// startConfig runs a server for cfg until the test ends.
func startConfig(t *testing.T, cfg config.Config, limits server.Limits) *server.Server {
	t.Helper()

	srv, err := server.New(cfg, limits, noLog)
	if err != nil {
		t.Fatal(err)
	}

	// t.Context() is cancelled as the test ends, before the cleanups run.
	served := make(chan error, 1)
	go func() { served <- srv.Serve(t.Context()) }()

	t.Cleanup(func() {
		// A spare connection that never sent a request holds Shutdown for 5 s: close it.
		http.DefaultClient.CloseIdleConnections()

		if err := <-served; err != nil {
			t.Errorf("Serve() error = %v", err)
		}
	})

	return srv
}
