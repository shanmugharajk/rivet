package main

import (
	"slices"
	"strings"
	"testing"
)

func TestParseRoutesAcceptsValidRoutes(t *testing.T) {
	tests := []struct {
		name  string
		pairs []string
		hosts []string
	}{
		{
			name:  "one route",
			pairs: []string{"app.localhost=http://127.0.0.1:9001"},
			hosts: []string{"app.localhost"},
		},
		{
			name:  "two routes",
			pairs: []string{"a.com=http://127.0.0.1:1", "b.com=https://10.0.0.1:2"},
			hosts: []string{"a.com", "b.com"},
		},
		{
			name:  "host is normalised",
			pairs: []string{"App.Example.COM.=http://x"},
			hosts: []string{"app.example.com"},
		},
		{
			name:  "port in host is dropped",
			pairs: []string{"app.localhost:8080=http://x"},
			hosts: []string{"app.localhost"},
		},
		{
			name:  "upstream with a path",
			pairs: []string{"a.com=http://x/api"},
			hosts: []string{"a.com"},
		},
		{
			name:  "no routes",
			pairs: nil,
			hosts: nil,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			routes, err := parseRoutes(tt.pairs)
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}

			var hosts []string
			for host, handler := range routes {
				if handler == nil {
					t.Errorf("host %q has a nil handler", host)
				}
				hosts = append(hosts, host)
			}
			slices.Sort(hosts)

			if !slices.Equal(hosts, tt.hosts) {
				t.Errorf("hosts = %q, want %q", hosts, tt.hosts)
			}
		})
	}
}

func TestParseRoutesRejectsBadRoutes(t *testing.T) {
	tests := []struct {
		name  string
		pairs []string
		want  string
	}{
		{
			name:  "no separator",
			pairs: []string{"bad"},
			want:  `route "bad": want host=upstream`,
		},
		{
			name:  "empty host",
			pairs: []string{"=http://x"},
			want:  `route "=http://x": empty host`,
		},
		{
			name:  "host is only a port",
			pairs: []string{":8080=http://x"},
			want:  `route ":8080=http://x": empty host`,
		},
		{
			name:  "host is only a dot",
			pairs: []string{".=http://x"},
			want:  `route ".=http://x": empty host`,
		},
		{
			name:  "host is a URL",
			pairs: []string{"https://a=http://x"},
			want:  `route "https://a=http://x": host must be a name like example.com, not a URL`,
		},
		{
			name:  "host has a path",
			pairs: []string{"a/b=http://x"},
			want:  `route "a/b=http://x": host must be a name`,
		},
		{
			name:  "upstream without scheme",
			pairs: []string{"a=x:1"},
			want:  `route "a=x:1": scheme`,
		},
		{
			name:  "upstream with another scheme",
			pairs: []string{"a=ftp://x"},
			want:  `route "a=ftp://x": scheme`,
		},
		{
			name:  "upstream without host",
			pairs: []string{"a=http://"},
			want:  `route "a=http://": upstream has no host`,
		},
		{
			name:  "empty upstream",
			pairs: []string{"a="},
			want:  `route "a=": scheme`,
		},
		{
			name:  "upstream that doesn't parse",
			pairs: []string{"a=http://x y"},
			want:  `route "a=http://x y": parse`,
		},
		{
			name:  "duplicate host",
			pairs: []string{"a=http://x", "a=http://y"},
			want:  `route "a=http://y": duplicate host "a"`,
		},
		{
			name:  "duplicate after lowercasing",
			pairs: []string{"a=http://x", "A=http://y"},
			want:  `duplicate host "a"`,
		},
		{
			name:  "duplicate after trailing dot",
			pairs: []string{"a=http://x", "a.=http://y"},
			want:  `duplicate host "a"`,
		},
		{
			name:  "duplicate after port",
			pairs: []string{"a=http://x", "a:8080=http://y"},
			want:  `duplicate host "a"`,
		},
		{
			name:  "one bad route among good ones",
			pairs: []string{"a=http://x", "bad", "b=http://y"},
			want:  `route "bad"`,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			routes, err := parseRoutes(tt.pairs)

			if err == nil {
				t.Fatalf("got routes %v, want an error containing %q", routes, tt.want)
			}

			if !strings.Contains(err.Error(), tt.want) {
				t.Errorf("error = %q, want it to contain %q", err, tt.want)
			}

			if routes != nil {
				t.Errorf("got routes %v alongside the error, want nil", routes)
			}
		})
	}
}
