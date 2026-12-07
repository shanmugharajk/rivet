package main

import (
	"fmt"
	"os"

	"github.com/shanmugharajk/rivet/internal/cli"
)

var version = "dev"

func main() {
	os.Exit(newRoot().Execute(os.Args[1:]))
}

func newRoot() *cli.Command {
	root := &cli.Command{Use: "rivet", Short: "A tiny self-hosted PaaS"}

	root.AddCommand(versionCmd())
	root.AddCommand(serveCmd())

	return root
}

func versionCmd() *cli.Command {
	return &cli.Command{
		Use:   "version",
		Short: "Print the version",
		Run: func(cmd *cli.Command, args []string) error {
			if len(args) != 0 {
				return cli.Usagef("version takes no arguments")
			}

			fmt.Fprintln(cmd.Out(), "rivet", version)

			return nil
		},
	}
}
