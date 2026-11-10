package mcp

import (
	"context"
	"database/sql"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	store "videocutlist/internal/db"
	exporter "videocutlist/internal/export"
	jobqueue "videocutlist/internal/jobs/model"
	librarymedia "videocutlist/internal/library/media"
)

type recoveryFixture struct {
	database     *sql.DB
	databasePath string
	credentials  *CredentialStore
	credential   Credential
	other        Credential
	secrets      map[string]string
	storage      *store.MCPStorage
	jobs         *store.JobStorage
	media        *recoveryMediaCatalog
	proposals    *ProposalService
	now          time.Time
}

type recoveryMediaCatalog struct {
	librarymedia.MediaCatalog
	items map[string]librarymedia.Media
}

func (m *recoveryMediaCatalog) Get(_ context.Context, id string) (librarymedia.Media, error) {
	media, ok := m.items[id]
	if !ok {
		return librarymedia.Media{}, store.ErrMediaNotFound
	}
	return media, nil
}

func newRecoveryFixture(t *testing.T) recoveryFixture {
	t.Helper()
	databasePath := filepath.Join(t.TempDir(), "recovery.db")
	db, err := store.OpenDatabase(t.Context(), databasePath)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	storage, err := store.NewMCPStorage(db)
	if err != nil {
		t.Fatal(err)
	}
	jobs, err := store.NewJobStorage(db)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 10, 22, 12, 0, 0, 0, time.UTC)
	credentials, err := NewCredentialStoreWithClock(storage, func() time.Time { return now })
	if err != nil {
		t.Fatal(err)
	}
	secrets := make(map[string]string)
	createCredential := func(name, mediaID string) Credential {
		t.Helper()
		created, err := credentials.Create(t.Context(), CredentialInput{
			Name: name, Permissions: []Permission{PermissionMediaRead, PermissionJobsRead, PermissionExportsRun},
			MediaScope: MediaScope{Kind: MediaScopeMedia, MediaIDs: []string{mediaID}}, ProjectScope: ProjectScope{Kind: ProjectScopeAll},
			ExpiresAt: new(now.Add(time.Hour)),
		})
		if err != nil {
			t.Fatal(err)
		}
		secrets[created.ID] = created.Secret
		credential, err := credentials.Authenticate(t.Context(), created.Secret)
		if err != nil {
			t.Fatal(err)
		}
		return credential
	}
	credential := createCredential("Recovery owner", "m_000000000001")
	other := createCredential("Other owner", "m_000000000002")
	media := &recoveryMediaCatalog{items: map[string]librarymedia.Media{
		"m_000000000001": {ID: "m_000000000001", RootID: "r_000000000001"},
		"m_000000000002": {ID: "m_000000000002", RootID: "r_000000000002"},
	}}
	return recoveryFixture{
		database: db, databasePath: databasePath, credentials: credentials, credential: credential, other: other, secrets: secrets,
		storage: storage, jobs: jobs, media: media,
		proposals: &ProposalService{repository: storage, Credentials: credentials, Media: media, now: func() time.Time { return now }}, now: now,
	}
}

func (f recoveryFixture) addProposal(t *testing.T, id, credentialID, mediaID, rootID string, expires time.Time) {
	t.Helper()
	payload, err := json.Marshal(proposalPayload{Snapshots: []exporter.ExportSnapshot{{Source: exporter.SourceSnapshot{MediaID: mediaID, RootID: rootID}}}})
	if err != nil {
		t.Fatal(err)
	}
	if err := f.storage.InsertProposal(t.Context(), store.MCPProposalRecord{
		ID: id, CredentialID: credentialID, PayloadJSON: string(payload), FindingsJSON: "[]",
		Accuracy: "frame_exact", DestinationID: "download", ExpiresAt: formatTime(expires), CreatedAt: formatTime(f.now),
	}); err != nil {
		t.Fatal(err)
	}
}

func (f recoveryFixture) addJob(t *testing.T, id string, credential Credential, kind jobqueue.JobKind, proposalID string) jobqueue.Job {
	t.Helper()
	job, err := f.jobs.CreateJob(t.Context(), jobqueue.Job{
		ID: id, BatchID: "b_000000000001", Kind: kind, ProjectID: "p_000000000001", ProjectItemID: "i_" + strings.TrimPrefix(id, "j_"),
		ProposalID: proposalID, CredentialID: credential.ID, RequestJSON: `{"secret":"/private/request-payload"}`,
	})
	if err != nil {
		t.Fatal(err)
	}
	return job
}

