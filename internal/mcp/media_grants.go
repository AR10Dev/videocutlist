package mcp

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"net/url"
	"strings"
	"time"

	store "videocutlist/internal/db"
	exporter "videocutlist/internal/export"
	"videocutlist/internal/exportpolicy"
	jobqueue "videocutlist/internal/jobs/model"
	librarymedia "videocutlist/internal/library/media"
	previewdomain "videocutlist/internal/preview"
)

const (
	mediaGrantPath       = "/mcp/media/"
	mediaGrantLifetime   = 5 * time.Minute
	mediaGrantTokenBytes = 32
)

type MediaGrantRepository interface {
	CreateMediaGrant(context.Context, store.MCPMediaGrantRecord) error
	GetMediaGrant(context.Context, string) (store.MCPMediaGrantRecord, error)
}

type MediaGrantMedia interface {
	Get(context.Context, string) (librarymedia.Media, error)
}

type MediaGrantPreview interface {
	Start(context.Context, previewdomain.PreviewSpec) (previewdomain.PreviewResult, error)
}

type MediaGrantJobs interface {
	Get(context.Context, string) (jobqueue.Job, error)
	Cancel(context.Context, string) (jobqueue.Job, error)
}

type MediaGrantDependencies struct {
	Repository       MediaGrantRepository
	Credentials      *CredentialStore
	Media            MediaGrantMedia
	Preview          MediaGrantPreview
	PreviewArtifacts PreviewMediaGrantLookup
	Proposals        *ProposalService
	Jobs             MediaGrantJobs
	Exports          exporter.ExportDownloadService
	PublicBaseURL    string
}

type MediaGrantService struct {
	repository       MediaGrantRepository
	credentials      *CredentialStore
	media            MediaGrantMedia
	preview          MediaGrantPreview
	previewArtifacts PreviewMediaGrantLookup
	proposals        *ProposalService
	jobs             MediaGrantJobs
	exports          exporter.ExportDownloadService
	publicBaseURL    string
	now              func() time.Time
}

func NewMediaGrantService(dependencies MediaGrantDependencies) (*MediaGrantService, error) {
	if dependencies.Repository == nil || dependencies.Credentials == nil {
		return nil, errors.New("media grant persistence and credentials are required")
	}
	if (dependencies.Media == nil) != (dependencies.Preview == nil) || (dependencies.Media == nil) != (dependencies.PreviewArtifacts == nil) {
		return nil, errors.New("preview media grant dependencies must be provided together")
	}
	if (dependencies.Proposals == nil) != (dependencies.Jobs == nil) || (dependencies.Proposals == nil) != (dependencies.Exports == nil) {
		return nil, errors.New("export media grant dependencies must be provided together")
	}
	if dependencies.Media == nil && dependencies.Proposals == nil {
		return nil, errors.New("at least one media grant artifact kind is required")
	}
	if dependencies.PublicBaseURL != "" {
		base, err := url.Parse(dependencies.PublicBaseURL)
		if err != nil || (base.Scheme != "http" && base.Scheme != "https") || base.Host == "" || base.User != nil || base.RawQuery != "" || base.Fragment != "" {
			return nil, errors.New("invalid media grant public base URL")
		}
	}
	return &MediaGrantService{
		repository: dependencies.Repository, credentials: dependencies.Credentials,
		media: dependencies.Media, preview: dependencies.Preview, previewArtifacts: dependencies.PreviewArtifacts,
		proposals: dependencies.Proposals, jobs: dependencies.Jobs, exports: dependencies.Exports,
		publicBaseURL: dependencies.PublicBaseURL, now: time.Now,
	}, nil
}

