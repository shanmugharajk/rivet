package main

import (
	"context"
	"io"
	"log"
	"os"
	"os/signal"
	"syscall"

	"github.com/shanmugharajk/rivet/internal/cli"
	"github.com/shanmugharajk/rivet/internal/config"
	"github.com/shanmugharajk/rivet/internal/server"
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

			ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
			defer stop()
			context.AfterFunc(ctx, stop) // once ctx is done, a second Ctrl-C kills rivet at once

			return serve(ctx, configPath, cmd.Err())
		},
	}
	cmd.Flags().StringVar(&configPath, "config", "rivet.json", "config file")

	return cmd
}

// serve proxies the config file's routes until ctx ends, logging to out; SIGHUP rereads the file.
func serve(ctx context.Context, configPath string, out io.Writer) error {
	logger := log.New(out, "rivet: ", 0)

	cfg, err := config.Load(configPath)
	if err != nil {
		return err
	}

	srv, err := server.New(cfg, server.DefaultLimits(), logger)
	if err != nil {
		return err
	}

	// Caught before the goroutine starts: an early SIGHUP must not kill rivet.
	hangup := make(chan os.Signal, 1)
	signal.Notify(hangup, syscall.SIGHUP)
	defer signal.Stop(hangup)

	go reloadOnHangup(ctx, hangup, srv, configPath, logger)

	logger.Printf("listening on %s", srv.Addr())

	return srv.Serve(ctx)
}

// reloadOnHangup rereads the config on every SIGHUP that hangup brings.
// A broken file is reported and the old routes stay.
func reloadOnHangup(ctx context.Context, hangup <-chan os.Signal, srv *server.Server, configPath string, logger *log.Logger) {
	for {
		select {
		case <-ctx.Done():
			return
		case <-hangup:
		}

		cfg, err := config.Load(configPath)
		if err == nil {
			err = srv.Reload(cfg)
		}

		if err != nil {
			logger.Printf("reload failed, old routes kept: %s", err)
			continue
		}

		logger.Print("reloaded")
	}
}
