package desktop

import (
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"

	"videocutlist/internal/mediatools"
)

func (b *Bridge) localTools() (*mediatools.Status, error) {
	var choice string
	raw, err := os.ReadFile(filepath.Join(b.root, "media-tools.json"))
	if !errors.Is(err, os.ErrNotExist) && (err != nil || json.Unmarshal(raw, &choice) != nil) {
		return nil, errors.New("cannot read media tools preference. Choose an installation again")
	}
	status, err := mediatools.Local(context.Background(), choice)
	if err != nil {
		if runtime.GOOS == "linux" {
			return nil, fmt.Errorf("%w. Install FFmpeg (Debian/Ubuntu: apt install ffmpeg) or choose a trusted folder in Media tools", err)
		}
		return nil, fmt.Errorf("%w. Reinstall VideoCutList or choose a trusted FFmpeg and FFprobe folder in Media tools", err)
	}
	return &status, nil
}

// MediaTools never takes a path from the webview. Only the native picker may
// authorize running executables from a new directory.
func (b *Bridge) MediaTools(source string) (result *mediatools.Status, err error) {
	defer func() { result.Release() }()
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.active != nil && b.active.Tools == nil {
		return nil, errors.New("the server manages media tools")
	}
	switch source {
	case "":
		if b.active == nil {
			return b.localTools()
		}
		current := b.active.Tools
		if current.Source == "bundled" {
			status, err := mediatools.Local(context.Background(), "bundled")
			return &status, err
		}
		status, err := mediatools.Configured(context.Background(), current.Paths)
		status.Source = current.Source
		return &status, err
	case "custom":
		dir, err := b.choose("Run FFmpeg and FFprobe from a trusted folder")
		if err != nil || dir == "" {
			return nil, err
		}
		source, err = filepath.EvalSymlinks(dir)
		if err != nil || !filepath.IsAbs(source) {
			return nil, errors.New("choose a trusted tools directory")
		}
	case "automatic", "bundled", "system":
	default:
		return nil, errors.New("invalid media tools source")
	}
	status, err := mediatools.Local(context.Background(), source)
	if err != nil {
		return nil, err
	}
	if err := saveMetadata(b.root, "media-tools", source); err != nil {
		status.Release()
		return nil, errors.New("cannot save media tools preference")
	}
	return &status, nil
}

func (b *Bridge) OpenToolsFolder() error {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.active == nil || b.active.Tools == nil {
		return errors.New("open a local workspace first")
	}
	return openFolder(filepath.Dir(b.active.Tools.Paths.FFmpeg))
}
