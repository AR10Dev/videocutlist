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

func submitExport(t *testing.T, p *process, projectID, itemID string, project map[string]any) (batchID, jobID string) {
	t.Helper()
	batchID, jobs := submitExportBatch(t, p, projectID, project, itemID)
	return batchID, jobs[0].ID
}

func submitExportBatch(t *testing.T, p *process, projectID string, project map[string]any, itemIDs ...string) (string, []realJob) {
	t.Helper()
	var saved realProject
	p.json(t, http.MethodPut, "/api/v2/projects/"+projectID, project, http.StatusOK, &saved)
	response := p.requestCommand(t, http.MethodPost, "/api/v2/projects/"+projectID+"/exports", map[string]any{"itemIds": itemIDs, "projectRevision": saved.Revision})
	var submitted struct {
		BatchID string    `json:"batchId"`
		Jobs    []realJob `json:"jobs"`
	}
	decodeErr := json.UnmarshalRead(response.Body, &submitted)
	if err := response.Body.Close(); err != nil {
		t.Fatal(err)
	}
	if response.StatusCode != http.StatusAccepted || decodeErr != nil || len(submitted.Jobs) != len(itemIDs) || submitted.BatchID == "" {
		t.Fatalf("submit export: HTTP %d, %v", response.StatusCode, decodeErr)
	}
	return submitted.BatchID, submitted.Jobs
}

func TestProductionLibraryExportLocations(t *testing.T) {
	root := t.TempDir()
	library := filepath.Join(root, "media")
	clips := filepath.Join(library, "Trips", "Exports")
	if err := os.MkdirAll(clips, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := copyFile(filepath.Join(repositoryRoot(t), fixturePath), filepath.Join(library, "Trips", "holiday.mp4")); err != nil {
		t.Fatal(err)
	}
	destinations, err := json.Marshal([]map[string]any{
		{"id": "beside", "kind": "source_adjacent", "mediaRoot": library, "sameFolder": true},
		{"id": "clips", "kind": "source_adjacent", "mediaRoot": library, "subfolder": "Exports"},
	})
	if err != nil {
		t.Fatal(err)
	}
	env := map[string]string{"VIDEOCUTLIST_DESTINATIONS_JSON": string(destinations)}
	p := startProcessWithEnv(t, root, env)
	var page realMediaPage
	getJSON(t, p, "/api/v2/media", &page)
	var items []any
	for _, media := range page.Items {
		id, destination := "i_aaaaaaaaaaaaaaaaaaaaaaaa", "beside"
		if media.Name == "holiday.mp4" {
			id, destination = "i_bbbbbbbbbbbbbbbbbbbbbbbb", "clips"
		}
		items = append(items, map[string]any{
			"id": id, "mediaId": media.ID,
			"segments":      []map[string]int{{"startMs": 1000, "endMs": 3000}, {"startMs": 4000, "endMs": 6000}},
			"exportOptions": map[string]any{"mode": "separate", "selection": "segments", "cutStrategy": "stream_copy_preferred", "container": "mkv", "destinationId": destination},
		})
	}
	p.stop()
	snapshot := filepath.Join(root, "before-export.db")
	db := filepath.Join(root, "videocutlist.db")
	if err := copyFile(db, snapshot); err != nil {
		t.Fatal(err)
	}
	p = startProcessWithEnv(t, root, env)
	_, jobs := submitExportBatch(t, p, "p_library_export_locations", map[string]any{
		"revision": 0, "schemaVersion": 2, "name": "locations", "items": items,
	}, "i_aaaaaaaaaaaaaaaaaaaaaaaa", "i_bbbbbbbbbbbbbbbbbbbbbbbb")
	for _, job := range jobs {
		waitForJobState(t, p, job.ID, "succeeded")
	}
	outputs := func(dir string) []string {
		t.Helper()
		files, err := filepath.Glob(filepath.Join(dir, "*.mkv"))
		if err != nil || len(files) != 2 {
			t.Fatalf("expected two clips in %s: %v, %v", dir, files, err)
		}
		return files
	}
	rootClips := outputs(library)
	files := outputs(clips)
	rescan := func(want int) {
		t.Helper()
		refresh := p.requestCommand(t, http.MethodPost, "/api/v2/media/refresh", nil)
		defer refresh.Body.Close()
		var job realJob
		if refresh.StatusCode != http.StatusAccepted || json.UnmarshalRead(refresh.Body, &job) != nil || job.ID == "" {
			t.Fatalf("refresh: HTTP %d", refresh.StatusCode)
		}
		waitForJobState(t, p, job.ID, "succeeded")
		var scanned realMediaPage
		getJSON(t, p, "/api/v2/media", &scanned)
		if len(scanned.Items) != want {
			t.Fatalf("wanted %d originals, got %+v", want, scanned.Items)
		}
	}
	rescan(2)
	p.stop()
	// Damage to one saved clip must not remove its siblings or break a library refresh.
	if err := os.Truncate(rootClips[0], 0); err != nil {
		t.Fatal(err)
	}
	// Replace just one output; neither the directory nor the remaining clip is an original.
	replacement := filepath.Join(clips, "replacement.mkv")
	if err := copyFile(files[0], replacement); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(replacement, files[0]); err != nil {
		t.Fatal(err)
	}
	p = startProcessWithEnv(t, root, env)
	rescan(3)
	outputs(library)
	outputs(clips)
	p.stop()

	// A database restored from before the batch has no corresponding jobs.
	if err := os.Rename(snapshot, db); err != nil {
		t.Fatal(err)
	}
	p = startProcessWithEnv(t, root, env)
	outputs(library)
	outputs(clips)
	rescan(3)
}

func TestProductionPreciseMergePreservesOrderAndTracks(t *testing.T) {
	root := t.TempDir()
	mediaDir := filepath.Join(root, "media")
	if err := os.Mkdir(mediaDir, 0o755); err != nil {
		t.Fatal(err)
	}
	source := filepath.Join(mediaDir, "dual.mp4")
	cmd := exec.CommandContext(t.Context(), "ffmpeg", "-v", "error", "-i", filepath.Join(repositoryRoot(t), fixturePath),
		"-map", "0:v", "-map", "0:a", "-map", "0:a", "-c", "copy", "-metadata:s:a:0", "language=eng", "-metadata:s:a:1", "language=spa", source)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("prepare dual audio: %v: %s", err, out)
	}
	p := startProcess(t, root)
	var media realMediaPage
	getJSON(t, p, "/api/v2/media", &media)
	var mediaID string
	for _, item := range media.Items {
		if item.Name == "dual.mp4" {
			mediaID = item.ID
		}
	}
	// Start on video frames but between audio packets.
	starts := []int{24125, 8125, 37125}
	var cuts []map[string]int
	for _, start := range starts {
		cuts = append(cuts, map[string]int{"startMs": start, "endMs": start + 1000})
	}
	itemID := "i_abcdefghijklmnopqrstuvwx"
	_, jobID := submitExport(t, p, "p_dual_audio_merge", itemID, map[string]any{
		"revision": 0, "schemaVersion": 2, "name": "reordered",
		"items": []any{map[string]any{
			"id": itemID, "mediaId": mediaID, "segments": cuts,
			"exportOptions": map[string]any{"mode": "merge", "selection": "segments", "cutStrategy": "precise_reencode", "container": "mkv", "destinationId": "download"},
		}},
	})
	var job struct {
		State  string `json:"state"`
		Result struct {
			OutputName string `json:"outputName"`
		} `json:"result"`
	}
	waitFor(t, 30*time.Second, func() bool {
		getJSON(t, p, "/api/v2/jobs/"+jobID, &job)
		if job.State == "failed" || job.State == "cancelled" {
			t.Fatalf("dual audio merge ended unexpectedly: %s", job.State)
		}
		return job.State == "succeeded"
	})
	output := filepath.Join(root, "exports", job.Result.OutputName)
	assertMergedContent(t, source, output, starts)
}

