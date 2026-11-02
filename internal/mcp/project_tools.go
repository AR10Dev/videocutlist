package mcp

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	store "videocutlist/internal/db"
	jobmodel "videocutlist/internal/jobs/model"
	librarymedia "videocutlist/internal/library/media"
	"videocutlist/internal/projects"
	"videocutlist/internal/projects/model"
)

const (
	projectPageDefault = 20
	projectPageLimit   = 50
	projectScanLimit   = 500
	projectMediaLimit  = 20
	cutlistOpLimit     = 100
)

// ProjectToolService is the project service surface needed for MCP tools.
// Creation is validated before storage atomically commits the project and grant.
type ProjectToolService interface {
	projects.ProjectService
	projects.ProjectListService
	PrepareCreate(context.Context, string, projects.ProjectInput, []librarymedia.Media) (projects.PreparedProject, error)
}

// ProjectTools provides scoped project inspection and revision-checked cutlist edits.
func ProjectTools(projects ProjectToolService, media MediaReader, credentials *CredentialStore) []Tool {
	return []Tool{
		{
			Name: "list_projects", Description: "List authorized project summaries by opaque ID.", Permission: PermissionProjectsRead,
			InputSchema: projectListSchema(),
			Resource:    func(Context, json.RawMessage) (Resource, error) { return Resource{ProjectSummary: true}, nil },
			Call:        func(ctx Context, raw json.RawMessage) (ToolResult, error) { return listProjects(ctx, projects, raw) },
		},
		{
			Name: "get_project", Description: "Get one authorized project including its cutlist and revision.", Permission: PermissionProjectsRead,
			InputSchema: projectGetSchema(),
			Resource: func(ctx Context, raw json.RawMessage) (Resource, error) {
				return projectResource(ctx, projects, media, raw)
			},
			Call: func(ctx Context, raw json.RawMessage) (ToolResult, error) {
				return getProject(ctx, projects, media, raw)
			},
		},
		{
			Name: "create_project", Description: "Create a project from authorized media.", Permission: PermissionProjectsWrite,
			InputSchema: projectCreateSchema(),
			Resource: func(ctx Context, raw json.RawMessage) (Resource, error) {
				return createProjectResource(ctx, media, raw)
			},
			Call: func(ctx Context, raw json.RawMessage) (ToolResult, error) {
				return createProject(ctx, projects, media, credentials, raw)
			},
		},
		{
			Name: "update_cutlist", Description: "Apply revision-checked segment add, adjust, remove, or reorder operations.", Permission: PermissionProjectsWrite,
			InputSchema: cutlistUpdateSchema(),
			Resource: func(ctx Context, raw json.RawMessage) (Resource, error) {
				args, err := decodeCutlistArgs(raw)
				if err != nil {
					return Resource{}, err
				}
				return projectResourceByID(ctx, projects, media, args.ProjectID)
			},
			Call: func(ctx Context, raw json.RawMessage) (ToolResult, error) {
				return updateCutlist(ctx, projects, media, raw)
			},
		},
	}
}

func listProjects(ctx Context, service ProjectToolService, raw json.RawMessage) (ToolResult, error) {
	args := struct {
		Cursor *string `json:"cursor"`
		Limit  *int    `json:"limit"`
	}{Cursor: new(""), Limit: new(projectPageDefault)}
	if err := decodeToolArguments(raw, &args); err != nil || args.Cursor == nil || args.Limit == nil {
		return ToolResult{}, ErrInvalidInput
	}
	limit := *args.Limit
	if !validProjectID(*args.Cursor) || limit < 1 || limit > projectPageLimit {
		return ToolResult{}, ErrInvalidInput
	}
	items := make([]projects.ProjectSummary, 0, limit)
	cursor := *args.Cursor
	for scanned := 0; scanned < projectScanLimit && len(items) < limit; {
		page, err := service.List(ctx.Request.Context(), cursor, min(projectPageLimit, projectScanLimit-scanned))
		if err != nil {
			return ToolResult{}, err
		}
		pageComplete := true
		for position, project := range page.Items {
			scanned++
			cursor = project.ID
			if ctx.Credential.AllowsProjectSummary(project.ID) {
				items = append(items, project)
				if len(items) == limit {
					pageComplete = position == len(page.Items)-1
					break
				}
			}
		}
		if len(items) == limit && !pageComplete {
			break
		}
		if page.NextCursor == nil || len(page.Items) == 0 {
			cursor = ""
			break
		}
		cursor = *page.NextCursor
	}
	result := map[string]any{"items": items}
	if cursor != "" {
		result["nextCursor"] = cursor
	}
	return ToolResult{Content: []ToolContent{{Type: "text", Text: "Projects listed."}}, StructuredContent: result}, nil
}