func MediaGrantTools(service *MediaGrantService) []Tool {
	if service == nil {
		return nil
	}
	tools := make([]Tool, 0, 2)
	if service.media != nil {
		tools = append(tools, Tool{
			Name: "create_preview_link", Description: "Create a short-lived link to an authorized bounded MP4 preview.",
			Permission: PermissionPreviewsCreate, InputSchema: previewSchema(),
			Resource: func(ctx Context, raw jsontext.Value) (Resource, error) {
				args, err := previewArguments(raw)
				if err != nil {
					return Resource{}, err
				}
				item, err := service.media.Get(ctx.Request.Context(), args.MediaID)
				return Resource{MediaID: item.ID, RootID: item.RootID}, err
			},
			Call: func(ctx Context, raw jsontext.Value) (ToolResult, error) {
				return service.createPreviewGrant(ctx, raw)
			},
		})
	}
	if service.proposals != nil {
		tools = append(tools, Tool{
			Name: "create_export_download_link", Description: "Create a short-lived artifact-scoped link to an authorized completed export.",
			Permission: PermissionExportsDownload, InputSchema: downloadSchema(),
			Resource: ownedJobResource(service.proposals, service.jobs, true),
			Call: func(ctx Context, raw jsontext.Value) (ToolResult, error) {
				return service.createExportGrant(ctx, raw)
			},
		})
	}
	return tools
}

func (s *MediaGrantService) createPreviewGrant(ctx Context, raw jsontext.Value) (ToolResult, error) {
	args, err := previewArguments(raw)
	if err != nil {
		return ToolResult{}, err
	}
	requestCtx := ctx.Request.Context()
	media, err := s.media.Get(requestCtx, args.MediaID)
	if err != nil || media.RootID == "" {
		return ToolResult{}, ErrResourceDenied
	}
	resource := Resource{MediaID: media.ID, RootID: media.RootID}
	if _, err := s.credentials.AuthorizeCredential(requestCtx, ctx.Credential.ID, PermissionPreviewsCreate, resource); err != nil {
		return ToolResult{}, err
	}
	spec, err := previewdomain.NormalizePreview(media.ID, media.DurationMS, args.CenterMS, args.Mute, previewdomain.WindowConfig{BeforeMS: args.BeforeMS, AfterMS: args.AfterMS, MaxMS: 15_000, GridMS: 500})
	if err != nil {
		return ToolResult{}, ErrInvalidInput
	}
	result, err := s.preview.Start(requestCtx, spec)
	if err != nil {
		return ToolResult{}, err
	}
	if result.Reader == nil {
		return ToolResult{}, errors.New("preview returned no artifact reader")
	}
	_, readErr := io.Copy(io.Discard, result.Reader)
	closeErr := result.Reader.Close()
	if readErr != nil {
		return ToolResult{}, readErr
	}
	if closeErr != nil {
		return ToolResult{}, closeErr
	}
	file, key, err := s.previewArtifacts.Open(requestCtx, spec)
	if err != nil {
		return ToolResult{}, err
	}
	defer func() { _ = file.Close() }()
	if !validPreviewCacheKey(key) {
		return ToolResult{}, ErrResourceDenied
	}
	snapshot, err := snapshotPreviewGrantFile(file)
	if err != nil {
		return ToolResult{}, ErrResourceDenied
	}
	record, token, err := s.newRecord(ctx.Credential.ID, "preview", media.ID, key, "preview.mp4", -1, args, snapshot)
	if err != nil {
		return ToolResult{}, err
	}
	if err := s.repository.CreateMediaGrant(requestCtx, record); err != nil {
		return ToolResult{}, err
	}
	return toolData("Preview link created.", map[string]any{
		"url": s.publicGrantURL(token), "expiresAt": record.ExpiresAt,
		"startMs": result.StartMS, "durationMs": result.DurationMS, "offsetMs": result.OffsetMS,
	}), nil
}

func (s *MediaGrantService) createExportGrant(ctx Context, raw jsontext.Value) (ToolResult, error) {
	job, err := authorizeOwnedJob(ctx, s.proposals, s.jobs, raw, PermissionExportsDownload, true)
	if err != nil {
		return ToolResult{}, err
	}
	position, err := downloadPosition(raw)
	if err != nil {
		return ToolResult{}, err
	}
	file, name, err := s.exports.Download(ctx.Request.Context(), job.ID, position)
	if err != nil || !safeDownloadName(name) {
		return ToolResult{}, ErrResourceDenied
	}
	defer func() { _ = file.Close() }()
	artifact, ok := file.(MediaGrantArtifactFile)
	if !ok {
		return ToolResult{}, errors.New("export download returned an unsupported artifact handle")
	}
	snapshot, err := snapshotMediaGrantFile(artifact)
	if err != nil {
		return ToolResult{}, err
	}
	record, token, err := s.newRecord(ctx.Credential.ID, "export", job.ID, "", name, position, previewArgs{}, snapshot)
	if err != nil {
		return ToolResult{}, err
	}
	if err := s.repository.CreateMediaGrant(ctx.Request.Context(), record); err != nil {
		return ToolResult{}, err
	}
	return toolData("Export link created.", map[string]any{"url": s.publicGrantURL(token), "expiresAt": record.ExpiresAt, "fileName": name}), nil
}

