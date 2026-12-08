//go:build e2e

package e2e

import (
	"bufio"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"
)

// process is one running rivet serve.
type process struct {
	cmd    *exec.Cmd
	addr   string        // where it listens, read from its first log line
	lines  chan string   // its log, one line at a time; closed when the log ends
	exited chan struct{} // closed once the process is gone
	logged []string      // the lines read so far, shown when the test fails
}

// startRivet runs rivet serve on the config at path and waits until it listens.
// The process is killed and waited on when the test ends; on failure its log is shown.
func startRivet(t *testing.T, path string) *process {
	t.Helper()

	logs, logWriter, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}

	p := &process{
		cmd:    exec.CommandContext(t.Context(), rivetBin, "serve", "-config", path),
		lines:  make(chan string, 64),
		exited: make(chan struct{}),
	}
	p.cmd.Stdout = logWriter
	p.cmd.Stderr = logWriter

	if err := p.cmd.Start(); err != nil {
		logs.Close()
		logWriter.Close()
		t.Fatal(err)
	}
	logWriter.Close() // while we hold the write end, the reader never sees EOF

	go readLines(logs, p.lines)

	go func() {
		p.cmd.Wait()
		close(p.exited)
	}()

	// t.Context is cancelled before this runs, which kills a rivet still running.
	t.Cleanup(func() {
		waitFor(t, p.exited, "rivet to exit")
		p.readRest(t)

		if t.Failed() {
			t.Logf("rivet's log:\n%s", strings.Join(p.logged, "\n"))
		}
	})

	line := p.nextLine(t)

	addr, ok := strings.CutPrefix(line, "rivet: listening on ")
	if !ok {
		t.Fatalf("first line %q, want rivet: listening on <addr>", line)
	}
	p.addr = addr

	return p
}

// readLines sends each line of rivet's log on lines, then closes lines when the log ends.
func readLines(logs *os.File, lines chan<- string) {
	defer close(lines)
	defer logs.Close()

	scanner := bufio.NewScanner(logs)
	for scanner.Scan() {
		lines <- scanner.Text()
	}

	// A read error ends the log early: pass it on, so a failing test shows why.
	if err := scanner.Err(); err != nil {
		lines <- "(reading rivet's log failed: " + err.Error() + ")"
	}
}

// nextLine returns the next line rivet logs and keeps it for the failure report.
func (p *process) nextLine(t *testing.T) string {
	t.Helper()

	select {
	case line, ok := <-p.lines:
		if !ok {
			t.Fatal("rivet's log closed")
		}
		p.logged = append(p.logged, line)
		return line
	case <-time.After(waitLimit):
		t.Fatalf("rivet logged nothing within %s", waitLimit)
	}

	return ""
}

// readRest keeps the lines no test read, until the log ends; this also lets readLines finish.
func (p *process) readRest(t *testing.T) {
	t.Helper()

	timeout := time.After(waitLimit)
	for {
		select {
		case line, ok := <-p.lines:
			if !ok {
				return
			}
			p.logged = append(p.logged, line)
		case <-timeout:
			t.Fatalf("rivet's log still open %s after it exited", waitLimit)
		}
	}
}

// signal sends sig to rivet.
func (p *process) signal(t *testing.T, sig os.Signal) {
	t.Helper()

	if err := p.cmd.Process.Signal(sig); err != nil {
		t.Fatal(err)
	}
}

// exitCode waits for rivet to exit and returns its exit code.
func (p *process) exitCode(t *testing.T) int {
	t.Helper()

	waitFor(t, p.exited, "rivet to exit")

	return p.cmd.ProcessState.ExitCode()
}

// waitFor fails the test if done is not closed within waitLimit.
func waitFor(t *testing.T, done <-chan struct{}, what string) {
	t.Helper()

	select {
	case <-done:
	case <-time.After(waitLimit):
		t.Fatalf("waited %s for %s", waitLimit, what)
	}
}

// waitUntilClosed waits until addr refuses new connections.
func waitUntilClosed(t *testing.T, addr string) {
	t.Helper()

	deadline := time.Now().Add(waitLimit)
	for time.Now().Before(deadline) {
		conn, err := net.Dial("tcp", addr)
		if err != nil {
			return
		}
		conn.Close()

		time.Sleep(20 * time.Millisecond)
	}

	t.Fatalf("%s still takes connections after %s", addr, waitLimit)
}

// get asks rivet at addr for host and path and returns the status and body.
func get(addr, host, path string) (int, string, error) {
	req, err := http.NewRequest(http.MethodGet, "http://"+addr+path, nil)
	if err != nil {
		return 0, "", err
	}
	req.Host = host

	client := http.Client{Timeout: waitLimit}

	resp, err := client.Do(req)
	if err != nil {
		return 0, "", err
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return 0, "", err
	}

	return resp.StatusCode, string(body), nil
}

// routeTo is a config file with one route.
func routeTo(host, upstream string) string {
	return fmt.Sprintf(`{"http_address": "127.0.0.1:0", "routes": [{"host": %q, "upstream": %q}]}`, host, upstream)
}

func writeFile(t *testing.T, path, content string) {
	t.Helper()

	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}
