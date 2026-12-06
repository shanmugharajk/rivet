package proxy

import (
	"net"
	"net/http"
	"strings"
)

// Router stores handlers for the registered domains
type Router struct {
	routes map[string]http.Handler
}

func NewRouter(routes map[string]http.Handler) *Router {
	return &Router{routes: normalizeRoutes(routes)}
}

func (rt *Router) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	host := NormalizeHost(r.Host)

	if host == "" {
		http.Error(w, "host is missing", http.StatusBadRequest)
		return
	}

	if hanlder, ok := rt.routes[host]; ok {
		hanlder.ServeHTTP(w, r)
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

	// having '.' trim since chrome allows like,
	// https://example.com. -> https://example.com.
	// https://example.com.... -> https://example.com. (one dot)
	// So we are also normalizing the single dot here
	return strings.ToLower(strings.TrimSuffix(host, "."))
}

func normalizeRoutes(routes map[string]http.Handler) map[string]http.Handler {
	normalized := make(map[string]http.Handler, len(routes))

	for host, handler := range routes {
		normalized[NormalizeHost(host)] = handler
	}

	return normalized
}
