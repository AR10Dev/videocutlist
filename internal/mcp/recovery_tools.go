package mcp

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"strings"
	"time"

	jobqueue "videocutlist/internal/jobs/model"
)

const (
	recoveryPageDefault = 25
	recoveryPageLimit   = 100
	recoveryCursorLimit = 512
)

// RecoveryJobRepository exposes only bounded credential-owned recovery pages.
type RecoveryJobRepository interface {
	ListCredentialRecoveryJobs(context.Context, string, string, string, int) ([]jobqueue.Job, error)
}

// RecoveryTools provides bounded, credential-owned MCP recovery listings.
func RecoveryTools(proposals *ProposalService, jobs RecoveryJobRepository) []Tool {
	if proposals == nil || proposals.Credentials == nil || jobs == nil {
		return nil
	}
	return []Tool{
		{
			Name: "list_jobs", Description: "List this credential's current-scope detection and export jobs.", Permission: PermissionJobsRead,
			InputSchema: recoveryListSchema(),
			Resource: func(ctx Context, raw json.RawMessage) (Resource, error) {
				_, err := recoveryListArguments(raw, ctx.Credential.ID, "j_")
				return Resource{}, err
			},
			Call: func(ctx Context, raw json.RawMessage) (ToolResult, error) {
				args, err := recoveryListArguments(raw, ctx.Credential.ID, "j_")
				if err != nil {
					return ToolResult{}, err
				}
				return listRecoveryJobs(ctx, proposals, jobs, args)
			},
		},
		{
			Name: "list_export_proposals", Description: "List this credential's current-scope pending export proposals, including their expiry times.", Permission: PermissionExportsRun,
			InputSchema: recoveryListSchema(),
			Resource: func(ctx Context, raw json.RawMessage) (Resource, error) {
				_, err := recoveryListArguments(raw, ctx.Credential.ID, "ep_")
				return Resource{}, err
			},
			Call: func(ctx Context, raw json.RawMessage) (ToolResult, error) {
				args, err := recoveryListArguments(raw, ctx.Credential.ID, "ep_")
				if err != nil {
					return ToolResult{}, err
				}
				return listRecoveryProposals(ctx, proposals, args)
			},
		},
	}
}

type recoveryListArgs struct {
	Cursor string
	Limit  int
}

func recoveryListArguments(raw json.RawMessage, credentialID, idPrefix string) (recoveryListArgs, error) {
	if !validCredentialID(credentialID) {
		return recoveryListArgs{}, ErrInvalidInput
	}
	args := struct {
		Cursor *string `json:"cursor"`
		Limit  *int    `json:"limit"`
	}{Cursor: new(""), Limit: new(recoveryPageDefault)}
	if err := decodeToolArguments(raw, &args); err != nil || args.Cursor == nil || args.Limit == nil || *args.Limit < 1 || *args.Limit > recoveryPageLimit {
		return recoveryListArgs{}, ErrInvalidInput
	}
	if _, err := decodeRecoveryCursor(*args.Cursor, credentialID, idPrefix); err != nil {
		return recoveryListArgs{}, err
	}
	return recoveryListArgs{Cursor: *args.Cursor, Limit: *args.Limit}, nil
}

func listRecoveryJobs(ctx Context, proposals *ProposalService, jobs RecoveryJobRepository, args recoveryListArgs) (ToolResult, error) {
	position, err := decodeRecoveryCursor(args.Cursor, ctx.Credential.ID, "j_")
	if err != nil {
		return ToolResult{}, err
	}
	rows, err := jobs.ListCredentialRecoveryJobs(ctx.Request.Context(), ctx.Credential.ID, position.createdAt, position.id, args.Limit+1)
	if err != nil {
		return ToolResult{}, err
	}
	next := ""
	if len(rows) > args.Limit {
		next = encodeRecoveryCursor(ctx.Credential.ID, rows[args.Limit-1].CreatedAt.Format(time.RFC3339Nano), rows[args.Limit-1].ID)
		rows = rows[:args.Limit]
	}
	items := make([]map[string]any, 0, len(rows))
	for _, job := range rows {
		if job.CredentialID != ctx.Credential.ID || job.ProjectID == "" || job.Kind != jobqueue.JobExport && job.Kind != jobqueue.JobDetect || !strings.HasPrefix(job.ID, "j_") || !validSafeIdentifier(job.ID) {
			return ToolResult{}, ErrResourceDenied
		}
		var resource Resource
		if job.ProposalID != "" {
			proposal, lookupErr := proposals.Get(ctx.Request.Context(), job.ProposalID)
			if errors.Is(lookupErr, ErrProposalNotFound) || lookupErr == nil && proposal.CredentialID != ctx.Credential.ID {
				return ToolResult{}, ErrResourceDenied
			}
			if lookupErr != nil {
				return ToolResult{}, lookupErr
			}
			resource, err = proposals.recoveryResourceForProposal(ctx.Request.Context(), proposal)
		} else {
			resource, err = proposals.ResourceForProject(ctx.Request.Context(), job.ProjectID)
		}
		if err != nil {
			return ToolResult{}, err
		}
		if _, err := proposals.Credentials.AuthorizeCredential(ctx.Request.Context(), ctx.Credential.ID, PermissionJobsRead, resource); err != nil {
			return ToolResult{}, err
		}
		items = append(items, safeRecoveryJob(job))
	}
	result := map[string]any{"items": items}
	if next != "" {
		result["nextCursor"] = next
	}
	return ToolResult{Content: []ToolContent{{Type: "text", Text: "Jobs listed."}}, StructuredContent: result}, nil
}

