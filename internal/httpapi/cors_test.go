package httpapi

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestCORSSameOriginCasing(t *testing.T) {
	next := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	})
	for name, handler := range map[string]http.Handler{
		"REST": CORS(nil, next),
		"MCP":  MCPCORS(nil, next),
	} {
		t.Run(name, func(t *testing.T) {
			for _, tc := range []struct {
				origin string
				status int
			}{
				{"https://video.example:8787", http.StatusNoContent},
				{"HTTPS://VIDEO.EXAMPLE:8787", http.StatusNoContent},
				{"http://video.example:8787", http.StatusForbidden},
				{"https://other.example:8787", http.StatusForbidden},
				{"https://video.example:8788", http.StatusForbidden},
				{"https://video.example:8787/path", http.StatusForbidden},
			} {
				request := httptest.NewRequest(http.MethodGet, "https://video.example:8787/api/v2/jobs", nil)
				request.Header.Set("Origin", tc.origin)
				response := httptest.NewRecorder()
				handler.ServeHTTP(response, request)
				if response.Code != tc.status {
					t.Errorf("origin=%q status=%d, want %d", tc.origin, response.Code, tc.status)
				}
			}
		})
	}
}
