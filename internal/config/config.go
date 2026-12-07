// Package config loads rivet.json and checks it.
package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"strings"

	"github.com/shanmugharajk/rivet/internal/proxy"
)

// Config holds everything in rivet.json.
type Config struct {
	HTTPAddress string  `json:"http_address"`
	Routes      []Route `json:"routes"`
}

// Route sends one host to an upstream URL.
type Route struct {
	Host     string `json:"host"`
	Upstream string `json:"upstream"`

	// UpstreamURL is Upstream parsed, set by Parse; not in the file.
	UpstreamURL *url.URL `json:"-"`
}

// Default returns the values used for any field the file leaves out.
func Default() Config {
	return Config{HTTPAddress: ":8080"}
}

// Load reads and checks the file at path.
func Load(path string) (Config, error) {
	file, err := os.Open(path)
	if err != nil {
		return Config{}, err
	}
	defer file.Close()

	cfg, err := Parse(file)
	if err != nil {
		return Config{}, fmt.Errorf("%s: %w", path, err)
	}

	return cfg, nil
}

// Parse decodes JSON over the defaults and checks the result.
// Hosts come back normalised, upstreams parsed.
func Parse(r io.Reader) (Config, error) {
	cfg := Default()

	decoder := json.NewDecoder(r)
	decoder.DisallowUnknownFields()

	if err := decoder.Decode(&cfg); err != nil {
		return Config{}, err
	}

	// One object, then the end: anything after it is a mistake, not ignored.
	if _, err := decoder.Token(); !errors.Is(err, io.EOF) {
		return Config{}, errors.New("data after the config object")
	}

	if err := cfg.check(); err != nil {
		return Config{}, err
	}

	return cfg, nil
}

// check normalises every host, parses every upstream and reports the first broken field by name.
func (c *Config) check() error {
	if c.HTTPAddress == "" {
		return errors.New("http_address: empty")
	}

	seen := make(map[string]bool, len(c.Routes))

	for i := range c.Routes {
		route := &c.Routes[i]

		host, err := checkHost(route.Host)
		if err != nil {
			return fmt.Errorf("routes[%d].host: %w", i, err)
		}

		if seen[host] {
			return fmt.Errorf("routes[%d].host: duplicate host %q", i, host)
		}

		upstream, err := parseUpstream(route.Upstream)
		if err != nil {
			return fmt.Errorf("routes[%d].upstream: %w", i, err)
		}

		seen[host] = true
		route.Host = host
		route.UpstreamURL = upstream
	}

	return nil
}

func checkHost(raw string) (string, error) {
	if strings.Contains(raw, "/") {
		return "", errors.New("want a name like example.com, not a URL")
	}

	host := proxy.NormalizeHost(raw)
	if host == "" {
		return "", errors.New("empty")
	}

	return host, nil
}

// parseUpstream parses an upstream address: an http or https URL with a host.
func parseUpstream(raw string) (*url.URL, error) {
	u, err := url.Parse(raw)
	if err != nil {
		return nil, err
	}

	if u.Scheme != "http" && u.Scheme != "https" {
		return nil, errors.New("scheme must be http or https")
	}

	if u.Host == "" {
		return nil, errors.New("no host")
	}

	return u, nil
}