func listRecoveryProposals(ctx Context, proposals *ProposalService, args recoveryListArgs) (ToolResult, error) {
	items, next, err := proposals.ListPendingForCredential(ctx.Request.Context(), ctx.Credential.ID, args.Cursor, args.Limit)
	if err != nil {
		return ToolResult{}, err
	}
	resultItems := make([]map[string]any, 0, len(items))
	for _, proposal := range items {
		if proposal.CredentialID != ctx.Credential.ID {
			return ToolResult{}, ErrResourceDenied
		}
		resource, err := proposals.recoveryResourceForProposal(ctx.Request.Context(), proposal)
		if err != nil {
			return ToolResult{}, err
		}
		if _, err := proposals.Credentials.AuthorizeCredential(ctx.Request.Context(), ctx.Credential.ID, PermissionExportsRun, resource); err != nil {
			return ToolResult{}, err
		}
		resultItems = append(resultItems, safeRecoveryProposal(proposal))
	}
	result := map[string]any{"items": resultItems}
	if next != nil {
		result["nextCursor"] = *next
	}
	return ToolResult{Content: []ToolContent{{Type: "text", Text: "Export proposals listed."}}, StructuredContent: result}, nil
}

func safeRecoveryJob(job jobqueue.Job) map[string]any {
	result := map[string]any{
		"id": job.ID, "type": job.Kind, "state": job.State,
		"createdAt": job.CreatedAt, "updatedAt": job.UpdatedAt,
	}
	if validSafeIdentifier(job.BatchID) {
		result["batchId"] = job.BatchID
	}
	if validSafeIdentifier(job.ProjectID) {
		result["projectId"] = job.ProjectID
	}
	if validSafeIdentifier(job.ProjectItemID) {
		result["projectItemId"] = job.ProjectItemID
	}
	if job.ErrorCode.Valid && safeRecoveryErrorCode(job.ErrorCode.String) {
		result["errorCode"] = job.ErrorCode.String
	}
	return result
}

func safeRecoveryErrorCode(value string) bool {
	if value == "" || len(value) > 64 {
		return false
	}
	for _, character := range value {
		if character < 'a' || character > 'z' {
			if character < '0' || character > '9' {
				if character != '_' {
					return false
				}
			}
		}
	}
	return true
}

func safeRecoveryProposal(proposal ExportProposal) map[string]any {
	result := map[string]any{
		"id": proposal.ID, "projectRevision": proposal.ProjectRevision,
		"allowed": proposal.Allowed, "requiresReencoding": proposal.RequiresReencoding,
		"accuracy": proposal.Accuracy, "destinationId": proposal.DestinationID,
		"status": "pending", "expiresAt": proposal.ExpiresAt, "createdAt": proposal.CreatedAt,
	}
	if proposal.ProjectID != "" {
		result["projectId"] = proposal.ProjectID
	}
	if proposal.MediaID != "" {
		result["mediaId"] = proposal.MediaID
	}
	return result
}

func recoveryListSchema() map[string]any {
	return map[string]any{
		"type": "object", "additionalProperties": false,
		"properties": map[string]any{
			"cursor": map[string]any{"type": "string", "maxLength": recoveryCursorLimit},
			"limit":  map[string]any{"type": "integer", "minimum": 1, "maximum": recoveryPageLimit},
		},
	}
}

type recoveryCursor struct {
	createdAt string
	id        string
}

func encodeRecoveryCursor(credentialID, createdAt, id string) string {
	return base64.RawURLEncoding.EncodeToString([]byte(credentialID + "\x00" + createdAt + "\x00" + id))
}

func decodeRecoveryCursor(value, credentialID, idPrefix string) (recoveryCursor, error) {
	if value == "" {
		return recoveryCursor{}, nil
	}
	if len(value) > recoveryCursorLimit || !validCredentialID(credentialID) {
		return recoveryCursor{}, ErrInvalidInput
	}
	raw, err := base64.RawURLEncoding.DecodeString(value)
	if err != nil || base64.RawURLEncoding.EncodeToString(raw) != value {
		return recoveryCursor{}, ErrInvalidInput
	}
	owner, remainder, ok := strings.Cut(string(raw), "\x00")
	if !ok {
		return recoveryCursor{}, ErrInvalidInput
	}
	if owner != credentialID {
		return recoveryCursor{}, ErrResourceDenied
	}
	createdAt, id, ok := strings.Cut(remainder, "\x00")
	if !ok || !strings.HasPrefix(id, idPrefix) || !validSafeIdentifier(id) {
		return recoveryCursor{}, ErrInvalidInput
	}
	if _, err := time.Parse(time.RFC3339Nano, createdAt); err != nil {
		return recoveryCursor{}, ErrInvalidInput
	}
	return recoveryCursor{createdAt: createdAt, id: id}, nil
}
