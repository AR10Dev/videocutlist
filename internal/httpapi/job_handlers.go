package httpapi

import (
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"net/http"
	"time"

	jobqueue "videocutlist/internal/jobs/model"
	"videocutlist/internal/projects"
)

func jobError(w http.ResponseWriter, id string, err error) {
	if errors.Is(err, jobqueue.ErrJobNotFound) {
		notFound(w, id)
	} else {
		internalError(w, id, err)
	}
}

func (s *Server) getJob(writer http.ResponseWriter, request *http.Request, job string, id string) {
	if s.config.Jobs == nil {
		internalError(writer, id, nil)
		return
	}
	value, err := s.config.Jobs.Get(request.Context(), job)
	if err != nil {
		jobError(writer, id, err)
		return
	}
	writeJobJSON(writer, http.StatusOK, id, value)
}

func (s *Server) cancelJob(writer http.ResponseWriter, request *http.Request, job string, id string) {
	if s.config.Jobs == nil {
		internalError(writer, id, nil)
		return
	}
	if err := s.config.Jobs.Cancel(request.Context(), job); err != nil {
		jobError(writer, id, err)
		return
	}
	writer.WriteHeader(http.StatusNoContent)
}

const (
	jobStreamPollInterval = time.Second
	jobStreamHeartbeat    = 15 * time.Second
)

type observation struct {
	cursor string
	state  string
	data   any
}

func (s *Server) streamJob(writer http.ResponseWriter, request *http.Request, jobID, requestID string) {
	if s.config.Jobs == nil {
		internalError(writer, requestID, nil)
		return
	}
	s.streamSnapshots(writer, request, requestID, jobError, func(ctx context.Context) (observation, error) {
		job, err := s.config.Jobs.Get(ctx, jobID)
		if err == nil && job.ID != jobID {
			err = errors.New("unexpected job ID")
		}
		return observation{job.SnapshotCursor(), job.State, job}, err
	})
}

type batchSnapshotReader interface {
	Snapshot(context.Context, string) (projects.Batch, string, error)
}

func (s *Server) streamBatch(writer http.ResponseWriter, request *http.Request, batchID, requestID string) {
	reader, ok := s.config.BatchExports.(batchSnapshotReader)
	if !ok {
		internalError(writer, requestID, nil)
		return
	}
	s.streamSnapshots(writer, request, requestID, resourceError, func(ctx context.Context) (observation, error) {
		batch, cursor, err := reader.Snapshot(ctx, batchID)
		if err == nil && (batch.BatchID != batchID || cursor == "" || len(cursor) > 256) {
			err = errors.New("invalid batch snapshot")
		}
		return observation{cursor, batch.State, batch}, err
	})
}

func (s *Server) streamSnapshots(w http.ResponseWriter, r *http.Request, requestID string,
	writeError func(http.ResponseWriter, string, error), read func(context.Context) (observation, error),
) {
	select {
	case s.observationSlots <- struct{}{}:
		defer func() { <-s.observationSlots }()
	default:
		httpx.Error(w, http.StatusTooManyRequests, "observation_capacity", "Too many active observations.", requestID)
		return
	}
	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()
	stop := context.AfterFunc(s.shutdown, cancel)
	defer stop()

	current, err := read(ctx)
	if err != nil {
		writeError(w, requestID, err)
		return
	}
	stream, err := newSSEWriter(w)
	if err != nil {
		internalError(w, requestID, err)
		return
	}
	stream.Header().Set("Content-Type", "text/event-stream")
	stream.Header().Set("Cache-Control", "no-cache")
	stream.Header().Set("X-Accel-Buffering", "no")
	event := "snapshot"
	// Only an exact match with the server's canonical cursor can resume.
	if ids := r.Header.Values("Last-Event-ID"); len(ids) > 0 && (len(ids) != 1 || ids[0] != current.cursor) {
		event = "resync"
	}
	if !stream.writeSnapshot(event, current) {
		return
	}

	poll := time.NewTicker(jobStreamPollInterval)
	defer poll.Stop()
	heartbeat := time.NewTicker(jobStreamHeartbeat)
	defer heartbeat.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-heartbeat.C:
			if err := s.config.Authenticator.Authenticate(r); err != nil {
				return
			}
			if _, err := fmt.Fprint(stream, ": keepalive\n\n"); err != nil || stream.flush() != nil {
				return
			}
		case <-poll.C:
			next, err := read(ctx)
			if err != nil {
				_, _ = fmt.Fprint(stream, "event: error\ndata: {\"code\":\"observation_failed\"}\n\n")
				_ = stream.flush()
				return
			}
			if next.cursor != current.cursor {
				if !stream.writeSnapshot("snapshot", next) {
					return
				}
				current = next
			}
		}
	}
}

func (w *sseWriter) writeSnapshot(event string, snapshot observation) bool {
	data, err := json.Marshal(snapshot.data)
	if err != nil {
		return false
	}
	if _, err := fmt.Fprintf(w, "id: %s\nevent: %s\ndata: %s\n\n", snapshot.cursor, event, data); err != nil || w.flush() != nil {
		return false
	}
	return snapshot.state != "succeeded" && snapshot.state != "failed" && snapshot.state != "cancelled"
}
