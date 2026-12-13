package export

import (
	"context"
	"encoding/json/v2"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"videocutlist/internal/jobs"
	jobqueue "videocutlist/internal/jobs/model"
	librarymedia "videocutlist/internal/library/media"
	"videocutlist/internal/library/media/index"
	"videocutlist/internal/library/media/probe"
)

type queuedMedia struct {
	librarymedia.MediaCatalog
	media librarymedia.Media
}

func (m queuedMedia) Get(context.Context, string) (librarymedia.Media, error) {
	return m.media, nil
}

type resolvedMedia struct {
	index.Catalog
	record index.Record
}

func (m resolvedMedia) Get(context.Context, string) (index.Record, error) {
	return m.record, nil
}

func TestQueuedExportChecksOpenedSource(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "clip.mp4")
	if err := os.WriteFile(path, []byte("video"), 0o600); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	scanner, err := index.NewScanner([]index.Root{{Alias: "media", Path: root}}, probe.Client{})
	if err != nil {
		t.Fatal(err)
	}
	record := index.Record{RootAlias: "media", RelativePath: info.Name(), Media: index.Media{
		ID: index.MediaID("media", info.Name()), SizeBytes: info.Size(), MtimeNS: info.ModTime().UnixNano(),
		Metadata: probe.Metadata{DurationMS: 1000},
	}}
	previous, longer, moved := record, record, record
	previous.MtimeNS--
	longer.Metadata.DurationMS++
	moved.RootAlias = "other"
	for _, tc := range []struct {
		name           string
		queued, opened index.Record
		rootID         string
		want           error
	}{
		{"refreshed", previous, record, "media", jobs.ErrSourceChanged},
		{"stale index", previous, previous, "media", jobs.ErrSourceChanged},
		{"duration", longer, record, "media", jobs.ErrSourceChanged},
		{"root", moved, record, "other", jobs.ErrSourceChanged},
		{"unchanged", record, record, "media", ErrInvalidRequest},
		{"legacy", record, record, "", ErrInvalidRequest},
	} {
		t.Run(tc.name, func(t *testing.T) {
			old := tc.queued
			media := librarymedia.Media{ID: old.ID, RootID: old.RootAlias, ETag: index.SourceFingerprint(old.Media), SizeBytes: old.SizeBytes, DurationMS: old.Metadata.DurationMS}
			snapshot := ExportSnapshot{Source: SourceSnapshot{MediaID: media.ID, RootID: tc.rootID, ETag: media.ETag, SizeBytes: media.SizeBytes, DurationMS: media.DurationMS}}
			// Only matching sources should reach container validation.
			snapshot.Item.ExportOptions.Container = "unsupported"
			payload, err := json.Marshal(snapshot)
			if err != nil {
				t.Fatal(err)
			}
			executor := Executor{Scanner: scanner, Media: resolvedMedia{record: tc.opened}}
			queue := QueuedExecutor{Media: queuedMedia{media: media}, RunSnapshot: executor.RunSnapshot}
			out := queue.Run(t.Context(), jobqueue.Job{RequestJSON: string(payload)})
			if !errors.Is(out.Err, tc.want) || out.Result != "" {
				t.Fatalf("got %+v, want %v without output", out, tc.want)
			}
		})
	}
}
