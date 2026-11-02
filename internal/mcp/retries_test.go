package mcp

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	store "videocutlist/internal/db"
	jobservice "videocutlist/internal/jobs"
	jobmodel "videocutlist/internal/jobs/model"
	librarymedia "videocutlist/internal/library/media"
	"videocutlist/internal/preview"
	"videocutlist/internal/projects"
	projectmodel "videocutlist/internal/projects/model"
)

const retryMediaID = "m_aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
const retryRestrictedMediaID = "m_bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
const retryRootID = "r_retry"
const retryRestrictedRootID = "r_restricted"

var retryNow = time.Date(2026, 10, 22, 12, 0, 0, 0, time.UTC)

type retryCatalog struct{}

func (retryCatalog) List(context.Context, string, int) (librarymedia.MediaPage, error) {
	return librarymedia.MediaPage{}, nil
}
func (retryCatalog) Browse(context.Context, string, string, int) (librarymedia.FolderPage, error) {
	return librarymedia.FolderPage{}, nil
}
func (retryCatalog) Get(_ context.Context, id string) (librarymedia.Media, error) {
	if id != retryMediaID && id != retryRestrictedMediaID {
		return librarymedia.Media{}, errors.New("media not found")
	}
	rootID := retryRootID
	if id == retryRestrictedMediaID {
		rootID = retryRestrictedRootID
	}
	return librarymedia.Media{ID: id, RootID: rootID, Name: "retry source", DurationMS: 60_000, SizeBytes: 1, Container: "mp4", Streams: map[string]any{}, ETag: "etag-retry"}, nil
}
func (retryCatalog) Refresh(context.Context) error { return nil }
func (retryCatalog) Preview(context.Context, preview.PreviewSpec) (preview.TranscodeSpec, error) {
	return preview.TranscodeSpec{}, nil
}

type retryPreview struct{}

func (retryPreview) Start(context.Context, preview.PreviewSpec) (preview.PreviewResult, error) {
	return preview.PreviewResult{}, errors.New("not used")
}

type retryFixture struct {
	t            *testing.T
	path         string
	db           *sql.DB
	storage      *store.MCPStorage
	projectStore *store.ProjectStore
	jobStorage   *store.JobStorage
	jobs         *jobservice.JobsStore
	scheduler    *jobservice.Scheduler
	credentials  *CredentialStore
	credential   Credential
	secret       string
	catalog      retryCatalog
	project      projects.ProjectUseCase
	projectTools []Tool
	detectTools  []Tool
}

func newRetryFixture(t *testing.T) *retryFixture {
	t.Helper()
	f := &retryFixture{t: t, path: filepath.Join(t.TempDir(), "mcp-retries.db"), catalog: retryCatalog{}}
	f.open()
	created, err := f.credentials.Create(t.Context(), CredentialInput{
		Name: "MCP retry", Permissions: []Permission{PermissionMediaRead, PermissionProjectsRead, PermissionProjectsWrite, PermissionDetectionRun},
		MediaScope:   MediaScope{Kind: MediaScopeRoots, RootIDs: []string{retryRootID}},
		ProjectScope: ProjectScope{Kind: ProjectScopeSelected, ProjectIDs: []string{"p_seed"}}, ExpiresAt: new(retryNow.Add(time.Hour)),
	})
	if err != nil {
		t.Fatal(err)
	}
	f.secret = created.Secret
	f.refreshCredential()
	return f
}

