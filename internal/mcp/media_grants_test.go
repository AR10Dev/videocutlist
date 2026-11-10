package mcp

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	store "videocutlist/internal/db"
	exporter "videocutlist/internal/export"
	jobqueue "videocutlist/internal/jobs/model"
	librarymedia "videocutlist/internal/library/media"
	previewdomain "videocutlist/internal/preview"
	"videocutlist/internal/preview/cache"
	"videocutlist/internal/projects"
	"videocutlist/internal/projects/model"
)

type grantTestMedia struct {
	item    librarymedia.Media
	items   map[string]librarymedia.Media
	missing bool
}

func (m *grantTestMedia) Get(_ context.Context, id string) (librarymedia.Media, error) {
	if m.items != nil {
		item, ok := m.items[id]
		if !ok {
			return librarymedia.Media{}, store.ErrMediaNotFound
		}
		return item, nil
	}
	if m.missing || id != m.item.ID {
		return librarymedia.Media{}, store.ErrMediaNotFound
	}
	return m.item, nil
}

func (*grantTestMedia) List(context.Context, string, int) (librarymedia.MediaPage, error) {
	return librarymedia.MediaPage{}, nil
}

func (*grantTestMedia) Browse(context.Context, string, string, int) (librarymedia.FolderPage, error) {
	return librarymedia.FolderPage{}, nil
}

func (*grantTestMedia) Refresh(context.Context) error { return nil }

func (*grantTestMedia) Preview(context.Context, previewdomain.PreviewSpec) (previewdomain.TranscodeSpec, error) {
	return previewdomain.TranscodeSpec{}, nil
}

type grantTestPreview struct{ data string }

func (p grantTestPreview) Start(context.Context, previewdomain.PreviewSpec) (previewdomain.PreviewResult, error) {
	return previewdomain.PreviewResult{Reader: io.NopCloser(strings.NewReader(p.data)), StartMS: 1000, DurationMS: 2000, OffsetMS: 0}, nil
}

type grantTestPreviewCatalog struct{ spec previewdomain.TranscodeSpec }

func (c grantTestPreviewCatalog) Preview(context.Context, previewdomain.PreviewSpec) (previewdomain.TranscodeSpec, error) {
	return c.spec, nil
}

type grantTestPreviewArtifacts struct {
	path string
	key  string
}

func (a grantTestPreviewArtifacts) Open(context.Context, previewdomain.PreviewSpec) (MediaGrantArtifactFile, string, error) {
	file, err := os.Open(a.path)
	return file, a.key, err
}

type grantTestJobs struct{ job jobqueue.Job }

func (j *grantTestJobs) Get(_ context.Context, id string) (jobqueue.Job, error) {
	if id != j.job.ID {
		return jobqueue.Job{}, jobqueue.ErrJobNotFound
	}
	return j.job, nil
}

func (j *grantTestJobs) Cancel(context.Context, string) (jobqueue.Job, error) {
	return j.job, nil
}

func (j *grantTestJobs) ListCredentialRecoveryJobs(context.Context, string, string, string, int) ([]jobqueue.Job, error) {
	return []jobqueue.Job{j.job}, nil
}

type grantTestDownloads struct {
	path      string
	name      string
	available bool
}

func (d *grantTestDownloads) Download(_ context.Context, _ string, _ int) (io.ReadCloser, string, error) {
	if !d.available {
		return nil, "", exporter.ErrOutputUnavailable
	}
	file, err := os.Open(d.path)
	return file, d.name, err
}

type mediaGrantFixture struct {
	db           *sql.DB
	databasePath string
	storage      *store.MCPStorage
	credentials  *CredentialStore
	credential   Credential
	secret       string
	now          time.Time
}

