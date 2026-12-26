package media_test

import (
	"database/sql"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	store "videocutlist/internal/db"
	jobs "videocutlist/internal/jobs/model"
	"videocutlist/internal/library/media"
	"videocutlist/internal/library/media/catalog"
	"videocutlist/internal/library/media/index"
	"videocutlist/internal/library/media/probe"
)

func TestScanExecutorReportsPartialRootAndClearsWarningAfterRepair(t *testing.T) {
	ffmpeg, err := exec.LookPath("ffmpeg")
	if err != nil {
		t.Skip("ffmpeg not installed")
	}
	ffprobe, err := exec.LookPath("ffprobe")
	if err != nil {
		t.Skip("ffprobe not installed")
	}
	ctx := t.Context()
	root := t.TempDir()
	broken := filepath.Join(root, "bad.mp4")
	if err := os.WriteFile(broken, []byte("not a video"), 0o600); err != nil {
		t.Fatal(err)
	}
	cmd := exec.CommandContext(ctx, ffmpeg, "-nostdin", "-v", "error", "-f", "lavfi", "-i", "color=size=16x16:rate=1:duration=1", "-c:v", "ffv1", filepath.Join(root, "good.mkv"))
	if output, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("create fixture: %v: %s", err, output)
	}
	db, err := store.OpenDatabase(ctx, filepath.Join(t.TempDir(), "media.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	mediaStore, err := store.NewMediaStore(db)
	if err != nil {
		t.Fatal(err)
	}
	scanner, err := index.NewScanner([]index.Root{{Alias: "fixture", Path: root}}, probe.Client{Path: ffprobe}, index.ScanLimits{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = scanner.Close() })
	library := catalog.MediaCatalog{Scanner: scanner, Store: mediaStore}
	service := &media.MediaUseCase{Configured: true, Catalog: library}
	executor := media.ScanExecutor{Media: service, Catalog: library}
	outcome := executor.Run(ctx, jobs.Job{})
	if outcome.Err != nil || outcome.FailureCode != "" {
		t.Fatalf("partial scan failed: %+v", outcome)
	}
	job := media.ImportJobResult(jobs.Job{State: jobs.JobSucceeded, ResultJSON: sql.NullString{String: outcome.Result, Valid: true}})
	want := media.RootLibraryStatus{State: media.LibraryReadyWithMedia, ErrorCode: "scan_partial"}
	if got := service.Status(); got.State != media.LibraryReadyWithMedia || got.Roots["fixture"] != want || job.RootResults["fixture"] != want {
		t.Fatalf("status=%+v import=%+v", got, job)
	}
	page, err := service.List(ctx, "", 10)
	if err != nil || len(page.Items) != 1 || page.Items[0].Name != "good.mkv" || page.Items[0].RootID != "fixture" {
		t.Fatalf("listed media=%+v err=%v", page, err)
	}
	if err := os.Remove(broken); err != nil {
		t.Fatal(err)
	}
	if err := service.RefreshMedia(ctx); err != nil {
		t.Fatal(err)
	}
	if got := service.Status().Roots["fixture"]; got.State != media.LibraryReadyWithMedia || got.ErrorCode != "" {
		t.Fatalf("after removing invalid video: %+v", got)
	}
}
