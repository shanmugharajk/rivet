// Package config loads rivet.json and checks it.
package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"strings"

	"github.com/shanmugharajk/rivet/internal/proxy"
)

// Config holds everything in rivet.json.
type Config struct {
	HTTPAddress string  `json:"http_address"`
	Routes      []Route `json:"routes"`
	Sites       []Site  `json:"sites"`
}

// Route sends one host to an upstream URL.
type Route struct {
	Host     string `json:"host"`
	Upstream string `json:"upstream"`

	// UpstreamURL is Upstream parsed, set by Parse; not in the file.
	UpstreamURL *url.URL `json:"-"`
}

// Site serves the files in one folder for one host.
type Site struct {
	Host string `json:"host"`
	Dir  string `json:"dir"`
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

// check normalises every host and folder, parses every upstream and reports the first broken field by name.
func (c *Config) check() error {
	if c.HTTPAddress == "" {
		return errors.New("http_address: empty")
	}

	// A host belongs to one route or one site, never both.
	seen := make(map[string]bool, len(c.Routes)+len(c.Sites))

	for i := range c.Routes {
		route := &c.Routes[i]

		host, err := claimHost(route.Host, seen)
		if err != nil {
			return fmt.Errorf("routes[%d].host: %w", i, err)
		}

		upstream, err := parseUpstream(route.Upstream)
		if err != nil {
			return fmt.Errorf("routes[%d].upstream: %w", i, err)
		}

		route.Host = host
		route.UpstreamURL = upstream
	}

	for i := range c.Sites {
		site := &c.Sites[i]

		host, err := claimHost(site.Host, seen)
		if err != nil {
			return fmt.Errorf("sites[%d].host: %w", i, err)
		}

		dir, err := checkDir(site.Dir)
		if err != nil {
			return fmt.Errorf("sites[%d].dir: %w", i, err)
		}

		site.Host = host
		site.Dir = dir
	}

	return nil
}

// claimHost normalises raw and marks it taken in seen.
func claimHost(raw string, seen map[string]bool) (string, error) {
	host, err := checkHost(raw)
	if err != nil {
		return "", err
	}

	if seen[host] {
		return "", fmt.Errorf("duplicate host %q", host)
	}

	seen[host] = true

	return host, nil
}

// checkHost normalises raw; a URL or an empty name is refused.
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

// checkDir wants an absolute path: rivet's working folder depends on how it was started.
func checkDir(raw string) (string, error) {
	if raw == "" {
		return "", errors.New("empty")
	}

	if !filepath.IsAbs(raw) {
		return "", errors.New("want an absolute path")
	}

	return filepath.Clean(raw), nil
}