func projectResource(ctx Context, service projects.ProjectService, media MediaReader, raw json.RawMessage) (Resource, error) {
	id, err := projectIDArgument(raw)
	if err != nil {
		return Resource{}, err
	}
	return projectResourceByID(ctx, service, media, id)
}

func projectResourceByID(ctx Context, service projects.ProjectService, media MediaReader, id string) (Resource, error) {
	project, err := service.Get(ctx.Request.Context(), id)
	if err != nil {
		return Resource{}, err
	}
	resources, err := projectMedia(ctx.Request.Context(), project, media)
	if err != nil {
		return Resource{}, err
	}
	return Resource{ProjectID: project.ID, ProjectMedia: resources}, nil
}

func getProject(ctx Context, service projects.ProjectService, media MediaReader, raw json.RawMessage) (ToolResult, error) {
	id, err := projectIDArgument(raw)
	if err != nil {
		return ToolResult{}, err
	}
	project, err := service.Get(ctx.Request.Context(), id)
	if err != nil {
		return ToolResult{}, err
	}
	resources, err := projectMedia(ctx.Request.Context(), project, media)
	if err != nil {
		return ToolResult{}, err
	}
	if !ctx.Credential.Allows(PermissionProjectsRead, Resource{ProjectID: project.ID, ProjectMedia: resources}) {
		return ToolResult{}, ErrResourceDenied
	}
	return ToolResult{Content: []ToolContent{{Type: "text", Text: "Project retrieved."}}, StructuredContent: projectResult(project)}, nil
}

func createProjectResource(ctx Context, media MediaReader, raw json.RawMessage) (Resource, error) {
	args, err := decodeCreateProjectArgs(raw)
	if err != nil {
		return Resource{}, err
	}
	resources := make([]MediaResource, 0, len(args.MediaIDs))
	for _, id := range args.MediaIDs {
		item, err := media.Get(ctx.Request.Context(), id)
		if err != nil {
			return Resource{}, err
		}
		resources = append(resources, MediaResource{ID: item.ID, RootID: item.RootID})
	}
	return Resource{ProjectMedia: resources}, nil
}

func createProject(ctx Context, service ProjectToolService, media MediaReader, credentials *CredentialStore, raw json.RawMessage) (ToolResult, error) {
	args, err := decodeCreateProjectArgs(raw)
	if err != nil {
		return ToolResult{}, err
	}
	items := make([]model.ProjectItem, 0, len(args.MediaIDs))
	resources := make([]MediaResource, 0, len(args.MediaIDs))
	resolved := make([]librarymedia.Media, 0, len(args.MediaIDs))
	for _, mediaID := range args.MediaIDs {
		item, err := media.Get(ctx.Request.Context(), mediaID)
		if err != nil {
			return ToolResult{}, err
		}
		resolved = append(resolved, item)
		resources = append(resources, MediaResource{ID: item.ID, RootID: item.RootID})
		itemID, err := randomIdentifier("i_", 18)
		if err != nil {
			return ToolResult{}, err
		}
		items = append(items, model.ProjectItem{ID: itemID, MediaID: item.ID, Segments: []model.Segment{}})
	}
	if !ctx.Credential.AllowsCreateProject(resources) {
		return ToolResult{}, ErrResourceDenied
	}
	if credentials == nil {
		return ToolResult{}, errors.New("mcp credential store is required")
	}
	projectID, err := randomIdentifier("p_", 18)
	if err != nil {
		return ToolResult{}, err
	}
	prepared, err := service.PrepareCreate(ctx.Request.Context(), projectID, projects.ProjectInput{Document: model.Document{SchemaVersion: model.ProjectSchemaVersion, Name: args.Name, Items: items}}, resolved)
	if err != nil {
		return ToolResult{}, err
	}
	projectRecord := store.ProjectRecord{ID: prepared.Project.ID, DocumentJSON: prepared.DocumentJSON}
	var created store.ProjectRecord
	var replayed bool
	if args.CommandKey == "" {
		created, _, err = credentials.CreateProjectAndGrant(ctx.Request.Context(), projectRecord, ctx.Credential.ID)
	} else {
		command, commandErr := mcpCommandAdmission(args.CommandKey, ctx.Credential.ID, "create_project", ctx.Credential.ID, struct {
			Name     string   `json:"name"`
			MediaIDs []string `json:"mediaIds"`
		}{args.Name, args.MediaIDs})
		if commandErr != nil {
			return ToolResult{}, commandErr
		}
		created, _, replayed, err = credentials.CreateProjectAndGrantCommand(ctx.Request.Context(), projectRecord, ctx.Credential.ID, command)
	}
	if err != nil {
		return ToolResult{}, err
	}
	if replayed {
		project, err := service.Get(ctx.Request.Context(), created.ID)
		if err != nil {
			return ToolResult{}, err
		}
		resources, err := projectMedia(ctx.Request.Context(), project, media)
		if err != nil {
			return ToolResult{}, err
		}
		if _, err := credentials.AuthorizeCredential(ctx.Request.Context(), ctx.Credential.ID, PermissionProjectsRead, Resource{ProjectID: project.ID, ProjectMedia: resources}); err != nil {
			return ToolResult{}, err
		}
		prepared.Project = project
	} else {
		prepared.Project.Revision, prepared.Project.UpdatedAt = created.Revision, created.UpdatedAt
	}
	return ToolResult{Content: []ToolContent{{Type: "text", Text: "Project created."}}, StructuredContent: projectResult(prepared.Project)}, nil
}

