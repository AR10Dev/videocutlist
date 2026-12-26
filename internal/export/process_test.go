package export

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"videocutlist/internal/exportpolicy"
)

func TestExportProgress(t *testing.T) {
	var stderr bytes.Buffer
	var ms int64
	w := progressWriter{stderr: &stderr, report: func(value int64) { ms = value }}
	for _, p := range []string{"error text\nframe=4\nout_t", "ime_us=1149000\r\nout_time_us=N/A\n"} {
		if _, err := w.Write([]byte(p)); err != nil {
			t.Fatal(err)
		}
	}
	if ms != 1149 || stderr.String() != "error text\n" {
		t.Fatalf("ms=%d stderr=%q", ms, stderr.String())
	}
	if atomicNoReplacePublicationSupported() {
		if err := (preparedDestination{path: t.TempDir()}).checkCapacity(Request{SourceSizeBytes: 1 << 60, outputMS: 100}, 100); !errors.Is(err, errInsufficientSpace) {
			t.Fatalf("capacity: %v", err)
		}
	}
}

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
