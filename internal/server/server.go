package server

import (
	"context"
	"fmt"
	"log"
	"net"
	"net/http"
	"time"

	"github.com/shanmugharajk/rivet/internal/config"
	"github.com/shanmugharajk/rivet/internal/proxy"
	"github.com/shanmugharajk/rivet/internal/static"
)

// Limits bound what one client can cost us.
type Limits struct {
	ReadHeaderTimeout time.Duration // a client gets this long to send its request, or we hang up
	IdleTimeout       time.Duration // an open connection with no next request is closed after this
	MaxHeaderBytes    int           // bigger headers are refused (431)
	MaxBodyBytes      int64         // bigger bodies are refused (413)
	ShutdownGrace     time.Duration // on stop, requests already taken get this long to finish
}

const (
	kib = 1024
	mib = 1024 * kib
)

// DefaultLimits are the limits rivet serve runs with.
func DefaultLimits() Limits {
	return Limits{
		ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout:       2 * time.Minute,
		MaxHeaderBytes:    64 * kib,
		MaxBodyBytes:      100 * mib,
		ShutdownGrace:     30 * time.Second,
	}
}

// Server is a listening rivet whose routes can be replaced while it serves.
type Server struct {
	router   *proxy.Router
	listener net.Listener
	http     *http.Server
	grace    time.Duration
	logger   *log.Logger // for requests that could not be forwarded
}

// New listens on cfg's address; nothing is served until Serve.
// Requests that could not be forwarded are logged to logger.
func New(cfg config.Config, limits Limits, logger *log.Logger) (*Server, error) {
	routes, err := handlers(cfg, logger)
	if err != nil {
		return nil, err
	}

	listener, err := net.Listen("tcp", cfg.HTTPAddress)
	if err != nil {
		return nil, err
	}

	router := proxy.NewRouter(routes)

	return &Server{
		router:   router,
		listener: listener,
		grace:    limits.ShutdownGrace,
		logger:   logger,
		http: &http.Server{
			Handler:           proxy.LimitBody(limits.MaxBodyBytes, router),
			ReadHeaderTimeout: limits.ReadHeaderTimeout,
			IdleTimeout:       limits.IdleTimeout,
			MaxHeaderBytes:    limits.MaxHeaderBytes,
		},
	}, nil
}

// Addr is the address the server listens on, such as "127.0.0.1:8080".
func (s *Server) Addr() string {
	return s.listener.Addr().String()
}

// Reload replaces the routes with cfg's. The listen address stays.
func (s *Server) Reload(cfg config.Config) error {
	routes, err := handlers(cfg, s.logger)
	if err != nil {
		return err
	}

	s.router.Swap(routes)

	return nil
}

// Serve answers requests until ctx is cancelled, then lets requests
// in flight finish, for up to the shutdown grace.
func (s *Server) Serve(ctx context.Context) error {
	failed := make(chan error, 1)

	go func() {
		failed <- s.http.Serve(s.listener)
	}()

	select {
	case err := <-failed:
		return err
	case <-ctx.Done():
	}

	// ctx is already cancelled, so the grace period needs its own.
	graceCtx, cancel := context.WithTimeout(context.Background(), s.grace)
	defer cancel()

	return s.http.Shutdown(graceCtx)
}

// handlers builds one handler per host from cfg: a proxy or a site,
// both just an http.Handler to the router.
func handlers(cfg config.Config, logger *log.Logger) (map[string]http.Handler, error) {
	routes := make(map[string]http.Handler, len(cfg.Routes)+len(cfg.Sites))

	for _, route := range cfg.Routes {
		routes[route.Host] = proxy.Forward(route.UpstreamURL, logger)
	}

	for _, site := range cfg.Sites {
		handler, err := static.NewSite(site.Dir)
		if err != nil {
			return nil, fmt.Errorf("site %s: %w", site.Host, err)
		}

		routes[site.Host] = handler
	}

	return routes, nil
}
