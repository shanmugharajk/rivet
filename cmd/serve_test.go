package main

import (
	"bufio"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

// serveEnv names the config file when this test binary runs as rivet serve.
const serveEnv = "RIVET_TEST_SERVE_CONFIG"

// TestMain lets a test start this binary as `rivet serve` in a child process.
func TestMain(m *testing.M) {
	if path := os.Getenv(serveEnv); path != "" {
		os.Exit(newRoot().Execute([]string{"serve", "-config", path}))
	}

	os.Exit(m.Run())
}

func TestHangupReloadsAndABrokenFileKeepsTheRoutes(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		io.WriteString(w, "up")
	}))
	t.Cleanup(upstream.Close)

	path := filepath.Join(t.TempDir(), "rivet.json")
	writeConfig(t, path, routeTo("old.test", upstream.URL))

	logs, log := io.Pipe()
	lines := bufio.NewScanner(logs)

	// serve stops when the test ends; closing the log unblocks a test still reading it.
	done := make(chan error, 1)
	go func() {
		err := serve(t.Context(), path, log)
		log.Close()
		done <- err
	}()
	t.Cleanup(func() {
		if err := <-done; err != nil {
			t.Errorf("serve: %v", err)
		}
	})

	addr := listeningAddr(t, lines)

	// A good file: its route serves after the SIGHUP.
	writeConfig(t, path, routeTo("new.test", upstream.URL))

	if line := hangUp(t, lines); line != "rivet: reloaded" {
		t.Errorf("logged %q, want rivet: reloaded", line)
	}
	if status := statusFor(t, addr, "new.test"); status != http.StatusOK {
		t.Errorf("new.test: status %d after the reload, want 200", status)
	}

	// A broken file: reported, and the routes stay.
	writeConfig(t, path, "{")

	if line := hangUp(t, lines); !strings.HasPrefix(line, "rivet: reload failed, old routes kept: ") {
		t.Errorf("logged %q, want the reload failure", line)
	}
	if status := statusFor(t, addr, "new.test"); status != http.StatusOK {
		t.Errorf("new.test: status %d after a broken file, want 200", status)
	}
}

func TestSecondInterruptExitsWhileDraining(t *testing.T) {
	entered := make(chan struct{})
	release := make(chan struct{})

	slow := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, _ *http.Request) {
		close(entered)
		<-release
	}))
	t.Cleanup(slow.Close)
	t.Cleanup(func() { close(release) })

	rivet, addr := startRivet(t, `{
		"http_address": "127.0.0.1:0",
		"routes": [{"host": "app.test", "upstream": "`+slow.URL+`"}]
	}`)

	req, err := http.NewRequest(http.MethodGet, "http://"+addr, nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Host = "app.test"

	// Its answer never comes: rivet dies first.
	go func() {
		if resp, err := http.DefaultClient.Do(req); err == nil {
			resp.Body.Close()
		}
	}()

	<-entered

	// The first Ctrl-C starts the drain; the request in flight holds it open.
	// Ctrl-C again until rivet is gone, well inside the 30 s grace.
	exited := make(chan error, 1)
	go func() { exited <- rivet.Wait() }()

	for deadline := time.After(5 * time.Second); ; {
		if err := rivet.Process.Signal(os.Interrupt); err != nil {
			t.Fatal(err)
		}

		select {
		case <-exited:
			if code := rivet.ProcessState.ExitCode(); code != -1 {
				t.Errorf("rivet exited with code %d, want killed by the signal", code)
			}
			return
		case <-deadline:
			t.Fatal("rivet still running 5 s after a second Ctrl-C")
		case <-time.After(50 * time.Millisecond):
		}
	}
}

func TestTerminateExitsCleanly(t *testing.T) {
	rivet, _ := startRivet(t, `{"http_address": "127.0.0.1:0"}`)

	if err := rivet.Process.Signal(syscall.SIGTERM); err != nil {
		t.Fatal(err)
	}

	if err := rivet.Wait(); err != nil {
		t.Errorf("rivet after SIGTERM: %v, want a clean exit", err)
	}
}

// == helpers ==

// hangUp sends SIGHUP to this process and returns the next line logged.
func hangUp(t *testing.T, lines *bufio.Scanner) string {
	t.Helper()

	if err := syscall.Kill(os.Getpid(), syscall.SIGHUP); err != nil {
		t.Fatal(err)
	}

	if !lines.Scan() {
		t.Fatal("log closed")
	}

	return lines.Text()
}

// listeningAddr reads the address from serve's first log line.
func listeningAddr(t *testing.T, lines *bufio.Scanner) string {
	t.Helper()

	if !lines.Scan() {
		t.Fatal("log closed before serve listened")
	}

	addr, ok := strings.CutPrefix(lines.Text(), "rivet: listening on ")
	if !ok {
		t.Fatalf("first line %q, want rivet: listening on <addr>", lines.Text())
	}

	return addr
}

// routeTo is a config file with one route.
func routeTo(host, upstream string) string {
	return `{"http_address": "127.0.0.1:0", "routes": [{"host": "` + host + `", "upstream": "` + upstream + `"}]}`
}

func writeConfig(t *testing.T, path, config string) {
	t.Helper()

	if err := os.WriteFile(path, []byte(config), 0o600); err != nil {
		t.Fatal(err)
	}
}

// statusFor asks the server at addr for host and returns the status.
func statusFor(t *testing.T, addr, host string) int {
	t.Helper()

	req, err := http.NewRequest(http.MethodGet, "http://"+addr, nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Host = host

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()

	return resp.StatusCode
}

// startRivet runs rivet serve on config in a child process and returns it
// with the address it listens on. The child is killed when the test ends.
func startRivet(t *testing.T, config string) (*exec.Cmd, string) {
	t.Helper()

	path := filepath.Join(t.TempDir(), "rivet.json")
	writeConfig(t, path, config)

	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}

	rivet := exec.Command(self)
	rivet.Env = append(os.Environ(), serveEnv+"="+path)

	stderr, err := rivet.StderrPipe()
	if err != nil {
		t.Fatal(err)
	}

	if err := rivet.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { rivet.Process.Kill() })

	return rivet, listeningAddr(t, bufio.NewScanner(stderr))
}