func recoveryCallContext(credential Credential) Context {
	return Context{Request: httptest.NewRequest("POST", "/mcp", nil), Credential: credential}
}

func recoveryTool(t *testing.T, tools []Tool, name string) Tool {
	t.Helper()
	for _, tool := range tools {
		if tool.Name == name {
			return tool
		}
	}
	t.Fatalf("tool %q not registered", name)
	return Tool{}
}

func TestRecoveryProposalListTransportAuthorization(t *testing.T) {
	fixture := newRecoveryFixture(t)
	transport, err := NewTransport(TransportConfig{
		Enabled: true, Credentials: fixture.credentials, Tools: RecoveryTools(fixture.proposals, fixture.storage),
	})
	if err != nil {
		t.Fatal(err)
	}
	request := httptest.NewRequest("POST", "/mcp", nil).WithContext(t.Context())
	arguments := jsontext.Value(`{"name":"list_export_proposals","arguments":{}}`)
	list := func(wantCount int) {
		t.Helper()
		result, rpcErr := transport.callTool(request, arguments, fixture.credential)
		if rpcErr != nil || result.IsError {
			t.Fatalf("listing failed: result=%#v error=%v", result, rpcErr)
		}
		items, ok := result.StructuredContent["items"].([]map[string]any)
		if !ok || len(items) != wantCount {
			t.Fatalf("items = %#v, want %d proposals", result.StructuredContent["items"], wantCount)
		}
		for _, item := range items {
			if item["id"] != "ep_000000000001" {
				t.Fatalf("unexpected proposal: %#v", item)
			}
		}
	}
	list(0)
	fixture.addProposal(t, "ep_000000000001", fixture.credential.ID, "m_000000000001", "r_000000000001", fixture.now.Add(time.Hour))
	fixture.addProposal(t, "ep_000000000002", fixture.other.ID, "m_000000000002", "r_000000000002", fixture.now.Add(time.Hour))
	list(1)

	withoutPermission := fixture.credential
	withoutPermission.Permissions = []Permission{PermissionMediaRead}
	if _, rpcErr := transport.callTool(request, arguments, withoutPermission); rpcErr == nil || rpcErr.Code != -32602 {
		t.Fatalf("missing permission error = %v, want unauthorized tool", rpcErr)
	}
	fixture.addProposal(t, "ep_000000000003", fixture.credential.ID, "m_000000000002", "r_000000000002", fixture.now.Add(time.Hour))
	result, rpcErr := transport.callTool(request, arguments, fixture.credential)
	failure, _ := result.StructuredContent["error"].(map[string]any)
	if rpcErr != nil || !result.IsError || failure["code"] != "access_denied" {
		t.Fatalf("scope loss result=%#v error=%v, want access denied", result, rpcErr)
	}
	for _, permission := range []Permission{PermissionExportsPrepare, PermissionExportsRun, PermissionExportsDownload} {
		credential := fixture.credential
		credential.Permissions = []Permission{permission}
		if credential.Allows(permission, Resource{}) {
			t.Fatalf("%s allowed an empty export resource", permission)
		}
	}
}

