package view

import (
	"database/sql"
	"testing"

	jobqueue "videocutlist/internal/jobs/model"
)

func TestStoredResultContainer(t *testing.T) {
	for fields, want := range map[string]string{
		`"outputName":"../clip.mkv"`:               "",
		`"outputName":"cut"`:                       "",
		`"outputName":"cut."`:                      "",
		`"outputNames":["a.mkv","b.mp4"]`:          "",
		`"outputNames":["a.txt","b.mp4"]`:          "",
		`"outputName":"a.mp4","container":"mkv"`:   "",
		`"outputName":"cut.mov"`:                   "mov",
		`"outputNames":["a.mp4","b.MP4"]`:          "mp4",
		`"outputName":"日本語.mkv","container":"mkv"`: "mkv",
	} {
		record := jobqueue.Job{State: jobqueue.JobSucceeded}
		record.ResultJSON = sql.NullString{Valid: true, String: `{"retainUntil":"2030-01-01T00:00:00Z",` + fields + `}`}
		result := jobResult(record).Result
		if want == "" && result != nil || want != "" && (result == nil || result.Container != want) {
			t.Errorf("%s: result = %+v, want container %q", fields, result, want)
		}
	}
}
