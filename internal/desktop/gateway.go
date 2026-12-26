// Package desktop hosts the bundled editor without navigating the native window to a server.
package desktop

import (
	"context"
	"crypto/rand"
	"encoding/json/v2"
	"errors"
	"io/fs"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"path"
	"strings"
	"time"

	"videocutlist/internal/application"
	"videocutlist/internal/mediatools"
	"videocutlist/internal/settings"
)

type Session struct {
	Tools     *mediatools.Status `json:"tools"`
	ID        string             `json:"id"`
	Address   string             `json:"address"`
	Token     string             `json:"token"`
	Locations []ExportLocation   `json:"locations"`
	Exports   string             `json:"exports"`
}

type session struct {
	Session
	cancel       context.CancelFunc
	done         chan error
	locations    *exportLocations
	sourceFolder func(string) string
	outputFolder func(string) string
}

func (s *session) stop() error {
	s.cancel()
	defer s.Tools.Release()
	return <-s.done
}

// Use real HTTP for streaming responses (preview, event streams and downloads).
// The webview only receives the random session token, never a saved server token.
func start(p Profile, data, token string, tools *mediatools.Status) (*session, error) {
	ctx, cancel := context.WithCancel(context.Background())
	s := &session{Session: Session{ID: p.ID, Tools: tools, Token: rand.Text() + rand.Text()}, cancel: cancel, done: make(chan error, 1)}
	ready := make(chan struct{})
	serve := func(next http.Handler) error {
		ln, err := net.Listen("tcp4", "127.0.0.1:0")
		if err != nil {
			return err
		}
		s.Address = "http://" + ln.Addr().String()
		server := &http.Server{
			Handler: gateway(s.Token, next), ReadHeaderTimeout: 5 * time.Second, IdleTimeout: time.Minute,
			BaseContext: func(net.Listener) context.Context { return ctx },
		}
		result := make(chan error, 1)
		go func() { result <- server.Serve(ln) }()
		close(ready)
		select {
		case err := <-result:
			return err
		case <-ctx.Done():
			shutdown, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			if err := server.Shutdown(shutdown); err != nil {
				return errors.Join(err, server.Close())
			}
			return nil
		}
	}
	go func() {
		defer cancel()
		if p.Server != "" {
			upstream, err := remote(ctx, p.Server, token)
			if err == nil {
				err = serve(upstream)
			}
			s.done <- err
			return
		}
		var err error
		s.locations, err = loadLocations(data, p.Library)
		if err != nil {
			s.done <- err
			return
		}
		s.Locations, s.Exports = s.locations.items, p.Exports
		cfg, err := config.Desktop(data, p.Library, p.Exports, s.Token)
		if err == nil {
			cfg.FFmpegPath, cfg.FFprobePath = tools.Paths.FFmpeg, tools.Paths.FFprobe
			cfg.DesktopLocations = s.locations.destinations
			err = application.Run(ctx, cfg, func(api application.DesktopAPI) error {
				s.sourceFolder = api.SourceFolder
				s.outputFolder = api.OutputFolder
				return serve(api.Handler)
			})
		}
		s.done <- err
	}()
	select {
	case <-ready:
		return s, nil
	case err := <-s.done:
		tools.Release()
		return nil, err
	}
}

func gateway(secret string, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		origin := r.Header.Get("Origin")
		switch origin {
		case "":
		case "wails://wails", "http://wails.localhost":
			w.Header().Set("Access-Control-Allow-Origin", origin)
			w.Header().Set("Access-Control-Expose-Headers", "*")
			if r.Method == http.MethodOptions {
				w.Header().Set("Access-Control-Allow-Headers", "Authorization, B3, Traceparent, Content-Type, If-Match, If-None-Match, Idempotency-Key, Last-Event-ID, Range")
				w.Header().Set("Access-Control-Allow-Methods", "GET, HEAD, PUT, POST, DELETE")
				w.WriteHeader(http.StatusNoContent)
				return
			}
		default:
			http.Error(w, "Wrong origin", http.StatusForbidden)
			return
		}
		if r.Header.Get("Authorization") != "Bearer "+secret {
			http.Error(w, "Session required", http.StatusUnauthorized)
			return
		}
		name := r.URL.Path
		if (!strings.HasPrefix(name, "/api/v2/") && !strings.HasPrefix(name, "/media/v2/")) || name == "/api/v2/automation" || !fs.ValidPath(strings.TrimPrefix(name, "/")) || strings.ContainsAny(name, "%\\") {
			http.NotFound(w, r)
			return
		}
		r.Header.Del("Origin")
		next.ServeHTTP(w, r)
	})
}

func serverURL(raw string) (*url.URL, error) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || strings.ContainsAny(raw, "?#\\") || u.RawPath != "" || strings.Contains(u.Path, "%") {
		return nil, errors.New("enter an HTTPS server URL without credentials, a query or fragment")
	}
	u.Path = strings.TrimRight(u.Path, "/")
	if u.Path != "" && path.Clean(u.Path) != u.Path {
		return nil, errors.New("use an absolute server path without dot segments")
	}
	u.Host = strings.ToLower(u.Host)
	return u, nil
}

func remote(ctx context.Context, address, token string) (http.Handler, error) {
	base, err := serverURL(address)
	if err != nil {
		return nil, err
	}
	authorize := func(h http.Header) {
		if token != "" {
			h.Set("Authorization", "Bearer "+token)
		}
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, base.String()+"/api/v2/settings", nil)
	if err != nil {
		return nil, errors.New("invalid server URL")
	}
	authorize(req.Header)
	client := http.Client{Timeout: 10 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err := client.Do(req)
	if err != nil {
		return nil, errors.New("cannot reach the server. Check the connection and HTTPS certificate")
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode == 401 || resp.StatusCode == 403 {
		return nil, errors.New("access denied. Check the server token")
	}
	var doc struct {
		Revision      int64 `json:"revision"`
		SchemaVersion int   `json:"schemaVersion"`
	}
	if resp.StatusCode != 200 || json.UnmarshalRead(http.MaxBytesReader(nil, resp.Body, 4<<20), &doc) != nil || doc.Revision < 1 || doc.SchemaVersion < 1 {
		return nil, errors.New("the server did not return VideoCutList settings. Check its base URL")
	}
	return &httputil.ReverseProxy{
		Rewrite: func(p *httputil.ProxyRequest) {
			p.SetURL(base)
			p.Out.Header = make(http.Header)
			for _, key := range []string{"Accept", "Content-Type", "If-Match", "If-None-Match", "Idempotency-Key", "Last-Event-ID", "Range"} {
				if v := p.In.Header.Get(key); v != "" {
					p.Out.Header.Set(key, v)
				}
			}
			authorize(p.Out.Header)
		},
		ModifyResponse: func(r *http.Response) error {
			if r.StatusCode >= 300 && r.StatusCode < 400 && r.StatusCode != 304 || r.StatusCode == 101 {
				return errors.New("unexpected server redirect or upgrade")
			}
			for key := range r.Header {
				if strings.HasPrefix(key, "Access-Control-") || key == "Set-Cookie" || key == "Location" || key == "Clear-Site-Data" {
					r.Header.Del(key)
				}
			}
			return nil
		},
	}, nil
}