func (f *retryFixture) open() {
	f.t.Helper()
	db, err := store.OpenDatabase(f.t.Context(), f.path)
	if err != nil {
		f.t.Fatal(err)
	}
	f.db = db
	f.t.Cleanup(func() { _ = db.Close() })
	f.storage, err = store.NewMCPStorage(db)
	if err != nil {
		f.t.Fatal(err)
	}
	f.projectStore, err = store.NewProjectStore(db)
	if err != nil {
		f.t.Fatal(err)
	}
	f.jobStorage, err = store.NewJobStorage(db)
	if err != nil {
		f.t.Fatal(err)
	}
	f.jobs, err = jobservice.NewJobsStore(f.jobStorage)
	if err != nil {
		f.t.Fatal(err)
	}
	f.scheduler, err = jobservice.NewScheduler(f.jobs, jobservice.SchedulerConfig{QueueCapacity: 16, WorkerLimit: 1}, func(context.Context, jobmodel.Job) error { return nil })
	if err != nil {
		f.t.Fatal(err)
	}
	f.t.Cleanup(func() { _ = f.scheduler.Shutdown(context.Background()) })
	f.credentials, err = NewCredentialStoreWithClock(f.storage, func() time.Time { return retryNow })
	if err != nil {
		f.t.Fatal(err)
	}
	f.project = projects.ProjectUseCase{Repository: projects.StoreRepository{Store: f.projectStore}, Media: f.catalog}
	f.projectTools = ProjectTools(f.project, f.catalog, f.credentials)
	detection := &projects.DetectionUseCase{Catalog: f.catalog, Projects: projects.StoreRepository{Store: f.projectStore}, UnifiedJobs: f.jobs, Scheduler: f.scheduler}
	f.detectTools = PreviewDetectionTools(f.catalog, retryPreview{}, detection, f.project)
}

func (f *retryFixture) refreshCredential() {
	f.t.Helper()
	credential, err := f.credentials.Authenticate(f.t.Context(), f.secret)
	if err != nil {
		f.t.Fatal(err)
	}
	f.credential = credential
}

func (f *retryFixture) restart() {
	f.t.Helper()
	if err := f.scheduler.Shutdown(context.Background()); err != nil {
		f.t.Fatal(err)
	}
	if err := f.db.Close(); err != nil {
		f.t.Fatal(err)
	}
	f.open()
	f.refreshCredential()
}

func (f *retryFixture) createOtherCredential() Credential {
	f.t.Helper()
	created, err := f.credentials.Create(f.t.Context(), CredentialInput{
		Name: "Other MCP retry", Permissions: []Permission{PermissionMediaRead, PermissionProjectsRead, PermissionProjectsWrite},
		MediaScope:   MediaScope{Kind: MediaScopeRoots, RootIDs: []string{retryRootID}},
		ProjectScope: ProjectScope{Kind: ProjectScopeSelected, ProjectIDs: []string{"p_seed"}}, ExpiresAt: new(retryNow.Add(time.Hour)),
	})
	if err != nil {
		f.t.Fatal(err)
	}
	credential, err := f.credentials.Authenticate(f.t.Context(), created.Secret)
	if err != nil {
		f.t.Fatal(err)
	}
	return credential
}

func retryTool(tools []Tool, name string) Tool {
	for _, tool := range tools {
		if tool.Name == name {
			return tool
		}
	}
	return Tool{}
}

func callRetryTool(credential Credential, tool Tool, raw string) (ToolResult, error) {
	if tool.Call == nil || tool.Resource == nil {
		return ToolResult{}, errors.New("tool is not configured")
	}
	ctx := Context{Request: httptest.NewRequest("POST", "/mcp", nil), Credential: credential}
	resource, err := tool.Resource(ctx, json.RawMessage(raw))
	if err != nil {
		return ToolResult{}, err
	}
	if !credential.Allows(tool.Permission, resource) {
		return ToolResult{}, ErrResourceDenied
	}
	return tool.Call(ctx, json.RawMessage(raw))
}

func retryProjectID(t *testing.T, result ToolResult) string {
	t.Helper()
	id, ok := result.StructuredContent["id"].(string)
	if !ok || id == "" {
		t.Fatalf("project result has no id: %#v", result.StructuredContent)
	}
	return id
}

func retryProjectItemID(t *testing.T, result ToolResult) string {
	t.Helper()
	items, ok := result.StructuredContent["items"].([]projectmodel.ProjectItem)
	if !ok || len(items) == 0 {
		t.Fatalf("project result has no items: %#v", result.StructuredContent["items"])
	}
	return items[0].ID
}

func retryJobID(t *testing.T, result ToolResult) string {
	t.Helper()
	id, ok := result.StructuredContent["id"].(string)
	if !ok || id == "" {
		t.Fatalf("detection result has no id: %#v", result.StructuredContent)
	}
	return id
}

func (f *retryFixture) projectCount() int {
	f.t.Helper()
	var count int
	if err := f.db.QueryRowContext(f.t.Context(), `SELECT COUNT(*) FROM projects`).Scan(&count); err != nil {
		f.t.Fatal(err)
	}
	return count
}

