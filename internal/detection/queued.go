package detection

import (
	"context"
	"encoding/json/v2"
	"errors"

	jobs "videocutlist/internal/jobs"
	jobmodel "videocutlist/internal/jobs/model"
	"videocutlist/internal/library/media"
)

type QueuedExecutor struct {
	Catalog  media.MediaCatalog
	Detector Detector
}

func (e QueuedExecutor) Run(ctx context.Context, job jobmodel.Job) jobs.JobOutcome {
	if e.Catalog == nil || e.Detector == nil {
		return jobs.JobOutcome{Err: errors.New("detection executor is not configured")}
	}
	var request Request
	if err := json.Unmarshal([]byte(job.RequestJSON), &request); err != nil {
		return jobs.JobOutcome{Err: err}
	}
	if err := ValidateRequest(request); err != nil {
		return jobs.JobOutcome{Err: err}
	}
	item, err := e.Catalog.Get(ctx, request.MediaID)
	if err != nil {
		return jobs.JobOutcome{Err: err}
	}
	if request.SourceFingerprint == "" || item.ETag != request.SourceFingerprint {
		return jobs.JobOutcome{Err: jobs.ErrSourceChanged}
	}
	request.ProjectID = job.ProjectID
	candidates, err := e.Detector.Detect(ctx, request)
	if err != nil {
		return jobs.JobOutcome{Err: err}
	}
	data, err := json.Marshal(candidates)
	if err != nil {
		return jobs.JobOutcome{Err: err}
	}
	return jobs.JobOutcome{Result: string(data)}
}