func TestRecoveryToolsListOwnedJobsWithBoundedSafePages(t *testing.T) {
	fixture := newRecoveryFixture(t)
	proposalID := "ep_000000000001"
	fixture.addProposal(t, proposalID, fixture.credential.ID, "m_000000000001", "r_000000000001", fixture.now.Add(time.Hour))
	fixture.addProposal(t, "ep_000000000002", fixture.other.ID, "m_000000000002", "r_000000000002", fixture.now.Add(time.Hour))

	running := fixture.addJob(t, "j_000000000001", fixture.credential, jobqueue.JobExport, proposalID)
	if _, err := fixture.jobs.TransitionJob(t.Context(), running.ID, jobqueue.JobQueued, jobqueue.JobRunning, sql.NullString{}, sql.NullString{}); err != nil {
		t.Fatal(err)
	}
	completed := fixture.addJob(t, "j_000000000002", fixture.credential, jobqueue.JobDetect, proposalID)
	if _, err := fixture.jobs.TransitionJob(t.Context(), completed.ID, jobqueue.JobQueued, jobqueue.JobRunning, sql.NullString{}, sql.NullString{}); err != nil {
		t.Fatal(err)
	}
	if _, err := fixture.jobs.TransitionJob(t.Context(), completed.ID, jobqueue.JobRunning, jobqueue.JobSucceeded, sql.NullString{String: `{"path":"/private/result-payload"}`, Valid: true}, sql.NullString{}); err != nil {
		t.Fatal(err)
	}
	interrupted := fixture.addJob(t, "j_000000000005", fixture.credential, jobqueue.JobExport, proposalID)
	if _, err := fixture.jobs.TransitionJob(t.Context(), interrupted.ID, jobqueue.JobQueued, jobqueue.JobRunning, sql.NullString{}, sql.NullString{}); err != nil {
		t.Fatal(err)
	}
	if _, err := fixture.jobs.TransitionJob(t.Context(), interrupted.ID, jobqueue.JobRunning, jobqueue.JobFailed, sql.NullString{}, sql.NullString{String: "interrupted_by_restart", Valid: true}); err != nil {
		t.Fatal(err)
	}
	fixture.addJob(t, "j_000000000003", fixture.other, jobqueue.JobExport, "ep_000000000002")
	if _, err := fixture.jobs.CreateJob(t.Context(), jobqueue.Job{
		ID: "j_000000000004", BatchID: "b_000000000001", Kind: jobqueue.JobScan, CredentialID: fixture.credential.ID, RequestJSON: `{}`,
	}); err != nil {
		t.Fatal(err)
	}

	tools := RecoveryTools(fixture.proposals, fixture.storage)
	tool := recoveryTool(t, tools, "list_jobs")
	if tool.Permission != PermissionJobsRead {
		t.Fatalf("permission = %q, want %q", tool.Permission, PermissionJobsRead)
	}
	cursor := ""
	seen := make(map[string]bool)
	states := make(map[jobqueue.JobState]bool)
	for range 3 {
		arguments := recoveryJSON(t, map[string]any{"cursor": cursor, "limit": 1})
		result, err := tool.Call(recoveryCallContext(fixture.credential), arguments)
		if err != nil {
			t.Fatal(err)
		}
		items, ok := result.StructuredContent["items"].([]map[string]any)
		if !ok || len(items) != 1 {
			t.Fatalf("items = %#v, want one item", result.StructuredContent["items"])
		}
		id, _ := items[0]["id"].(string)
		if id == "j_000000000003" || id == "j_000000000004" || seen[id] {
			t.Fatalf("unexpected or repeated job: %q", id)
		}
		seen[id] = true
		state, ok := items[0]["state"].(jobqueue.JobState)
		if !ok {
			t.Fatalf("job state has type %T", items[0]["state"])
		}
		states[state] = true
		if items[0]["type"] != jobqueue.JobExport && items[0]["type"] != jobqueue.JobDetect {
			t.Fatalf("unexpected job type: %#v", items[0]["type"])
		}
		if state == jobqueue.JobFailed && items[0]["errorCode"] != "interrupted_by_restart" {
			t.Fatalf("interrupted state missing safe code: %#v", items[0])
		}
		encoded, err := json.Marshal(result.StructuredContent)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(encoded), "/private/") || strings.Contains(string(encoded), "request-payload") || strings.Contains(string(encoded), "result-payload") || strings.Contains(string(encoded), `"result"`) {
			t.Fatalf("recovery output exposed payload data: %s", encoded)
		}
		cursor, _ = result.StructuredContent["nextCursor"].(string)
		if len(seen) < 3 && cursor == "" || len(seen) == 3 && cursor != "" {
			t.Fatalf("unexpected cursor after %d jobs: %q", len(seen), cursor)
		}
	}
	if len(seen) != 3 {
		t.Fatalf("listed %d jobs, want 3", len(seen))
	}
	requestedLimit := 0
	boundedTool := recoveryTool(t, RecoveryTools(fixture.proposals, recoveryJobListFunc(func(_ context.Context, _ string, _, _ string, limit int) ([]jobqueue.Job, error) {
		requestedLimit = limit
		return nil, nil
	})), "list_jobs")
	if _, err := boundedTool.Call(recoveryCallContext(fixture.credential), jsontext.Value(`{"limit":100}`)); err != nil {
		t.Fatal(err)
	}
	if requestedLimit != recoveryPageLimit+1 {
		t.Fatalf("maximum page requested %d rows, want %d including sentinel", requestedLimit, recoveryPageLimit+1)
	}
	for _, state := range []jobqueue.JobState{jobqueue.JobRunning, jobqueue.JobSucceeded, jobqueue.JobFailed} {
		if !states[state] {
			t.Errorf("missing recovery state %q in %v", state, states)
		}
	}
	for _, input := range []string{`{"limit":0}`, `{"limit":101}`, `{"cursor":"%%%"}`} {
		if _, err := recoveryListArguments(jsontext.Value(input), fixture.credential.ID, "j_"); !errors.Is(err, ErrInvalidInput) {
			t.Errorf("invalid arguments %s error = %v, want invalid input", input, err)
		}
	}
	foreignCursor := encodeRecoveryCursor(fixture.other.ID, formatTime(fixture.now), "j_000000000001")
	if _, err := recoveryListArguments(recoveryJSON(t, map[string]string{"cursor": foreignCursor}), fixture.credential.ID, "j_"); !errors.Is(err, ErrResourceDenied) {
		t.Fatalf("cross-credential cursor error = %v, want resource denied", err)
	}
}

