//go:build e2e

package e2e

import (
	"context"
	"errors"
	"os/exec"
	"testing"
)

func TestBadConfigStopsRivetAtOnce(t *testing.T) {
	t.Parallel()

	tests := []struct {
		file string
		want string
	}{
		{"testdata/typo.json", `rivet: testdata/typo.json: json: unknown field "hots"`},
		{"testdata/relative-dir.json", "rivet: testdata/relative-dir.json: sites[0].dir: want an absolute path"},
		{"testdata/missing-dir.json", "rivet: site site.test: stat /nonexistent/rivet-e2e-site: no such file or directory"},
	}

	for _, tt := range tests {
		t.Run(tt.file, func(t *testing.T) {
			t.Parallel()

			ctx, cancel := context.WithTimeout(t.Context(), waitLimit)
			defer cancel()

			out, err := exec.CommandContext(ctx, rivetBin, "serve", "-config", tt.file).CombinedOutput()

			if exit, ok := errors.AsType[*exec.ExitError](err); !ok || exit.ExitCode() != 1 {
				t.Errorf("rivet: %v, want exit code 1", err)
			}

			if got := string(out); got != tt.want+"\n" {
				t.Errorf("output %q, want the one line %q", got, tt.want)
			}
		})
	}
}
