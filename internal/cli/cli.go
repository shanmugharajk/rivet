package cli

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"
)

// Command is one CLI command.
// If Run is set, it executes.
// Otherwise, it holds subcommands in children.
type Command struct {
	// Usage line, e.g. "deploy <app>".
	Use string

	// One-line description, e.g. "Deploy an app".
	Short string
	Run   func(cmd *Command, args []string) error

	outWriter io.Writer
	errWriter io.Writer

	flags    *flag.FlagSet
	parent   *Command
	children []*Command
}

// Name is the first word of Use.
func (c *Command) Name() string {
	name, _, _ := strings.Cut(c.Use, " ")
	return name
}

func (c *Command) AddCommand(child *Command) {
	if child == c {
		panic("cli: a command cannot be its own child")
	}

	child.parent = c
	c.children = append(c.children, child)
}

// SetOut sends output to writer instead of stdout, e.g. a buffer so tests can read it.
func (c *Command) SetOut(writer io.Writer) {
	c.outWriter = writer
}

// SetErr sends errors to writer instead of stderr, e.g. a buffer so tests can read it.
func (c *Command) SetErr(writer io.Writer) {
	c.errWriter = writer
}

// Out is where results go
// this command's writer, else its parent's, else stdout.
func (c *Command) Out() io.Writer {
	if c.outWriter != nil {
		return c.outWriter
	}

	if c.parent != nil {
		return c.parent.Out()
	}

	return os.Stdout
}

// Err is where errors go
// this command's writer, else its parent's, else stderr.
func (c *Command) Err() io.Writer {
	if c.errWriter != nil {
		return c.errWriter
	}

	if c.parent != nil {
		return c.parent.Err()
	}

	return os.Stderr
}

// Flags returns this command's flag set, the same one on every call.
func (c *Command) Flags() *flag.FlagSet {
	if c.flags == nil {
		c.flags = flag.NewFlagSet(c.Name(), flag.ContinueOnError)
		// io.Discard - prevents the FlagSet's own internal printing.
		c.flags.SetOutput(io.Discard)
	}

	return c.flags
}

// Execute runs the command that args select and returns the exit code:
// 0 done, 1 the command failed, 2 it was called the wrong way.
func (c *Command) Execute(args []string) int {
	err := c.Flags().Parse(args)

	if errors.Is(err, flag.ErrHelp) {
		c.printUsage(c.Out())
		return 0
	}

	if err != nil {
		return c.report(Usagef("%s", err))
	}

	rest := c.Flags().Args()

	if c.Run != nil {
		return c.report(c.Run(c, rest))
	}

	return c.dispatch(rest)
}

// dispatch hands args to the child that their first word names.
func (c *Command) dispatch(args []string) int {
	if len(args) == 0 {
		c.printUsage(c.Err())
		return 2
	}

	name, rest := args[0], args[1:]

	if name == "help" {
		c.printUsage(c.Out())
		return 0
	}

	child := c.findChild(name)
	if child == nil {
		fmt.Fprintf(c.Err(), "%s: unknown command %q\n\n", c.path(), name)
		c.printUsage(c.Err())
		return 2
	}

	return child.Execute(rest)
}

func (c *Command) findChild(name string) *Command {
	for _, child := range c.children {
		if child.Name() == name {
			return child
		}
	}

	return nil
}

// report prints err, if any, and turns it into an exit code.
func (c *Command) report(err error) int {
	if err == nil {
		return 0
	}

	fmt.Fprintf(c.Err(), "%s: %s\n", c.root().Name(), err)

	if _, ok := errors.AsType[*UsageError](err); ok {
		return 2
	}

	return 1
}

func (c *Command) root() *Command {
	if c.parent == nil {
		return c
	}

	return c.parent.root()
}

// printUsage writes the help for this command: what it is, how to call it,
// its flags and its subcommands.
func (c *Command) printUsage(out io.Writer) {
	if c.Short != "" {
		fmt.Fprintf(out, "%s\n\n", c.Short)
	}

	fmt.Fprintf(out, "Usage:\n  %s\n", c.useLine())

	if c.hasFlags() {
		fmt.Fprintln(out, "\nFlags:")
		c.Flags().VisitAll(func(f *flag.Flag) {
			fmt.Fprintf(out, "  -%-12s %s\n", f.Name, f.Usage)
		})
	}

	if len(c.children) > 0 {
		fmt.Fprintln(out, "\nCommands:")
		for _, child := range c.children {
			fmt.Fprintf(out, "  %-13s %s\n", child.Name(), child.Short)
		}
	}
}

// useLine is the full call, such as "rivet app set <name>".
func (c *Command) useLine() string {
	line := c.Use

	if c.parent != nil {
		line = c.parent.path() + " " + line
	}

	if c.Run == nil {
		line += " <command>"
	}

	return line
}

// path is the words typed to reach this command, such as "rivet app".
func (c *Command) path() string {
	if c.parent == nil {
		return c.Name()
	}

	return c.parent.path() + " " + c.Name()
}

func (c *Command) hasFlags() bool {
	found := false
	c.Flags().VisitAll(func(*flag.Flag) { found = true })

	return found
}