type projectCommandToolService interface {
	LookupCommand(context.Context, jobmodel.CommandAdmission) (projects.Project, bool, error)
	SaveCommand(context.Context, string, projects.ProjectInput, jobmodel.CommandAdmission) (projects.Project, bool, error)
}

func updateCutlist(ctx Context, service projects.ProjectService, media MediaReader, raw json.RawMessage) (ToolResult, error) {
	args, err := decodeCutlistArgs(raw)
	if err != nil {
		return ToolResult{}, err
	}
	project, err := service.Get(ctx.Request.Context(), args.ProjectID)
	if err != nil {
		return ToolResult{}, err
	}
	resources, err := projectMedia(ctx.Request.Context(), project, media)
	if err != nil {
		return ToolResult{}, err
	}
	if !ctx.Credential.Allows(PermissionProjectsWrite, Resource{ProjectID: project.ID, ProjectMedia: resources}) {
		return ToolResult{}, ErrResourceDenied
	}
	var command jobmodel.CommandAdmission
	if args.CommandKey != "" {
		command, err = mcpCommandAdmission(args.CommandKey, ctx.Credential.ID, "update_cutlist", args.ProjectID, struct {
			ProjectID        string             `json:"projectId"`
			ExpectedRevision int64              `json:"expectedRevision"`
			Operations       []cutlistOperation `json:"operations"`
		}{args.ProjectID, args.ExpectedRevision, args.Operations})
		if err != nil {
			return ToolResult{}, err
		}
		commandService, ok := service.(projectCommandToolService)
		if !ok {
			return ToolResult{}, errors.New("project command service is required")
		}
		if replay, found, lookupErr := commandService.LookupCommand(ctx.Request.Context(), command); lookupErr != nil {
			return ToolResult{}, lookupErr
		} else if found {
			return ToolResult{Content: []ToolContent{{Type: "text", Text: "Cutlist updated."}}, StructuredContent: projectResult(replay)}, nil
		}
	}
	if project.Revision != args.ExpectedRevision {
		return staleRevisionResult(), nil
	}
	for _, operation := range args.Operations {
		if err := applyCutlistOperation(&project.Document, operation); err != nil {
			return ToolResult{}, err
		}
	}
	var saved projects.Project
	if args.CommandKey == "" {
		saved, err = service.Save(ctx.Request.Context(), project.ID, projects.ProjectInput{Revision: args.ExpectedRevision, Document: project.Document})
	} else {
		commandService := service.(projectCommandToolService)
		saved, _, err = commandService.SaveCommand(ctx.Request.Context(), project.ID, projects.ProjectInput{Revision: args.ExpectedRevision, Document: project.Document}, command)
	}
	if errors.Is(err, store.ErrRevisionConflict) {
		return staleRevisionResult(), nil
	}
	if err != nil {
		return ToolResult{}, err
	}
	return ToolResult{Content: []ToolContent{{Type: "text", Text: "Cutlist updated."}}, StructuredContent: projectResult(saved)}, nil
}

