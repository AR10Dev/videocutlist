package httpapi

import (
	"encoding/json/v2"
	"reflect"
	"testing"

	"videocutlist/internal/export"
	"videocutlist/internal/httpapi/transport"
	"videocutlist/internal/jobs/view"
	librarymedia "videocutlist/internal/library/media"
	"videocutlist/internal/projects/model"
)

func TestJobTransportPreservesWireFormat(t *testing.T) {
	for name, job := range map[string]view.Job{
		"export": {
			ID: "export", Type: "export", State: "succeeded", Revision: 2, Verified: true,
			BatchID: "batch", ProjectID: "project", MediaID: "media", Container: "mp4",
			Mode: "separate", Selection: "segments", SelectedStreams: []int{0, 2},
			Warnings: []string{"warning"}, WarningDetails: []export.Finding{{Severity: "warn", Message: "warning"}},
			Result: &view.JobResult{
				OutputNames: []string{"clip.mp4"}, Container: "mp4", DestinationKind: "download",
				OutputFailures:    []export.OutputFailure{{Segment: 2, Code: "failed", Message: "error"}},
				AppliedStrategies: []export.AppliedStrategy{{Segment: 1, Strategy: "stream_copy", OutputName: "clip.mp4"}},
			},
		},
		"scan": {
			ID: "scan", Type: "library_scan", State: "failed", Revision: 2,
			RootResults: map[string]librarymedia.RootLibraryStatus{
				"ready":  {State: librarymedia.LibraryReadyWithMedia},
				"failed": {State: librarymedia.LibraryFailed, ErrorCode: "scan_limit"},
			},
		},
		"detection": {
			ID: "detect", Type: "detection", State: "succeeded", Revision: 3,
			Candidates: []model.Candidate{
				{ID: "range", MediaID: "media", ProjectID: "project", ProjectRevision: 4, Source: model.DetectSilence, StartMS: 100, EndMS: 200},
				{ID: "point", MediaID: "media", ProjectID: "project", ProjectRevision: 4, Source: model.DetectScene, PointMS: new(int64(1234))},
			},
		},
	} {
		t.Run(name, func(t *testing.T) {
			mapped, ok, err := jobTransport(job)
			if err != nil || !ok {
				t.Fatalf("job not representable: %v", err)
			}
			assertSameJSON(t, mapped, job)
		})
	}
}

func TestJobTransportRetainsFallbackForUnrepresentableCandidate(t *testing.T) {
	job := view.Job{Candidates: []model.Candidate{{Source: model.DetectScene}}}
	if _, ok, err := jobTransport(job); err != nil || ok {
		t.Fatalf("invalid scene candidate: representable=%v, err=%v", ok, err)
	}
}

func TestLibraryStatusGeneratedContractPreservesRoots(t *testing.T) {
	status := librarymedia.LibraryStatus{
		State: librarymedia.LibraryFailed, Message: "Scan failed",
		Roots: map[string]librarymedia.RootLibraryStatus{
			"ready":  {State: librarymedia.LibraryReadyEmpty},
			"failed": {State: librarymedia.LibraryFailed, ErrorCode: "scan_failed"},
		},
	}
	data, err := json.Marshal(status)
	if err != nil {
		t.Fatal(err)
	}
	var mapped transport.LibraryStatus
	if err := json.Unmarshal(data, &mapped, json.RejectUnknownMembers(true)); err != nil {
		t.Fatal(err)
	}
	assertSameJSON(t, mapped, status)
}

func assertSameJSON(t *testing.T, got, want any) {
	t.Helper()
	decode := func(value any) any {
		t.Helper()
		data, err := json.Marshal(value)
		if err != nil {
			t.Fatal(err)
		}
		var decoded any
		if err := json.Unmarshal(data, &decoded); err != nil {
			t.Fatal(err)
		}
		return decoded
	}
	if actual, expected := decode(got), decode(want); !reflect.DeepEqual(actual, expected) {
		t.Fatalf("wire mismatch:\ngot  %#v\nwant %#v", actual, expected)
	}
}
