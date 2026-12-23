package index

import (
	"context"
	"errors"
	"maps"
	"os"
	"path/filepath"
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

type scanProbe func(name string) error

func (p scanProbe) ProbeFile(_ context.Context, file *os.File) (probe.Metadata, error) {
	return probe.Metadata{}, p(filepath.Base(file.Name()))
}

type scanCatalog struct {
	Catalog
	synced map[string][]Record
}

func (c scanCatalog) Sync(_ context.Context, alias string, records []Record) error {
	c.synced[alias] = records
	return nil
}

func scanRoot(t *testing.T, names ...string) string {
	t.Helper()
	root := t.TempDir()
	for _, name := range names {
		path := filepath.Join(root, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return root
}

func TestRefreshKeepsHealthyFilesAndIsolatesRootFailures(t *testing.T) {
	missing := scanRoot(t, "a.mp4", "bad.mp4", "remove-dir.mp4")
	nested := filepath.Join(missing, "z")
	if err := os.Mkdir(nested, 0o700); err != nil {
		t.Fatal(err)
	}
	roots := []Root{
		{Alias: "broken", Path: scanRoot(t, "bad.mp4")},
		{Alias: "missing", Path: missing},
		{Alias: "mixed", Path: scanRoot(t, "a.mp4", "bad.mp4", "c.mp4")},
		{Alias: "ready", Path: scanRoot(t, "ok.mp4", ".videocutlist-exports/bad.mp4", "notes.txt")},
	}
	scanner, err := NewScanner(roots, scanProbe(func(name string) error {
		switch name {
		case "bad.mp4":
			return probe.ErrInvalidMedia
		case "remove-dir.mp4":
			// The walk has listed z but has not yet read its contents.
			if err := os.Remove(nested); err != nil {
				t.Fatal(err)
			}
		}
		return nil
	}), ScanLimits{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = scanner.Close() })
	catalog := scanCatalog{synced: make(map[string][]Record)}
	if err := scanner.Refresh(t.Context(), catalog); !errors.Is(err, probe.ErrInvalidMedia) {
		t.Fatalf("expected first failed root error, got %v", err)
	}
	want := map[string]RootStatus{
		"broken":  {State: "failed", ErrorCode: "scan_failed"},
		"missing": {State: "failed", ErrorCode: "scan_failed"},
		"mixed":   {State: "ready_with_media", ErrorCode: "scan_partial"},
		"ready":   {State: "ready_with_media"},
	}
	if got := scanner.RootStatuses(); !maps.Equal(got, want) {
		t.Fatalf("root statuses: %+v", got)
	}
	if len(catalog.synced) != 2 || len(catalog.synced["mixed"]) != 2 || len(catalog.synced["ready"]) != 1 {
		t.Fatalf("synced roots: %+v", catalog.synced)
	}
}

func TestRefreshRejectsIncompleteWalkAfterInvalidMedia(t *testing.T) {
	root := scanRoot(t, "a.mp4", "bad.mp4", "c.mp4")
	for _, tc := range []struct {
		name     string
		maxFiles int
		wantErr  error
		code     string
	}{
		{"invalid counts toward limit", 2, ErrScanLimit, "scan_limit"},
		{"cancel during final probe", 3, context.Canceled, "cancelled"},
		{"probe output limit", 3, probe.ErrOutputTooLarge, "scan_failed"},
		{"probe unavailable", 3, os.ErrNotExist, "scan_failed"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			scanner, err := NewScanner([]Root{{Alias: "fixture", Path: root}}, scanProbe(func(name string) error {
				switch name {
				case "bad.mp4":
					return probe.ErrInvalidMedia
				case "c.mp4":
					if tc.maxFiles == 2 {
						t.Fatal("probed past the file limit")
					}
					if errors.Is(tc.wantErr, context.Canceled) {
						cancel()
						return probe.ErrInvalidMedia
					}
					return tc.wantErr
				}
				return nil
			}), ScanLimits{MaxFiles: tc.maxFiles})
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = scanner.Close() })
			catalog := scanCatalog{synced: make(map[string][]Record)}
			err = scanner.Refresh(ctx, catalog)
			if !errors.Is(err, tc.wantErr) || len(catalog.synced) != 0 {
				t.Fatalf("refresh err=%v synced=%+v", err, catalog.synced)
			}
			if got := scanner.RootStatuses()["fixture"]; got.State != "failed" || got.ErrorCode != tc.code {
				t.Fatalf("root status: %+v", got)
			}
		})
	}
}
