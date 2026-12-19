package application

import (
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"videocutlist/internal/settings"
)

func TestPrivateSession(t *testing.T) {
	t.Setenv("VIDEOCUTLIST_AUTH_MODE", "none")
	t.Setenv("VIDEOCUTLIST_MCP_ENABLED", "true")
	t.Setenv("VIDEOCUTLIST_FFMPEG_PATH", "untrusted")
	t.Setenv("VIDEOCUTLIST_MEDIA_ROOTS_JSON", "invalid")
	token := strings.Repeat("x", 48)
	data, media, exports := t.TempDir(), t.TempDir(), t.TempDir()
	cfg, err := config.Desktop(data, media, exports, token)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.MCPEnabled || cfg.FFmpegPath != "ffmpeg" || cfg.MediaRoots["Library"] != media || cfg.ExportDir != exports || filepath.Dir(cfg.DatabasePath) != data || filepath.Dir(cfg.CacheDir) != data {
		t.Fatal("unexpected desktop paths or environment overrides")
	}
	for range 2 {
		called := false
		err = Run(t.Context(), cfg, func(api http.Handler) error {
			called = true
			for _, tc := range []struct {
				token string
				want  int
			}{{"", 401}, {token, 200}} {
				req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/api/v2/projects", nil)
				if tc.token != "" {
					req.Header.Set("Authorization", "Bearer "+tc.token)
				}
				recorder := httptest.NewRecorder()
				api.ServeHTTP(recorder, req)
				if recorder.Code != tc.want {
					t.Errorf("got %d, want %d: %s", recorder.Code, tc.want, recorder.Body.String())
				}
			}
			return nil
		})
		if err != nil || !called {
			t.Fatalf("session: called=%t, err=%v", called, err)
		}
	}
	cfg.AuthMode = "none"
	if err := Run(t.Context(), cfg, func(http.Handler) error { t.Fatal("unauthenticated session opened"); return nil }); err == nil {
		t.Fatal("accepted anonymous access")
	}
}
