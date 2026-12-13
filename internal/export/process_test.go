package export

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"videocutlist/internal/exportpolicy"
)

func TestCancelledExportSkipsFFmpegStart(t *testing.T) {
	service := Service{FFmpegPath: filepath.Join(t.TempDir(), "missing-ffmpeg")}
	run := func(ctx context.Context) error {
		return service.runWithOutput(ctx, nil, nil, nil, nil, exportpolicy.Policy{})
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if err := run(ctx); !errors.Is(err, ErrCancelled) || !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled before start: %v", err)
	}
	if err := run(t.Context()); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("expected start error: %v", err)
	}
}
