package desktop

import (
	"context"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	exporter "videocutlist/internal/export"
)

var outputPath = regexp.MustCompile(`^(jobs/[a-zA-Z0-9_-]+/outputs/[0-9]+|batches/[a-zA-Z0-9_-]+/download)$`)

func (b *Bridge) CancelDownload(id string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if cancel := b.transfers[id]; cancel != nil {
		cancel()
	}
}

func (b *Bridge) Download(id, relative, name string) error {
	if !outputPath.MatchString(relative) {
		return errors.New("invalid export path")
	}
	b.mu.Lock()
	if b.active == nil || b.transfers[id] != nil {
		b.mu.Unlock()
		return errors.New("no active download session")
	}
	s := b.active.Session
	ctx, cancel := context.WithCancel(context.Background())
	b.transfers[id] = cancel
	b.mu.Unlock()
	defer func() {
		cancel()
		b.mu.Lock()
		delete(b.transfers, id)
		b.mu.Unlock()
	}()
	target, err := b.save(suggestedName(name))
	if err != nil || target == "" {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, s.Address+"/media/v2/"+relative, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+s.Token)
	client := http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	response, err := client.Do(req)
	if err != nil {
		return errors.New("could not start the download")
	}
	defer func() { _ = response.Body.Close() }()
	if response.StatusCode != http.StatusOK {
		return errors.New("the output is unavailable. Check access and retention")
	}
	return saveFile(ctx, target, response.Body)
}

func (b *Bridge) SaveCutList(name, content string) error {
	target, err := b.save(suggestedName(name))
	if err != nil || target == "" {
		return err
	}
	return saveFile(context.Background(), target, strings.NewReader(content))
}

func suggestedName(name string) string {
	if !filepath.IsLocal(name) || strings.ContainsAny(name, "/\\:") {
		return "export"
	}
	switch strings.ToLower(filepath.Ext(name)) {
	case ".zip", ".mp4", ".mkv", ".webm", ".mov", ".csv", ".txt", ".json":
		return name
	}
	return "export"
}

func saveFile(ctx context.Context, target string, source io.Reader) error {
	dir, err := os.Open(filepath.Dir(target))
	if err != nil {
		return err
	}
	defer func() { _ = dir.Close() }()
	tmp, err := os.CreateTemp(dir.Name(), ".videocutlist-*.part")
	if err != nil {
		return err
	}
	defer func() { _ = os.Remove(tmp.Name()) }()
	_, err = io.Copy(tmp, source)
	if err = errors.Join(err, tmp.Close(), ctx.Err()); err != nil {
		return err
	}
	if err := exporter.PublishOpenedNoReplace(dir, dir, filepath.Base(tmp.Name()), filepath.Base(target)); err != nil {
		return errors.New("cannot save the file. Choose a new filename in a writable folder")
	}
	return nil
}
