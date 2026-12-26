package texttracks_test

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	store "videocutlist/internal/db"
	"videocutlist/internal/library/media/index"
	"videocutlist/internal/library/media/probe"
	"videocutlist/internal/preview"
	"videocutlist/internal/texttracks"
)

func TestEmbeddedTrackThroughIndexedDescriptor(t *testing.T) {
	ffmpeg, err := exec.LookPath("ffmpeg")
	if err != nil {
		t.Skip("ffmpeg not installed")
	}
	ffprobe, err := exec.LookPath("ffprobe")
	if err != nil {
		t.Skip("ffprobe not installed")
	}
	root := t.TempDir()
	captions := filepath.Join(root, "captions.srt")
	if err := os.WriteFile(captions, []byte("1\n00:00:02,500 --> 00:00:03,500\nExisting caption\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	video := filepath.Join(root, "video.mkv")
	cmd := exec.CommandContext(t.Context(), ffmpeg, "-nostdin", "-v", "error", "-f", "lavfi", "-i", "color=size=16x16:rate=1:duration=5", "-i", captions, "-map", "0:v", "-map", "1:s", "-c:v", "ffv1", "-c:s", "srt", "-metadata:s:s:0", "language=eng", "-t", "5", video)
	if output, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("create fixture: %v: %s", err, output)
	}
	db, err := store.OpenDatabase(t.Context(), filepath.Join(t.TempDir(), "tracks.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	catalog, err := store.NewMediaStore(db)
	if err != nil {
		t.Fatal(err)
	}
	if err := catalog.ReconcileRoots(t.Context(), map[string]string{"media": root}); err != nil {
		t.Fatal(err)
	}
	scanner, err := index.NewScanner([]index.Root{{Alias: "media", Path: root}}, probe.Client{Path: ffprobe}, index.ScanLimits{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = scanner.Close() })
	records, err := scanner.Scan(t.Context(), "media")
	if err != nil {
		t.Fatal(err)
	}
	if err := catalog.Sync(t.Context(), "media", records); err != nil {
		t.Fatal(err)
	}
	limiter, err := preview.NewPreviewLimits(1)
	if err != nil {
		t.Fatal(err)
	}
	service, err := texttracks.NewService(scanner, catalog, ffmpeg, limiter)
	if err != nil {
		t.Fatal(err)
	}
	id := index.MediaID("media", "video.mkv")
	tracks, err := service.List(t.Context(), id)
	if err != nil || len(tracks) != 1 || !tracks[0].Supported || tracks[0].Language != "eng" {
		t.Fatalf("tracks=%+v, err=%v", tracks, err)
	}
	text, err := service.Get(t.Context(), id, tracks[0].StreamIndex)
	if err != nil {
		t.Fatal(err)
	}
	if len(text.Cues) != 1 || text.Cues[0].StartMS != 2500 || text.Cues[0].EndMS != 3500 || text.Cues[0].Text != "Existing caption" {
		t.Fatalf("cue offsets/text changed: %+v", text)
	}
	if err := os.WriteFile(video, []byte("replaced source"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := service.Get(t.Context(), id, tracks[0].StreamIndex); !errors.Is(err, index.ErrSourceChanged) {
		t.Fatalf("changed source accepted: %v", err)
	}
}
