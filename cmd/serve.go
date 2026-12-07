package main

import (
	"fmt"
	"io"
	"net/http"

	"github.com/shanmugharajk/rivet/internal/cli"
	"github.com/shanmugharajk/rivet/internal/config"
	"github.com/shanmugharajk/rivet/internal/proxy"
)

func serveCmd() *cli.Command {
	var configPath string

	cmd := &cli.Command{
		Use:   "serve",
		Short: "Run the server",
		Run: func(cmd *cli.Command, args []string) error {
			if len(args) != 0 {
				return cli.Usagef("serve takes no arguments")
			}

			return serve(configPath, cmd.Err())
		},
	}
	cmd.Flags().StringVar(&configPath, "config", "rivet.json", "config file")

	return cmd
}

// serve reads the config file and serves its routes.
func serve(configPath string, log io.Writer) error {
	cfg, err := config.Load(configPath)
	if err != nil {
		return err
	}

	routes := handlers(cfg)

	fmt.Fprintf(log, "rivet: listening on %s\n", cfg.HTTPAddress)

	return http.ListenAndServe(cfg.HTTPAddress, proxy.NewRouter(routes))
}

// handlers builds one handler per host from cfg.
func handlers(cfg config.Config) map[string]http.Handler {
	routes := make(map[string]http.Handler, len(cfg.Routes))

	for _, route := range cfg.Routes {
		routes[route.Host] = proxy.Forward(route.UpstreamURL)
	}

	return routes
}
