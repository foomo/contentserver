package client_test

import (
	"testing"

	"github.com/foomo/contentserver/v2/client"
	"github.com/stretchr/testify/assert"
)

func TestIsValidURL(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		url  string
		want bool
	}{
		// valid
		{name: "http", url: "http://example.com", want: true},
		{name: "https", url: "https://example.com", want: true},
		{name: "with port", url: "http://localhost:8080", want: true},
		{name: "with path query fragment", url: "https://example.com/a/b?c=d#e", want: true},
		{name: "with userinfo", url: "http://user:pass@example.com", want: true},
		{name: "ipv4", url: "http://127.0.0.1:9191", want: true},
		{name: "ipv6", url: "http://[::1]:9191", want: true},
		{name: "uppercase scheme", url: "HTTPS://example.com", want: true},

		// wrong or missing scheme
		{name: "empty", url: "", want: false},
		{name: "no scheme", url: "example.com", want: false},
		{name: "host and port only", url: "localhost:8080", want: false},
		{name: "scheme relative", url: "//example.com", want: false},
		{name: "absolute path", url: "/foo/bar", want: false},
		{name: "ftp", url: "ftp://example.com", want: false},
		{name: "tcp", url: "tcp://example.com:9191", want: false},
		{name: "file", url: "file:///etc/passwd", want: false},
		{name: "httpx", url: "httpx://example.com", want: false},

		// missing host
		{name: "scheme only", url: "http://", want: false},
		{name: "scheme and path only", url: "http:///path", want: false},
		{name: "opaque", url: "http:example.com", want: false},

		// unparsable: url.Parse returns an error
		{name: "leading space", url: " http://example.com", want: false},
		{name: "space in host", url: "http://exa mple.com", want: false},
		{name: "unclosed ipv6 bracket", url: "http://[::1", want: false},
		{name: "invalid port", url: "http://example.com:port", want: false},
		{name: "control character", url: "http://example.com/\x7f", want: false},
		{name: "invalid escape in host", url: "http://%zz", want: false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, tt.want, client.IsValidURL(tt.url), "IsValidURL(%q)", tt.url)
		})
	}
}
