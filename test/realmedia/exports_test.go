//go:build realmedia

package realmedia

import (
	"archive/zip"
	"bufio"
	"bytes"
	"crypto/sha256"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func assertRealStreamSnapshot(t *testing.T, response *http.Response, resourceField, resourceID string) {
	t.Helper()
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK || response.Header.Get("Content-Type") != "text/event-stream" || response.Header.Get("X-Request-ID") == "" {
		body, err := io.ReadAll(response.Body)
		if err != nil {
			t.Fatalf("read error response body: %v", err)
		}
		t.Fatalf("SSE response status=%d content-type=%q request-id=%q body=%s", response.StatusCode, response.Header.Get("Content-Type"), response.Header.Get("X-Request-ID"), body)
	}
	reader := bufio.NewReader(response.Body)
	var event, data string
	for {
		line, err := reader.ReadString('\n')
		if err != nil {
			t.Fatalf("read initial SSE frame: %v", err)
		}
		line = strings.TrimSuffix(strings.TrimSuffix(line, "\n"), "\r")
		if line == "" {
			break
		}
		if value, ok := strings.CutPrefix(line, "event: "); ok {
			event = value
		}
		if value, ok := strings.CutPrefix(line, "data: "); ok {
			data = value
		}
	}
	var snapshot map[string]jsontext.Value
	if event != "snapshot" || json.Unmarshal([]byte(data), &snapshot) != nil {
		t.Fatalf("invalid initial SSE snapshot event=%q data=%q", event, data)
	}
	var actual string
	if err := json.Unmarshal(snapshot[resourceField], &actual); err != nil || actual != resourceID {
		t.Fatalf("SSE snapshot %s=%q, want %q (decode error %v)", resourceField, actual, resourceID, err)
	}
}

func assertNoTemporaryArtifacts(t *testing.T, root string) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if !temporaryArtifactsPresent(root) {
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
	var remaining []string
	for _, dir := range []string{filepath.Join(root, "exports"), filepath.Join(root, "cache")} {
		_ = filepath.Walk(dir, func(path string, info os.FileInfo, err error) error {
			if err == nil && info != nil && isTemporaryArtifact(info) {
				remaining = append(remaining, strings.TrimPrefix(path, root))
			}
			return nil
		})
	}
	t.Fatalf("temporary export/cache artifacts remain: %v", remaining)
}

func temporaryArtifactsPresent(root string) bool {
	present := false
	for _, dir := range []string{filepath.Join(root, "exports"), filepath.Join(root, "cache")} {
		_ = filepath.Walk(dir, func(path string, info os.FileInfo, err error) error {
			if err == nil && info != nil && isTemporaryArtifact(info) {
				present = true
			}
			return nil
		})
	}
	return present
}

func isTemporaryArtifact(info os.FileInfo) bool {
	if info.IsDir() {
		return false
	}
	name := info.Name()
	if name == ".videocutlist-batches.lock" {

		return false
	}
	return strings.HasSuffix(name, ".partial") ||
		strings.HasPrefix(name, ".videocutlist-") &&
			!(strings.HasPrefix(name, ".videocutlist-export-") && strings.HasSuffix(name, ".json"))
}

func TestProductionExportsPreserveSource(t *testing.T) {
	root := t.TempDir()
	p := startProcess(t, root)
	var media realMediaPage
	getJSON(t, p, "/api/v2/media", &media)
	if len(media.Items) != 1 {
		t.Fatalf("media items=%d", len(media.Items))
	}
	sourcePath := filepath.Join(root, "media", "sintel-trailer.mp4")
	before, err := os.ReadFile(sourcePath)
	if err != nil {
		t.Fatal(err)
	}
	beforeInfo, err := os.Stat(sourcePath)
	if err != nil {
		t.Fatal(err)
	}
	projectID := "p_real_media_exports"
	itemID := "i_abcdefghijklmnopqrstuvwx"
	project := map[string]any{
		"revision": 0, "schemaVersion": 2, "name": "source preservation",
		"items": []any{map[string]any{
			"id": itemID, "mediaId": media.Items[0].ID,
			"segments": []any{map[string]any{"startMs": 1000, "endMs": 3000}},
			"exportOptions": map[string]any{
				"mode": "merge", "selection": "segments", "cutStrategy": "stream_copy_preferred",
				"container": "mkv", "destinationId": "download", "filenameTemplate": "café-日本語.{ext}",
			},
		}},
	}
	var saved realProject
	p.json(t, http.MethodPut, "/api/v2/projects/"+projectID, project, http.StatusOK, &saved)
	response := p.requestCommand(t, http.MethodPost, "/api/v2/projects/"+projectID+"/exports",
		map[string]any{"itemIds": []string{itemID}, "projectRevision": saved.Revision})
	var submitted struct {
		BatchID string `json:"batchId"`
		Jobs    []struct {
			ID string `json:"id"`
		} `json:"jobs"`
	}
	if response.StatusCode != http.StatusAccepted || json.UnmarshalRead(response.Body, &submitted) != nil || len(submitted.Jobs) != 1 || submitted.BatchID == "" {
		response.Body.Close()
		t.Fatalf("export submission status=%d value=%+v", response.StatusCode, submitted)
	}
	response.Body.Close()
	jobID := submitted.Jobs[0].ID
	assertRealStreamSnapshot(t, p.request(t, http.MethodGet, "/api/v2/jobs/"+jobID+"/events"), "id", jobID)
	assertRealStreamSnapshot(t, p.request(t, http.MethodGet, "/api/v2/batches/"+submitted.BatchID+"/events"), "batchId", submitted.BatchID)
	var job struct {
		State  string `json:"state"`
		Result struct {
			OutputName string `json:"outputName"`
		} `json:"result"`
		WarningDetails []struct {
			Code string `json:"code"`
		} `json:"warningDetails"`
	}
	waitFor(t, 30*time.Second, func() bool {
		getJSON(t, p, "/api/v2/jobs/"+jobID, &job)
		if job.State == "failed" || job.State == "cancelled" {
			t.Fatalf("export ended unexpectedly: %s", job.State)
		}
		return job.State == "succeeded"
	})
	if len(job.WarningDetails) != 1 || job.WarningDetails[0].Code != "stream_copy_cut_may_not_be_frame_exact" {
		t.Fatalf("stream-copy warning missing: %+v", job.WarningDetails)
	}
	if !strings.HasPrefix(job.Result.OutputName, "café-日本語") {
		t.Fatalf("Unicode job output name lost: %q", job.Result.OutputName)
	}
	output := p.request(t, http.MethodGet, "/media/v2/jobs/"+jobID+"/outputs/0")
	data, err := io.ReadAll(output.Body)
	output.Body.Close()
	if output.StatusCode != http.StatusOK || err != nil || len(data) == 0 {
		t.Fatalf("output status=%d bytes=%d err=%v", output.StatusCode, len(data), err)
	}
	if !strings.Contains(output.Header.Get("Content-Disposition"), "café-日本語") {
		t.Fatalf("Unicode export filename lost: %q", output.Header.Get("Content-Disposition"))
	}
	probeBytes(t, data, ".mkv")
	after, err := os.ReadFile(sourcePath)
	if err != nil {
		t.Fatal(err)
	}
	afterInfo, err := os.Stat(sourcePath)
	if err != nil {
		t.Fatal(err)
	}
	if sha256.Sum256(after) != sha256.Sum256(before) || afterInfo.Size() != beforeInfo.Size() || !afterInfo.ModTime().Equal(beforeInfo.ModTime()) {
		t.Fatal("export changed the source file")
	}
	downloadPath := "/media/v2/batches/" + submitted.BatchID + "/download"
	archive := fetchBatchZip(t, p, downloadPath)
	parsed, err := zip.NewReader(bytes.NewReader(archive), int64(len(archive)))
	if err != nil || len(parsed.File) != 1 || parsed.File[0].Name != job.Result.OutputName {
		t.Fatalf("batch ZIP did not preserve the Unicode filename: %v", err)
	}
	archivePath := filepath.Join(root, "exports", "videocutlist-clips-"+submitted.BatchID+".zip")
	archiveInfo, err := os.Stat(archivePath)
	if err != nil {
		t.Fatal(err)
	}
	assertNoTemporaryArtifacts(t, root)
	p.stop()
	p = startProcess(t, root)
	restartedInfo, err := os.Stat(archivePath)
	if err != nil || !os.SameFile(archiveInfo, restartedInfo) {
		t.Fatalf("restart discarded the previously published Unicode ZIP: %v", err)
	}
	if restarted := fetchBatchZip(t, p, downloadPath); !bytes.Equal(archive, restarted) {
		t.Fatal("restarted server did not return the retained batch ZIP")
	}
	suiteSummary.Add("export job_id=%s source_unchanged temp_free unicode_zip_retained", jobID)
}

func fetchBatchZip(t *testing.T, p *process, path string) []byte {
	t.Helper()
	response := p.request(t, http.MethodGet, path)
	defer response.Body.Close()
	archive, err := io.ReadAll(response.Body)
	if response.StatusCode != http.StatusOK || err != nil || len(archive) == 0 {
		t.Fatalf("batch ZIP status=%d bytes=%d err=%v", response.StatusCode, len(archive), err)
	}
	return archive
}

func TestProductionExportOwnershipAcrossRestartAndRestore(t *testing.T) {
	root := t.TempDir()
	p := startProcess(t, root)
	var media realMediaPage
	getJSON(t, p, "/api/v2/media", &media)
	projectID, itemID := "p_export_ownership", "i_abcdefghijklmnopqrstuvwx"
	project := map[string]any{"revision": 0, "schemaVersion": 2, "name": "ownership", "items": []any{map[string]any{
		"id": itemID, "mediaId": media.Items[0].ID, "segments": []any{map[string]any{"startMs": 1000, "endMs": 3000}, map[string]any{"startMs": 4000, "endMs": 6000}},
		"exportOptions": map[string]any{"mode": "separate", "selection": "segments", "cutStrategy": "stream_copy_preferred", "container": "mkv", "destinationId": "download"},
	}}}
	var saved realProject
	p.json(t, http.MethodPut, "/api/v2/projects/"+projectID, project, http.StatusOK, &saved)
	response := p.requestCommand(t, http.MethodPost, "/api/v2/projects/"+projectID+"/exports", map[string]any{"itemIds": []string{itemID}, "projectRevision": saved.Revision})
	var submitted struct {
		BatchID string `json:"batchId"`
		Jobs    []struct {
			ID string `json:"id"`
		} `json:"jobs"`
	}
	decodeErr := json.UnmarshalRead(response.Body, &submitted)
	response.Body.Close()
	if response.StatusCode != http.StatusAccepted || decodeErr != nil || len(submitted.Jobs) != 1 || submitted.BatchID == "" {
		t.Fatalf("submit export: HTTP %d, %v", response.StatusCode, decodeErr)
	}
	jobID := submitted.Jobs[0].ID
	waitForJobState(t, p, jobID, "succeeded")
	var job struct {
		Result struct {
			OutputNames []string `json:"outputNames"`
		} `json:"result"`
	}
	getJSON(t, p, "/api/v2/jobs/"+jobID, &job)
	if len(job.Result.OutputNames) != 2 {
		t.Fatalf("expected two outputs, got %v", job.Result.OutputNames)
	}
	outputURL := "/media/v2/jobs/" + jobID + "/outputs/0"
	batchURL := "/media/v2/batches/" + submitted.BatchID + "/download"
	readDownload := func(p *process) []byte {
		t.Helper()
		resp := p.request(t, http.MethodGet, outputURL)
		defer resp.Body.Close()
		data, err := io.ReadAll(resp.Body)
		if resp.StatusCode != http.StatusOK || len(data) == 0 || err != nil {
			t.Fatalf("export download: HTTP %d bytes=%d, %v", resp.StatusCode, len(data), err)
		}
		return data
	}
	original := readDownload(p)
	archive := fetchBatchZip(t, p, batchURL)
	p.stop()

	exports := filepath.Join(root, "exports")
	manifestName := func(id string) string { return ".videocutlist-export-" + id + ".json" }
	writeManifest := func(dir, id string, manifest map[string]jsontext.Value) {
		t.Helper()
		data, err := json.Marshal(manifest)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, manifestName(id)), data, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	readManifest := func(dir, id string) map[string]jsontext.Value {
		t.Helper()
		var manifest map[string]jsontext.Value
		data, err := os.ReadFile(filepath.Join(dir, manifestName(id)))
		if err != nil {
			t.Fatal(err)
		}
		if err := json.Unmarshal(data, &manifest); err != nil {
			t.Fatal(err)
		}
		return manifest
	}
	past := jsontext.Value(`"2000-01-01T00:00:00Z"`)
	for _, tc := range []struct {
		id, originalID string
		ownerless      bool
	}{
		{"legacy-job", jobID, false}, {"legacy-batch", submitted.BatchID, false}, {"legacy-ownerless", jobID, true},
	} {
		manifest := readManifest(exports, tc.originalID)
		delete(manifest, "installationId")
		if tc.ownerless {
			delete(manifest, "outputOwners")
		}
		manifest["jobId"] = jsontext.Value(`"` + tc.id + `"`)
		manifest["expires"] = past
		writeManifest(exports, tc.id, manifest)
	}
	link := filepath.Join(root, "linked-exports")
	if err := os.Symlink(exports, link); err != nil {
		t.Fatal(err)
	}
	blocked := filepath.Join(root, "not-a-directory")
	if err := os.WriteFile(blocked, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	loop := filepath.Join(root, "loop")
	if err := os.Symlink(loop, loop); err != nil {
		t.Fatal(err)
	}
	destinations, err := json.Marshal([]map[string]string{
		{"id": "loop", "kind": "archive", "label": "Loop", "root": loop},
		{"id": "download", "kind": "download", "label": "Downloads", "root": link, "retention": "24h"},
		{"id": "unavailable", "kind": "archive", "label": "Unavailable", "root": filepath.Join(blocked, "exports")},
	})
	if err != nil {
		t.Fatal(err)
	}
	p = startProcessWithEnv(t, root, map[string]string{"VIDEOCUTLIST_EXPORT_DIR": link, "VIDEOCUTLIST_DESTINATIONS_JSON": string(destinations)})
	if strings.Count(p.log.Snapshot(), "skipped unavailable export destination during recovery") < 2 {
		t.Fatal("unavailable destination was not logged")
	}
	for _, id := range []string{"legacy-job", "legacy-batch", "legacy-ownerless"} {
		readManifest(exports, id)
	}
	if !bytes.Equal(readDownload(p), original) {
		t.Fatal("restart changed download")
	}
	if err := os.Remove(link); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(t.TempDir(), link); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(readDownload(p), original) || !bytes.Equal(fetchBatchZip(t, p, batchURL), archive) {
		t.Fatal("download lost reconciled artifact after the configured symlink changed")
	}
	p.stop()

	command := func(dir, mode string, wantSuccess bool) {
		t.Helper()
		cmd := exec.CommandContext(t.Context(), p.cmd.Path, mode)
		cmd.Env = append(p.cmd.Environ(), "VIDEOCUTLIST_DESTINATIONS_JSON=", "VIDEOCUTLIST_DATABASE_PATH="+filepath.Join(dir, "videocutlist.db"), "VIDEOCUTLIST_EXPORT_DIR="+filepath.Join(dir, "exports"))
		out, err := cmd.CombinedOutput()
		if (err == nil) != wantSuccess {
			t.Fatalf("%s: %v\n%s", mode, err, out)
		}
		if ctxErr := t.Context().Err(); ctxErr != nil {
			t.Fatal(ctxErr)
		}
	}
	missing := t.TempDir()
	command(missing, "export-backup-proof", false)
	if _, err := os.Stat(filepath.Join(missing, "videocutlist.db")); !os.IsNotExist(err) {
		t.Fatalf("offline command created a new DB: %v", err)
	}
	legacy := t.TempDir()
	legacyExports := filepath.Join(legacy, "exports")
	if err := os.CopyFS(legacyExports, os.DirFS(exports)); err != nil {
		t.Fatal(err)
	}
	if err := copyFile(filepath.Join(root, "videocutlist.db"), filepath.Join(legacy, "videocutlist.db")); err != nil {
		t.Fatal(err)
	}
	legacyOwners := readManifest(legacyExports, jobID)["outputOwners"]
	command(legacy, "export-restore-ownership", true)
	p = startProcess(t, legacy)
	if !bytes.Equal(readDownload(p), original) || !bytes.Equal(readManifest(legacyExports, jobID)["outputOwners"], legacyOwners) {
		t.Fatal("proof-less backup lost fallback download or gained cleanup ownership")
	}
	p.stop()
	command(root, "export-backup-proof", true)
	for _, changed := range []bool{true, false} {
		restored := t.TempDir()
		restoredExports := filepath.Join(restored, "exports")
		if err := os.CopyFS(restoredExports, os.DirFS(exports)); err != nil {
			t.Fatal(err)
		}
		if err := copyFile(filepath.Join(root, "videocutlist.db"), filepath.Join(restored, "videocutlist.db")); err != nil {
			t.Fatal(err)
		}
		var storedOwners = readManifest(restoredExports, jobID)["outputOwners"]
		if !bytes.Contains(storedOwners, []byte(`"sha256"`)) {
			t.Fatal("offline backup did not capture a digest")
		}
		path := filepath.Join(restoredExports, job.Result.OutputNames[0])
		if changed {
			bad := bytes.Clone(original)
			bad[len(bad)-1] ^= 1
			if err := os.WriteFile(path, bad, 0o600); err != nil {
				t.Fatal(err)
			}
			command(restored, "export-restore-ownership", false)
			if !bytes.Equal(readManifest(restoredExports, jobID)["outputOwners"], storedOwners) {
				t.Fatal("digest mismatch changed manifest ownership")
			}
			continue
		}
		command(restored, "export-restore-ownership", true)
		if bytes.Equal(readManifest(restoredExports, jobID)["outputOwners"], storedOwners) {
			t.Fatal("verified restore did not rebind copied file identity")
		}
		p = startProcess(t, restored)
		if !bytes.Equal(readDownload(p), original) || !bytes.Equal(fetchBatchZip(t, p, batchURL), archive) {
			t.Fatal("restored downloads differ from backup")
		}
		p.stop()
		// One clip was already removed; expiry must still clean up its owned sibling.
		if err := os.Remove(filepath.Join(restoredExports, job.Result.OutputNames[1])); err != nil {
			t.Fatal(err)
		}
		for _, id := range []string{jobID, submitted.BatchID} {
			manifest := readManifest(restoredExports, id)
			manifest["expires"] = past
			writeManifest(restoredExports, id, manifest)
		}
		startProcess(t, restored)
		for _, expired := range []string{path, filepath.Join(restoredExports, "videocutlist-clips-"+submitted.BatchID+".zip")} {
			if _, err := os.Stat(expired); !os.IsNotExist(err) {
				t.Fatalf("restored owned artifact survived expiry: %v", err)
			}
		}
	}

	// Recreate a crash after publishing only the first of the two outputs.
	conn := beginSQLiteWriteLock(t, root)
	if _, err := conn.ExecContext(t.Context(), "UPDATE jobs SET state='running', result_json=NULL WHERE id=?", jobID); err != nil {
		t.Fatal(err)
	}
	releaseSQLiteWriteLock(t, conn)
	if err := os.Remove(filepath.Join(exports, job.Result.OutputNames[1])); err != nil {
		t.Fatal(err)
	}
	p = startProcess(t, root)
	waitForJobState(t, p, jobID, "failed")
	p.stop()
	for _, name := range []string{job.Result.OutputNames[0], manifestName(jobID)} {
		if _, err := os.Stat(filepath.Join(exports, name)); !os.IsNotExist(err) {
			t.Fatalf("partial export survived recovery: %s: %v", name, err)
		}
	}
	command(root, "export-backup-proof", true)
}
