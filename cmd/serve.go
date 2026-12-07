package main

import (
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"

	"github.com/shanmugharajk/rivet/internal/cli"
	"github.com/shanmugharajk/rivet/internal/proxy"
)

func serveCmd() *cli.Command {
	return &cli.Command{
		Use:   "serve <addr> <host>=<upstream>...",
		Short: "Run the server",
		Run: func(cmd *cli.Command, args []string) error {
			if len(args) < 2 {
				return cli.Usagef("serve needs an address and at least one route")
			}

			routes, err := parseRoutes(args[1:])
			if err != nil {
				return cli.Usagef("%s", err)
			}

			return serve(args[0], routes)
		},
	}
}

func serve(addr string, routes map[string]http.Handler) error {
	return http.ListenAndServe(addr, proxy.NewRouter(routes))
}

// parseRoutes turns host=upstream arguments into one handler per host.
func parseRoutes(pairs []string) (map[string]http.Handler, error) {
	routes := make(map[string]http.Handler, len(pairs))

	for _, pair := range pairs {
		host, upstream, err := parseRoute(pair)
		if err != nil {
			return nil, fmt.Errorf("route %q: %w", pair, err)
		}

		if _, ok := routes[host]; ok {
			return nil, fmt.Errorf("route %q: duplicate host %q", pair, host)
		}

		routes[host] = proxy.Forward(upstream)
	}

	return routes, nil
}

// parseRoute splits one host=upstream argument and checks both values.
func parseRoute(pair string) (string, *url.URL, error) {
	host, rawUpstreamURL, ok := strings.Cut(pair, "=")
	if !ok {
		return "", nil, errors.New("want host=upstream")
	}

	if strings.Contains(host, "/") {
		return "", nil, errors.New("host must be a name like example.com, not a URL")
	}

	host = proxy.NormalizeHost(host)
	if host == "" {
		return "", nil, errors.New("empty host")
	}

	upstreamURL, err := parseURL(rawUpstreamURL)
	if err != nil {
		return "", nil, err
	}

	return host, upstreamURL, nil
}

// parseURL parses an upstream address: an http or https URL with a host.
func parseURL(rawURL string) (*url.URL, error) {
	u, err := url.Parse(rawURL)
	if err != nil {
		return nil, err
	}

	if u.Scheme != "http" && u.Scheme != "https" {
		return nil, errors.New("scheme should be either http or https")
	}

	if u.Host == "" {
		return nil, errors.New("upstream has no host")
	}

	return u, nil
}
