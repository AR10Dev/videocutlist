//go:build realmedia

package realmedia

import (
	"context"
	"database/sql"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"

	_ "modernc.org/sqlite"
)

func TestProductionSettingsAndAutomationWorkflows(t *testing.T) {
	root := t.TempDir()
	p := startProcess(t, root)
	var settings struct {
		Settings map[string]any `json:"settings"`
		Revision int64          `json:"revision"`
	}
	getJSON(t, p, "/api/v2/settings", &settings)
	if settings.Revision < 1 {
		t.Fatal("settings revision was not initialized")
	}
	settings.Settings["previewGlobalLimit"] = 2
	resp := p.requestBody(t, http.MethodPut, "/api/v2/settings", map[string]any{"revision": settings.Revision, "settings": settings.Settings})
	if resp.StatusCode != http.StatusOK {
		resp.Body.Close()
		t.Fatalf("settings update status=%d", resp.StatusCode)
	}
	resp.Body.Close()
	p.stop()
	p = startProcess(t, root)
	var persisted struct {
		Settings map[string]any `json:"settings"`
		Revision int64          `json:"revision"`
	}
	getJSON(t, p, "/api/v2/settings", &persisted)
	projects := p.request(t, http.MethodGet, "/api/v2/projects")
	projects.Body.Close()
	if value, ok := persisted.Settings["previewGlobalLimit"].(float64); !ok || value != 2 {
		t.Fatalf("settings did not persist after restart: %#v", persisted.Settings)
	}
	stale := p.requestBody(t, http.MethodPut, "/api/v2/settings", map[string]any{"revision": settings.Revision, "settings": settings.Settings})
	if stale.StatusCode != http.StatusConflict {
		stale.Body.Close()
		t.Fatalf("stale settings status=%d", stale.StatusCode)
	}
	stale.Body.Close()
	deploymentSettings := make(map[string]any, len(persisted.Settings)+1)
	for key, value := range persisted.Settings {
		deploymentSettings[key] = value
	}
	deploymentSettings["mediaRoots"] = map[string]string{"escape": "/tmp"}
	deployment := p.requestBody(t, http.MethodPut, "/api/v2/settings", map[string]any{"revision": persisted.Revision, "settings": deploymentSettings})
	var deploymentError struct {
		Error struct {
			Code string `json:"code"`
		} `json:"error"`
	}
	if deployment.StatusCode != http.StatusBadRequest || json.UnmarshalRead(deployment.Body, &deploymentError) != nil || deploymentError.Error.Code != "deployment_settings_read_only" {
		deployment.Body.Close()
		t.Fatalf("deployment settings status=%d code=%q", deployment.StatusCode, deploymentError.Error.Code)
	}
	deployment.Body.Close()

	missingAuth := p.requestNoAuth(t, http.MethodPost, "/api/v2/automation")
	if missingAuth.StatusCode != http.StatusUnauthorized {
		missingAuth.Body.Close()
		t.Fatalf("missing automation auth status=%d", missingAuth.StatusCode)
	}
	missingAuth.Body.Close()
	command := func(payload map[string]any) *http.Response {
		return p.requestBody(t, http.MethodPost, "/api/v2/automation", payload)
	}
	malformed := p.requestHeaders(t, http.MethodPost, "/api/v2/automation", strings.NewReader("{"), nil)
	if malformed.StatusCode != http.StatusBadRequest {
		malformed.Body.Close()
		t.Fatalf("malformed automation status=%d", malformed.StatusCode)
	}
	malformed.Body.Close()
	overlarge := p.requestHeaders(t, http.MethodPost, "/api/v2/automation", strings.NewReader(strings.Repeat("x", 2<<20)), nil)
	if overlarge.StatusCode != http.StatusRequestEntityTooLarge {
		overlarge.Body.Close()
		t.Fatalf("oversized automation status=%d", overlarge.StatusCode)
	}
	overlarge.Body.Close()
	for _, bad := range []map[string]any{{"action": "filesystem.read"}, {"action": "project.export", "projectId": "p_real_automation", "format": "csv", "extra": true}} {
		rejected := command(bad)
		if rejected.StatusCode < 400 || rejected.StatusCode >= 500 {
			rejected.Body.Close()
			t.Fatalf("automation rejection status=%d", rejected.StatusCode)
		}
		rejected.Body.Close()
	}
}

func TestProductionMCPAdministrationUsesRealProcess(t *testing.T) {
	p := startProcessWithEnv(t, t.TempDir(), map[string]string{"VIDEOCUTLIST_MCP_ENABLED": "true"})
	const endpoint = "/api/v2/settings/mcp"
	for _, query := range []string{"limit=0", "proposalLimit=101", "limit=1&proposalLimit=none"} {
		p.json(t, http.MethodGet, endpoint+"?"+query, nil, http.StatusBadRequest, nil)
	}
	p.json(t, http.MethodGet, endpoint+"?limit=1&proposalLimit=100", nil, http.StatusOK, nil)
	settings := p.request(t, http.MethodGet, endpoint)
	var view struct {
		Enabled             bool   `json:"enabled"`
		Endpoint            string `json:"endpoint"`
		ClientCompatibility string `json:"clientCompatibility"`
	}
	if settings.StatusCode != http.StatusOK || json.UnmarshalRead(settings.Body, &view) != nil || !view.Enabled || view.Endpoint != "/mcp" || !strings.Contains(view.ClientCompatibility, "2025-06-18") {
		settings.Body.Close()
		t.Fatalf("MCP settings status=%d value=%+v", settings.StatusCode, view)
	}
	settings.Body.Close()
	expires := time.Now().UTC().Add(time.Hour).Format(time.RFC3339Nano)
	created := p.requestBody(t, http.MethodPost, "/api/v2/settings/mcp/credentials", map[string]any{
		"name": "real-media MCP", "permissions": []string{"media:read"},
		"mediaScope": map[string]any{"kind": "all"}, "projectScope": map[string]any{"kind": "all"}, "expiresAt": expires,
	})
	var credential struct {
		ID     string `json:"id"`
		Secret string `json:"secret"`
	}
	if created.StatusCode != http.StatusCreated || json.UnmarshalRead(created.Body, &credential) != nil || credential.ID == "" || credential.Secret == "" {
		created.Body.Close()
		t.Fatalf("MCP credential status=%d credential=%+v", created.StatusCode, credential)
	}
	created.Body.Close()
	revoked := p.request(t, http.MethodDelete, "/api/v2/settings/mcp/credentials/"+credential.ID)
	if revoked.StatusCode != http.StatusOK {
		revoked.Body.Close()
		t.Fatalf("MCP revoke status=%d", revoked.StatusCode)
	}
	revoked.Body.Close()
}