func (f *retryFixture) receiptCount() int {
	f.t.Helper()
	var count int
	if err := f.db.QueryRowContext(f.t.Context(), `SELECT COUNT(*) FROM command_admissions WHERE command_scope LIKE 'mcp:%'`).Scan(&count); err != nil {
		f.t.Fatal(err)
	}
	return count
}

func (f *retryFixture) jobCount() int {
	f.t.Helper()
	var count int
	if err := f.db.QueryRowContext(f.t.Context(), `SELECT COUNT(*) FROM jobs`).Scan(&count); err != nil {
		f.t.Fatal(err)
	}
	return count
}

func createProjectArguments(key, name string) string {
	keyField := ""
	if key != "" {
		keyField = `,"commandKey":"` + key + `"`
	}
	return fmt.Sprintf(`{"name":%q,"mediaIds":[%q]%s}`, name, retryMediaID, keyField)
}

func createRetryProject(t *testing.T, f *retryFixture) (string, string) {
	t.Helper()
	result, err := callRetryTool(f.credential, retryTool(f.projectTools, "create_project"), createProjectArguments("create-key", "Retry project"))
	if err != nil {
		t.Fatal(err)
	}
	f.refreshCredential()
	return retryProjectID(t, result), retryProjectItemID(t, result)
}

func TestMCPCreateProjectCommandConcurrentRestartMismatchAndIsolation(t *testing.T) {
	f := newRetryFixture(t)
	tool := retryTool(f.projectTools, "create_project")
	arguments := createProjectArguments("same-key", "Concurrent project")
	const workers = 6
	ids := make(chan string, workers)
	errs := make(chan error, workers)
	var wg sync.WaitGroup
	for range workers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			result, err := callRetryTool(f.credential, tool, arguments)
			if err != nil {
				errs <- err
				return
			}
			ids <- result.StructuredContent["id"].(string)
		}()
	}
	wg.Wait()
	close(ids)
	close(errs)
	for err := range errs {
		t.Fatal(err)
	}
	var projectID string
	for id := range ids {
		if projectID != "" && projectID != id {
			t.Fatalf("concurrent retries created different projects: %q and %q", projectID, id)
		}
		projectID = id
	}
	if projectID == "" || f.projectCount() != 1 || f.receiptCount() != 1 {
		t.Fatalf("project=%q projects=%d receipts=%d", projectID, f.projectCount(), f.receiptCount())
	}

	f.restart()
	result, err := callRetryTool(f.credential, retryTool(f.projectTools, "create_project"), arguments)
	if err != nil || retryProjectID(t, result) != projectID {
		t.Fatalf("restart replay result=%#v err=%v", result, err)
	}
	if f.projectCount() != 1 {
		t.Fatalf("restart replay created another project: %d", f.projectCount())
	}
	_, err = callRetryTool(f.credential, retryTool(f.projectTools, "create_project"), createProjectArguments("same-key", "Different payload"))
	if !errors.Is(err, jobmodel.ErrAdmissionConflict) {
		t.Fatalf("payload mismatch error = %v", err)
	}
	sanitized := toolError(err)
	if sanitized.StructuredContent["error"].(map[string]any)["code"] != "idempotency_conflict" || sanitized.Content[0].Text != "Tool failed." {
		t.Fatalf("conflict error was not sanitized: %#v", sanitized)
	}
	other := f.createOtherCredential()
	otherResult, err := callRetryTool(other, retryTool(f.projectTools, "create_project"), arguments)
	if err != nil {
		t.Fatal(err)
	}
	if otherID := retryProjectID(t, otherResult); otherID == projectID || f.projectCount() != 2 {
		t.Fatalf("credential namespace was shared: other project=%q count=%d", otherID, f.projectCount())
	}
}