func TestRecoveryToolsListPendingOwnedProposalsAndExpiry(t *testing.T) {
	fixture := newRecoveryFixture(t)
	fixture.addProposal(t, "ep_000000000001", fixture.credential.ID, "m_000000000001", "r_000000000001", fixture.now.Add(time.Hour))
	fixture.addProposal(t, "ep_000000000002", fixture.credential.ID, "m_000000000001", "r_000000000001", fixture.now.Add(2*time.Hour))
	fixture.addProposal(t, "ep_000000000003", fixture.other.ID, "m_000000000002", "r_000000000002", fixture.now.Add(time.Hour))
	fixture.addProposal(t, "ep_000000000004", fixture.credential.ID, "m_000000000001", "r_000000000001", fixture.now.Add(-time.Second))

	tool := recoveryTool(t, RecoveryTools(fixture.proposals, fixture.storage), "list_export_proposals")
	if tool.Permission != PermissionExportsRun {
		t.Fatalf("permission = %q, want %q", tool.Permission, PermissionExportsRun)
	}
	cursor := ""
	seen := make(map[string]bool)
	for range 2 {
		arguments := recoveryJSON(t, map[string]any{"cursor": cursor, "limit": 1})
		result, err := tool.Call(recoveryCallContext(fixture.credential), arguments)
		if err != nil {
			t.Fatal(err)
		}
		items, ok := result.StructuredContent["items"].([]map[string]any)
		if !ok || len(items) != 1 {
			t.Fatalf("items = %#v, want one item", result.StructuredContent["items"])
		}
		proposal := items[0]
		id, _ := proposal["id"].(string)
		if id == "ep_000000000003" || id == "ep_000000000004" || seen[id] {
			t.Fatalf("unexpected or repeated proposal: %q", id)
		}
		if proposal["status"] != "pending" || proposal["expiresAt"] == nil {
			t.Fatalf("pending expiry missing: %#v", proposal)
		}
		if _, exists := proposal["snapshots"]; exists {
			t.Fatalf("proposal payload exposed: %#v", proposal)
		}
		seen[id] = true
		cursor, _ = result.StructuredContent["nextCursor"].(string)
		if len(seen) == 1 && cursor == "" || len(seen) == 2 && cursor != "" {
			t.Fatalf("unexpected cursor after %d proposals: %q", len(seen), cursor)
		}
	}
	if len(seen) != 2 {
		t.Fatalf("listed %d proposals, want 2", len(seen))
	}
}

func TestRecoveryToolsRecheckJobPermission(t *testing.T) {
	fixture := newRecoveryFixture(t)
	created, err := fixture.credentials.Create(t.Context(), CredentialInput{
		Name: "Export only", Permissions: []Permission{PermissionMediaRead, PermissionExportsRun},
		MediaScope:   MediaScope{Kind: MediaScopeMedia, MediaIDs: []string{"m_000000000001"}},
		ProjectScope: ProjectScope{Kind: ProjectScopeAll}, ExpiresAt: new(fixture.now.Add(time.Hour)),
	})
	if err != nil {
		t.Fatal(err)
	}
	credential, err := fixture.credentials.Authenticate(t.Context(), created.Secret)
	if err != nil {
		t.Fatal(err)
	}
	fixture.addProposal(t, "ep_000000000005", credential.ID, "m_000000000001", "r_000000000001", fixture.now.Add(time.Hour))
	job := jobqueue.Job{
		ID: "j_000000000006", BatchID: "b_000000000001", ProjectID: "p_000000000001", ProjectItemID: "i_000000000006",
		ProposalID: "ep_000000000005", CredentialID: credential.ID, Kind: jobqueue.JobExport, State: jobqueue.JobRunning,
		CreatedAt: fixture.now, UpdatedAt: fixture.now,
	}
	tool := recoveryTool(t, RecoveryTools(fixture.proposals, recoveryJobListFunc(func(context.Context, string, string, string, int) ([]jobqueue.Job, error) {
		return []jobqueue.Job{job}, nil
	})), "list_jobs")
	if _, err := tool.Call(recoveryCallContext(credential), jsontext.Value(`{}`)); !errors.Is(err, ErrPermissionDenied) {
		t.Fatalf("missing jobs permission error = %v, want permission denied", err)
	}
}