func newMediaGrantFixture(t *testing.T, permissions []Permission) mediaGrantFixture {
	t.Helper()
	databasePath := filepath.Join(t.TempDir(), "media-grants.db")
	db, err := store.OpenDatabase(t.Context(), databasePath)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	storage, err := store.NewMCPStorage(db)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 11, 2, 12, 0, 0, 0, time.UTC)
	credentials, err := NewCredentialStoreWithClock(storage, func() time.Time { return now })
	if err != nil {
		t.Fatal(err)
	}
	expires := now.Add(time.Hour)
	created, err := credentials.Create(t.Context(), CredentialInput{
		Name: "Media grants", Permissions: permissions,
		MediaScope:   MediaScope{Kind: MediaScopeRoots, RootIDs: []string{"root_1"}},
		ProjectScope: ProjectScope{Kind: ProjectScopeAll}, ExpiresAt: &expires,
	})
	if err != nil {
		t.Fatal(err)
	}
	return mediaGrantFixture{db: db, databasePath: databasePath, storage: storage, credentials: credentials, credential: created.Credential, secret: created.Secret, now: now}
}

func grantTestHandler(t *testing.T, service *MediaGrantService, credentials *CredentialStore, enabled *bool) http.Handler {
	t.Helper()
	handler, err := MediaGrantHandler(TransportConfig{
		Enabled: true, EnabledFunc: func() bool { return *enabled }, Credentials: credentials,
		RequestInfo: func(*http.Request) RequestInfo {
			return RequestInfo{ClientIP: net.IPv4(127, 0, 0, 1), Host: "public.example.test", Proto: "https"}
		},
	}, service)
	if err != nil {
		t.Fatal(err)
	}
	return handler
}

func invokeGrantTool(t *testing.T, tools []Tool, name string, credential Credential, raw string) ToolResult {
	t.Helper()
	for _, tool := range tools {
		if tool.Name == name {
			result, err := tool.Call(Context{Request: httptest.NewRequest(http.MethodPost, "/mcp", nil), Credential: credential}, jsontext.Value(raw))
			if err != nil {
				t.Fatalf("call %s: %v", name, err)
			}
			return result
		}
	}
	t.Fatalf("tool %q not found", name)
	return ToolResult{}
}

func grantURLPath(t *testing.T, result ToolResult) string {
	t.Helper()
	grantURL, ok := result.StructuredContent["url"].(string)
	if !ok {
		t.Fatal("grant tool did not return a link")
	}
	parsed, err := url.Parse(grantURL)
	if err != nil {
		t.Fatal(err)
	}
	return parsed.Path
}

func requestGrant(handler http.Handler, method, path, byteRange string) *httptest.ResponseRecorder {
	request := httptest.NewRequest(method, path, nil)
	if byteRange != "" {
		request.Header.Set("Range", byteRange)
	}
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	return response
}

