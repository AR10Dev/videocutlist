package store

import (
	"context"
	"errors"
	"fmt"
	"time"

	"videocutlist/internal/jobs/model"
)

const mcpRecoveryPageMaximum = 101

func (s *MCPStorage) ListCredentialRecoveryJobs(ctx context.Context, credentialID, cursorCreatedAt, cursorID string, limit int) (result []model.Job, err error) {
	if credentialID == "" || limit < 1 || limit > mcpRecoveryPageMaximum || (cursorCreatedAt == "") != (cursorID == "") {
		return nil, errors.New("invalid mcp recovery job page")
	}
	if cursorCreatedAt != "" {
		if _, err := time.Parse(time.RFC3339Nano, cursorCreatedAt); err != nil {
			return nil, errors.New("invalid mcp recovery job cursor")
		}
	}
	query := `SELECT ` + jobRecordColumns + ` FROM jobs
WHERE credential_id = ? AND kind IN ('export','detection')`
	args := []any{credentialID}
	if cursorID != "" {
		query += ` AND (created_at < ? OR (created_at = ? AND id < ?))`
		args = append(args, cursorCreatedAt, cursorCreatedAt, cursorID)
	}
	query += ` ORDER BY created_at DESC, id DESC LIMIT ?`
	args = append(args, limit)
	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("list mcp recovery jobs: %w", err)
	}
	defer func() {
		if closeErr := rows.Close(); closeErr != nil {
			err = errors.Join(err, fmt.Errorf("close mcp recovery job rows: %w", closeErr))
		}
	}()
	for rows.Next() {
		job, scanErr := scanJob(rows)
		if scanErr != nil {
			return nil, scanErr
		}
		result = append(result, job)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return result, nil
}

func (s *MCPStorage) ListPendingProposalsForCredential(ctx context.Context, credentialID, now, cursorCreatedAt, cursorID string, limit int) ([]MCPProposalPageEntry, error) {
	if credentialID == "" || limit < 1 || limit > mcpRecoveryPageMaximum || (cursorCreatedAt == "") != (cursorID == "") {
		return nil, errors.New("invalid mcp recovery proposal page")
	}
	if cursorCreatedAt != "" {
		if _, err := time.Parse(time.RFC3339Nano, cursorCreatedAt); err != nil {
			return nil, errors.New("invalid mcp recovery proposal cursor")
		}
	}
	return s.listPendingProposals(ctx, credentialID, now, cursorCreatedAt, cursorID, limit)
}