func TestMCPCreateProjectCommandReplayReauthorizesCurrentProjectMedia(t *testing.T) {
	f := newRetryFixture(t)
	projectID, _ := createRetryProject(t, f)
	current, err := f.project.Get(t.Context(), projectID)
	if err != nil {
		t.Fatal(err)
	}
	current.Items = append(current.Items, projectmodel.ProjectItem{
		ID: "i_bbbbbbbbbbbbbbbbbbbbbbbb", MediaID: retryRestrictedMediaID, Segments: []projectmodel.Segment{},
	})
	updated, err := f.project.Save(t.Context(), projectID, projects.ProjectInput{Revision: current.Revision, Document: current.Document})
	if err != nil {
		t.Fatal(err)
	}
	if updated.Revision != 2 || len(updated.Items) != 2 {
		t.Fatalf("browser edit result revision=%d items=%d", updated.Revision, len(updated.Items))
	}

	create := retryTool(f.projectTools, "create_project")
	if _, err := callRetryTool(f.credential, create, createProjectArguments("create-key", "Retry project")); !errors.Is(err, ErrResourceDenied) {
		t.Fatalf("replay after browser added restricted media error = %v, want resource denied", err)
	}
	get := retryTool(f.projectTools, "get_project")
	if _, err := callRetryTool(f.credential, get, fmt.Sprintf(`{"id":%q}`, projectID)); !errors.Is(err, ErrResourceDenied) {
		t.Fatalf("ordinary project read after browser added restricted media error = %v, want resource denied", err)
	}
	stored, err := f.project.Get(t.Context(), projectID)
	if err != nil {
		t.Fatal(err)
	}
	if f.projectCount() != 1 || f.receiptCount() != 1 || stored.Revision != 2 || len(stored.Items) != 2 {
		t.Fatalf("denied replay changed state: projects=%d receipts=%d revision=%d items=%d", f.projectCount(), f.receiptCount(), stored.Revision, len(stored.Items))
	}
}

