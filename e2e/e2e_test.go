//go:build e2e

// Package e2e runs the built rivet binary the way a user does: a config
// file on disk, a real process, real signals and real HTTP.
package e2e

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

// waitLimit bounds every wait, so a hang fails the test instead of stalling it.
const waitLimit = 10 * time.Second

// rivetBin is the binary TestMain builds.
var rivetBin string

func TestMain(m *testing.M) {
	os.Exit(buildAndRun(m))
}

// buildAndRun builds rivet once into a temp folder, runs the tests, then removes it.
func buildAndRun(m *testing.M) int {
	dir, err := os.MkdirTemp("", "rivet-e2e-")
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	defer os.RemoveAll(dir)

	rivetBin = filepath.Join(dir, "rivet")
	build := exec.Command("go", "build", "-o", rivetBin, "github.com/shanmugharajk/rivet/cmd")
	if out, err := build.CombinedOutput(); err != nil {
		fmt.Fprintf(os.Stderr, "build rivet: %v\n%s", err, out)
		return 1
	}

	return m.Run()
}