func staleRevisionResult() ToolResult {
	return ToolResult{Content: []ToolContent{{Type: "text", Text: "Stale project revision. Reload the project and retry."}}, StructuredContent: map[string]any{"error": "stale_revision"}, IsError: true}
}

type createProjectArgs struct {
	Name       string   `json:"name"`
	MediaIDs   []string `json:"mediaIds"`
	CommandKey string   `json:"commandKey"`
}

func decodeCreateProjectArgs(raw json.RawMessage) (createProjectArgs, error) {
	var args createProjectArgs
	if err := decodeToolArguments(raw, &args); err != nil || !validProjectName(args.Name) || len(args.MediaIDs) == 0 || len(args.MediaIDs) > projectMediaLimit || !validOptionalCommandKey(args.CommandKey) {
		return createProjectArgs{}, ErrInvalidInput
	}
	seen := make(map[string]struct{}, len(args.MediaIDs))
	for _, id := range args.MediaIDs {
		if !validMediaCursor(id) || id == "" {
			return createProjectArgs{}, ErrInvalidInput
		}
		if _, ok := seen[id]; ok {
			return createProjectArgs{}, ErrInvalidInput
		}
		seen[id] = struct{}{}
	}
	return args, nil
}

type cutlistArgs struct {
	ProjectID        string             `json:"projectId"`
	ExpectedRevision int64              `json:"expectedRevision"`
	Operations       []cutlistOperation `json:"operations"`
	CommandKey       string             `json:"commandKey"`
}

type cutlistOperation struct {
	Type       string        `json:"type"`
	ItemID     string        `json:"itemId"`
	SegmentID  string        `json:"segmentId"`
	Segment    model.Segment `json:"segment"`
	Position   int           `json:"position"`
	SegmentIDs []string      `json:"segmentIds"`
}

func decodeCutlistArgs(raw json.RawMessage) (cutlistArgs, error) {
	var args cutlistArgs
	if err := decodeToolArguments(raw, &args); err != nil || args.ProjectID == "" || !validProjectID(args.ProjectID) || args.ExpectedRevision < 1 || len(args.Operations) == 0 || len(args.Operations) > cutlistOpLimit || !validOptionalCommandKey(args.CommandKey) {
		return cutlistArgs{}, ErrInvalidInput
	}
	for _, operation := range args.Operations {
		if !validSafeIdentifier(operation.ItemID) {
			return cutlistArgs{}, ErrInvalidInput
		}
		switch operation.Type {
		case "add":
			if operation.Segment.ID != "" || operation.Position < 0 || len(operation.SegmentIDs) != 0 || operation.SegmentID != "" {
				return cutlistArgs{}, ErrInvalidInput
			}
		case "adjust":
			if !validSafeIdentifier(operation.SegmentID) || operation.Segment.ID != operation.SegmentID || operation.Position != 0 || len(operation.SegmentIDs) != 0 {
				return cutlistArgs{}, ErrInvalidInput
			}
		case "remove":
			if !validSafeIdentifier(operation.SegmentID) || operation.Segment != (model.Segment{}) || operation.Position != 0 || len(operation.SegmentIDs) != 0 {
				return cutlistArgs{}, ErrInvalidInput
			}
		case "reorder":
			if operation.Segment != (model.Segment{}) || operation.SegmentID != "" || operation.Position != 0 || len(operation.SegmentIDs) == 0 || len(operation.SegmentIDs) > cutlistOpLimit || !validSegmentIDs(operation.SegmentIDs) {
				return cutlistArgs{}, ErrInvalidInput
			}
		default:
			return cutlistArgs{}, ErrInvalidInput
		}
	}
	return args, nil
}

