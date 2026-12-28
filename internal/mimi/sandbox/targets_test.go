package sandbox

import "testing"

func TestNormalizeLoopbackOrigin(t *testing.T) {
	tests := []struct {
		name    string
		origin  string
		want    string
		wantErr bool
	}{
		{name: "IPv4", origin: "http://127.0.0.1:43170", want: "127.0.0.1:43170"},
		{name: "localhost is pinned", origin: "http://localhost:43170/", want: "127.0.0.1:43170"},
		{name: "IPv6", origin: "http://[::1]:43170", want: "[::1]:43170"},
		{name: "external IPv4", origin: "http://8.8.8.8:443", wantErr: true},
		{name: "external hostname", origin: "http://example.com:443", wantErr: true},
		{name: "lookalike localhost", origin: "http://localhost.example.com:43170", wantErr: true},
		{name: "HTTPS is not a local broker origin", origin: "https://127.0.0.1:43170", wantErr: true},
		{name: "path is not an origin", origin: "http://127.0.0.1:43170/api", wantErr: true},
		{name: "credentials are rejected", origin: "http://user:pass@127.0.0.1:43170", wantErr: true},
		{name: "query is rejected", origin: "http://127.0.0.1:43170?next=example.com", wantErr: true},
		{name: "empty query marker is rejected", origin: "http://127.0.0.1:43170?", wantErr: true},
		{name: "invalid port", origin: "http://127.0.0.1:0", wantErr: true},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got, err := normalizeLoopbackOrigin(test.origin)
			if (err != nil) != test.wantErr {
				t.Fatalf("normalizeLoopbackOrigin(%q) error = %v, wantErr %v", test.origin, err, test.wantErr)
			}
			if err == nil && got != test.want {
				t.Fatalf("normalizeLoopbackOrigin(%q) = %q, want %q", test.origin, got, test.want)
			}
		})
	}
}
