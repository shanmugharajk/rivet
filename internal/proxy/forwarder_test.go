package proxy

import (
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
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

// proxyTo starts a test server that forwards everything to upstream.
func proxyTo(t *testing.T, upstream string) *httptest.Server {
	t.Helper()
	u, err := url.Parse(upstream)
	if err != nil {
		t.Fatal(err)
	}
	proxy := httptest.NewServer(Forward(u))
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
