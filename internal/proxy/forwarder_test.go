package proxy

import (
	"context"
	"errors"
	"io"
	"log"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"testing/synctest"
	"time"
)

func TestForwardSendsRequestToUpstream(t *testing.T) {
	var seen *http.Request
	var seenBody string

	fakeUpstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seen = r
		b, _ := io.ReadAll(r.Body)
		seenBody = string(b)
		io.WriteString(w, "from upstream")
	}))
	defer fakeUpstream.Close()
	proxy := proxyTo(t, fakeUpstream.URL)

	req, err := http.NewRequest(http.MethodPost, proxy.URL+"/path/to?q=1", strings.NewReader("hello"))
	if err != nil {
		t.Fatal(err)
	}

	req.Host = "app.example.com"
	req.Header.Set("X-Custom", "kept")

	status, body := do(t, req)

	if status != http.StatusOK || body != "from upstream" {
		t.Errorf("got %d %q, want 200 %q", status, body, "from upstream")
	}

	if seen.Method != http.MethodPost {
		t.Errorf("upstream saw method %q, want POST", seen.Method)
	}

	if seen.URL.RequestURI() != "/path/to?q=1" {
		t.Errorf("upstream saw %q, want /path/to?q=1", seen.URL.RequestURI())
	}

	if seen.Host != "app.example.com" {
		t.Errorf("upstream saw Host %q, want the original app.example.com", seen.Host)
	}

	if seen.Header.Get("X-Custom") != "kept" {
		t.Errorf("custom header lost: %v", seen.Header)
	}

	if seenBody != "hello" {
		t.Errorf("upstream saw body %q, want %q", seenBody, "hello")
	}

	if got := seen.Header.Get("X-Forwarded-For"); got != "127.0.0.1" {
		t.Errorf("upstream saw X-Forwarded-For %q, want the client 127.0.0.1", got)
	}

	if got := seen.Header.Get("X-Forwarded-Host"); got != "app.example.com" {
		t.Errorf("upstream saw X-Forwarded-Host %q, want app.example.com", got)
	}
}

func TestForwardUpstreamDownIsBadGateway(t *testing.T) {
	upstream := httptest.NewServer(http.NotFoundHandler())
	upstream.Close() // nothing listens on this address any more
	proxy := proxyTo(t, upstream.URL)

	req, err := http.NewRequest(http.MethodGet, proxy.URL, nil)
	if err != nil {
		t.Fatal(err)
	}
	status, _ := do(t, req)

	if status != http.StatusBadGateway {
		t.Errorf("status = %d, want 502", status)
	}
}

func TestOnlyUpstreamFailuresAreLogged(t *testing.T) {
	down := httptest.NewServer(http.NotFoundHandler())
	down.Close()

	up := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		io.Copy(io.Discard, r.Body)
	}))
	t.Cleanup(up.Close)

	tests := []struct {
		name     string
		upstream string
		status   int
		logged   bool
	}{
		{"upstream down", down.URL, http.StatusBadGateway, true},
		{"body over the limit", up.URL, http.StatusRequestEntityTooLarge, false}, // the client's fault
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			u, err := url.Parse(tt.upstream)
			if err != nil {
				t.Fatal(err)
			}

			var logged strings.Builder
			handler := LimitBody(5, Forward(u, log.New(&logged, "", 0)))

			// Length unknown: the limit cuts the body off while it is forwarded.
			body := io.NopCloser(strings.NewReader("0123456789"))
			rec := httptest.NewRecorder()
			handler.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "http://app.example.com/", body))

			if rec.Code != tt.status {
				t.Errorf("status = %d, want %d", rec.Code, tt.status)
			}

			got := logged.String()

			if tt.logged && (strings.Count(got, "\n") != 1 || !strings.HasPrefix(got, "forward for app.example.com failed: ")) {
				t.Errorf("logged %q, want one line naming the host", got)
			}

			if !tt.logged && got != "" {
				t.Errorf("logged %q, want nothing", got)
			}
		})
	}
}

func TestUpstreamCutMidBodyIsLogged(t *testing.T) {
	cut := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Length", "10")
		io.WriteString(w, "01234")
		http.NewResponseController(w).Flush() // headers and half the body reach the proxy
		panic(http.ErrAbortHandler)           // then the connection drops
	}))
	t.Cleanup(cut.Close)

	u, err := url.Parse(cut.URL)
	if err != nil {
		t.Fatal(err)
	}

	var logged strings.Builder
	handler := Forward(u, log.New(&logged, "", 0))
	handler.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "http://app.example.com/", nil))

	if got := logged.String(); !strings.Contains(got, "read error during body copy") {
		t.Errorf("logged %q, want the cut body reported", got)
	}
}

func TestStalledTLSHandshakeGivesUp(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		stalled := transport.Clone()

		// The upstream reads the TLS hello and never answers it.
		stalled.DialContext = func(context.Context, string, string) (net.Conn, error) {
			ours, theirs := net.Pipe()
			go io.Copy(io.Discard, theirs)

			return ours, nil
		}

		req, err := http.NewRequest(http.MethodGet, "https://app.example.com/", nil)
		if err != nil {
			t.Fatal(err)
		}

		start := time.Now()
		_, err = stalled.RoundTrip(req)

		if timeout, ok := errors.AsType[net.Error](err); !ok || !timeout.Timeout() {
			t.Fatalf("RoundTrip() error = %v, want a handshake timeout", err)
		}

		if waited := time.Since(start); waited != 10*time.Second {
			t.Errorf("gave up after %v, want 10s", waited)
		}
	})
}

// == helpers ==

// proxyTo starts a test server that forwards everything to upstream.
func proxyTo(t *testing.T, upstream string) *httptest.Server {
	t.Helper()
	u, err := url.Parse(upstream)
	if err != nil {
		t.Fatal(err)
	}
	proxy := httptest.NewServer(Forward(u, log.New(io.Discard, "", 0)))
	t.Cleanup(proxy.Close)
	return proxy
}

// do sends req and returns the status and body.
func do(t *testing.T, req *http.Request) (int, string) {
	t.Helper()
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	b, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	return resp.StatusCode, string(b)
}
