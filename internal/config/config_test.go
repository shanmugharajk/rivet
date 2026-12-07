package config

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestParseAcceptsValidConfig(t *testing.T) {
	type route struct{ host, upstream string }

	tests := []struct {
		name   string
		json   string
		addr   string
		routes []route // host normalised, upstream as parsed
	}{
		{"empty object keeps defaults", `{}`, ":8080", nil},
		{"address only", `{"http_address": ":9000"}`, ":9000", nil},
		{
			"two routes",
			`{"routes": [
				{"host": "a.com", "upstream": "http://127.0.0.1:1"},
				{"host": "b.com", "upstream": "https://10.0.0.1:2/api"}
			]}`,
			":8080", []route{{"a.com", "http://127.0.0.1:1"}, {"b.com", "https://10.0.0.1:2/api"}},
		},
		{
			"host is normalised",
			`{"routes": [{"host": "App.Example.COM.:8080", "upstream": "http://x"}]}`,
			":8080", []route{{"app.example.com", "http://x"}},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cfg, err := Parse(strings.NewReader(tt.json))
			if err != nil {
				t.Fatalf("Parse() error = %v, want nil", err)
			}

			if cfg.HTTPAddress != tt.addr {
				t.Errorf("HTTPAddress = %q, want %q", cfg.HTTPAddress, tt.addr)
			}

			if len(cfg.Routes) != len(tt.routes) {
				t.Fatalf("got %d routes, want %d", len(cfg.Routes), len(tt.routes))
			}

			for i, want := range tt.routes {
				got := cfg.Routes[i]

				if got.Host != want.host {
					t.Errorf("Routes[%d].Host = %q, want %q", i, got.Host, want.host)
				}

				if got.UpstreamURL == nil || got.UpstreamURL.String() != want.upstream {
					t.Errorf("Routes[%d].UpstreamURL = %v, want %s", i, got.UpstreamURL, want.upstream)
				}
			}
		})
	}
}

func TestParseRejectsBadConfig(t *testing.T) {
	tests := []struct {
		name string
		json string
		has  string // in the error
	}{
		{"not json", `{`, "EOF"},
		{"unknown field", `{"http_adress": ":80"}`, "http_adress"},
		{"a second object", `{"http_address": ":9000"} {"http_address": ""}`, "data after the config object"},
		{"unknown route field", `{"routes": [{"host": "a.com", "upstraem": "http://x"}]}`, "upstraem"},
		{"empty address", `{"http_address": ""}`, "http_address"},
		{
			"empty host in the second route",
			`{"routes": [{"host": "a.com", "upstream": "http://x"}, {"host": "", "upstream": "http://x"}]}`,
			"routes[1].host",
		},
		{"host is only a port", `{"routes": [{"host": ":8080", "upstream": "http://x"}]}`, "routes[0].host: empty"},
		{"host is a URL", `{"routes": [{"host": "http://a.com", "upstream": "http://x"}]}`, "routes[0].host"},
		{"missing upstream", `{"routes": [{"host": "a.com"}]}`, "routes[0].upstream"},
		{
			"host:port without scheme, in the second route",
			`{"routes": [{"host": "a.com", "upstream": "http://x"}, {"host": "b.com", "upstream": "127.0.0.1:9001"}]}`,
			"routes[1].upstream",
		},
		{"upstream with ftp", `{"routes": [{"host": "a.com", "upstream": "ftp://x"}]}`, "scheme"},
		{"upstream that does not parse", `{"routes": [{"host": "a.com", "upstream": "http://x y"}]}`, "routes[0].upstream"},
		{"upstream without host", `{"routes": [{"host": "a.com", "upstream": "http://"}]}`, "no host"},
		{
			"duplicate host after normalising",
			`{"routes": [
				{"host": "a.com", "upstream": "http://x"},
				{"host": "A.COM.", "upstream": "http://y"}
			]}`,
			`routes[1].host: duplicate host "a.com"`,
		},
		{"empty site host", `{"sites": [{"host": "", "dir": "/srv/a"}]}`, "sites[0].host"},
		{"missing site dir", `{"sites": [{"host": "a.com"}]}`, "sites[0].dir: empty"},
		{"relative site dir", `{"sites": [{"host": "a.com", "dir": "site"}]}`, "sites[0].dir: want an absolute path"},
		{
			"site and route on one host",
			`{
				"routes": [{"host": "a.com", "upstream": "http://x"}],
				"sites": [{"host": "A.com", "dir": "/srv/a"}]
			}`,
			`sites[0].host: duplicate host "a.com"`,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := Parse(strings.NewReader(tt.json))
			if err == nil {
				t.Fatal("Parse() error = nil, want an error")
			}

			if !strings.Contains(err.Error(), tt.has) {
				t.Errorf("error = %q, want it to contain %q", err, tt.has)
			}
		})
	}
}

func TestParseSites(t *testing.T) {
	cfg, err := Parse(strings.NewReader(`{"sites": [
		{"host": "Docs.Example.com", "dir": "/srv/docs/"}
	]}`))
	if err != nil {
		t.Fatalf("Parse() error = %v, want nil", err)
	}

	want := []Site{{Host: "docs.example.com", Dir: "/srv/docs"}}

	if !slices.Equal(cfg.Sites, want) {
		t.Errorf("Sites = %+v, want %+v", cfg.Sites, want)
	}
}

func TestLoadReadsAFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "rivet.json")
	writeFile(t, path, `{"http_address": ":9000"}`)

	cfg, err := Load(path)
	if err != nil {
		t.Fatalf("Load() error = %v, want nil", err)
	}

	if cfg.HTTPAddress != ":9000" {
		t.Errorf("HTTPAddress = %q, want %q", cfg.HTTPAddress, ":9000")
	}
}

func TestLoadErrorsNameTheFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "rivet.json")

	if _, err := Load(path); err == nil {
		t.Error("Load() of a missing file: error = nil, want an error")
	}

	writeFile(t, path, `{"nope": 1}`)

	_, err := Load(path)
	if err == nil || !strings.Contains(err.Error(), path) {
		t.Errorf("error = %v, want it to contain %q", err, path)
	}
}

func writeFile(t *testing.T, path, content string) {
	t.Helper()

	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}
