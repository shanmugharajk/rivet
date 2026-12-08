//go:build e2e

package e2e

import (
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

func TestHangupReloadsAndABrokenFileKeepsTheRoutes(t *testing.T) {
	t.Parallel()

	backend := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		io.WriteString(w, "up")
	}))
	t.Cleanup(backend.Close)

	path := filepath.Join(t.TempDir(), "rivet.json")
	writeFile(t, path, routeTo("old.test", backend.URL))

	rivet := startRivet(t, path)

	// A good file: its route serves after the SIGHUP.
	writeFile(t, path, routeTo("new.test", backend.URL))
	rivet.signal(t, syscall.SIGHUP)

	if line := rivet.nextLine(t); line != "rivet: reloaded" {
		t.Errorf("logged %q, want rivet: reloaded", line)
	}
	if status, _, err := get(rivet.addr, "new.test", "/"); err != nil || status != http.StatusOK {
		t.Errorf("new.test after the reload: got %d, %v; want 200", status, err)
	}

	// A broken file: reported, and the routes stay.
	writeFile(t, path, "{")
	rivet.signal(t, syscall.SIGHUP)

	if line := rivet.nextLine(t); !strings.HasPrefix(line, "rivet: reload failed, old routes kept: ") {
		t.Errorf("logged %q, want the reload failure", line)
	}
	if status, _, err := get(rivet.addr, "new.test", "/"); err != nil || status != http.StatusOK {
		t.Errorf("new.test after a broken file: got %d, %v; want 200", status, err)
	}
}

func TestInterruptFinishesTheRequestInFlightThenExits(t *testing.T) {
	t.Parallel()

	entered := make(chan struct{})
	finish := make(chan struct{})

	// Answers only once the test says so; gives up if rivet goes away first.
	slow := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		close(entered)

		select {
		case <-finish:
			io.WriteString(w, "slow done")
		case <-r.Context().Done():
		}
	}))
	t.Cleanup(slow.Close)

	path := filepath.Join(t.TempDir(), "rivet.json")
	writeFile(t, path, routeTo("slow.test", slow.URL))

	rivet := startRivet(t, path)

	type answer struct {
		status int
		body   string
		err    error
	}
	answered := make(chan answer, 1)

	go func() {
		status, body, err := get(rivet.addr, "slow.test", "/")
		answered <- answer{status, body, err}
	}()

	select {
	case <-entered:
	case got := <-answered:
		t.Fatalf("answered before reaching the backend: %d %q, %v", got.status, got.body, got.err)
	case <-time.After(waitLimit):
		t.Fatal("the request never reached the backend")
	}

	rivet.signal(t, os.Interrupt)

	// rivet stops taking connections but stays up for the request in flight.
	waitUntilClosed(t, rivet.addr)

	select {
	case <-rivet.exited:
		t.Fatal("rivet exited with a request still in flight")
	default:
	}

	close(finish)

	select {
	case got := <-answered:
		if got.err != nil || got.status != http.StatusOK || got.body != "slow done" {
			t.Errorf("slow request: got %d %q, %v; want 200 \"slow done\"", got.status, got.body, got.err)
		}
	case <-time.After(waitLimit):
		t.Fatal("slow request never answered")
	}

	if code := rivet.exitCode(t); code != 0 {
		t.Errorf("rivet exited with code %d after Ctrl-C, want 0", code)
	}
}

func TestTerminateExitsCleanly(t *testing.T) {
	t.Parallel()

	path := filepath.Join(t.TempDir(), "rivet.json")
	writeFile(t, path, `{"http_address": "127.0.0.1:0"}`)

	rivet := startRivet(t, path)
	rivet.signal(t, syscall.SIGTERM)

	if code := rivet.exitCode(t); code != 0 {
		t.Errorf("rivet exited with code %d after SIGTERM, want 0", code)
	}
}
