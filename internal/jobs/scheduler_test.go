package jobs

import (
	"context"
	"errors"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"
	store "videocutlist/internal/db"
	"videocutlist/internal/jobs/model"
)

func schedulerTestJobs(t *testing.T) *JobsStore {
	t.Helper()
	db, err := store.OpenDatabase(t.Context(), filepath.Join(t.TempDir(), "jobs.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	storage, err := store.NewJobStorage(db)
	if err != nil {
		t.Fatal(err)
	}
	jobs, err := NewJobsStore(storage)
	if err != nil {
		t.Fatal(err)
	}
	return jobs
}

type postClaimReadFault struct {
	Persistence
	reads    atomic.Int32
	retrying chan struct{}
}

func (f *postClaimReadFault) GetJob(ctx context.Context, id string) (model.Job, error) {
	switch f.reads.Add(1) {
	case 1:
		return model.Job{}, context.DeadlineExceeded
	case 2:
		if f.retrying != nil {
			close(f.retrying)
			<-ctx.Done()
			return model.Job{}, ctx.Err()
		}
	}
	return f.Persistence.GetJob(ctx, id)
}

func TestSchedulerRetriesTransientPostClaimRead(t *testing.T) {
	for _, tc := range []struct {
		name      string
		wantState model.JobState
		wantCode  string
		wantRuns  int
	}{
		{"success", model.JobSucceeded, "", 1},
		{"cancel", model.JobCancelled, "", 0},
		{"shutdown", model.JobFailed, "interrupted_by_restart", 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			jobs := schedulerTestJobs(t)
			storage := &postClaimReadFault{Persistence: jobs.storage}
			if tc.wantRuns == 0 {
				storage.retrying = make(chan struct{})
			}
			jobs.storage = storage
			finalized := make(chan struct{})
			config := SchedulerConfig{
				QueueCapacity: 1, WorkerLimit: 1,
				TerminalFinalization: func(time.Duration, bool) { close(finalized) },
			}
			runs := 0
			scheduler, err := NewScheduler(jobs, config, func(context.Context, model.Job) JobOutcome {
				runs++
				return JobOutcome{}
			})
			if err != nil {
				t.Fatal(err)
			}
			ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
			defer cancel()
			job := model.Job{ID: "j_aaaaaaaaaaaa", BatchID: "b_aaaaaaaaaaaa", Kind: model.JobScan, RequestJSON: "{}"}
			if _, err := scheduler.Submit(ctx, []model.Job{job}); err != nil {
				t.Fatal(err)
			}
			scheduler.Start()
			select {
			case <-storage.retrying:
				if tc.wantState == model.JobCancelled {
					if _, err := scheduler.Cancel(ctx, job.ID); err != nil {
						t.Error(err)
					}
				}
			case <-finalized:
			case <-ctx.Done():
				t.Error(ctx.Err())
			}
			if err := scheduler.Shutdown(ctx); err != nil {
				t.Fatal(err)
			}
			got, err := storage.Persistence.GetJob(ctx, job.ID)
			if err != nil {
				t.Fatal(err)
			}
			if got.State != tc.wantState || got.ErrorCode.String != tc.wantCode || runs != tc.wantRuns {
				t.Fatalf("state=%v, code=%q, runs=%d", got.State, got.ErrorCode.String, runs)
			}
		})
	}
}

func TestSchedulerRetriesTransientTerminalTransition(t *testing.T) {
	jobs := schedulerTestJobs(t)
	job := model.Job{ID: "j_aaaaaaaaaaaa", BatchID: "b_aaaaaaaaaaaa", Kind: model.JobScan, RequestJSON: "{}"}
	if _, err := jobs.Create(t.Context(), job); err != nil {
		t.Fatal(err)
	}
	if _, err := jobs.Start(t.Context(), job.ID); err != nil {
		t.Fatal(err)
	}
	scheduler, err := NewScheduler(jobs, SchedulerConfig{QueueCapacity: 1, WorkerLimit: 1}, func(context.Context, model.Job) JobOutcome { return JobOutcome{} })
	if err != nil {
		t.Fatal(err)
	}
	attempts := 0
	scheduler.terminalTransition = func(ctx context.Context, id string, target model.JobState, result, code string) (model.Job, error) {
		attempts++
		if attempts == 1 {
			return model.Job{}, context.DeadlineExceeded
		}
		return jobs.Succeed(ctx, id, result)
	}
	got, err := scheduler.persistTerminal(t.Context(), job.ID, model.JobSucceeded, `{}`, "")
	if err != nil || attempts != 2 || got.State != model.JobSucceeded {
		t.Fatalf("persist terminal = %#v, attempts=%d, err=%v", got, attempts, err)
	}
	persisted, err := jobs.Get(t.Context(), job.ID)
	if err != nil || persisted.State != model.JobSucceeded || !persisted.ResultJSON.Valid || persisted.ResultJSON.String != `{}` {
		t.Fatalf("persisted terminal = %#v, err=%v", persisted, err)
	}
}

func TestSchedulerAdmissionCancellationAndShutdown(t *testing.T) {
	jobs := schedulerTestJobs(t)
	scheduler, err := NewScheduler(jobs, SchedulerConfig{QueueCapacity: 1, WorkerLimit: 1}, func(context.Context, model.Job) JobOutcome { return JobOutcome{} })
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := scheduler.Shutdown(ctx); err != nil {
			t.Error(err)
		}
	})
	first := model.Job{ID: "j_aaaaaaaaaaaa", BatchID: "b_aaaaaaaaaaaa", Kind: model.JobScan, RequestJSON: "{}"}
	if _, err := scheduler.Submit(t.Context(), []model.Job{first}); err != nil {
		t.Fatal(err)
	}
	second := first
	second.ID, second.BatchID = "j_bbbbbbbbbbbb", "b_bbbbbbbbbbbb"
	if _, err := scheduler.Submit(t.Context(), []model.Job{second}); !errors.Is(err, model.ErrQueueFull) {
		t.Fatalf("full queue: %v", err)
	}
	if _, err := jobs.Get(t.Context(), second.ID); !errors.Is(err, model.ErrJobNotFound) {
		t.Fatalf("rejected admission persisted: %v", err)
	}
	if cancelled, err := scheduler.Cancel(t.Context(), first.ID); err != nil || cancelled.State != model.JobCancelled {
		t.Fatalf("cancel = %#v, %v", cancelled, err)
	}
	if _, err := scheduler.Submit(t.Context(), []model.Job{second}); err != nil {
		t.Fatal(err)
	}
	scheduler.Start()
	deadline := time.NewTimer(5 * time.Second)
	defer deadline.Stop()
	for {
		job, err := jobs.Get(t.Context(), second.ID)
		if err != nil {
			t.Fatal(err)
		}
		if job.State == model.JobSucceeded {
			break
		}
		select {
		case <-deadline.C:
			t.Fatalf("job did not complete: %#v", job)
		case <-time.After(10 * time.Millisecond):
		}
	}
	if err := scheduler.Shutdown(t.Context()); err != nil {
		t.Fatal(err)
	}
	if _, err := scheduler.Submit(t.Context(), []model.Job{first}); !errors.Is(err, ErrSchedulerStopped) {
		t.Fatalf("submit after shutdown: %v", err)
	}
}
