package main

import (
	"fmt"
	"os"
)

var version = "dev"

const usage = `Usage:
  rivet version
  rivet serve <addr> <host>=<upstream>...`

func printUsageAndExit() {
	fmt.Fprintln(os.Stderr, usage)
	os.Exit(2)
}

func main() {
	// os.Args[0] - path to the running executable
	args := os.Args[1:]

	if len(args) == 0 {
		printUsageAndExit()
	}

	cmd := args[0]

	switch cmd {
	case "version":
		if len(args) != 1 {
			printUsageAndExit()
		}
		fmt.Println("rivet", version)

	case "serve":
		serveArgs := args[1:]
		if len(serveArgs) < 2 {
			printUsageAndExit()
		}

		addr := serveArgs[0]
		pairs := serveArgs[1:]

		routes, err := parseRoutes(pairs)
		if err != nil {
			fmt.Fprintln(os.Stderr, "rivet:", err)
			os.Exit(2)
		}

		if err := serve(addr, routes); err != nil {
			fmt.Fprintln(os.Stderr, "rivet:", err)
			os.Exit(1)
		}

	default:
		printUsageAndExit()
	}
}