func TestProductionCORSAndTrustedProxy(t *testing.T) {
	p := startProcessWithEnv(t, t.TempDir(), map[string]string{"VIDEOCUTLIST_ALLOWED_ORIGINS": "https://allowed.example", "VIDEOCUTLIST_TRUSTED_PROXY_CIDRS": "127.0.0.1/32"})
	allowed := p.requestHeaders(t, http.MethodOptions, "/api/v2/media", nil, map[string]string{"Origin": "https://allowed.example", "Access-Control-Request-Method": "GET"})
	if allowed.StatusCode != http.StatusNoContent || allowed.Header.Get("Access-Control-Allow-Origin") != "https://allowed.example" {
		allowed.Body.Close()
		t.Fatalf("allowed CORS status=%d origin=%q", allowed.StatusCode, allowed.Header.Get("Access-Control-Allow-Origin"))
	}
	allowed.Body.Close()
	disallowed := p.requestHeaders(t, http.MethodOptions, "/api/v2/media", nil, map[string]string{"Origin": "https://evil.example", "Access-Control-Request-Method": "GET"})
	if disallowed.StatusCode == http.StatusNoContent {
		disallowed.Body.Close()
		t.Fatal("disallowed CORS preflight succeeded")
	}
	disallowed.Body.Close()
	excluded := startProcessWithEnv(t, t.TempDir(), map[string]string{"VIDEOCUTLIST_AUTH_MODE": "trusted_proxy", "VIDEOCUTLIST_TRUSTED_PROXY_CIDRS": "192.0.2.0/24"})
	unauthenticated := excluded.requestHeaders(t, http.MethodGet, "/api/v2/media", nil, map[string]string{"X-Forwarded-For": "203.0.113.9", "X-Forwarded-Proto": "https"})
	if unauthenticated.StatusCode != http.StatusUnauthorized {
		unauthenticated.Body.Close()
		t.Fatalf("untrusted forwarded request status=%d", unauthenticated.StatusCode)
	}
	unauthenticated.Body.Close()
	included := startProcessWithEnv(t, t.TempDir(), map[string]string{"VIDEOCUTLIST_AUTH_MODE": "trusted_proxy", "VIDEOCUTLIST_TRUSTED_PROXY_CIDRS": "127.0.0.1/32"})
	forwarded := included.requestHeaders(t, http.MethodGet, "/api/v2/media", nil, map[string]string{"X-Forwarded-For": "203.0.113.9", "X-Forwarded-Proto": "https"})
	if forwarded.StatusCode != http.StatusOK {
		forwarded.Body.Close()
		t.Fatalf("trusted forwarded request status=%d", forwarded.StatusCode)
	}
	forwarded.Body.Close()
	malformed := included.requestHeaders(t, http.MethodGet, "/api/v2/media", nil, map[string]string{"X-Forwarded-For": "not-an-ip"})
	if malformed.StatusCode != http.StatusBadRequest {
		malformed.Body.Close()
		t.Fatalf("malformed forwarded request status=%d", malformed.StatusCode)
	}
	malformed.Body.Close()
}

func TestProductionSymlinkAndSourceChange(t *testing.T) {
	root := t.TempDir()
	p := startProcess(t, root)
	if err := os.Symlink("/etc/passwd", filepath.Join(root, "media", "escape.mp4")); err != nil {
		t.Fatal(err)
	}
	refresh := p.requestCommand(t, http.MethodPost, "/api/v2/media/refresh", nil)
	var refreshJob struct {
		ID string `json:"id"`
	}
	if refresh.StatusCode != http.StatusAccepted || json.UnmarshalRead(refresh.Body, &refreshJob) != nil || refreshJob.ID == "" {
		refresh.Body.Close()
		t.Fatalf("refresh status=%d job=%+v", refresh.StatusCode, refreshJob)
	}
	refresh.Body.Close()
	waitFor(t, 10*time.Second, func() bool {
		response := p.request(t, http.MethodGet, "/api/v2/media/import/"+refreshJob.ID)
		defer response.Body.Close()
		var job struct {
			State string `json:"state"`
		}
		if err := json.UnmarshalRead(response.Body, &job); err != nil {
			t.Fatalf("refresh status: %v", err)
		}
		if job.State == "failed" || job.State == "cancelled" {
			t.Fatalf("refresh ended unexpectedly: %s", job.State)
		}
		return job.State == "succeeded"
	})
	var media struct {
		Items []struct {
			ID string `json:"id"`
		} `json:"items"`
	}
	getJSON(t, p, "/api/v2/media", &media)
	if len(media.Items) != 1 {
		t.Fatalf("escaped symlink indexed: %d items", len(media.Items))
	}
	if err := os.Remove(filepath.Join(root, "media", "sintel-trailer.mp4")); err != nil {
		t.Fatal(err)
	}
	project := map[string]any{"revision": 0, "schemaVersion": 2, "name": "source change", "items": []any{map[string]any{"id": "i_abcdefghijklmnopqrstuvwx", "mediaId": media.Items[0].ID, "segments": []any{map[string]any{"startMs": 0, "endMs": 1000}}, "exportOptions": map[string]any{"mode": "merge", "selection": "segments", "cutStrategy": "stream_copy_preferred", "container": "mkv", "destinationId": "download"}}}}
	created := p.requestBody(t, http.MethodPut, "/api/v2/projects/p_source_change", project)
	if created.StatusCode != http.StatusOK {
		created.Body.Close()
		t.Fatalf("project status=%d", created.StatusCode)
	}
	created.Body.Close()
	var savedProject struct {
		Revision int64 `json:"revision"`
	}
	getJSON(t, p, "/api/v2/projects/p_source_change", &savedProject)
	exportSubmission := map[string]any{"itemIds": []string{"i_abcdefghijklmnopqrstuvwx"}, "projectRevision": savedProject.Revision}
	export := p.requestCommand(t, http.MethodPost, "/api/v2/projects/p_source_change/exports", exportSubmission)
	assertCommandProjectRevision(t, export, savedProject.Revision)
	var submitted struct {
		Jobs []struct {
			ID string `json:"id"`
		} `json:"jobs"`
	}
	if export.StatusCode != http.StatusAccepted || json.UnmarshalRead(export.Body, &submitted) != nil {
		export.Body.Close()
		t.Fatalf("export status=%d", export.StatusCode)
	}
	export.Body.Close()
	if len(submitted.Jobs) != 1 {
		t.Fatal("source-change export returned no job")
	}
	waitFor(t, 10*time.Second, func() bool {
		response := p.request(t, http.MethodGet, "/api/v2/jobs/"+submitted.Jobs[0].ID)
		defer response.Body.Close()
		var job struct {
			State string `json:"state"`
		}
		if json.UnmarshalRead(response.Body, &job) != nil {
			return false
		}
		return job.State == "failed"
	})
	retry := p.requestCommand(t, http.MethodPost, "/api/v2/jobs/"+submitted.Jobs[0].ID+"/retry", nil)
	var retried struct {
		BatchID string `json:"batchId"`
	}
	if retry.StatusCode != http.StatusAccepted || json.UnmarshalRead(retry.Body, &retried) != nil || retried.BatchID == "" {
		retry.Body.Close()
		t.Fatalf("failed export retry status=%d", retry.StatusCode)
	}
	retry.Body.Close()
}

