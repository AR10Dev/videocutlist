package runtime

import (
	"context"
	"errors"

	"videocutlist/internal/detection"
	exporter "videocutlist/internal/export"
	jobservice "videocutlist/internal/jobs"
	jobs "videocutlist/internal/jobs/model"
	librarymedia "videocutlist/internal/library/media"
)

type QueuedJobs struct {
	Exports   exporter.QueuedExecutor
	Scans     librarymedia.ScanExecutor
	Detection detection.QueuedExecutor
}

func (q QueuedJobs) Run(ctx context.Context, job jobs.Job) jobservice.JobOutcome {
	switch job.Kind {
	case jobs.JobExport:
		return q.Exports.Run(ctx, job)
	case jobs.JobScan:
		return q.Scans.Run(ctx, job)
	case jobs.JobDetect:
		return q.Detection.Run(ctx, job)
	default:
		return jobservice.JobOutcome{Err: errors.New("unsupported job kind")}
	}
}
