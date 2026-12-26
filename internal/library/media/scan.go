package media

import (
	"context"
	"encoding/json/v2"
	"errors"

	jobservice "videocutlist/internal/jobs"
	jobs "videocutlist/internal/jobs/model"
)

type ScanExecutor struct {
	Media   MediaService
	Catalog MediaCatalog
}

func (e ScanExecutor) Run(ctx context.Context, job jobs.Job) jobservice.JobOutcome {
	if e.Media == nil || e.Catalog == nil {
		return jobservice.JobOutcome{Err: errors.New("media scan executor is not configured")}
	}
	scanErr := e.Media.RefreshMedia(ctx)
	rootStatuses, ok := e.Catalog.(RootStatusCatalog)
	if !ok {
		return jobservice.JobOutcome{Err: errors.New("media root status catalog is not configured")}
	}
	result, err := json.Marshal(rootStatuses.RootStatuses())
	if err != nil {
		return jobservice.JobOutcome{Err: err}
	}
	outcome := jobservice.JobOutcome{Result: string(result), Err: scanErr}
	if scanErr != nil {
		outcome.FailureCode = "scan_failed"
	}
	return outcome
}
