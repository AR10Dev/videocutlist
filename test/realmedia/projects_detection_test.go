//go:build realmedia

package realmedia

import (
	"encoding/json/v2"
	"io"
	"net/http"
	"reflect"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

type realMediaPage struct {
	Items []struct {
		ID         string `json:"id"`
		Name       string `json:"name"`
		ETag       string `json:"etag"`
		DurationMS int64  `json:"durationMs"`
	} `json:"items"`
}

type realProject struct {
	ID            string `json:"id"`
	Revision      int64  `json:"revision"`
	SchemaVersion int    `json:"schemaVersion"`
	Name          string `json:"name"`
	Items         []struct {
		ID       string `json:"id"`
		MediaID  string `json:"mediaId"`
		Segments []struct {
			StartMS int64 `json:"startMs"`
			EndMS   int64 `json:"endMs"`
		} `json:"segments"`
	} `json:"items"`
}

type realJob struct {
	ID         string `json:"id"`
	State      string `json:"state"`
	Kind       string `json:"kind"`
	Candidates []struct {
		ID              string `json:"id"`
		MediaID         string `json:"mediaId"`
		ProjectID       string `json:"projectId"`
		ProjectRevision int64  `json:"projectRevision"`
		StartMS         int64  `json:"startMs"`
		EndMS           int64  `json:"endMs"`
		PointMS         *int64 `json:"pointMs"`
		Source          string `json:"source"`
	} `json:"candidates"`
}

func TestProductionDetectionAndImportSafety(t *testing.T) {
	p := startProcess(t, t.TempDir())
	var media realMediaPage
	getJSON(t, p, "/api/v2/media", &media)
	if len(media.Items) != 1 || len(media.Items[0].ID) < 3 {
		t.Fatalf("media did not return one opaque item: %+v", media)
	}
	m := media.Items[0]
	projectID := "p_real-media-project"
	itemID := "i_" + "real-media-item-00000000"
	payload := map[string]any{"revision": 0, "schemaVersion": 2, "name": "Real trailer", "items": []any{map[string]any{
		"id": itemID, "mediaId": m.ID, "segments": []any{map[string]any{"startMs": 1000, "endMs": 3000, "label": "opening"}, map[string]any{"startMs": 5000, "endMs": 7000, "label": "second"}},
	}}}
	var project realProject
	p.json(t, http.MethodPut, "/api/v2/projects/"+projectID, payload, http.StatusOK, &project)
	if project.Revision != 1 {
		t.Fatalf("create revision=%d, want 1", project.Revision)
	}
	getJSON(t, p, "/api/v2/projects/"+projectID, &project)
	getJSON(t, p, "/api/v2/projects?limit=1", &struct {
		Items []realProject `json:"items"`
	}{})
	p.json(t, http.MethodPut, "/api/v2/projects/"+projectID, payload, http.StatusConflict, nil)

	var beforeBadCSV realProject
	getJSON(t, p, "/api/v2/projects/"+projectID, &beforeBadCSV)
	badCSV := p.requestHeaders(t, http.MethodPost, "/api/v2/projects/"+projectID+"/interchange/csv?revision=1&itemId="+itemID, strings.NewReader("start,end,label\n999:00,999:01,bad\n"), nil)
	if badCSV.StatusCode != http.StatusBadRequest {
		data, _ := io.ReadAll(badCSV.Body)
		badCSV.Body.Close()
		t.Fatalf("out-of-range CSV status=%d want=%d: %s", badCSV.StatusCode, http.StatusBadRequest, data)
	}
	badCSV.Body.Close()
	var afterBadCSV realProject
	getJSON(t, p, "/api/v2/projects/"+projectID, &afterBadCSV)
	if !reflect.DeepEqual(afterBadCSV, beforeBadCSV) {
		t.Fatalf("rejected out-of-range CSV changed project: before=%+v after=%+v", beforeBadCSV, afterBadCSV)
	}

	request := map[string]any{"mediaId": m.ID, "projectItemId": itemID, "projectRevision": project.Revision, "kind": "black", "sourceFingerprint": m.ETag, "minDurationMs": 100}
	var job realJob
	response := p.requestCommand(t, http.MethodPost, "/api/v2/projects/"+projectID+"/detections", request)
	assertCommandProjectRevision(t, response, project.Revision)
	if response.StatusCode != http.StatusAccepted || json.UnmarshalRead(response.Body, &job) != nil {
		response.Body.Close()
		t.Fatalf("black detection submission status=%d", response.StatusCode)
	}
	response.Body.Close()
	waitFor(t, 45*time.Second, func() bool {
		getJSON(t, p, "/api/v2/jobs/"+job.ID, &job)
		return job.State == "succeeded"
	})
	var status realJob
	p.json(t, http.MethodPost, "/api/v2/automation", map[string]string{"action": "job.status", "jobId": job.ID}, http.StatusOK, &status)
	if !reflect.DeepEqual(status, job) {
		t.Fatalf("automation job status differs from GET: %+v vs %+v", status, job)
	}
	for _, candidate := range job.Candidates {
		if candidate.MediaID != m.ID || candidate.ProjectID != projectID || candidate.Source != "black" || candidate.ProjectRevision != project.Revision {
			t.Fatalf("invalid black candidate identity: %+v", candidate)
		}
		if candidate.StartMS < 0 || candidate.EndMS > m.DurationMS || candidate.StartMS >= candidate.EndMS || candidate.PointMS != nil {
			t.Fatalf("invalid black range: %+v", candidate)
		}
	}
	cancelRequest := map[string]any{"mediaId": m.ID, "projectItemId": itemID, "projectRevision": project.Revision, "kind": "scene", "sourceFingerprint": m.ETag, "minDurationMs": 100}
	var cancelled realJob
	response = p.requestCommand(t, http.MethodPost, "/api/v2/projects/"+projectID+"/detections", cancelRequest)
	assertCommandProjectRevision(t, response, project.Revision)
	if response.StatusCode != http.StatusAccepted || json.UnmarshalRead(response.Body, &cancelled) != nil {
		response.Body.Close()
		t.Fatalf("cancellation detection submission status=%d", response.StatusCode)
	}
	response.Body.Close()
	waitFor(t, 10*time.Second, func() bool {
		getJSON(t, p, "/api/v2/jobs/"+cancelled.ID, &cancelled)
		return cancelled.State == "running"
	})
	ffmpegPID := ffmpegDescendant(t, p)
	cancelResponse := p.request(t, http.MethodDelete, "/api/v2/jobs/"+cancelled.ID)
	if cancelResponse.StatusCode != http.StatusNoContent {
		cancelResponse.Body.Close()
		t.Fatalf("detection cancellation status=%d", cancelResponse.StatusCode)
	}
	cancelResponse.Body.Close()
	_ = syscall.Kill(ffmpegPID, syscall.SIGCONT)
	waitPIDExit(t, ffmpegPID)
	waitFor(t, 45*time.Second, func() bool {
		getJSON(t, p, "/api/v2/jobs/"+cancelled.ID, &cancelled)
		return cancelled.State == "cancelled"
	})
	badDetection := map[string]any{"mediaId": m.ID, "projectItemId": itemID, "projectRevision": project.Revision, "kind": "scene", "sourceFingerprint": "stale"}
	response = p.requestCommand(t, http.MethodPost, "/api/v2/projects/"+projectID+"/detections", badDetection)
	assertCommandProjectRevision(t, response, project.Revision)
	var staleError struct {
		Error struct {
			Code      string `json:"code"`
			RequestID string `json:"requestId"`
		} `json:"error"`
	}
	if response.StatusCode != http.StatusConflict || json.UnmarshalRead(response.Body, &staleError) != nil || staleError.Error.Code != "stale_project" || staleError.Error.RequestID == "" || response.Header.Get("X-Request-ID") != staleError.Error.RequestID {
		response.Body.Close()
		t.Fatalf("stale detection response status=%d error=%+v", response.StatusCode, staleError.Error)
	}
	response.Body.Close()
	var unchanged realProject
	getJSON(t, p, "/api/v2/projects/"+projectID, &unchanged)
	if unchanged.Revision != project.Revision || len(unchanged.Items) != len(project.Items) {
		t.Fatalf("stale detection mutated project: before revision %d, after %d", project.Revision, unchanged.Revision)
	}

	assertInterchangeRoundTrip(t, p, project)
}

func assertInterchangeRoundTrip(t *testing.T, p *process, project realProject) {
	t.Helper()
	projectID, itemID := project.ID, project.Items[0].ID
	const automation = "/api/v2/automation"
	const csv = "start,end,label\n00:00:01.000,00:00:02.000,first\n"
	const chapters = "00:00:03.000 --> 00:00:04.000 second\n"
	var saved struct {
		ProjectID string `json:"projectId"`
	}
	p.json(t, http.MethodPost, automation, map[string]any{
		"action": "project.import", "projectRevision": project.Revision, "projectId": projectID, "format": "csv", "input": csv,
	}, http.StatusOK, &saved)
	if saved.ProjectID != projectID {
		t.Fatalf("automation saved project %q", saved.ProjectID)
	}
	file := p.request(t, http.MethodGet, "/media/v2/projects/"+projectID+"/interchange/csv?itemId="+itemID)
	defer file.Body.Close()
	data, err := io.ReadAll(file.Body)
	if err != nil || file.StatusCode != http.StatusOK || string(data) != csv || file.Header.Get("Content-Type") != "text/csv; charset=utf-8" {
		t.Fatalf("download status=%d headers=%v data=%q: %v", file.StatusCode, file.Header, data, err)
	}
	path := "/api/v2/projects/" + projectID + "/interchange/chapters?revision="
	stale := p.requestHeaders(t, http.MethodPost, path+strconv.FormatInt(project.Revision, 10), strings.NewReader(chapters), nil)
	stale.Body.Close()
	if stale.StatusCode != http.StatusConflict {
		t.Fatalf("stale import status=%d", stale.StatusCode)
	}
	imported := p.requestHeaders(t, http.MethodPost, path+strconv.FormatInt(project.Revision+1, 10), strings.NewReader(chapters), nil)
	defer imported.Body.Close()
	var updated realProject
	if imported.StatusCode != http.StatusOK || json.UnmarshalRead(imported.Body, &updated) != nil || updated.Revision != project.Revision+2 {
		t.Fatalf("chapter import status=%d revision=%d", imported.StatusCode, updated.Revision)
	}
	var exported struct {
		Filename string `json:"filename"`
		Content  string `json:"content"`
	}
	p.json(t, http.MethodPost, automation, map[string]string{
		"action": "project.export", "projectId": projectID, "projectItemId": itemID, "format": "chapters",
	}, http.StatusOK, &exported)
	if exported.Filename != "cutlist.chapters" || exported.Content != chapters {
		t.Fatalf("automation export: %+v", exported)
	}
}

func (p *process) json(t *testing.T, method, path string, value any, status int, out any) {
	t.Helper()
	resp := p.requestBody(t, method, path, value)
	defer resp.Body.Close()
	if resp.StatusCode != status {
		data, _ := io.ReadAll(resp.Body)
		t.Fatalf("%s %s status=%d want=%d: %s", method, path, resp.StatusCode, status, data)
	}
	if out != nil {
		if err := json.UnmarshalRead(resp.Body, out); err != nil {
			t.Fatal(err)
		}
	}
}