func applyCutlistOperation(document *model.Document, operation cutlistOperation) error {
	itemIndex := slices.IndexFunc(document.Items, func(item model.ProjectItem) bool { return item.ID == operation.ItemID })
	if itemIndex < 0 {
		return ErrInvalidInput
	}
	item := &document.Items[itemIndex]
	switch operation.Type {
	case "add":
		if operation.Position > len(item.Segments) {
			return ErrInvalidInput
		}
		segmentID, err := randomIdentifier("s_", 18)
		if err != nil {
			return err
		}
		operation.Segment.ID = segmentID
		item.Segments = append(item.Segments, model.Segment{})
		copy(item.Segments[operation.Position+1:], item.Segments[operation.Position:])
		item.Segments[operation.Position] = operation.Segment
	case "adjust":
		index := slices.IndexFunc(item.Segments, func(segment model.Segment) bool { return segment.ID == operation.SegmentID })
		if index < 0 {
			return ErrInvalidInput
		}
		item.Segments[index] = operation.Segment
	case "remove":
		index := slices.IndexFunc(item.Segments, func(segment model.Segment) bool { return segment.ID == operation.SegmentID })
		if index < 0 {
			return ErrInvalidInput
		}
		item.Segments = append(item.Segments[:index], item.Segments[index+1:]...)
	case "reorder":
		ordered := make([]model.Segment, 0, len(item.Segments))
		for _, id := range operation.SegmentIDs {
			index := slices.IndexFunc(item.Segments, func(segment model.Segment) bool { return segment.ID == id })
			if index < 0 {
				return ErrInvalidInput
			}
			ordered = append(ordered, item.Segments[index])
		}
		if len(ordered) != len(item.Segments) {
			return ErrInvalidInput
		}
		item.Segments = ordered
	}
	return nil
}

func projectMedia(ctx context.Context, project projects.Project, media MediaReader) ([]MediaResource, error) {
	resources := make([]MediaResource, 0, len(project.Items))
	for _, item := range project.Items {
		media, err := media.Get(ctx, item.MediaID)
		if err != nil {
			return nil, err
		}
		resources = append(resources, MediaResource{ID: media.ID, RootID: media.RootID})
	}
	return resources, nil
}

func projectIDArgument(raw json.RawMessage) (string, error) {
	var args struct {
		ID string `json:"id"`
	}
	if err := decodeToolArguments(raw, &args); err != nil || args.ID == "" || !validProjectID(args.ID) {
		return "", ErrInvalidInput
	}
	return args.ID, nil
}

func projectResult(project projects.Project) map[string]any {
	return map[string]any{"id": project.ID, "revision": project.Revision, "schemaVersion": project.SchemaVersion, "name": project.Name, "items": project.Items, "updatedAt": project.UpdatedAt}
}

func validProjectID(value string) bool {
	return value == "" || strings.HasPrefix(value, "p_") && validSafeIdentifier(value)
}

func validProjectName(value string) bool {
	return utf8.ValidString(value) && strings.TrimSpace(value) != "" && utf8.RuneCountInString(value) <= 200 && strings.IndexFunc(value, unicode.IsControl) < 0
}

func validSegmentIDs(ids []string) bool {
	seen := make(map[string]struct{}, len(ids))
	for _, id := range ids {
		if !validSafeIdentifier(id) {
			return false
		}
		if _, ok := seen[id]; ok {
			return false
		}
		seen[id] = struct{}{}
	}
	return true
}

func projectListSchema() map[string]any {
	return map[string]any{"type": "object", "additionalProperties": false, "properties": map[string]any{"cursor": map[string]any{"type": "string"}, "limit": map[string]any{"type": "integer", "minimum": 1, "maximum": projectPageLimit}}}
}

func projectGetSchema() map[string]any {
	return map[string]any{"type": "object", "additionalProperties": false, "required": []string{"id"}, "properties": map[string]any{"id": map[string]any{"type": "string"}}}
}

func projectCreateSchema() map[string]any {
	return map[string]any{"type": "object", "additionalProperties": false, "required": []string{"name", "mediaIds"}, "properties": map[string]any{"name": map[string]any{"type": "string", "maxLength": 200}, "mediaIds": map[string]any{"type": "array", "minItems": 1, "maxItems": projectMediaLimit, "items": map[string]any{"type": "string"}}, "commandKey": map[string]any{"type": "string", "maxLength": 128, "pattern": "^[A-Za-z0-9_-]{1,128}$"}}}
}

func cutlistUpdateSchema() map[string]any {
	return map[string]any{"type": "object", "additionalProperties": false, "required": []string{"projectId", "expectedRevision", "operations"}, "properties": map[string]any{
		"projectId": map[string]any{"type": "string"}, "expectedRevision": map[string]any{"type": "integer", "minimum": 1}, "operations": map[string]any{"type": "array", "minItems": 1, "maxItems": cutlistOpLimit, "items": map[string]any{"type": "object"}}, "commandKey": map[string]any{"type": "string", "maxLength": 128, "pattern": "^[A-Za-z0-9_-]{1,128}$"},
	}}
}