func TestMCPCreateProjectCommandRollbackAndScopeLoss(t *testing.T) {
	f := newRetryFixture(t)
	commandScope := "mcp:" + f.credential.ID + ":create_project"
	trigger := fmt.Sprintf(`CREATE TRIGGER fail_create_receipt BEFORE INSERT ON command_admissions WHEN NEW.command_scope='%s' BEGIN SELECT RAISE(ABORT, 'forced receipt failure'); END`, commandScope)
	if _, err := f.db.ExecContext(t.Context(), trigger); err != nil {
		t.Fatal(err)
	}
	arguments := createProjectArguments("rollback-key", "Atomic project")
	if _, err := callRetryTool(f.credential, retryTool(f.projectTools, "create_project"), arguments); err == nil {
		t.Fatal("expected receipt insertion failure")
	}
	if f.projectCount() != 0 || f.receiptCount() != 0 {
		t.Fatalf("failed command left project or receipt: projects=%d receipts=%d", f.projectCount(), f.receiptCount())
	}
	f.refreshCredential()
	if len(f.credential.ProjectScope.ProjectIDs) != 1 || f.credential.ProjectScope.ProjectIDs[0] != "p_seed" {
		t.Fatalf("failed create left project grant: %#v", f.credential.ProjectScope)
	}
	if _, err := f.db.ExecContext(t.Context(), `DROP TRIGGER fail_create_receipt`); err != nil {
		t.Fatal(err)
	}
	result, err := callRetryTool(f.credential, retryTool(f.projectTools, "create_project"), arguments)
	if err != nil {
		t.Fatal(err)
	}
	projectID := retryProjectID(t, result)
	if f.projectCount() != 1 || f.receiptCount() != 1 {
		t.Fatalf("successful retry left projects=%d receipts=%d", f.projectCount(), f.receiptCount())
	}

	lostScope, err := json.Marshal(ProjectScope{Kind: ProjectScopeSelected, ProjectIDs: []string{"p_seed"}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.db.ExecContext(t.Context(), `UPDATE mcp_credentials SET project_scope_json=? WHERE id=?`, string(lostScope), f.credential.ID); err != nil {
		t.Fatal(err)
	}
	f.refreshCredential()
	if _, err := callRetryTool(f.credential, retryTool(f.projectTools, "create_project"), arguments); !errors.Is(err, ErrResourceDenied) {
		t.Fatalf("replay after grant loss error = %v", err)
	}
	if f.projectCount() != 1 {
		t.Fatalf("scope-loss replay created project %q again", projectID)
	}
}

func TestMCPUpdateCutlistCommandReplayMismatchRollbackAndKeyless(t *testing.T) {
	f := newRetryFixture(t)
	projectID, itemID := createRetryProject(t, f)
	tool := retryTool(f.projectTools, "update_cutlist")
	command := fmt.Sprintf(`{"projectId":%q,"expectedRevision":1,"commandKey":"update-key","operations":[{"type":"add","itemId":%q,"position":0,"segment":{"startMs":0,"endMs":500,"label":"first","included":true}}]}`, projectID, itemID)
	first, err := callRetryTool(f.credential, tool, command)
	if err != nil {
		t.Fatal(err)
	}
	if first.StructuredContent["revision"] != int64(2) {
		t.Fatalf("first update revision = %#v", first.StructuredContent["revision"])
	}
	f.restart()
	tool = retryTool(f.projectTools, "update_cutlist")
	replay, err := callRetryTool(f.credential, tool, command)
	if err != nil || replay.StructuredContent["revision"] != int64(2) {
		t.Fatalf("update replay result=%#v err=%v", replay, err)
	}
	mismatch := strings.Replace(command, `"label":"first"`, `"label":"changed"`, 1)
	if _, err := callRetryTool(f.credential, tool, mismatch); !errors.Is(err, jobmodel.ErrAdmissionConflict) {
		t.Fatalf("update payload mismatch error = %v", err)
	}

	keyless := fmt.Sprintf(`{"projectId":%q,"expectedRevision":2,"operations":[{"type":"add","itemId":%q,"position":1,"segment":{"startMs":500,"endMs":1000,"label":"second","included":true}}]}`, projectID, itemID)
	advanced, err := callRetryTool(f.credential, tool, keyless)
	if err != nil || advanced.StructuredContent["revision"] != int64(3) {
		t.Fatalf("keyless update result=%#v err=%v", advanced, err)
	}
	staleKeyless, err := callRetryTool(f.credential, tool, keyless)
	if err != nil || !staleKeyless.IsError || staleKeyless.StructuredContent["error"] != "stale_revision" {
		t.Fatalf("repeated keyless update result=%#v err=%v", staleKeyless, err)
	}
	staleReplay, err := callRetryTool(f.credential, tool, command)
	if err != nil || staleReplay.StructuredContent["revision"] != int64(3) {
		t.Fatalf("old keyed command replay result=%#v err=%v", staleReplay, err)
	}

	commandScope := "mcp:" + f.credential.ID + ":update_cutlist"
	trigger := fmt.Sprintf(`CREATE TRIGGER fail_update_receipt BEFORE INSERT ON command_admissions WHEN NEW.command_scope='%s' BEGIN SELECT RAISE(ABORT, 'forced receipt failure'); END`, commandScope)
	if _, err := f.db.ExecContext(t.Context(), trigger); err != nil {
		t.Fatal(err)
	}
	rollback := fmt.Sprintf(`{"projectId":%q,"expectedRevision":3,"commandKey":"rollback-update","operations":[{"type":"add","itemId":%q,"position":2,"segment":{"startMs":1000,"endMs":1500,"label":"rollback","included":true}}]}`, projectID, itemID)
	if _, err := callRetryTool(f.credential, tool, rollback); err == nil {
		t.Fatal("expected update receipt insertion failure")
	}
	stored, err := f.project.Get(t.Context(), projectID)
	if err != nil {
		t.Fatal(err)
	}
	if stored.Revision != 3 || len(stored.Items[0].Segments) != 2 || f.receiptCount() != 2 {
		t.Fatalf("failed update was partially committed: revision=%d segments=%d receipts=%d", stored.Revision, len(stored.Items[0].Segments), f.receiptCount())
	}
	if _, err := f.db.ExecContext(t.Context(), `DROP TRIGGER fail_update_receipt`); err != nil {
		t.Fatal(err)
	}

	plainCreate1, err := callRetryTool(f.credential, retryTool(f.projectTools, "create_project"), createProjectArguments("", "Keyless one"))
	if err != nil {
		t.Fatal(err)
	}
	plainCreate2, err := callRetryTool(f.credential, retryTool(f.projectTools, "create_project"), createProjectArguments("", "Keyless two"))
	if err != nil {
		t.Fatal(err)
	}
	if retryProjectID(t, plainCreate1) == retryProjectID(t, plainCreate2) {
		t.Fatal("keyless creates unexpectedly shared a project")
	}
	if f.projectCount() != 3 {
		t.Fatalf("keyless clients project count = %d", f.projectCount())
	}
}

func TestMCPStartDetectionCommandConcurrentRestartOwnershipAndScope(t *testing.T) {
	f := newRetryFixture(t)
	projectID, itemID := createRetryProject(t, f)
	tool := retryTool(f.detectTools, "start_detection")
	arguments := fmt.Sprintf(`{"projectId":%q,"projectItemId":%q,"mediaId":%q,"projectRevision":1,"kind":"scene","commandKey":"detect-key"}`, projectID, itemID, retryMediaID)
	const workers = 6
	ids := make(chan string, workers)
	errs := make(chan error, workers)
	var wg sync.WaitGroup
	for range workers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			result, err := callRetryTool(f.credential, tool, arguments)
			if err != nil {
				errs <- err
				return
			}
			ids <- result.StructuredContent["id"].(string)
		}()
	}
	wg.Wait()
	close(ids)
	close(errs)
	for err := range errs {
		t.Fatal(err)
	}
	var jobID string
	for id := range ids {
		if jobID != "" && jobID != id {
			t.Fatalf("concurrent retries created different jobs: %q and %q", jobID, id)
		}
		jobID = id
	}
	if f.jobCount() != 1 {
		t.Fatalf("concurrent retries created %d jobs", f.jobCount())
	}
	job, err := f.jobs.Get(t.Context(), jobID)
	if err != nil {
		t.Fatal(err)
	}
	if job.CredentialID != f.credential.ID {
		t.Fatalf("MCP detection ownership lost: got %q want %q", job.CredentialID, f.credential.ID)
	}

	// A committed job remains replayable after a later project revision, but only while its item/media remain owned.
	current, err := f.project.Get(t.Context(), projectID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.project.Save(t.Context(), projectID, projects.ProjectInput{Revision: current.Revision, Document: current.Document}); err != nil {
		t.Fatal(err)
	}
	f.restart()
	result, err := callRetryTool(f.credential, retryTool(f.detectTools, "start_detection"), arguments)
	if err != nil || retryJobID(t, result) != jobID || f.jobCount() != 1 {
		t.Fatalf("detection restart replay result=%#v err=%v jobs=%d", result, err, f.jobCount())
	}
	mismatch := strings.Replace(arguments, `"kind":"scene"`, `"kind":"black"`, 1)
	if _, err := callRetryTool(f.credential, retryTool(f.detectTools, "start_detection"), mismatch); !errors.Is(err, jobmodel.ErrAdmissionConflict) {
		t.Fatalf("detection payload mismatch error = %v", err)
	}

	lostScope, err := json.Marshal(ProjectScope{Kind: ProjectScopeSelected, ProjectIDs: []string{"p_seed"}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.db.ExecContext(t.Context(), `UPDATE mcp_credentials SET project_scope_json=? WHERE id=?`, string(lostScope), f.credential.ID); err != nil {
		t.Fatal(err)
	}
	f.refreshCredential()
	if _, err := callRetryTool(f.credential, retryTool(f.detectTools, "start_detection"), arguments); !errors.Is(err, ErrResourceDenied) {
		t.Fatalf("detection replay after scope loss error = %v", err)
	}
	if f.jobCount() != 1 {
		t.Fatalf("scope-loss retry created another job: %d", f.jobCount())
	}
}

func TestMCPDetectionKeylessStillAdmitsOwnerJobs(t *testing.T) {
	f := newRetryFixture(t)
	projectID, itemID := createRetryProject(t, f)
	tool := retryTool(f.detectTools, "start_detection")
	arguments := fmt.Sprintf(`{"projectId":%q,"projectItemId":%q,"mediaId":%q,"projectRevision":1,"kind":"scene"}`, projectID, itemID, retryMediaID)
	first, err := callRetryTool(f.credential, tool, arguments)
	if err != nil {
		t.Fatal(err)
	}
	second, err := callRetryTool(f.credential, tool, arguments)
	if err != nil {
		t.Fatal(err)
	}
	if retryJobID(t, first) == retryJobID(t, second) || f.jobCount() != 2 {
		t.Fatalf("keyless detection did not retain legacy admission: jobs=%d", f.jobCount())
	}
	for _, result := range []ToolResult{first, second} {
		job, err := f.jobs.Get(t.Context(), retryJobID(t, result))
		if err != nil {
			t.Fatal(err)
		}
		if job.CredentialID != f.credential.ID {
			t.Fatalf("keyless detection ownership lost: got %q want %q", job.CredentialID, f.credential.ID)
		}
	}
}
