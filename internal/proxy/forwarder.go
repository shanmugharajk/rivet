package proxy

import (
	"errors"
	"log"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"time"
)

// transport is shared by every upstream, so idle connections are reused.
var transport = &http.Transport{
	DialContext:           (&net.Dialer{Timeout: 5 * time.Second}).DialContext,
	TLSHandshakeTimeout:   10 * time.Second, // an https upstream that stalls mid-handshake
	ResponseHeaderTimeout: time.Minute,
	IdleConnTimeout:       90 * time.Second,
	MaxIdleConnsPerHost:   32,
}

// Forward returns a handler that sends each request to upstream,
// keeping the original Host. Failures are logged to logger.
func Forward(upstream *url.URL, logger *log.Logger) http.Handler {
	return &httputil.ReverseProxy{
		Transport: transport,
		Rewrite: func(r *httputil.ProxyRequest) {
			r.SetURL(upstream)
			r.Out.Host = r.In.Host
			r.SetXForwarded()
		},
		ErrorHandler: answerFailure(logger),
		ErrorLog:     logger, // the proxy's own complaints, such as a body cut short
	}
}

// answerFailure replies when a request could not be forwarded: 413 if its
// body was over the limit, the client's doing, else 502, logged as ours.
func answerFailure(logger *log.Logger) func(http.ResponseWriter, *http.Request, error) {
	return func(w http.ResponseWriter, r *http.Request, err error) {
		if _, ok := errors.AsType[*http.MaxBytesError](err); ok {
			http.Error(w, "request body too large", http.StatusRequestEntityTooLarge)
			return
		}

		logger.Printf("forward for %s failed: %s", r.Host, err)
		http.Error(w, "bad gateway", http.StatusBadGateway)
	}
}
