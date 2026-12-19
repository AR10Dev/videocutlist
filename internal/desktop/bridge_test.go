package desktop

import (
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/zalando/go-keyring"
)

func TestSessionBoundary(t *testing.T) {
	for _, raw := range []string{"http://example.org", "https://user:pass@example.org", "https://example.org/a/../b", "https://example.org/?token", "https://example.org/#fragment", "https://example.org/%2e%2e"} {
		if _, err := serverURL(raw); err == nil {
			t.Errorf("accepted %q", raw)
		}
	}
	h := gateway("ephemeral", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Origin") != "" {
			t.Error("webview origin leaked")
		}
		w.WriteHeader(200)
	}))
	for _, tc := range []struct {
		origin, method, path, token string
		want                        int
	}{
		{"wails://wails", "GET", "/media/v2/media/foo/preview", "ephemeral", 200},
		{"http://wails.localhost", "OPTIONS", "/api/v2/projects", "", 204},
		{"https://example.org", "GET", "/api/v2/settings", "ephemeral", 403},
		{"", "GET", "/api/v2/settings", "", 401},
		{"", "GET", "/api/v2/projects", "old", 401},
		{"", "GET", "/api/v2/../settings", "ephemeral", 404},
		{"", "GET", "/api/v2/automation", "ephemeral", 404},
		{"", "GET", "/index.html", "ephemeral", 404},
	} {
		req := httptest.NewRequestWithContext(t.Context(), tc.method, tc.path, nil)
		req.Header.Set("Origin", tc.origin)
		req.Header.Set("Authorization", "Bearer "+tc.token)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)
		if tc.method == "OPTIONS" {
			for _, name := range []string{"authorization", "b3", "traceparent"} {
				if !strings.Contains(strings.ToLower(w.Header().Get("Access-Control-Allow-Headers")), name) {
					t.Errorf("preflight missing %s", name)
				}
			}
		}
		if w.Code != tc.want || tc.want < 300 && w.Header().Get("Access-Control-Allow-Origin") != tc.origin {
			t.Errorf("%s %s: %d, want %d", tc.method, tc.path, w.Code, tc.want)
		}
	}
}

func TestServerProfile(t *testing.T) {
	keyring.MockInit()
	const token = "server-key-not-for-the-webview"
	upstream := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer "+token {
			w.WriteHeader(401)
			return
		}
		if r.Header.Get("Cookie") != "" || r.Header.Get("Origin") != "" {
			t.Error("forwarded webview headers")
		}
		switch r.URL.Path {
		case "/studio/api/v2/settings":
			_, _ = io.WriteString(w, `{"revision":1,"schemaVersion":1}`)
		case "/studio/media/v2/jobs/j_123/outputs/0":
			_, _ = io.WriteString(w, "movie")
		case "/studio/api/v2/projects":
			http.Redirect(w, r, "https://other.invalid/", http.StatusFound)
		default:
			t.Errorf("unexpected URL %s", r.URL)
			w.WriteHeader(404)
		}
	}))
	defer upstream.Close()
	original := http.DefaultTransport
	http.DefaultTransport = upstream.Client().Transport
	defer func() { http.DefaultTransport = original }()
	root := t.TempDir()
	out := filepath.Join(root, "test.mp4")
	bridge := New(root, nil, func(name string) (string, error) {
		if name != "test.mp4" {
			t.Errorf("suggested %q", name)
		}
		return out, nil
	})
	defer func() {
		if err := bridge.Disconnect(); err != nil {
			t.Error(err)
		}
	}()
	p := Profile{Server: upstream.URL + "/studio/", Default: true, Saved: true}
	if _, err := bridge.Connect(p, "wrong"); err == nil {
		t.Fatal("accepted wrong credentials")
	}
	s, err := bridge.Connect(p, token)
	if err != nil {
		t.Fatal(err)
	}
	if s.Token == token || !strings.HasPrefix(s.Address, "http://127.0.0.1:") {
		t.Fatal("webview received upstream credentials or address")
	}
	if _, err := bridge.Connect(p, token); err == nil {
		t.Fatal("second concurrent session")
	}
	data, err := os.ReadFile(filepath.Join(root, "workspaces.json"))
	if err != nil || strings.Contains(string(data), token) || strings.Contains(string(data), s.Token) {
		t.Fatal("profile missing or contains secrets", err)
	}
	if err := bridge.Download("id", "jobs/j_123/outputs/0", "test.mp4"); err != nil {
		t.Fatal(err)
	}
	if err := bridge.SaveCutList("test.mp4", "overwrite"); err == nil {
		t.Error("overwrote existing file")
	}
	data, err = os.ReadFile(out)
	if err != nil || string(data) != "movie" {
		t.Fatalf("download %q %v", data, err)
	}
	if err := bridge.Download("id", "../api/v2/settings", "x"); err == nil {
		t.Fatal("download escaped the media root")
	}
	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, s.Address+"/api/v2/projects", nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer "+s.Token)
	req.Header.Set("Cookie", "other=private")
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	_ = res.Body.Close()
	if res.StatusCode != http.StatusBadGateway {
		t.Fatal("unexpected upstream redirect", res.StatusCode)
	}
	if err := bridge.Disconnect(); err != nil {
		t.Fatal(err)
	}
	records, err := bridge.Profiles()
	if err != nil || len(records) != 1 || !records[0].Default || !records[0].Saved {
		t.Fatal(records, err)
	}
	next, err := bridge.Connect(records[0], "")
	if err != nil || next.ID != s.ID || next.Token == s.Token {
		t.Fatal("saved login did not establish a fresh session", err)
	}
	if err := bridge.Disconnect(); err != nil {
		t.Fatal(err)
	}
	if err := bridge.Forget(s.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := keyring.Get(keyringService, s.ID); !errors.Is(err, keyring.ErrNotFound) {
		t.Error("forgotten token retained", err)
	}
}

func TestLocalProfile(t *testing.T) {
	for _, name := range []string{"ffmpeg", "ffprobe"} {
		if _, err := exec.LookPath(name); err != nil {
			t.Skip(err)
		}
	}
	root := t.TempDir()
	p := Profile{Library: t.TempDir(), Exports: t.TempDir()}
	b := New(root, func(title string) (string, error) {
		if strings.Contains(title, "media") {
			return p.Library, nil
		}
		return p.Exports, nil
	}, nil)
	if _, err := b.Connect(p, ""); err == nil {
		t.Fatal("unselected paths accepted")
	}
	var err error
	p.Library, err = b.ChooseDirectory(false)
	if err != nil {
		t.Fatal(err)
	}
	p.Exports, err = b.ChooseDirectory(true)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := b.Connect(Profile{Library: p.Library, Exports: p.Library}, ""); err == nil {
		t.Error("accepted library as export folder")
	}
	s, err := b.Connect(p, "")
	if err != nil {
		t.Fatal(err)
	}
	if err := b.Disconnect(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(root, s.ID, "library.db")); err != nil {
		t.Fatal(err)
	}
	b = New(root, nil, nil)
	next, err := b.Connect(p, "")
	if err != nil || next.ID != s.ID || next.Token == s.Token {
		t.Fatal("reopen", err)
	}
	if err := b.Disconnect(); err != nil {
		t.Fatal(err)
	}
}
