package proxy

import (
	"net/http"
	"net/http/httputil"
	"net/url"
)

// Forward returns a handler that sends each request to upstream,
// keeping the original Host.
func Forward(upstream *url.URL) http.Handler {
	return &httputil.ReverseProxy{
		Rewrite: func(r *httputil.ProxyRequest) {
			r.SetURL(upstream)
			r.Out.Host = r.In.Host

			// Tell the upstream the real client: IP, original host, http or https.
			r.SetXForwarded()
		},
	}
}
