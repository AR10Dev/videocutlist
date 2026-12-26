package export

import (
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"

	jobs "videocutlist/internal/jobs"
	jobqueue "videocutlist/internal/jobs/model"
	librarymedia "videocutlist/internal/library/media"
)

type QueuedExecutor struct {
	Media           librarymedia.MediaCatalog
	RunSnapshot     func(context.Context, string, ExportSnapshot) (string, error)
	RemoveArtifacts func(string) error
}

func (e QueuedExecutor) Run(ctx context.Context, job jobqueue.Job) jobs.JobOutcome {
	if e.RunSnapshot == nil || e.Media == nil {
		return jobs.JobOutcome{Err: errors.New("batch export runner is not configured")}
	}
	var snapshot ExportSnapshot
	if err := json.Unmarshal([]byte(job.RequestJSON), &snapshot); err != nil {
		return jobs.JobOutcome{Err: errors.New("invalid export snapshot")}
	}
	snapshot.Item.ExportOptions = snapshot.Item.ExportOptions.WithExportDefaults()
	media, err := e.Media.Get(ctx, snapshot.Source.MediaID)
	if err != nil {
		return jobs.JobOutcome{Err: fmt.Errorf("%w: media unavailable", jobs.ErrSourceChanged)}
	}
	if err := ValidateSnapshot(snapshot, media); err != nil {
		return jobs.JobOutcome{Err: err}
	}
	result, err := e.RunSnapshot(ctx, job.ID, snapshot)
	if err != nil {
		return jobs.JobOutcome{Err: err}
	}
	outcome := jobs.JobOutcome{Result: result}
	if e.RemoveArtifacts != nil {
		outcome.CleanupOnCancel = func() error { return e.RemoveArtifacts(job.ID) }
	}
	return outcome
}

func ValidateSnapshot(snapshot ExportSnapshot, media librarymedia.Media) error {
	if media.ID != snapshot.Source.MediaID || snapshot.Source.RootID != "" && media.RootID != snapshot.Source.RootID || media.ETag != snapshot.Source.ETag || media.SizeBytes != snapshot.Source.SizeBytes || media.DurationMS != snapshot.Source.DurationMS {
		return fmt.Errorf("%w", jobs.ErrSourceChanged)
	}
	return nil
}
