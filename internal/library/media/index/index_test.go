package index

import (
	"errors"
	"os"
	"testing"

	"videocutlist/internal/library/media/probe"
)

func TestScannerCloseReleasesLibrary(t *testing.T) {
	scanner, err := NewScanner([]Root{{Alias: "library", Path: t.TempDir()}}, probe.Client{}, ScanLimits{})
	if err != nil {
		t.Fatal(err)
	}
	root, err := scanner.root("library")
	if err != nil {
		t.Fatal(err)
	}
	if err := scanner.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := root.handle.Stat("."); !errors.Is(err, os.ErrClosed) {
		t.Fatalf("library still open after close: %v", err)
	}
	if _, err := scanner.Scan(t.Context(), "library"); err == nil {
		t.Fatal("scan reopened a closed library")
	}
}
