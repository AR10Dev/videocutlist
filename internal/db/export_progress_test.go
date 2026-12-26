package store

import (
	"path/filepath"
	"testing"
	"time"

	"videocutlist/internal/jobs"
	"videocutlist/internal/jobs/model"
	"videocutlist/internal/jobs/view"
)

func TestEncodingProgress(t *testing.T) {
	ctx := t.Context()
	path := filepath.Join(t.TempDir(), "jobs.db")
	db, err := OpenDatabase(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := db.Close(); err != nil {
			t.Error(err)
		}
	})
	store, err := NewJobStorage(db)
	if err != nil {
		t.Fatal(err)
	}
	queue, err := jobs.NewJobsStore(store)
	if err != nil {
		t.Fatal(err)
	}
	job, err := store.CreateJob(ctx, model.Job{ID: "j_0123456789ab", BatchID: "b_0123456789ab", Kind: model.JobExport, ProjectID: "p_test", ProjectItemID: "itm", RequestJSON: "{}"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := queue.Start(ctx, job.ID); err != nil {
		t.Fatal(err)
	}
	before, err := queue.BatchCursor(ctx, job.BatchID)
	if err != nil {
		t.Fatal(err)
	}
	other, err := OpenDatabase(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := other.Close(); err != nil {
			t.Error(err)
		}
	})
	if _, err := other.ExecContext(ctx, "BEGIN IMMEDIATE"); err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	store.ExportProgress(ctx, job.ID, 12)
	if elapsed := time.Since(start); elapsed >= time.Second {
		t.Errorf("progress blocked the FFmpeg stderr reader for %v", elapsed)
	}
	if _, err := other.ExecContext(ctx, "ROLLBACK"); err != nil {
		t.Fatal(err)
	}
	var timeout int
	if err := db.QueryRowContext(ctx, "PRAGMA busy_timeout").Scan(&timeout); err != nil || timeout != 5000 {
		t.Fatalf("busy timeout changed: %d err=%v", timeout, err)
	}
	store.ExportProgress(ctx, job.ID, 37)
	store.ExportProgress(ctx, job.ID, 22)
	after, err := queue.BatchCursor(ctx, job.BatchID)
	if err != nil || after == before {
		t.Fatalf("cursor %v", err)
	}
	current, err := queue.Get(ctx, job.ID)
	if err != nil || view.FromRecord(current).Progress != 0.37 {
		t.Fatalf("progress %+v err=%v", current, err)
	}
	if _, progress, err := queue.Batch(ctx, job.BatchID); err != nil || progress != 0.37 {
		t.Fatalf("batch %v err=%v", progress, err)
	}
	if _, err := queue.Cancel(ctx, job.ID); err != nil {
		t.Fatal(err)
	}
	store.ExportProgress(ctx, job.ID, 88)
	current, err = queue.Get(ctx, job.ID)
	if err != nil || current.ResultJSON.Valid || view.FromRecord(current).Progress != 1 {
		t.Fatalf("terminal %+v err=%v", current, err)
	}
}