func TestRecoveryToolsResolveProposalAgainstCurrentMediaScope(t *testing.T) {
	fixture := newRecoveryFixture(t)
	created, err := fixture.credentials.Create(t.Context(), CredentialInput{
		Name: "Root-scoped recovery", Permissions: []Permission{PermissionMediaRead, PermissionJobsRead, PermissionExportsRun},
		MediaScope:   MediaScope{Kind: MediaScopeRoots, RootIDs: []string{"r_000000000001"}},
		ProjectScope: ProjectScope{Kind: ProjectScopeAll}, ExpiresAt: new(fixture.now.Add(time.Hour)),
	})
	if err != nil {
		t.Fatal(err)
	}
	credential, err := fixture.credentials.Authenticate(t.Context(), created.Secret)
	if err != nil {
		t.Fatal(err)
	}
	proposalID := "ep_000000000010"
	fixture.addProposal(t, proposalID, credential.ID, "m_000000000001", "r_000000000001", fixture.now.Add(time.Hour))
	fixture.addJob(t, "j_000000000010", credential, jobqueue.JobExport, proposalID)
	fixture.media.items["m_000000000001"] = librarymedia.Media{ID: "m_000000000001", RootID: "r_000000000009"}

	proposalTool := recoveryTool(t, RecoveryTools(fixture.proposals, fixture.storage), "list_export_proposals")
	if _, err := proposalTool.Call(recoveryCallContext(credential), jsontext.Value(`{}`)); !errors.Is(err, ErrResourceDenied) {
		t.Fatalf("moved proposal media error = %v, want resource denied", err)
	}
	jobTool := recoveryTool(t, RecoveryTools(fixture.proposals, fixture.storage), "list_jobs")
	if _, err := jobTool.Call(recoveryCallContext(credential), jsontext.Value(`{}`)); !errors.Is(err, ErrResourceDenied) {
		t.Fatalf("moved job media error = %v, want resource denied", err)
	}
	delete(fixture.media.items, "m_000000000001")
	if _, err := jobTool.Call(recoveryCallContext(credential), jsontext.Value(`{}`)); !errors.Is(err, ErrResourceDenied) {
		t.Fatalf("missing job media error = %v, want resource denied", err)
	}
}

