package proxy

import (
	"net"
	"net/http"
	"strings"
	"sync/atomic"
)

// Router sends each request to the handler registered for its host.
type Router struct {
	// The whole table can be swapped while requests are being served.
	// Load/Store swap the whole pointer in one step:
	// a reader gets the old table or the new one, never half of each.
	routes atomic.Pointer[map[string]http.Handler]
}

// NewRouter returns a Router for routes, keyed by host name.
func NewRouter(routes map[string]http.Handler) *Router {
	rt := &Router{}
	rt.Swap(routes)

	return rt
}

// ServeHTTP receives every user request and serves it from the upstream matching its host.
func (rt *Router) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	host := NormalizeHost(r.Host)

	if host == "" {
		http.Error(w, "missing host", http.StatusBadRequest)
		return
	}

	routes := *rt.routes.Load()

	if handler, ok := routes[host]; ok {
		handler.ServeHTTP(w, r)
		return
	}

	http.NotFound(w, r)
}

// NormalizeHost lowercases host and drops its port, IPv6 brackets and trailing dot:
// "[::1]:8080" and "[::1]" are both "::1".
func NormalizeHost(host string) string {
	// if not port then 'SplitHostPort' gives error
	if name, _, err := net.SplitHostPort(host); err == nil {
		host = name
	} else if strings.HasPrefix(host, "[") && strings.HasSuffix(host, "]") {
		host = host[1 : len(host)-1]
	}

	// Browsers accept "example.com." with a trailing dot; drop it so it matches "example.com".
	return strings.ToLower(strings.TrimSuffix(host, "."))
}

// Swap replaces every route at once. A request already being served
// finishes on the table it started with.
func (rt *Router) Swap(routes map[string]http.Handler) {
	table := normalizeRoutes(routes)
	rt.routes.Store(&table)
}

func normalizeRoutes(routes map[string]http.Handler) map[string]http.Handler {
	normalized := make(map[string]http.Handler, len(routes))

	for host, handler := range routes {
		normalized[NormalizeHost(host)] = handler
	}

	return normalized
}