func TestProductionBatchCancellationLifecycle(t *testing.T) {
	root := t.TempDir()
	p := startProcess(t, root)
	var media struct {
		Items []struct {
			ID string `json:"id"`
		} `json:"items"`
	}
	getJSON(t, p, "/api/v2/media", &media)
	project := map[string]any{"revision": 0, "schemaVersion": 2, "name": "cancel", "items": []any{map[string]any{"id": "i_abcdefghijklmnopqrstuvwx", "mediaId": media.Items[0].ID, "segments": []any{map[string]any{"startMs": 0, "endMs": 52000}}, "exportOptions": map[string]any{"mode": "merge", "selection": "segments", "cutStrategy": "precise_reencode", "container": "mkv", "destinationId": "download"}}}}
	created := p.requestBody(t, http.MethodPut, "/api/v2/projects/p_cancel_123456", project)
	created.Body.Close()
	var savedProject struct {
		Revision int64 `json:"revision"`
	}
	getJSON(t, p, "/api/v2/projects/p_cancel_123456", &savedProject)
	submit := func() (string, string) {
		submission := map[string]any{"itemIds": []string{"i_abcdefghijklmnopqrstuvwx"}, "projectRevision": savedProject.Revision}
		response := p.requestCommand(t, http.MethodPost, "/api/v2/projects/p_cancel_123456/exports", submission)
		assertCommandProjectRevision(t, response, savedProject.Revision)
		defer response.Body.Close()
		var value struct {
			BatchID string `json:"batchId"`
			Jobs    []struct {
				ID string `json:"id"`
			} `json:"jobs"`
		}
		if response.StatusCode != http.StatusAccepted || json.UnmarshalRead(response.Body, &value) != nil {
			t.Fatalf("cancel export status=%d", response.StatusCode)
		}
		if len(value.Jobs) != 1 {
			t.Fatal("cancel export returned no job")
		}
		return value.BatchID, value.Jobs[0].ID
	}
	firstBatch, firstJob := submit()
	waitFor(t, 10*time.Second, func() bool {
		response := p.request(t, http.MethodGet, "/api/v2/jobs/"+firstJob)
		defer response.Body.Close()
		var job struct {
			State string `json:"state"`
		}
		return json.UnmarshalRead(response.Body, &job) == nil && job.State == "running"
	})
	ffmpegPID := ffmpegDescendant(t, p)
	resumedFFmpeg := false
	resumeFFmpeg := func() {
		if !resumedFFmpeg {
			_ = syscall.Kill(ffmpegPID, syscall.SIGCONT)
			resumedFFmpeg = true
		}
	}
	t.Cleanup(resumeFFmpeg)
	second, secondJob := submit()
	waitFor(t, 10*time.Second, func() bool {
		response := p.request(t, http.MethodGet, "/api/v2/jobs/"+secondJob)
		defer response.Body.Close()
		var job struct {
			State string `json:"state"`
		}
		return json.UnmarshalRead(response.Body, &job) == nil && job.State == "queued"
	})
	queuedCancel := p.request(t, http.MethodDelete, "/api/v2/batches/"+second)
	if queuedCancel.StatusCode != http.StatusNoContent {
		queuedCancel.Body.Close()
		t.Fatalf("queued batch cancellation status=%d", queuedCancel.StatusCode)
	}
	queuedCancel.Body.Close()
	waitFor(t, 10*time.Second, func() bool {
		response := p.request(t, http.MethodGet, "/api/v2/batches/"+second)
		defer response.Body.Close()
		var value struct {
			State string `json:"state"`
		}
		if json.UnmarshalRead(response.Body, &value) != nil {
			return false
		}
		return value.State == "cancelled"
	})
	repeat := p.request(t, http.MethodDelete, "/api/v2/batches/"+second)
	if repeat.StatusCode != http.StatusNoContent {
		repeat.Body.Close()
		t.Fatalf("terminal batch cancellation status=%d", repeat.StatusCode)
	}
	repeat.Body.Close()
	output := p.request(t, http.MethodGet, "/media/v2/jobs/"+secondJob+"/outputs/0")
	if output.StatusCode != http.StatusNotFound {
		output.Body.Close()
		t.Fatalf("cancelled output status=%d", output.StatusCode)
	}
	output.Body.Close()
	runningCancel := p.request(t, http.MethodDelete, "/api/v2/batches/"+firstBatch)
	if runningCancel.StatusCode != http.StatusNoContent {
		runningCancel.Body.Close()
		t.Fatalf("running batch cancellation status=%d", runningCancel.StatusCode)
	}
	runningCancel.Body.Close()
	waitFor(t, 10*time.Second, func() bool {
		response := p.request(t, http.MethodGet, "/api/v2/batches/"+firstBatch)
		defer response.Body.Close()
		var value struct {
			State string `json:"state"`
		}
		return json.UnmarshalRead(response.Body, &value) == nil && value.State == "cancelled"
	})
	var cancelledJob struct {
		State  string `json:"state"`
		Result any    `json:"result"`
	}
	getJSON(t, p, "/api/v2/jobs/"+firstJob, &cancelledJob)
	if cancelledJob.State != "cancelled" || cancelledJob.Result != nil {
		t.Fatalf("running cancellation job state=%q result=%#v", cancelledJob.State, cancelledJob.Result)
	}
	runningOutput := p.request(t, http.MethodGet, "/media/v2/jobs/"+firstJob+"/outputs/0")
	if runningOutput.StatusCode != http.StatusNotFound {
		runningOutput.Body.Close()
		t.Fatalf("running cancelled output status=%d", runningOutput.StatusCode)
	}
	runningOutput.Body.Close()
	resumeFFmpeg()
	waitPIDExit(t, ffmpegPID)
	assertNoTemporaryArtifacts(t, root)
	suiteSummary.Add("cancellation batch_id=%s job_id=%s state=cancelled", second, secondJob)
}