func (s *MediaGrantService) newRecord(credentialID, kind, resourceID, artifactKey, name string, position int, preview previewArgs, snapshot mediaGrantFileSnapshot) (store.MCPMediaGrantRecord, string, error) {
	tokenBytes := make([]byte, mediaGrantTokenBytes)
	if _, err := io.ReadFull(rand.Reader, tokenBytes); err != nil {
		return store.MCPMediaGrantRecord{}, "", fmt.Errorf("generate media grant token: %w", err)
	}
	token := "mg_" + base64.RawURLEncoding.EncodeToString(tokenBytes)
	verifier := sha256.Sum256([]byte(token))
	created := s.now().UTC()
	expires := created.Add(mediaGrantLifetime)
	record := store.MCPMediaGrantRecord{
		Verifier: hex.EncodeToString(verifier[:]), CredentialID: credentialID, Kind: kind, ResourceID: resourceID,
		ArtifactKey: artifactKey, ArtifactName: name, Position: position,
		CenterMS: preview.CenterMS, BeforeMS: preview.BeforeMS, AfterMS: preview.AfterMS, Mute: preview.Mute,
		ArtifactID: snapshot.ID, ArtifactSize: snapshot.Size, ArtifactMtime: snapshot.Mtime, ArtifactMode: snapshot.Mode,
		CreatedAt: formatTime(created), ExpiresAt: formatTime(expires),
	}
	return record, token, nil
}

func (s *MediaGrantService) publicGrantURL(token string) string {
	if s.publicBaseURL == "" {
		return mediaGrantPath + token
	}
	base, _ := url.Parse(s.publicBaseURL)
	base.Path = strings.TrimRight(base.Path, "/") + mediaGrantPath + token
	base.RawPath = ""
	return base.String()
}

func validPreviewCacheKey(value string) bool {
	if len(value) != 64 || strings.ToLower(value) != value {
		return false
	}
	_, err := hex.DecodeString(value)
	return err == nil
}

func mediaGrantVerifier(token string) (string, bool) {
	if !strings.HasPrefix(token, "mg_") {
		return "", false
	}
	encoded := strings.TrimPrefix(token, "mg_")
	decoded, err := base64.RawURLEncoding.DecodeString(encoded)
	if err != nil || len(decoded) != mediaGrantTokenBytes || base64.RawURLEncoding.EncodeToString(decoded) != encoded {
		return "", false
	}
	verifier := sha256.Sum256([]byte(token))
	return hex.EncodeToString(verifier[:]), true
}

func MediaGrantHandler(config TransportConfig, service *MediaGrantService) (http.Handler, error) {
	if service == nil {
		return nil, errors.New("media grant service is required")
	}
	transport, err := NewTransport(config)
	if err != nil {
		return nil, err
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !transport.enabled() {
			http.NotFound(w, r)
			return
		}
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			w.Header().Set("Allow", "GET, HEAD")
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		if !transport.validTransport(r, transport.requestInfo(r)) {
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}
		if r.URL.RawQuery != "" || r.URL.ForceQuery {
			http.NotFound(w, r)
			return
		}
		escapedPath := r.URL.EscapedPath()
		if !strings.HasPrefix(escapedPath, mediaGrantPath) {
			http.NotFound(w, r)
			return
		}
		token := strings.TrimPrefix(escapedPath, mediaGrantPath)
		verifier, ok := mediaGrantVerifier(token)
		if !ok {
			http.NotFound(w, r)
			return
		}
		record, err := service.repository.GetMediaGrant(r.Context(), verifier)
		if err != nil || subtle.ConstantTimeCompare([]byte(record.Verifier), []byte(verifier)) != 1 {
			http.NotFound(w, r)
			return
		}
		created, createdErr := parseTime(record.CreatedAt)
		expires, expiresErr := parseTime(record.ExpiresAt)
		now := service.now().UTC()
		if createdErr != nil || expiresErr != nil || created.After(now) || !expires.After(now) || expires.After(created.Add(mediaGrantLifetime)) {
			http.NotFound(w, r)
			return
		}
		file, name, contentType, err := service.openGrant(r.Context(), record)
		if err != nil {
			http.NotFound(w, r)
			return
		}
		defer func() { _ = file.Close() }()
		w.Header().Set("Cache-Control", "private, no-store")
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Content-Type", contentType)
		if record.Kind == "export" {
			w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": name}))
		}
		info, err := file.Stat()
		if err != nil {
			http.NotFound(w, r)
			return
		}
		http.ServeContent(w, r, name, info.ModTime(), file)
	}), nil
}

