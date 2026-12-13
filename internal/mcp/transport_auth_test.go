package mcp

import (
	"net"
	"net/http/httptest"
	"testing"
)

func TestValidTransportSameOrigin(t *testing.T) {
	transport := &Transport{}
	info := RequestInfo{ClientIP: net.ParseIP("127.0.0.1"), Proto: "https", Host: "video.example:8787"}
	for _, tc := range []struct {
		origin string
		valid  bool
	}{
		{"https://video.example:8787", true},
		{"https://VIDEO.EXAMPLE:8787", true},
		{"HTTPS://VIDEO.EXAMPLE:8787", true},
		{"http://video.example:8787", false},
		{"https://video.example:8788", false},
		{"https://other.example:8787", false},
		{"https://video.example:8787/path", false},
		{"https://user@video.example:8787", false},
		{"null", false},
	} {
		t.Run(tc.origin, func(t *testing.T) {
			request := httptest.NewRequest("POST", "https://video.example:8787/mcp", nil)
			request.Header.Set("Origin", tc.origin)
			if got := transport.validTransport(request, info); got != tc.valid {
				t.Fatalf("validTransport=%v, want %v", got, tc.valid)
			}
		})
	}
}

func TestBearerToken(t *testing.T) {
	for _, scheme := range []string{"Bearer", "bearer", "BEARER", "bEaReR"} {
		t.Run(scheme, func(t *testing.T) {
			token, ok := bearerToken([]string{scheme + " secret-token"})
			if !ok || token != "secret-token" {
				t.Fatalf("token=%q ok=%v", token, ok)
			}
		})
	}
	for _, values := range [][]string{nil, {""}, {"Bearer"}, {"Bearer "}, {"Basic secret"}, {" Bearer secret"}, {"Bearer  secret"}, {"Bearer\tsecret"}, {"Bearer secret token"}, {"Bearer secret\n"}, {"Bearer secret", "Bearer secret"}} {
		if token, ok := bearerToken(values); ok {
			t.Errorf("accepted malformed authorization %q as %q", values, token)
		}
	}
}
