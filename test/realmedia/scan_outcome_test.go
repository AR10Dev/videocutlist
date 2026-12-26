//go:build realmedia

package realmedia

import (
	"encoding/json/v2"
	"net/http"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestProductionMixedRootScanFailurePersistsPartialResult(t *testing.T) {
	root := t.TempDir()
	brokenRoot := filepath.Join(root, "broken")
	if err := os.Mkdir(brokenRoot, 0o755); err != nil {
		t.Fatal(err)
	}
	roots, err := json.Marshal(map[string]string{
		"fixture": filepath.Join(root, "media"),
		"broken":  brokenRoot,
	})
	if err != nil {
		t.Fatal(err)
	}
	p := startProcessWithEnv(t, root, map[string]string{"VIDEOCUTLIST_MEDIA_ROOTS_JSON": string(roots)})
	if err := os.WriteFile(filepath.Join(brokenRoot, "corrupt.mp4"), []byte("not a media file"), 0o600); err != nil {
		t.Fatal(err)
	}

	accepted := p.requestCommand(t, http.MethodPost, "/api/v2/media/refresh", nil)
	var refresh struct {
		ID string `json:"id"`
	}
	if accepted.StatusCode != http.StatusAccepted || json.UnmarshalRead(accepted.Body, &refresh) != nil || refresh.ID == "" {
		accepted.Body.Close()
		t.Fatalf("refresh status=%d job=%+v", accepted.StatusCode, refresh)
	}
	accepted.Body.Close()

	type rootResult struct {
		State     string `json:"state"`
		ErrorCode string `json:"errorCode"`
	}
	var importJob struct {
		State       string                `json:"state"`
		ErrorCode   string                `json:"errorCode"`
		RootResults map[string]rootResult `json:"rootResults"`
	}
	waitFor(t, 15*time.Second, func() bool {
		response := p.request(t, http.MethodGet, "/api/v2/media/import/"+refresh.ID)
		defer response.Body.Close()
		var current struct {
			State string `json:"state"`
		}
		if err := json.UnmarshalRead(response.Body, &current); err != nil {
			t.Fatalf("import status: %v", err)
		}
		if current.State == "failed" {
			getJSON(t, p, "/api/v2/media/import/"+refresh.ID, &importJob)
			return true
		}
		if current.State == "succeeded" || current.State == "cancelled" {
			t.Fatalf("mixed-root refresh ended unexpectedly: %s", current.State)
		}
		return false
	})
	if importJob.State != "failed" || importJob.ErrorCode != "scan_failed" {
		t.Fatalf("import job state=%q errorCode=%q", importJob.State, importJob.ErrorCode)
	}
	if got := importJob.RootResults["fixture"]; got.State != "ready_with_media" {
		t.Fatalf("fixture root result=%+v", got)
	}
	if got := importJob.RootResults["broken"]; got.State != "failed" || got.ErrorCode != "scan_failed" {
		t.Fatalf("broken root result=%+v", got)
	}

	var durableJob struct {
		State       string                `json:"state"`
		ErrorCode   *string               `json:"errorCode"`
		RootResults map[string]rootResult `json:"rootResults"`
	}
	getJSON(t, p, "/api/v2/jobs/"+refresh.ID, &durableJob)
	if durableJob.State != "failed" || durableJob.ErrorCode == nil || *durableJob.ErrorCode != "scan_failed" || durableJob.RootResults["fixture"].State != "ready_with_media" || durableJob.RootResults["broken"].State != "failed" || durableJob.RootResults["broken"].ErrorCode != "scan_failed" {
		t.Fatalf("durable job state=%q errorCode=%v roots=%+v", durableJob.State, durableJob.ErrorCode, durableJob.RootResults)
	}
	var media struct {
		Items []struct {
			ID string `json:"id"`
		} `json:"items"`
	}
	getJSON(t, p, "/api/v2/media", &media)
	if len(media.Items) == 0 {
		t.Fatal("healthy fixture media was not indexed")
	}
}