func TestRecoveryToolsResumePagesAfterDatabaseRestart(t *testing.T) {
	fixture := newRecoveryFixture(t)
	fixture.addProposal(t, "ep_000000000011", fixture.credential.ID, "m_000000000001", "r_000000000001", fixture.now.Add(time.Hour))
	fixture.addProposal(t, "ep_000000000012", fixture.credential.ID, "m_000000000001", "r_000000000001", fixture.now.Add(time.Hour))
	fixture.addJob(t, "j_000000000011", fixture.credential, jobqueue.JobExport, "ep_000000000011")
	fixture.addJob(t, "j_000000000012", fixture.credential, jobqueue.JobExport, "ep_000000000012")

	tools := RecoveryTools(fixture.proposals, fixture.storage)
	jobsTool := recoveryTool(t, tools, "list_jobs")
	proposalsTool := recoveryTool(t, tools, "list_export_proposals")
	jobsFirst, err := jobsTool.Call(recoveryCallContext(fixture.credential), recoveryJSON(t, map[string]any{"limit": 1}))
	if err != nil {
		t.Fatal(err)
	}
	proposalsFirst, err := proposalsTool.Call(recoveryCallContext(fixture.credential), recoveryJSON(t, map[string]any{"limit": 1}))
	if err != nil {
		t.Fatal(err)
	}
	jobsCursor, _ := jobsFirst.StructuredContent["nextCursor"].(string)
	proposalsCursor, _ := proposalsFirst.StructuredContent["nextCursor"].(string)
	if jobsCursor == "" || proposalsCursor == "" {
		t.Fatal("first recovery pages did not return continuation cursors")
	}

	if err := fixture.database.Close(); err != nil {
		t.Fatal(err)
	}
	db, err := store.OpenDatabase(t.Context(), fixture.databasePath)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	storage, err := store.NewMCPStorage(db)
	if err != nil {
		t.Fatal(err)
	}
	credentials, err := NewCredentialStoreWithClock(storage, func() time.Time { return fixture.now })
	if err != nil {
		t.Fatal(err)
	}
	credential, err := credentials.Authenticate(t.Context(), fixture.secrets[fixture.credential.ID])
	if err != nil {
		t.Fatal(err)
	}
	proposals := &ProposalService{repository: storage, Credentials: credentials, Media: fixture.media, now: func() time.Time { return fixture.now }}
	jobsTool = recoveryTool(t, RecoveryTools(proposals, storage), "list_jobs")
	proposalsTool = recoveryTool(t, RecoveryTools(proposals, storage), "list_export_proposals")

	jobsSecond, err := jobsTool.Call(recoveryCallContext(credential), recoveryJSON(t, map[string]any{"cursor": jobsCursor, "limit": 1}))
	if err != nil {
		t.Fatal(err)
	}
	proposalsSecond, err := proposalsTool.Call(recoveryCallContext(credential), recoveryJSON(t, map[string]any{"cursor": proposalsCursor, "limit": 1}))
	if err != nil {
		t.Fatal(err)
	}
	for _, page := range []ToolResult{jobsSecond, proposalsSecond} {
		items, ok := page.StructuredContent["items"].([]map[string]any)
		if !ok || len(items) != 1 {
			t.Fatalf("resumed items = %#v, want one item", page.StructuredContent["items"])
		}
		if _, exists := page.StructuredContent["nextCursor"]; exists {
			t.Fatalf("last resumed page unexpectedly has another cursor: %#v", page.StructuredContent)
		}
	}
}

func TestRecoveryToolsDenyCrossCredentialJobsAndScopeLoss(t *testing.T) {
	fixture := newRecoveryFixture(t)
	fixture.addProposal(t, "ep_000000000001", fixture.credential.ID, "m_000000000002", "r_000000000002", fixture.now.Add(time.Hour))
	job := jobqueue.Job{
		ID: "j_000000000001", BatchID: "b_000000000001", ProjectID: "p_000000000001", ProjectItemID: "i_000000000001",
		ProposalID: "ep_000000000001", CredentialID: fixture.other.ID, Kind: jobqueue.JobExport, State: jobqueue.JobRunning,
		CreatedAt: fixture.now, UpdatedAt: fixture.now,
	}
	tool := recoveryTool(t, RecoveryTools(fixture.proposals, recoveryJobListFunc(func(context.Context, string, string, string, int) ([]jobqueue.Job, error) {
		return []jobqueue.Job{job}, nil
	})), "list_jobs")
	if _, err := tool.Call(recoveryCallContext(fixture.credential), jsontext.Value(`{}`)); !errors.Is(err, ErrResourceDenied) {
		t.Fatalf("cross-credential job error = %v, want resource denied", err)
	}

	job.CredentialID = fixture.credential.ID
	tool = recoveryTool(t, RecoveryTools(fixture.proposals, recoveryJobListFunc(func(context.Context, string, string, string, int) ([]jobqueue.Job, error) {
		return []jobqueue.Job{job}, nil
	})), "list_jobs")
	if _, err := tool.Call(recoveryCallContext(fixture.credential), jsontext.Value(`{}`)); !errors.Is(err, ErrResourceDenied) {
		t.Fatalf("scope-loss job error = %v, want resource denied", err)
	}

	proposalTool := recoveryTool(t, RecoveryTools(fixture.proposals, fixture.storage), "list_export_proposals")
	if _, err := proposalTool.Call(recoveryCallContext(fixture.credential), jsontext.Value(`{}`)); !errors.Is(err, ErrResourceDenied) {
		t.Fatalf("scope-loss proposal error = %v, want resource denied", err)
	}
}

type recoveryJobListFunc func(context.Context, string, string, string, int) ([]jobqueue.Job, error)

func (list recoveryJobListFunc) ListCredentialRecoveryJobs(ctx context.Context, credentialID, createdAt, id string, limit int) ([]jobqueue.Job, error) {
	return list(ctx, credentialID, createdAt, id, limit)
}

func recoveryJSON(t *testing.T, value any) jsontext.Value {
	t.Helper()
	data, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	return data
}
