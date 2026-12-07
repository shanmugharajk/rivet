package server

import (
	"context"
	"net"
	"net/http"
	"time"

	"github.com/shanmugharajk/rivet/internal/config"
	"github.com/shanmugharajk/rivet/internal/proxy"
)

// Limits are the bounds rivet serve runs with; for now, how long a stop waits.
type Limits struct {
	ShutdownGrace time.Duration // for requests in flight when we stop
}

// DefaultLimits are the limits rivet serve runs with.
func DefaultLimits() Limits {
	return Limits{ShutdownGrace: 30 * time.Second}
}

// Server is a listening rivet whose routes can be replaced while it serves.
type Server struct {
	router   *proxy.Router
	listener net.Listener
	http     *http.Server
	grace    time.Duration
}

// New listens on cfg's address; nothing is served until Serve.
func New(cfg config.Config, limits Limits) (*Server, error) {
	listener, err := net.Listen("tcp", cfg.HTTPAddress)
	if err != nil {
		return nil, err
	}

	router := proxy.NewRouter(handlers(cfg))

	return &Server{
		router:   router,
		listener: listener,
		http:     &http.Server{Handler: router},
		grace:    limits.ShutdownGrace,
	}, nil
}

// Addr is the address the server listens on, such as "127.0.0.1:8080".
func (s *Server) Addr() string {
	return s.listener.Addr().String()
}

// Reload replaces the routes with cfg's. The listen address stays.
func (s *Server) Reload(cfg config.Config) {
	s.router.Swap(handlers(cfg))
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

// handlers builds one handler per host from cfg.
func handlers(cfg config.Config) map[string]http.Handler {
	routes := make(map[string]http.Handler, len(cfg.Routes))

	for _, route := range cfg.Routes {
		routes[route.Host] = proxy.Forward(route.UpstreamURL)
	}

	return routes
}
