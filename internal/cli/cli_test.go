package cli

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"strings"
	"testing"
)

func TestWritersDefaultToProcessStreams(t *testing.T) {
	cmd := &Command{Use: "x"}

	if cmd.Out() != os.Stdout {
		t.Error("Out() is not os.Stdout when nothing is set")
	}

	if cmd.Err() != os.Stderr {
		t.Error("Err() is not os.Stderr when nothing is set")
	}
}

func TestWritersAreInheritedAndOverridable(t *testing.T) {
	var parentOut, parentErr, childOut bytes.Buffer

	parent := &Command{Use: "parent"}
	child := &Command{Use: "child"}
	parent.AddCommand(child)
	parent.SetOut(&parentOut)
	parent.SetErr(&parentErr)

	if child.Out() != &parentOut {
		t.Error("child.Out() is not the parent's writer")
	}

	if child.Err() != &parentErr {
		t.Error("child.Err() is not the parent's writer")
	}

	child.SetOut(&childOut)

	if child.Out() != &childOut {
		t.Error("child.Out() is not its own writer after SetOut")
	}

	if parent.Out() != &parentOut {
		t.Error("parent.Out() changed when the child set its own writer")
	}
}

func TestAddCommandRejectsItself(t *testing.T) {
	cmd := &Command{Use: "x"}

	defer func() {
		if recover() == nil {
			t.Error("AddCommand(itself) did not panic")
		}
	}()

	cmd.AddCommand(cmd)
}

// result is what one Execute call produced.
type result struct {
	code   int
	stdout string
	stderr string
}

func (r result) wantCode(t *testing.T, want int) {
	t.Helper()

	if r.code != want {
		t.Errorf("exit code = %d, want %d\nstdout: %q\nstderr: %q", r.code, want, r.stdout, r.stderr)
	}
}

func (r result) wantStdout(t *testing.T, want string) {
	t.Helper()

	if r.stdout != want {
		t.Errorf("stdout = %q, want %q", r.stdout, want)
	}
}

func (r result) wantStderr(t *testing.T, want string) {
	t.Helper()

	if r.stderr != want {
		t.Errorf("stderr = %q, want %q", r.stderr, want)
	}
}

func (r result) stdoutHas(t *testing.T, parts ...string) {
	t.Helper()

	for _, part := range parts {
		if !strings.Contains(r.stdout, part) {
			t.Errorf("stdout = %q, want it to contain %q", r.stdout, part)
		}
	}
}

func (r result) stderrHas(t *testing.T, parts ...string) {
	t.Helper()

	for _, part := range parts {
		if !strings.Contains(r.stderr, part) {
			t.Errorf("stderr = %q, want it to contain %q", r.stderr, part)
		}
	}
}

// newTestRoot builds the tree every Execute test runs against:
//
//	rivet [-port n]
//	├── echo <words>
//	├── version
//	├── greet [-shout] <name>
//	├── start [-config path]
//	├── app
//	│   └── set [-image name] <name>
//	└── fail                      returns failErr
func newTestRoot(failErr error) *Command {
	var port int

	root := &Command{Use: "rivet", Short: "A test root"}
	root.Flags().IntVar(&port, "port", 8080, "port to listen on")

	root.AddCommand(&Command{
		Use:   "echo <words>",
		Short: "Print the arguments",
		Run: func(cmd *Command, args []string) error {
			fmt.Fprintln(cmd.Out(), strings.Join(args, " "))
			return nil
		},
	})

	root.AddCommand(&Command{
		Use:   "version",
		Short: "Print the version",
		Run: func(cmd *Command, args []string) error {
			fmt.Fprintln(cmd.Out(), "rivet test")
			return nil
		},
	})

	root.AddCommand(greetCmd())

	var config string

	start := &Command{
		Use:   "start",
		Short: "Start the server",
		Run: func(cmd *Command, args []string) error {
			fmt.Fprintf(cmd.Out(), "port=%d config=%s args=%v\n", port, config, args)
			return nil
		},
	}
	start.Flags().StringVar(&config, "config", "rivet.json", "config file")
	root.AddCommand(start)

	root.AddCommand(appCmd(&port))

	root.AddCommand(&Command{
		Use:   "fail",
		Short: "Return the test's error",
		Run: func(cmd *Command, args []string) error {
			return failErr
		},
	})

	return root
}

// greetCmd is a leaf with one flag: greet [-shout] <name>.
func greetCmd() *Command {
	var shout bool

	cmd := &Command{
		Use:   "greet <name>",
		Short: "Greet someone",
		Run: func(cmd *Command, args []string) error {
			if len(args) != 1 {
				return Usagef("greet needs exactly one name")
			}

			msg := fmt.Sprintf("Hello, %s!", args[0])
			if shout {
				msg = strings.ToUpper(msg)
			}

			fmt.Fprintln(cmd.Out(), msg)
			return nil
		},
	}
	cmd.Flags().BoolVar(&shout, "shout", false, "uppercase the greeting")

	return cmd
}

// appCmd is a group: app → set [-image name] <name>; set also prints a non-default root port.
func appCmd(port *int) *Command {
	var image string

	set := &Command{
		Use:   "set <name>",
		Short: "Create or update an app",
		Run: func(cmd *Command, args []string) error {
			if len(args) != 1 {
				return Usagef("set needs exactly one name")
			}

			line := fmt.Sprintf("set %s image=%s", args[0], image)
			if *port != 8080 {
				line += fmt.Sprintf(" port=%d", *port)
			}

			fmt.Fprintln(cmd.Out(), line)
			return nil
		},
	}
	set.Flags().StringVar(&image, "image", "", "image to run")

	app := &Command{Use: "app", Short: "Manage apps"}
	app.AddCommand(set)

	return app
}

