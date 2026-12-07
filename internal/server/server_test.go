package server_test

import (
	"context"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
	"time"

	"github.com/shanmugharajk/rivet/internal/config"
	"github.com/shanmugharajk/rivet/internal/server"
)

func TestShutdownFinishesRequestsInFlight(t *testing.T) {
	entered := make(chan struct{})
	release := make(chan struct{})

	slow := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		close(entered)
		<-release
		io.WriteString(w, "done")
	})

	cfg := configOf(route("app.test", upstream(t, slow)))

	srv, err := server.New(cfg, testLimits())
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

// == helpers ==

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

	return &url.URL{Scheme: "http", Host: backend.Listener.Addr().String()}
}

// get sends a GET for host to srv and returns the status and body.
func get(t *testing.T, srv *server.Server, host string) (int, string) {
	t.Helper()

	req, err := http.NewRequest(http.MethodGet, "http://"+srv.Addr(), nil)
	if err != nil {
		t.Error(err)
		return 0, ""
	}
	req.Host = host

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