func (s *MediaGrantService) openGrant(ctx context.Context, record store.MCPMediaGrantRecord) (MediaGrantArtifactFile, string, string, error) {
	if record.Kind == "preview" {
		if s.media == nil || record.Position != -1 || !validPreviewCacheKey(record.ArtifactKey) || !validMediaCursor(record.ResourceID) || record.ArtifactName != "preview.mp4" {
			return nil, "", "", ErrResourceDenied
		}
		media, err := s.media.Get(ctx, record.ResourceID)
		if err != nil || media.RootID == "" {
			return nil, "", "", ErrResourceDenied
		}
		resource := Resource{MediaID: media.ID, RootID: media.RootID}
		if _, err := s.credentials.AuthorizeCredential(ctx, record.CredentialID, PermissionPreviewsCreate, resource); err != nil {
			return nil, "", "", err
		}
		spec, err := previewdomain.NormalizePreview(media.ID, media.DurationMS, record.CenterMS, record.Mute, previewdomain.WindowConfig{BeforeMS: record.BeforeMS, AfterMS: record.AfterMS, MaxMS: 15_000, GridMS: 500})
		if err != nil {
			return nil, "", "", ErrResourceDenied
		}
		file, key, err := s.previewArtifacts.Open(ctx, spec)
		if err != nil {
			return nil, "", "", err
		}
		if key != record.ArtifactKey || !matchesPreviewGrantFile(file, mediaGrantFileSnapshot{ID: record.ArtifactID, Size: record.ArtifactSize, Mode: record.ArtifactMode}) {
			_ = file.Close()
			return nil, "", "", ErrResourceDenied
		}
		return file, "preview.mp4", "video/mp4", nil
	}
	if record.Kind != "export" || s.proposals == nil || record.Position < 0 || record.Position > 99 || !strings.HasPrefix(record.ResourceID, "j_") || !validSafeIdentifier(record.ResourceID) || !safeDownloadName(record.ArtifactName) {
		return nil, "", "", ErrResourceDenied
	}
	credential, err := s.credentials.GetActive(ctx, record.CredentialID)
	if err != nil {
		return nil, "", "", err
	}
	raw, _ := json.Marshal(map[string]any{"jobId": record.ResourceID, "position": record.Position})
	job, err := authorizeOwnedJob(Context{Request: requestWithContext(ctx), Credential: credential}, s.proposals, s.jobs, raw, PermissionExportsDownload, true)
	if err != nil || job.ID != record.ResourceID {
		return nil, "", "", ErrResourceDenied
	}
	reader, name, err := s.exports.Download(ctx, job.ID, record.Position)
	if err != nil || name != record.ArtifactName {
		if reader != nil {
			_ = reader.Close()
		}
		return nil, "", "", ErrResourceDenied
	}
	file, ok := reader.(MediaGrantArtifactFile)
	if !ok {
		_ = reader.Close()
		return nil, "", "", errors.New("export download returned an unsupported artifact handle")
	}
	if !matchesMediaGrantFile(file, mediaGrantFileSnapshot{ID: record.ArtifactID, Size: record.ArtifactSize, Mtime: record.ArtifactMtime, Mode: record.ArtifactMode}) {
		_ = file.Close()
		return nil, "", "", ErrResourceDenied
	}
	return file, name, exportpolicy.MIMEForOutputName(name), nil
}

func requestWithContext(ctx context.Context) *http.Request {
	return (&http.Request{}).WithContext(ctx)
}
