package httpapi

import (
	"context"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"videocutlist/internal/jobs/view"
	"videocutlist/internal/projects"
)

type eventRecorder struct{ *httptest.ResponseRecorder }

func (eventRecorder) SetWriteDeadline(time.Time) error { return nil }

type observedJobs struct {
	view.JobService
	reads int
}

func (j *observedJobs) Get(_ context.Context, id string) (view.Job, error) {
	j.reads++
	if j.reads <= 2 {
		return view.Job{ID: id, Revision: 2, State: "running"}, nil
	}
	return view.Job{ID: id, Revision: 3, State: "succeeded"}, nil
}

type observedBatches struct{ BatchExportService }

func (observedBatches) Snapshot(_ context.Context, id string) (projects.Batch, string, error) {
	return projects.Batch{BatchID: id, State: "failed"}, "batch-cursor", nil
}

func TestSnapshotStreams(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := Server{shutdown: t.Context(), observationSlots: make(chan struct{}, 1)}
		s.config.Jobs, s.config.BatchExports = &observedJobs{}, observedBatches{}
		req := httptest.NewRequestWithContext(t.Context(), "GET", "/", nil)
		req.Header.Set("Last-Event-ID", "job:02")
		w := eventRecorder{httptest.NewRecorder()}
		s.streamJob(w, req, "job", "request")
		body := w.Body.String()
		if !strings.HasPrefix(body, "id: job:2\nevent: resync\n") || !strings.Contains(body, "id: job:3\nevent: snapshot\n") || strings.Count(body, "event: ") != 2 {
			t.Fatalf("unexpected job events: %s", body)
		}
		req.Header.Set("Last-Event-ID", "batch-cursor")
		w = eventRecorder{httptest.NewRecorder()}
		s.streamBatch(w, req, "batch", "request")
		if !strings.HasPrefix(w.Body.String(), "id: batch-cursor\nevent: snapshot\n") || len(s.observationSlots) != 0 {
			t.Fatalf("unexpected batch stream or leaked slot: %s", w.Body)
		}
	})
}