// execute runs root with args, capturing both streams.
func execute(root *Command, args ...string) result {
	var stdout, stderr bytes.Buffer

	root.SetOut(&stdout)
	root.SetErr(&stderr)
	code := root.Execute(args)

	return result{code: code, stdout: stdout.String(), stderr: stderr.String()}
}

func TestExecuteRuns(t *testing.T) {
	tests := []struct {
		name string
		args []string
		want string // exact stdout; exit 0, stderr empty
	}{
		{"leaf with args", []string{"echo", "a", "b"}, "a b\n"},
		{"leaf flag off", []string{"greet", "bob"}, "Hello, bob!\n"},
		{"leaf flag on", []string{"greet", "-shout", "bob"}, "HELLO, BOB!\n"},
		{"defaults", []string{"start"}, "port=8080 config=rivet.json args=[]\n"},
		{"root flag", []string{"--port", "3000", "start"}, "port=3000 config=rivet.json args=[]\n"},
		{"root and leaf flags", []string{"--port", "3000", "start", "--config", "a.json"}, "port=3000 config=a.json args=[]\n"},
		{"single dash and =", []string{"-port=3000", "start", "-config=a.json", "extra"}, "port=3000 config=a.json args=[extra]\n"},
		{"two levels down", []string{"app", "set", "blog"}, "set blog image=\n"},
		{"flags at every level", []string{"--port", "3000", "app", "set", "--image", "nginx", "blog"}, "set blog image=nginx port=3000\n"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := execute(newTestRoot(nil), tt.args...)

			got.wantCode(t, 0)
			got.wantStdout(t, tt.want)
			got.wantStderr(t, "")
		})
	}
}

func TestExecuteHelp(t *testing.T) {
	tests := []struct {
		name string
		args []string
		has  []string // in stdout; exit 0, stderr empty
	}{
		{"-h", []string{"-h"}, []string{"Usage:", "echo", "Print the arguments", "version", "Print the version"}},
		{"-help", []string{"-help"}, []string{"Usage:", "echo"}},
		{"--help", []string{"--help"}, []string{"Usage:", "echo"}},
		{"help word", []string{"help"}, []string{"Usage:", "echo"}},
		{"root help lists root flags", []string{"-h"}, []string{"-port", "port to listen on", "start", "Start the server"}},
		{"help after a root flag", []string{"--port", "3000", "help"}, []string{"Usage:", "start"}},
		{"leaf help shows use line and flags", []string{"greet", "-h"}, []string{"greet <name>", "-shout", "uppercase the greeting"}},
		{"leaf without flags still answers -h", []string{"version", "-h"}, []string{"version"}},
		{"group help", []string{"app", "-h"}, []string{"rivet app <command>", "set", "Create or update an app"}},
		{"leaf help two levels down", []string{"app", "set", "-h"}, []string{"rivet app set <name>", "-image"}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := execute(newTestRoot(nil), tt.args...)

			got.wantCode(t, 0)
			got.stdoutHas(t, tt.has...)
			got.wantStderr(t, "")
		})
	}
}

func TestExecuteUsageMistakes(t *testing.T) {
	tests := []struct {
		name string
		args []string
		has  []string // in stderr; exit 2, stdout empty
	}{
		{"no args", nil, []string{"Usage:", "echo", "Print the arguments", "version", "Print the version"}},
		{"unknown command", []string{"bogus"}, []string{`unknown command "bogus"`, "Usage:", "echo"}},
		{"unknown leaf flag", []string{"greet", "-nope", "bob"}, []string{"-nope"}},
		{"flag after the argument is an argument", []string{"greet", "bob", "-shout"}, []string{"greet needs exactly one name"}},
		{"unknown root flag", []string{"--nope", "start"}, []string{"-nope"}},
		{"bad root flag value", []string{"--port", "abc", "start"}, []string{"abc"}},
		{"root flag after the command", []string{"start", "--port", "3000"}, []string{"-port"}},
		{"root flag but no command", []string{"--port", "3000"}, []string{"Usage:", "start"}},
		{"group without a subcommand", []string{"app"}, []string{"Usage:", "set", "Create or update an app"}},
		{"unknown subcommand", []string{"app", "bogus"}, []string{`rivet app: unknown command "bogus"`, "set"}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := execute(newTestRoot(nil), tt.args...)

			got.wantCode(t, 2)
			got.wantStdout(t, "")
			got.stderrHas(t, tt.has...)
		})
	}
}

func TestExecuteRunErrors(t *testing.T) {
	tests := []struct {
		name     string
		err      error
		wantCode int
		has      string // in stderr; stdout empty
	}{
		{"runtime error", errors.New("boom"), 1, "rivet: boom\n"},
		{"usage error", Usagef("fail takes no %s", "arguments"), 2, "fail takes no arguments"},
		{"wrapped usage error", fmt.Errorf("loading: %w", Usagef("bad input")), 2, "loading: bad input"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := execute(newTestRoot(tt.err), "fail")

			got.wantCode(t, tt.wantCode)
			got.wantStdout(t, "")
			got.stderrHas(t, tt.has)
		})
	}
}

func TestExecuteRunsWithItsOwnCommand(t *testing.T) {
	var ran *Command

	root := &Command{Use: "rivet"}
	leaf := &Command{
		Use: "leaf",
		Run: func(cmd *Command, args []string) error {
			ran = cmd
			return nil
		},
	}
	root.AddCommand(leaf)

	execute(root, "leaf").wantCode(t, 0)

	if ran != leaf {
		t.Error("Run did not receive its own command as cmd")
	}
}