func TestProductionRestartReconcilesExport(t *testing.T) {
	root := t.TempDir()
	p := startProcess(t, root)
	var media struct {
		Items []struct {
			ID string `json:"id"`
		} `json:"items"`
	}
	getJSON(t, p, "/api/v2/media", &media)
	project := map[string]any{"revision": 0, "schemaVersion": 2, "name": "restart", "items": []any{map[string]any{"id": "i_abcdefghijklmnopqrstuvwx", "mediaId": media.Items[0].ID, "segments": []any{map[string]any{"startMs": 0, "endMs": 52000}}, "exportOptions": map[string]any{"mode": "merge", "selection": "segments", "cutStrategy": "precise_reencode", "container": "mkv", "destinationId": "download"}}}}
	created := p.requestBody(t, http.MethodPut, "/api/v2/projects/p_restart_reconcile", project)
	created.Body.Close()
	var savedProject struct {
		Revision int64 `json:"revision"`
	}
	getJSON(t, p, "/api/v2/projects/p_restart_reconcile", &savedProject)
	submit := func() string {
		submission := map[string]any{"itemIds": []string{"i_abcdefghijklmnopqrstuvwx"}, "projectRevision": savedProject.Revision}
		export := p.requestCommand(t, http.MethodPost, "/api/v2/projects/p_restart_reconcile/exports", submission)
		assertCommandProjectRevision(t, export, savedProject.Revision)
		defer export.Body.Close()
		var submitted struct {
			Jobs []struct {
				ID string `json:"id"`
			} `json:"jobs"`
		}
		if export.StatusCode != http.StatusAccepted || json.UnmarshalRead(export.Body, &submitted) != nil || len(submitted.Jobs) != 1 {
			t.Fatalf("restart export submission status=%d", export.StatusCode)
		}
		return submitted.Jobs[0].ID
	}
	runningID := submit()
	waitFor(t, 10*time.Second, func() bool {
		response := p.request(t, http.MethodGet, "/api/v2/jobs/"+runningID)
		defer response.Body.Close()
		var job struct {
			State string `json:"state"`
		}
		return json.UnmarshalRead(response.Body, &job) == nil && job.State == "running"
	})
	exportRoot := filepath.Join(root, "exports")
	var markers []string
	waitFor(t, 10*time.Second, func() bool {
		markers, _ = filepath.Glob(filepath.Join(exportRoot, ".videocutlist-scratch-*", ".owner-*"))
		return len(markers) == 1
	})
	_ = ffmpegDescendant(t, p)
	queuedID := submit()
	waitFor(t, 10*time.Second, func() bool {
		response := p.request(t, http.MethodGet, "/api/v2/jobs/"+queuedID)
		defer response.Body.Close()
		var job struct {
			State string `json:"state"`
		}
		return json.UnmarshalRead(response.Body, &job) == nil && job.State == "queued"
	})
	scratch := filepath.Dir(markers[0])
	other := startProcessWithEnv(t, t.TempDir(), map[string]string{"VIDEOCUTLIST_EXPORT_DIR": exportRoot})
	if _, err := os.Stat(markers[0]); err != nil {
		t.Fatalf("another installation reclaimed live scratch: %v", err)
	}
	other.stop()

	decoy := filepath.Join(exportRoot, ".videocutlist-scratch-unrelated")
	if err := os.Mkdir(decoy, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(decoy, filepath.Base(markers[0])), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	unrelated := filepath.Join(decoy, "keep.txt")
	if err := os.WriteFile(unrelated, []byte("unrelated"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := syscall.Kill(-p.cmd.Process.Pid, syscall.SIGKILL); err != nil {
		t.Fatal(err)
	}
	p.stop()
	linkedRoot := filepath.Join(t.TempDir(), "exports-link")
	if err := os.Symlink(exportRoot, linkedRoot); err != nil {
		t.Fatal(err)
	}
	restartEnv := map[string]string{"VIDEOCUTLIST_EXPORT_DIR": linkedRoot}
	var readonly string
	if os.Geteuid() != 0 {
		readonly = filepath.Join(scratch, "readonly")
		if err := os.Mkdir(readonly, 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(readonly, "partial-output"), []byte("incomplete"), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(readonly, 0o500); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = os.Chmod(readonly, 0o700) })
	}
	p = startProcessWithEnv(t, root, restartEnv)
	if readonly != "" {
		if _, err := os.Stat(markers[0]); err != nil || !strings.Contains(p.log.Snapshot(), "deferred interrupted export scratch cleanup") {
			t.Fatalf("startup did not defer non-writable scratch cleanup: %v", err)
		}
	}
	getJSON(t, p, "/api/v2/projects/p_restart_reconcile", &map[string]any{})
	var recovered struct {
		State string `json:"state"`
		Error string `json:"errorCode"`
	}
	getJSON(t, p, "/api/v2/jobs/"+runningID, &recovered)
	if recovered.State != "failed" || recovered.Error != "interrupted_by_restart" {
		t.Fatalf("running recovery state=%q error=%q", recovered.State, recovered.Error)
	}
	waitFor(t, 90*time.Second, func() bool {
		response := p.request(t, http.MethodGet, "/api/v2/jobs/"+queuedID)
		defer response.Body.Close()
		var job struct {
			State string `json:"state"`
		}
		return json.UnmarshalRead(response.Body, &job) == nil && job.State == "succeeded"
	})
	var completedJob struct {
		State  string `json:"state"`
		Result *struct {
			OutputName  string   `json:"outputName"`
			OutputNames []string `json:"outputNames"`
			SizeBytes   int64    `json:"sizeBytes"`
		} `json:"result"`
	}
	getJSON(t, p, "/api/v2/jobs/"+queuedID, &completedJob)
	if completedJob.State != "succeeded" || completedJob.Result == nil || completedJob.Result.SizeBytes <= 0 || completedJob.Result.OutputName == "" && len(completedJob.Result.OutputNames) == 0 {
		t.Fatalf("successful restart job has no persisted result: state=%q result=%+v", completedJob.State, completedJob.Result)
	}
	output := p.request(t, http.MethodGet, "/media/v2/jobs/"+queuedID+"/outputs/0")
	data, err := io.ReadAll(output.Body)
	output.Body.Close()
	if output.StatusCode != http.StatusOK || err != nil || len(data) == 0 {
		t.Fatalf("queued restart output status=%d bytes=%d: %v", output.StatusCode, len(data), err)
	}
	probeBytes(t, data, ".mkv")
	if readonly != "" {
		p.stop()
		if err := os.Chmod(readonly, 0o700); err != nil {
			t.Fatal(err)
		}
		startProcessWithEnv(t, root, restartEnv)
	}
	if _, err := os.Stat(scratch); !os.IsNotExist(err) {
		t.Fatalf("owned scratch survived writable restart: %v", err)
	}
	if data, err := os.ReadFile(unrelated); err != nil || string(data) != "unrelated" {
		t.Fatalf("restart touched unrelated scratch: bytes=%q err=%v", data, err)
	}
	suiteSummary.Add("restart running_job=%s state=interrupted_by_restart queued_job=%s state=succeeded", runningID, queuedID)
}

func TestProductionAuthNoneLoopback(t *testing.T) {
	p := startProcessWithEnv(t, t.TempDir(), map[string]string{"VIDEOCUTLIST_AUTH_MODE": "none"})
	media := p.requestNoAuth(t, http.MethodGet, "/api/v2/media")
	if media.StatusCode != http.StatusOK {
		media.Body.Close()
		t.Fatalf("auth-none application resource=%d", media.StatusCode)
	}
	var page struct {
		Items []jsontext.Value `json:"items"`
	}
	if err := json.UnmarshalRead(media.Body, &page); err != nil || len(page.Items) == 0 {
		media.Body.Close()
		t.Fatalf("unauthenticated media response items=%d err=%v", len(page.Items), err)
	}
	media.Body.Close()
	resp := p.request(t, http.MethodGet, "/ready")
	if resp.StatusCode != http.StatusOK {
		resp.Body.Close()
		t.Fatalf("auth-none readiness=%d", resp.StatusCode)
	}
	resp.Body.Close()
	startProcessWithEnv(t, t.TempDir(), map[string]string{"VIDEOCUTLIST_AUTH_MODE": "none", "VIDEOCUTLIST_LISTEN_ADDRESS": "0.0.0.0", "VIDEOCUTLIST_EXPECT_STARTUP_FAILURE": "1"})
}

type publishedArtifact struct {
	manifest string
	output   string
}

type recordedJob struct {
	State     string `json:"state"`
	Result    any    `json:"result"`
	ErrorCode string `json:"errorCode"`
}

func recordingFFmpeg(t *testing.T, root string) (map[string]string, string) {
	t.Helper()
	realFFmpeg, err := exec.LookPath("ffmpeg")
	if err != nil {
		t.Fatalf("real FFmpeg is required: %v", err)
	}
	wrapper := filepath.Join(root, "ffmpeg-recording-wrapper")
	record := filepath.Join(root, "ffmpeg-invocations.log")
	const script = `#!/bin/sh
for arg do
  case "$arg" in
    -muxers|-encoders|-filters|-version|-protocols) exec "$VCL_REAL_FFMPEG" "$@" ;;
  esac
done
printf 'started\n' >> "$VCL_FFMPEG_RECORD"
"$VCL_REAL_FFMPEG" "$@"
status=$?
printf 'finished:%s\n' "$status" >> "$VCL_FFMPEG_RECORD"
exit "$status"
`
	if err := os.WriteFile(wrapper, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	return map[string]string{
		"VIDEOCUTLIST_FFMPEG_PATH": wrapper,
		"VCL_REAL_FFMPEG":          realFFmpeg,
		"VCL_FFMPEG_RECORD":        record,
	}, record
}

func assertFFmpegInvocations(t *testing.T, record string, want int) {
	t.Helper()
	data, err := os.ReadFile(record)
	if err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	started, finished := 0, 0
	for _, line := range strings.Fields(string(data)) {
		switch {
		case line == "started":
			started++
		case strings.HasPrefix(line, "finished:"):
			finished++
			if line != "finished:0" {
				t.Fatalf("real FFmpeg invocation failed: %q", line)
			}
		}
	}
	if started != want || finished != want {
		t.Fatalf("real FFmpeg export invocations started=%d finished=%d, want %d", started, finished, want)
	}
}

func submitPausedExport(t *testing.T, p *process, root, projectID, mode string) (string, int, *sql.Conn) {
	t.Helper()
	var media struct {
		Items []struct {
			ID string `json:"id"`
		} `json:"items"`
	}
	getJSON(t, p, "/api/v2/media", &media)
	if len(media.Items) != 1 {
		t.Fatalf("real-media setup expected one item, got %d", len(media.Items))
	}
	itemID := "i_abcdefghijklmnopqrstuvwx"
	project := map[string]any{
		"revision": 0, "schemaVersion": 2, "name": "terminal persistence fault",
		"items": []any{map[string]any{
			"id": itemID, "mediaId": media.Items[0].ID,
			"segments": []any{map[string]any{"startMs": 0, "endMs": 52000}},
			"exportOptions": map[string]any{
				"mode": mode, "selection": "segments", "cutStrategy": "precise_reencode",
				"container": "mkv", "destinationId": "download",
			},
		}},
	}
	var saved struct {
		Revision int64 `json:"revision"`
	}
	p.json(t, http.MethodPut, "/api/v2/projects/"+projectID, project, http.StatusOK, &saved)
	response := p.requestCommand(t, http.MethodPost, "/api/v2/projects/"+projectID+"/exports", map[string]any{
		"itemIds": []string{itemID}, "projectRevision": saved.Revision,
	})
	var submitted struct {
		Jobs []struct {
			ID string `json:"id"`
		} `json:"jobs"`
	}
	if response.StatusCode != http.StatusAccepted || json.UnmarshalRead(response.Body, &submitted) != nil || len(submitted.Jobs) != 1 {
		response.Body.Close()
		t.Fatalf("fault export submission status=%d jobs=%+v", response.StatusCode, submitted.Jobs)
	}
	response.Body.Close()
	jobID := submitted.Jobs[0].ID
	waitForJobState(t, p, jobID, "running")
	ffmpegPID := ffmpegDescendant(t, p)
	return jobID, ffmpegPID, beginSQLiteWriteLock(t, root)
}

func beginSQLiteWriteLock(t *testing.T, root string) *sql.Conn {
	t.Helper()
	databasePath := filepath.Join(root, "videocutlist.db")
	dsn := (&url.URL{Scheme: "file", Path: databasePath, RawQuery: "_busy_timeout=5000&_journal_mode=wal"}).String()
	database, err := sql.Open("sqlite", dsn)
	if err != nil {
		t.Fatal(err)
	}
	database.SetMaxOpenConns(1)
	connection, err := database.Conn(t.Context())
	if err != nil {
		database.Close()
		t.Fatal(err)
	}
	if _, err := connection.ExecContext(t.Context(), "BEGIN IMMEDIATE"); err != nil {
		connection.Close()
		database.Close()
		t.Fatalf("begin external SQLite write transaction: %v", err)
	}
	t.Cleanup(func() {
		_, _ = connection.ExecContext(context.Background(), "ROLLBACK")
		_ = connection.Close()
		_ = database.Close()
	})
	return connection
}

func cancelJobInSQLiteTransaction(t *testing.T, connection *sql.Conn, jobID string) {
	t.Helper()
	result, err := connection.ExecContext(t.Context(), `UPDATE jobs
		SET state='cancelled', result_json=NULL, error_code=NULL, updated_at=?, revision=revision+1
		WHERE id=? AND state='running'`, time.Now().UTC().Format(time.RFC3339Nano), jobID)
	if err != nil {
		t.Fatalf("synthetic durable cancellation update: %v", err)
	}
	updated, err := result.RowsAffected()
	if err != nil || updated != 1 {
		t.Fatalf("synthetic durable cancellation rows=%d err=%v", updated, err)
	}
	if _, err := connection.ExecContext(t.Context(), "COMMIT"); err != nil {
		t.Fatalf("commit synthetic durable cancellation: %v", err)
	}
}

func releaseSQLiteWriteLock(t *testing.T, connection *sql.Conn) {
	t.Helper()
	if _, err := connection.ExecContext(t.Context(), "COMMIT"); err != nil {
		t.Fatalf("release external SQLite write transaction: %v", err)
	}
}

func resumeAndWaitPublished(t *testing.T, p *process, ffmpegPID int, root, jobID, record string) publishedArtifact {
	t.Helper()
	if err := syscall.Kill(ffmpegPID, syscall.SIGCONT); err != nil {
		t.Fatalf("resume real FFmpeg: %v", err)
	}
	var artifact publishedArtifact
	waitFor(t, 45*time.Second, func() bool {
		manifestPath := filepath.Join(root, "exports", ".videocutlist-export-"+jobID+".json")
		data, err := os.ReadFile(manifestPath)
		if err != nil {
			return false
		}
		var manifest struct {
			OutputNames []string `json:"outputNames"`
		}
		if json.Unmarshal(data, &manifest) != nil || len(manifest.OutputNames) == 0 {
			return false
		}
		for _, name := range manifest.OutputNames {
			if filepath.Base(name) != name {
				continue
			}
			outputPath := filepath.Join(root, "exports", name)
			info, err := os.Stat(outputPath)
			if err == nil && info.Mode().IsRegular() && info.Size() > 0 {
				artifact = publishedArtifact{manifest: manifestPath, output: outputPath}
				return true
			}
		}
		return false
	})
	waitFor(t, 45*time.Second, func() bool {
		data, err := os.ReadFile(record)
		return err == nil && strings.Contains(string(data), "finished:0")
	})
	assertFFmpegInvocations(t, record, 1)
	return artifact
}

func waitForJobState(t *testing.T, p *process, jobID, want string) recordedJob {
	t.Helper()
	var actual recordedJob
	waitFor(t, 30*time.Second, func() bool {
		getJSON(t, p, "/api/v2/jobs/"+jobID, &actual)
		return actual.State == want
	})
	return actual
}

func waitForCleanupLog(t *testing.T, p *process, jobID string) string {
	t.Helper()
	var log string
	waitFor(t, 10*time.Second, func() bool {
		log = p.log.Snapshot()
		return strings.Contains(log, "job "+jobID+" cancellation cleanup failed:")
	})
	return log
}

func makeExportDirectoryReadOnly(t *testing.T, directory string) {
	t.Helper()
	info, err := os.Stat(directory)
	if err != nil {
		t.Fatal(err)
	}
	mode := info.Mode().Perm()
	probe := filepath.Join(directory, ".permission-probe")
	if err := os.WriteFile(probe, []byte("probe"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = os.Chmod(directory, mode)
		_ = os.Remove(probe)
	})
	readOnly := mode &^ 0o222
	if err := os.Chmod(directory, readOnly); err != nil {
		t.Fatalf("make output directory read-only: %v", err)
	}
	removeErr := os.Remove(probe)
	if err := os.Chmod(directory, mode); err != nil {
		t.Fatalf("restore output permissions after probe: %v", err)
	}
	if removeErr == nil {
		_ = os.Remove(probe)
		t.Skip("filesystem permissions do not deny directory removal for this test process")
	}
	if !os.IsPermission(removeErr) {
		t.Fatalf("read-only directory removal failed unexpectedly: %v", removeErr)
	}
	if err := os.Chmod(directory, readOnly); err != nil {
		t.Fatalf("make published output directory read-only: %v", err)
	}
}

func assertArtifactGone(t *testing.T, artifact publishedArtifact) {
	t.Helper()
	if _, err := os.Stat(artifact.output); !os.IsNotExist(err) {
		t.Fatalf("cancelled physical output remains: %v", err)
	}
	if _, err := os.Stat(artifact.manifest); !os.IsNotExist(err) {
		t.Fatalf("cancelled artifact manifest remains: %v", err)
	}
}

func waitForHTTPListenerClosed(t *testing.T, p *process) {
	t.Helper()
	client := &http.Client{Timeout: 200 * time.Millisecond}
	waitFor(t, 5*time.Second, func() bool {
		response, err := client.Get(p.base + "/ready")
		if response != nil {
			response.Body.Close()
		}
		return err != nil
	})
}

func TestProductionSyntheticDBCancellationAfterPublishedExportRemovesArtifacts(t *testing.T) {
	root := t.TempDir()
	env, record := recordingFFmpeg(t, root)
	p := startProcessWithEnv(t, root, env)
	jobID, ffmpegPID, connection := submitPausedExport(t, p, root, "p_cancel_published_artifact", "merge")
	artifact := resumeAndWaitPublished(t, p, ffmpegPID, root, jobID, record)
	cancelJobInSQLiteTransaction(t, connection, jobID)
	job := waitForJobState(t, p, jobID, "cancelled")
	waitFor(t, 10*time.Second, func() bool {
		_, outputErr := os.Stat(artifact.output)
		_, manifestErr := os.Stat(artifact.manifest)
		return os.IsNotExist(outputErr) && os.IsNotExist(manifestErr)
	})
	if job.Result != nil || job.ErrorCode != "" {
		t.Fatalf("synthetically cancelled job retained terminal data: %+v", job)
	}
	output := p.request(t, http.MethodGet, "/media/v2/jobs/"+jobID+"/outputs/0")
	if output.StatusCode != http.StatusNotFound {
		output.Body.Close()
		t.Fatalf("cancelled output status=%d", output.StatusCode)
	}
	output.Body.Close()
	assertArtifactGone(t, artifact)
	assertFFmpegInvocations(t, filepath.Join(root, "ffmpeg-invocations.log"), 1)
	suiteSummary.Add("synthetic_db_cancel_after_publication job_id=%s physical_artifact_removed", jobID)
}

func TestProductionSyntheticDBCancellationCleanupFailureIsRedacted(t *testing.T) {
	root := t.TempDir()
	env, record := recordingFFmpeg(t, root)
	p := startProcessWithEnv(t, root, env)
	jobID, ffmpegPID, connection := submitPausedExport(t, p, root, "p_cancel_cleanup_failure", "merge")
	artifact := resumeAndWaitPublished(t, p, ffmpegPID, root, jobID, record)
	makeExportDirectoryReadOnly(t, filepath.Dir(artifact.output))
	cancelJobInSQLiteTransaction(t, connection, jobID)
	job := waitForJobState(t, p, jobID, "cancelled")
	log := waitForCleanupLog(t, p, jobID)
	assertNoSecrets(t, p)
	if !strings.Contains(log, "job "+jobID+" cancellation cleanup failed: artifact cleanup error") {
		t.Fatalf("sanitized cleanup evidence missing from process log: %s", log)
	}
	if job.Result != nil || job.ErrorCode != "" {
		t.Fatalf("cleanup failure changed durable cancelled job: %+v", job)
	}
	if _, err := os.Stat(artifact.output); err != nil {
		t.Fatalf("failed cleanup did not retain physical output: %v", err)
	}
	if _, err := os.Stat(artifact.manifest); err != nil {
		t.Fatalf("failed cleanup did not retain manifest evidence: %v", err)
	}
	output := p.request(t, http.MethodGet, "/media/v2/jobs/"+jobID+"/outputs/0")
	if output.StatusCode != http.StatusNotFound {
		output.Body.Close()
		t.Fatalf("cancelled output after cleanup failure status=%d", output.StatusCode)
	}
	output.Body.Close()
	assertFFmpegInvocations(t, record, 1)
	suiteSummary.Add("cleanup_failure job_id=%s retained_physical_artifact sanitized_log=true", jobID)
}

func TestProductionTerminalWriteLockRetriesAndSucceeds(t *testing.T) {
	root := t.TempDir()
	env, record := recordingFFmpeg(t, root)
	p := startProcessWithEnv(t, root, env)
	jobID, ffmpegPID, connection := submitPausedExport(t, p, root, "p_terminal_lock_retry", "merge")
	artifact := resumeAndWaitPublished(t, p, ffmpegPID, root, jobID, record)
	if state := waitForJobState(t, p, jobID, "running"); state.State != "running" {
		t.Fatalf("job escaped terminal write lock: %+v", state)
	}
	releaseSQLiteWriteLock(t, connection)
	job := waitForJobState(t, p, jobID, "succeeded")
	if job.Result == nil {
		t.Fatal("successful job has no persisted result")
	}
	output := p.request(t, http.MethodGet, "/media/v2/jobs/"+jobID+"/outputs/0")
	data, err := io.ReadAll(output.Body)
	output.Body.Close()
	if output.StatusCode != http.StatusOK || err != nil || len(data) == 0 {
		t.Fatalf("retried output status=%d bytes=%d err=%v", output.StatusCode, len(data), err)
	}
	probeBytes(t, data, ".mkv")
	if _, err := os.Stat(artifact.output); err != nil {
		t.Fatalf("successful output not retained: %v", err)
	}
	assertFFmpegInvocations(t, record, 1)
	suiteSummary.Add("terminal_write_lock released_before_bound job_id=%s state=succeeded ffmpeg_runs=1", jobID)
}

func TestProductionTerminalWriteLockRecoversAfterSixSeconds(t *testing.T) {
	root := t.TempDir()
	env, record := recordingFFmpeg(t, root)
	p := startProcessWithEnv(t, root, env)
	jobID, ffmpegPID, connection := submitPausedExport(t, p, root, "p_terminal_lock_timeout", "merge")
	artifact := resumeAndWaitPublished(t, p, ffmpegPID, root, jobID, record)
	// Hold the lock past the former live finalization deadline.
	time.Sleep(6 * time.Second)
	job := waitForJobState(t, p, jobID, "running")
	if job.Result != nil || job.ErrorCode != "" {
		t.Fatalf("unfinalized job has terminal data: %+v", job)
	}
	if _, err := os.Stat(artifact.output); err != nil {
		t.Fatalf("terminal write timeout removed published output: %v", err)
	}
	if _, err := os.Stat(artifact.manifest); err != nil {
		t.Fatalf("terminal write timeout removed published manifest: %v", err)
	}
	releaseSQLiteWriteLock(t, connection)
	job = waitForJobState(t, p, jobID, "succeeded")
	if job.Result == nil {
		t.Fatal("live retry did not persist the published export result")
	}
	output := p.request(t, http.MethodGet, "/media/v2/jobs/"+jobID+"/outputs/0")
	data, err := io.ReadAll(output.Body)
	output.Body.Close()
	if output.StatusCode != http.StatusOK || err != nil || len(data) == 0 {
		t.Fatalf("live-retried output status=%d bytes=%d err=%v", output.StatusCode, len(data), err)
	}
	probeBytes(t, data, ".mkv")
	if _, err := os.Stat(artifact.output); err != nil {
		t.Fatalf("live retry did not retain physical output: %v", err)
	}
	assertFFmpegInvocations(t, record, 1)
	suiteSummary.Add("terminal_write_lock job_id=%s recovered_while_live ffmpeg_runs=1", jobID)
}

func TestProductionRestartPreservesPublishedExportResult(t *testing.T) {
	for _, mode := range []string{"merge", "separate"} {
		t.Run(mode, func(t *testing.T) { assertPublishedResultSurvivesRestart(t, mode) })
	}
}

func assertPublishedResultSurvivesRestart(t *testing.T, mode string) {
	t.Helper()
	root := t.TempDir()
	env, record := recordingFFmpeg(t, root)
	p := startProcessWithEnv(t, root, env)
	jobID, ffmpegPID, connection := submitPausedExport(t, p, root, "p_restart_published_export", mode)
	artifact := resumeAndWaitPublished(t, p, ffmpegPID, root, jobID, record)
	waitForJobState(t, p, jobID, "running")
	if err := syscall.Kill(-p.cmd.Process.Pid, syscall.SIGKILL); err != nil {
		t.Fatal(err)
	}
	p.stop()
	releaseSQLiteWriteLock(t, connection)
	p = startProcessWithEnv(t, root, env)
	var job struct {
		State           string `json:"state"`
		Verified        bool   `json:"verified"`
		AppliedStrategy string `json:"appliedStrategy"`
		Result          struct {
			OutputName  string   `json:"outputName"`
			OutputNames []string `json:"outputNames"`
			SizeBytes   int64    `json:"sizeBytes"`
		} `json:"result"`
		WarningDetails []struct {
			Code string `json:"code"`
		} `json:"warningDetails"`
	}
	getJSON(t, p, "/api/v2/jobs/"+jobID, &job)
	info, err := os.Stat(artifact.output)
	if err != nil {
		t.Fatal(err)
	}
	name := filepath.Base(artifact.output)
	switch mode {
	case "merge":
		if job.Result.OutputName != name || len(job.Result.OutputNames) != 0 {
			t.Fatalf("restart changed the merged output name: %+v", job.Result)
		}
	case "separate":
		if job.Result.OutputName != "" || !slices.Equal(job.Result.OutputNames, []string{name}) {
			t.Fatalf("restart changed the separate output names: %+v", job.Result)
		}
	}
	if job.State != "succeeded" || job.Result.SizeBytes != info.Size() || job.Verified || job.AppliedStrategy != "precise_reencode" ||
		len(job.WarningDetails) != 1 || job.WarningDetails[0].Code != "experimental_precise_reencode" {
		t.Fatalf("restart changed the published export result: %+v", job)
	}
	output := p.request(t, http.MethodGet, "/media/v2/jobs/"+jobID+"/outputs/0")
	data, err := io.ReadAll(output.Body)
	output.Body.Close()
	if output.StatusCode != http.StatusOK || err != nil || int64(len(data)) != info.Size() {
		t.Fatalf("recovered output status=%d bytes=%d err=%v", output.StatusCode, len(data), err)
	}
	probeBytes(t, data, ".mkv")
	assertFFmpegInvocations(t, record, 1)
	suiteSummary.Add("restart_published_export job_id=%s result_metadata_preserved ffmpeg_runs=1", jobID)
}

func TestProductionGracefulShutdownPersistsPublishedExport(t *testing.T) {
	root := t.TempDir()
	env, record := recordingFFmpeg(t, root)
	p := startProcessWithEnv(t, root, env)
	jobID, ffmpegPID, connection := submitPausedExport(t, p, root, "p_shutdown_published_export", "merge")
	artifact := resumeAndWaitPublished(t, p, ffmpegPID, root, jobID, record)
	_ = waitForJobState(t, p, jobID, "running")
	blockedAt := time.Now()
	if err := syscall.Kill(p.cmd.Process.Pid, syscall.SIGTERM); err != nil {
		t.Fatalf("send graceful shutdown signal: %v", err)
	}
	waitForHTTPListenerClosed(t, p)
	if time.Since(blockedAt) >= 4*time.Second {
		t.Fatal("shutdown observation left insufficient time before terminal-finalization deadline")
	}
	releaseSQLiteWriteLock(t, connection)
	p.stop()
	if p.cmd.ProcessState == nil || !p.cmd.ProcessState.Success() {
		t.Fatalf("graceful shutdown process did not exit successfully: state=%v", p.cmd.ProcessState)
	}
	var persistedState string
	var persistedResultJSON, persistedErrorCode sql.NullString
	if err := connection.QueryRowContext(t.Context(), `SELECT state, result_json, error_code FROM jobs WHERE id = ?`, jobID).Scan(&persistedState, &persistedResultJSON, &persistedErrorCode); err != nil {
		t.Fatalf("read job state after graceful shutdown: %v", err)
	}
	if persistedState != "succeeded" || !persistedResultJSON.Valid || persistedResultJSON.String == "" || persistedErrorCode.Valid && persistedErrorCode.String != "" {
		t.Fatalf("job was not durably successful before restart: state=%q result_json_valid=%v error_code=%q", persistedState, persistedResultJSON.Valid, persistedErrorCode.String)
	}
	var persistedResult struct {
		OutputName  string   `json:"outputName"`
		OutputNames []string `json:"outputNames"`
		SizeBytes   int64    `json:"sizeBytes"`
	}
	if err := json.Unmarshal([]byte(persistedResultJSON.String), &persistedResult); err != nil || persistedResult.SizeBytes <= 0 || persistedResult.OutputName == "" && len(persistedResult.OutputNames) == 0 {
		t.Fatalf("job has no valid persisted export result before restart: size=%d output_name=%q output_names=%d err=%v", persistedResult.SizeBytes, persistedResult.OutputName, len(persistedResult.OutputNames), err)
	}
	if info, err := os.Stat(artifact.output); err != nil || !info.Mode().IsRegular() || info.Size() <= 0 {
		t.Fatalf("graceful shutdown did not retain physical output before restart: info=%v err=%v", info, err)
	}
	if info, err := os.Stat(artifact.manifest); err != nil || !info.Mode().IsRegular() || info.Size() <= 0 {
		t.Fatalf("graceful shutdown did not retain manifest before restart: info=%v err=%v", info, err)
	}
	p = startProcessWithEnv(t, root, env)
	job := waitForJobState(t, p, jobID, "succeeded")
	if job.Result == nil {
		t.Fatal("gracefully finalized job has no persisted result")
	}
	output := p.request(t, http.MethodGet, "/media/v2/jobs/"+jobID+"/outputs/0")
	data, err := io.ReadAll(output.Body)
	output.Body.Close()
	if output.StatusCode != http.StatusOK || err != nil || len(data) == 0 {
		t.Fatalf("post-shutdown output status=%d bytes=%d err=%v", output.StatusCode, len(data), err)
	}
	probeBytes(t, data, ".mkv")
	if _, err := os.Stat(artifact.output); err != nil {
		t.Fatalf("graceful shutdown did not retain physical artifact: %v", err)
	}
	assertFFmpegInvocations(t, record, 1)
	suiteSummary.Add("graceful_shutdown job_id=%s persisted_success retained_downloadable ffmpeg_runs=1", jobID)
}