func writeGrantArtifact(t *testing.T, path, content string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestMediaGrantHandlerPreviewRangesScopeExpiryReplacementAndState(t *testing.T) {
	fixture := newMediaGrantFixture(t, []Permission{PermissionPreviewsCreate})
	content := "bounded mp4 preview"
	path := filepath.Join(t.TempDir(), "preview.mp4")
	writeGrantArtifact(t, path, content)
	media := &grantTestMedia{item: librarymedia.Media{ID: "m_000000000001", RootID: "root_1", DurationMS: 20_000}}
	service, err := NewMediaGrantService(MediaGrantDependencies{
		Repository: fixture.storage, Credentials: fixture.credentials, Media: media,
		Preview: grantTestPreview{data: content}, PreviewArtifacts: grantTestPreviewArtifacts{path: path, key: strings.Repeat("a", 64)},
		PublicBaseURL: "https://public.example.test/prefix",
	})
	if err != nil {
		t.Fatal(err)
	}
	result := invokeGrantTool(t, MediaGrantTools(service), "create_preview_link", fixture.credential,
		`{"mediaId":"m_000000000001","centerMs":1000,"beforeMs":500,"afterMs":1500,"mute":true}`)
	publicPath := grantURLPath(t, result)
	if !strings.HasPrefix(publicPath, "/prefix/mcp/media/mg_") {
		t.Fatalf("public URL prefix not preserved: %q", publicPath)
	}
	pathURL := strings.TrimPrefix(publicPath, "/prefix")
	enabled := true
	handler := grantTestHandler(t, service, fixture.credentials, &enabled)
	response := requestGrant(handler, http.MethodGet, pathURL, "")
	if response.Code != http.StatusOK || response.Body.String() != content || response.Header().Get("Cache-Control") != "private, no-store" || response.Header().Get("Referrer-Policy") != "no-referrer" {
		t.Fatalf("GET response: status=%d body=%q headers=%v", response.Code, response.Body.String(), response.Header())
	}
	rangeResponse := requestGrant(handler, http.MethodGet, pathURL, "bytes=2-7")
	if rangeResponse.Code != http.StatusPartialContent || rangeResponse.Body.String() != content[2:8] || rangeResponse.Header().Get("Content-Range") != "bytes 2-7/"+strconv.Itoa(len(content)) {
		t.Fatalf("range response: status=%d body=%q range=%q", rangeResponse.Code, rangeResponse.Body.String(), rangeResponse.Header().Get("Content-Range"))
	}
	head := requestGrant(handler, http.MethodHead, pathURL, "")
	if head.Code != http.StatusOK || head.Body.Len() != 0 || head.Header().Get("Content-Length") != strconv.Itoa(len(content)) {
		t.Fatalf("HEAD response: status=%d body=%q length=%q", head.Code, head.Body.String(), head.Header().Get("Content-Length"))
	}
	if response := requestGrant(handler, http.MethodPost, pathURL, ""); response.Code != http.StatusMethodNotAllowed || response.Header().Get("Allow") != "GET, HEAD" {
		t.Fatalf("POST response: status=%d allow=%q", response.Code, response.Header().Get("Allow"))
	}
	if response := requestGrant(handler, http.MethodGet, "/mcp/media/%2e%2e/other", ""); response.Code != http.StatusNotFound {
		t.Fatalf("malformed token path status=%d", response.Code)
	}
	media.item.RootID = "root_2"
	if response := requestGrant(handler, http.MethodGet, pathURL, ""); response.Code != http.StatusNotFound {
		t.Fatalf("scope loss status=%d", response.Code)
	}
	media.item.RootID = "root_1"
	oldTime := service.now
	service.now = func() time.Time { return fixture.now.Add(mediaGrantLifetime + time.Second) }
	if response := requestGrant(handler, http.MethodGet, pathURL, ""); response.Code != http.StatusNotFound {
		t.Fatalf("expired grant status=%d", response.Code)
	}
	service.now = oldTime
	originalInfo, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	replacementPath := path + ".replacement"
	writeGrantArtifact(t, replacementPath, strings.Repeat("x", len(content)))
	if err := os.Chtimes(replacementPath, originalInfo.ModTime(), originalInfo.ModTime()); err != nil {
		t.Fatal(err)
	}
	replacementInfo, err := os.Stat(replacementPath)
	if err != nil || replacementInfo.Size() != originalInfo.Size() || !replacementInfo.ModTime().Equal(originalInfo.ModTime()) || os.SameFile(originalInfo, replacementInfo) {
		t.Fatalf("replacement fixture does not preserve size/mtime or replace inode: original=%v replacement=%v error=%v", originalInfo, replacementInfo, err)
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(replacementPath, path); err != nil {
		t.Fatal(err)
	}
	if response := requestGrant(handler, http.MethodGet, pathURL, ""); response.Code != http.StatusNotFound {
		t.Fatalf("same-size/mtime replaced artifact status=%d", response.Code)
	}
	enabled = false
	if response := requestGrant(handler, http.MethodGet, pathURL, ""); response.Code != http.StatusNotFound {
		t.Fatalf("disabled MCP status=%d", response.Code)
	}
}

func TestMediaGrantPreviewCacheAccessPreservesGrantAndAllowsLargeArtifacts(t *testing.T) {
	fixture := newMediaGrantFixture(t, []Permission{PermissionPreviewsCreate})
	content := strings.Repeat("x", 400*1024)
	mediaID := "m_000000000001"
	transcodeSpec := previewdomain.TranscodeSpec{MediaID: mediaID, SizeBytes: 1, MtimeNS: 1, StartMS: 0, DurationMS: 15_000, Width: 1280, Height: 720, FPS: 30}
	key := previewdomain.PreviewKey(transcodeSpec)
	cacheRoot := filepath.Join(t.TempDir(), "preview-cache")
	cacheStore, err := cache.New(cacheRoot, int64(len(content)*2))
	if err != nil {
		t.Fatal(err)
	}
	partial, err := cacheStore.Begin(key)
	if err != nil {
		t.Fatal(err)
	}
	if n, err := partial.Write([]byte(content)); err != nil || n != len(content) {
		t.Fatalf("write cache artifact: bytes=%d error=%v", n, err)
	}
	validator := func(context.Context, *os.File) error { return nil }
	if err := partial.Commit(t.Context(), validator); err != nil {
		t.Fatal(err)
	}
	relativePath, err := cache.RelativePath(key)
	if err != nil {
		t.Fatal(err)
	}
	artifactPath := filepath.Join(cacheRoot, relativePath)
	oldMtime := time.Date(2001, time.January, 1, 0, 0, 0, 0, time.UTC)
	if err := os.Chtimes(artifactPath, oldMtime, oldMtime); err != nil {
		t.Fatal(err)
	}
	lookup, err := NewPreviewMediaGrantLookup(grantTestPreviewCatalog{spec: transcodeSpec}, cacheStore, validator)
	if err != nil {
		t.Fatal(err)
	}
	media := &grantTestMedia{item: librarymedia.Media{ID: mediaID, RootID: "root_1", DurationMS: 20_000}}
	service, err := NewMediaGrantService(MediaGrantDependencies{
		Repository: fixture.storage, Credentials: fixture.credentials, Media: media,
		Preview: grantTestPreview{data: content}, PreviewArtifacts: lookup,
	})
	if err != nil {
		t.Fatal(err)
	}
	result := invokeGrantTool(t, MediaGrantTools(service), "create_preview_link", fixture.credential,
		`{"mediaId":"m_000000000001","centerMs":1000,"beforeMs":500,"afterMs":1500,"mute":true}`)
	urlPath := grantURLPath(t, result)
	enabled := true
	handler := grantTestHandler(t, service, fixture.credentials, &enabled)
	if response := requestGrant(handler, http.MethodGet, urlPath, ""); response.Code != http.StatusOK || response.Body.String() != content {
		t.Fatalf("cache GET: status=%d size=%d", response.Code, response.Body.Len())
	}
	if response := requestGrant(handler, http.MethodHead, urlPath, ""); response.Code != http.StatusOK || response.Body.Len() != 0 || response.Header().Get("Content-Length") != strconv.Itoa(len(content)) {
		t.Fatalf("cache HEAD: status=%d body=%d length=%q", response.Code, response.Body.Len(), response.Header().Get("Content-Length"))
	}
	if response := requestGrant(handler, http.MethodGet, urlPath, "bytes=100-109"); response.Code != http.StatusPartialContent || response.Body.String() != content[100:110] {
		t.Fatalf("cache Range: status=%d body=%q", response.Code, response.Body.String())
	}
}

func TestMediaGrantPreviewRejectsSameInodeContentMutation(t *testing.T) {
	fixture := newMediaGrantFixture(t, []Permission{PermissionPreviewsCreate})
	content := "stable preview bytes"
	path := filepath.Join(t.TempDir(), "preview.mp4")
	writeGrantArtifact(t, path, content)
	media := &grantTestMedia{item: librarymedia.Media{ID: "m_000000000001", RootID: "root_1", DurationMS: 20_000}}
	service, err := NewMediaGrantService(MediaGrantDependencies{
		Repository: fixture.storage, Credentials: fixture.credentials, Media: media,
		Preview: grantTestPreview{data: content}, PreviewArtifacts: grantTestPreviewArtifacts{path: path, key: strings.Repeat("c", 64)},
	})
	if err != nil {
		t.Fatal(err)
	}
	result := invokeGrantTool(t, MediaGrantTools(service), "create_preview_link", fixture.credential,
		`{"mediaId":"m_000000000001","centerMs":1000,"beforeMs":500,"afterMs":1500,"mute":true}`)
	urlPath := grantURLPath(t, result)
	before, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	file, err := os.OpenFile(path, os.O_WRONLY|os.O_TRUNC, 0)
	if err != nil {
		t.Fatal(err)
	}
	changed := strings.Repeat("z", len(content))
	if n, err := file.WriteString(changed); err != nil || n != len(changed) {
		_ = file.Close()
		t.Fatalf("rewrite artifact: bytes=%d error=%v", n, err)
	}
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(path, before.ModTime(), before.ModTime()); err != nil {
		t.Fatal(err)
	}
	after, err := os.Stat(path)
	if err != nil || before.Size() != after.Size() || !before.ModTime().Equal(after.ModTime()) || !os.SameFile(before, after) {
		t.Fatalf("mutation fixture changed metadata or inode: before=%v after=%v error=%v", before, after, err)
	}
	enabled := true
	handler := grantTestHandler(t, service, fixture.credentials, &enabled)
	if response := requestGrant(handler, http.MethodGet, urlPath, ""); response.Code != http.StatusNotFound {
		t.Fatalf("same-inode byte mutation status=%d", response.Code)
	}
}

func TestMediaGrantPersistsVerifierOnlyAcrossDatabaseRestart(t *testing.T) {
	fixture := newMediaGrantFixture(t, []Permission{PermissionPreviewsCreate})
	token := "mg_" + base64.RawURLEncoding.EncodeToString([]byte(strings.Repeat("x", mediaGrantTokenBytes)))
	hash := sha256.Sum256([]byte(token))
	record := store.MCPMediaGrantRecord{
		Verifier: hex.EncodeToString(hash[:]), CredentialID: fixture.credential.ID, Kind: "preview", ResourceID: "m_000000000001",
		ArtifactKey: strings.Repeat("a", 64), ArtifactName: "preview.mp4", Position: -1,
		CenterMS: 1000, BeforeMS: 500, AfterMS: 1500, Mute: true, ArtifactID: "unix:1:2", ArtifactSize: 10,
		CreatedAt: formatTime(fixture.now), ExpiresAt: formatTime(fixture.now.Add(mediaGrantLifetime)),
	}
	if err := fixture.storage.CreateMediaGrant(t.Context(), record); err != nil {
		t.Fatal(err)
	}
	var stored string
	if err := fixture.db.QueryRowContext(t.Context(), `SELECT verifier FROM mcp_media_grants WHERE verifier = ?`, record.Verifier).Scan(&stored); err != nil || stored != record.Verifier || stored == token {
		t.Fatalf("stored verifier=%q error=%v", stored, err)
	}
	if err := fixture.db.Close(); err != nil {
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
	restored, err := storage.GetMediaGrant(t.Context(), record.Verifier)
	if err != nil || restored != record {
		t.Fatalf("restored grant mismatch: record=%+v error=%v", restored, err)
	}
	for _, value := range []string{restored.Verifier, restored.CredentialID, restored.Kind, restored.ResourceID, restored.ArtifactKey, restored.ArtifactName, restored.ArtifactID} {
		if value == token {
			t.Fatal("grant token was stored instead of its verifier")
		}
	}
}

func TestMediaGrantExportRevalidatesOwnerPermissionAndArtifactState(t *testing.T) {
	fixture := newMediaGrantFixture(t, []Permission{PermissionExportsDownload, PermissionJobsRead})
	mediaAID, mediaBID, proposalID, jobID := "m_"+strings.Repeat("a", 43), "m_"+strings.Repeat("b", 43), "ep_000000000001", "j_000000000001"
	projectID := "p_000000000001"
	itemA := model.ProjectItem{ID: "i_" + strings.Repeat("a", 24), MediaID: mediaAID, Segments: []model.Segment{{StartMS: 0, EndMS: 1000}}}
	itemB := model.ProjectItem{ID: "i_" + strings.Repeat("b", 24), MediaID: mediaBID, Segments: []model.Segment{{StartMS: 0, EndMS: 1000}}}
	snapshot := exporter.ExportSnapshot{
		Item:   itemA,
		Source: exporter.SourceSnapshot{MediaID: mediaAID, RootID: "root_1", ETag: "etag", SizeBytes: 10, DurationMS: 2000},
	}
	payload, err := json.Marshal(proposalPayload{Snapshots: []exporter.ExportSnapshot{snapshot}})
	if err != nil {
		t.Fatal(err)
	}
	projectStore, err := store.NewProjectStore(fixture.db)
	if err != nil {
		t.Fatal(err)
	}
	projectDocument := model.Document{SchemaVersion: model.ProjectSchemaVersion, Name: "grant test", Items: []model.ProjectItem{itemA, itemB}}
	projectJSON, err := json.Marshal(projectDocument)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := projectStore.Save(t.Context(), projectID, 0, string(projectJSON)); err != nil {
		t.Fatal(err)
	}
	if err := fixture.storage.InsertProposal(t.Context(), store.MCPProposalRecord{
		ID: proposalID, CredentialID: fixture.credential.ID, ProjectID: &projectID, ProjectRevision: 1,
		PayloadJSON: string(payload), FindingsJSON: "[]", Accuracy: "frame_exact", DestinationID: "download",
		ExpiresAt: formatTime(fixture.now.Add(time.Hour)), CreatedAt: formatTime(fixture.now),
	}); err != nil {
		t.Fatal(err)
	}
	catalog := &grantTestMedia{items: map[string]librarymedia.Media{
		mediaAID: {ID: mediaAID, RootID: "root_1", DurationMS: 2000},
		mediaBID: {ID: mediaBID, RootID: "root_1", DurationMS: 2000},
	}}
	proposalService := &ProposalService{
		repository: fixture.storage, Credentials: fixture.credentials, Media: catalog,
		Projects: projects.ProjectUseCase{Repository: projects.StoreRepository{Store: projectStore}, Media: catalog},
		now:      func() time.Time { return fixture.now },
	}
	jobs := &grantTestJobs{job: jobqueue.Job{ID: jobID, Kind: jobqueue.JobExport, ProjectID: projectID, ProposalID: proposalID, CredentialID: fixture.credential.ID}}
	path := filepath.Join(t.TempDir(), "export.mp4")
	writeGrantArtifact(t, path, "export content")
	downloads := &grantTestDownloads{path: path, name: "export.mp4", available: true}
	service, err := NewMediaGrantService(MediaGrantDependencies{
		Repository: fixture.storage, Credentials: fixture.credentials, Proposals: proposalService, Jobs: jobs, Exports: downloads,
	})
	if err != nil {
		t.Fatal(err)
	}
	result := invokeGrantTool(t, MediaGrantTools(service), "create_export_download_link", fixture.credential, `{"jobId":"j_000000000001","position":0}`)
	urlPath := grantURLPath(t, result)
	enabled := true
	handler := grantTestHandler(t, service, fixture.credentials, &enabled)
	response := requestGrant(handler, http.MethodGet, urlPath, "bytes=0-5")
	if response.Code != http.StatusPartialContent || response.Body.String() != "export" || response.Header().Get("Content-Disposition") == "" {
		t.Fatalf("export response: status=%d body=%q disposition=%q", response.Code, response.Body.String(), response.Header().Get("Content-Disposition"))
	}
	bearerHandler, err := ExportDownloadHandler(TransportConfig{
		Enabled: true, EnabledFunc: func() bool { return true }, Credentials: fixture.credentials,
		RequestInfo: func(*http.Request) RequestInfo {
			return RequestInfo{ClientIP: net.IPv4(127, 0, 0, 1), Host: "public.example.test", Proto: "https"}
		},
	}, proposalService, jobs, downloads)
	if err != nil {
		t.Fatal(err)
	}
	requestBearer := func() *httptest.ResponseRecorder {
		request := httptest.NewRequest(http.MethodGet, exportDownloadPath+jobID+"/0", nil)
		request.Header.Set("Authorization", "Bearer "+fixture.secret)
		response := httptest.NewRecorder()
		bearerHandler.ServeHTTP(response, request)
		return response
	}
	if response := requestBearer(); response.Code != http.StatusOK || response.Body.String() != "export content" {
		t.Fatalf("original bearer download: status=%d body=%q", response.Code, response.Body.String())
	}
	exportTools := MediaGrantTools(service)
	mint := func() error {
		_, err := exportTools[0].Call(Context{Request: httptest.NewRequest(http.MethodPost, "/mcp", nil), Credential: fixture.credential}, jsontext.Value(`{"jobId":"j_000000000001","position":0}`))
		return err
	}
	recoveryTools := RecoveryTools(proposalService, jobs)
	listRecoveryJobs := func() error {
		for _, tool := range recoveryTools {
			if tool.Name == "list_jobs" {
				_, err := tool.Call(Context{Request: httptest.NewRequest(http.MethodPost, "/mcp", nil), Credential: fixture.credential}, jsontext.Value(`{}`))
				return err
			}
		}
		return ErrInvalidInput
	}
	if _, err := proposalService.Projects.Save(t.Context(), projectID, projects.ProjectInput{
		Revision: 1, Document: model.Document{SchemaVersion: model.ProjectSchemaVersion, Name: "grant test", Items: []model.ProjectItem{itemB}},
	}); err != nil {
		t.Fatalf("browser-style edit removing source A: %v", err)
	}
	for _, request := range []struct {
		method      string
		rangeHeader string
	}{{http.MethodGet, ""}, {http.MethodHead, ""}, {http.MethodGet, "bytes=0-5"}} {
		response := requestGrant(handler, request.method, urlPath, request.rangeHeader)
		wantStatus := http.StatusOK
		if request.rangeHeader != "" {
			wantStatus = http.StatusPartialContent
		}
		if response.Code != wantStatus {
			t.Fatalf("grant after browser-style source removal %s: status=%d want=%d", request.method, response.Code, wantStatus)
		}
	}
	if err := mint(); err != nil {
		t.Fatalf("mint after browser-style source removal while source A remains allowed: %v", err)
	}
	if response := requestBearer(); response.Code != http.StatusOK || response.Body.String() != "export content" {
		t.Fatalf("bearer after browser-style source removal: status=%d body=%q", response.Code, response.Body.String())
	}
	if err := listRecoveryJobs(); err != nil {
		t.Fatalf("recovery after browser-style source removal while source A remains allowed: %v", err)
	}
	assertDenied := func(stage string) {
		t.Helper()
		for _, request := range []struct {
			method      string
			rangeHeader string
		}{{http.MethodGet, ""}, {http.MethodHead, ""}, {http.MethodGet, "bytes=0-5"}} {
			if response := requestGrant(handler, request.method, urlPath, request.rangeHeader); response.Code != http.StatusNotFound {
				t.Errorf("existing grant %s after %s status=%d", request.method, stage, response.Code)
			}
		}
		if err := mint(); err == nil {
			t.Errorf("created export grant after %s", stage)
		}
		if response := requestBearer(); response.Code != http.StatusNotFound {
			t.Errorf("original bearer download after %s status=%d", stage, response.Code)
		}
		if err := listRecoveryJobs(); err == nil {
			t.Errorf("listed export job in recovery after %s", stage)
		}
	}
	mediaB := catalog.items[mediaBID]
	mediaB.RootID = "root_2"
	catalog.items[mediaBID] = mediaB
	assertDenied("current project source B scope loss")
	mediaB.RootID = "root_1"
	catalog.items[mediaBID] = mediaB
	mediaA := catalog.items[mediaAID]
	mediaA.RootID = "root_2"
	catalog.items[mediaAID] = mediaA
	assertDenied("frozen source A root move")
	delete(catalog.items, mediaAID)
	assertDenied("frozen source A removal")
	catalog.items[mediaAID] = librarymedia.Media{ID: mediaAID, RootID: "root_1", DurationMS: 2000}
	downloads.available = false
	if response := requestGrant(handler, http.MethodGet, urlPath, ""); response.Code != http.StatusNotFound {
		t.Fatalf("missing export artifact status=%d", response.Code)
	}
	downloads.available = true
	jobs.job.CredentialID = "c_other"
	if response := requestGrant(handler, http.MethodGet, urlPath, ""); response.Code != http.StatusNotFound {
		t.Fatalf("changed artifact owner status=%d", response.Code)
	}
	jobs.job.CredentialID = fixture.credential.ID
	if _, err := fixture.credentials.Revoke(t.Context(), fixture.credential.ID); err != nil {
		t.Fatal(err)
	}
	if response := requestGrant(handler, http.MethodGet, urlPath, ""); response.Code != http.StatusNotFound {
		t.Fatalf("revoked credential status=%d", response.Code)
	}
}