func assertMergedContent(t *testing.T, source, output string, starts []int) {
	t.Helper()
	// Sample one luminance byte per displayed frame, including any padding between cuts.
	frames := func(path string) []byte {
		t.Helper()
		cmd := exec.CommandContext(t.Context(), "ffmpeg", "-v", "error", "-i", path, "-vf", "fps=24,scale=1:1,format=gray", "-f", "rawvideo", "-")
		data, err := cmd.Output()
		if err != nil {
			t.Fatalf("decode frames: %v", err)
		}
		return data
	}
	got, original := frames(output), frames(source)
	if len(got) != len(starts)*24 {
		t.Fatalf("merged duration: got %d frames at 24 fps, want %d", len(got), len(starts)*24)
	}
	for i, value := range got {
		want := original[starts[i/24]*24/1000+i%24]
		if delta := int(value) - int(want); delta < -5 || delta > 5 {
			t.Fatalf("merged frame %d: luminance %d, want ~%d", i, value, want)
		}
	}
	for _, language := range []string{"eng", "spa"} {
		pcm, err := exec.CommandContext(t.Context(), "ffmpeg", "-v", "error", "-i", output, "-map", "0:a:m:language:"+language, "-ac", "1", "-ar", "8000", "-f", "s16le", "-").Output()
		// Allow up to one frame of AAC padding at each end.
		if want := len(starts) * 8000 * 2; err != nil || len(pcm) < want-1000 || len(pcm) > want+1000 {
			t.Fatalf("unexpected duration for %s audio, got %d bytes: %v", language, len(pcm), err)
		}
	}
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
	batchID, jobID := submitExport(t, p, projectID, itemID, project)
	assertRealStreamSnapshot(t, p.request(t, http.MethodGet, "/api/v2/jobs/"+jobID+"/events"), "id", jobID)
	assertRealStreamSnapshot(t, p.request(t, http.MethodGet, "/api/v2/batches/"+batchID+"/events"), "batchId", batchID)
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
	downloadPath := "/media/v2/batches/" + batchID + "/download"
	archive := fetchBatchZip(t, p, downloadPath)
	parsed, err := zip.NewReader(bytes.NewReader(archive), int64(len(archive)))
	if err != nil || len(parsed.File) != 1 || parsed.File[0].Name != job.Result.OutputName {
		t.Fatalf("batch ZIP did not preserve the Unicode filename: %v", err)
	}
	archivePath := filepath.Join(root, "exports", "videocutlist-clips-"+batchID+".zip")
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
	batchID, jobID := submitExport(t, p, projectID, itemID, project)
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
	batchURL := "/media/v2/batches/" + batchID + "/download"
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
		{"legacy-job", jobID, false}, {"legacy-batch", batchID, false}, {"legacy-ownerless", jobID, true},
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
		for _, id := range []string{jobID, batchID} {
			manifest := readManifest(restoredExports, id)
			manifest["expires"] = past
			writeManifest(restoredExports, id, manifest)
		}
		startProcess(t, restored)
		for _, expired := range []string{path, filepath.Join(restoredExports, "videocutlist-clips-"+batchID+".zip")} {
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
