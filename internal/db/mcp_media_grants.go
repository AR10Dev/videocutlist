package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
)

var ErrMCPMediaGrantNotFound = errors.New("mcp media grant not found")

// MCPMediaGrantRecord stores only a grant verifier and its artifact binding.
type MCPMediaGrantRecord struct {
	Verifier      string
	CredentialID  string
	Kind          string
	ResourceID    string
	ArtifactKey   string
	ArtifactName  string
	Position      int
	CenterMS      int64
	BeforeMS      int64
	AfterMS       int64
	Mute          bool
	ArtifactID    string
	ArtifactSize  int64
	ArtifactMtime int64
	ArtifactMode  int64
	CreatedAt     string
	ExpiresAt     string
}

func (s *MCPStorage) CreateMediaGrant(ctx context.Context, record MCPMediaGrantRecord) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin mcp media grant: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.ExecContext(ctx, `DELETE FROM mcp_media_grants WHERE expires_at <= ?`, record.CreatedAt); err != nil {
		return fmt.Errorf("remove expired mcp media grants: %w", err)
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO mcp_media_grants
(verifier, credential_id, kind, resource_id, artifact_key, artifact_name, position, center_ms, before_ms, after_ms, mute, artifact_id, artifact_size, artifact_mtime, artifact_mode, created_at, expires_at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		record.Verifier, record.CredentialID, record.Kind, record.ResourceID, record.ArtifactKey, record.ArtifactName,
		record.Position, record.CenterMS, record.BeforeMS, record.AfterMS, record.Mute, record.ArtifactID,
		record.ArtifactSize, record.ArtifactMtime, record.ArtifactMode, record.CreatedAt, record.ExpiresAt)
	if err != nil {
		return fmt.Errorf("create mcp media grant: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit mcp media grant: %w", err)
	}
	return nil
}

func (s *MCPStorage) GetMediaGrant(ctx context.Context, verifier string) (MCPMediaGrantRecord, error) {
	var record MCPMediaGrantRecord
	err := s.db.QueryRowContext(ctx, `SELECT verifier, credential_id, kind, resource_id, artifact_key, artifact_name, position, center_ms, before_ms, after_ms, mute, artifact_id, artifact_size, artifact_mtime, artifact_mode, created_at, expires_at
FROM mcp_media_grants WHERE verifier = ?`, verifier).Scan(
		&record.Verifier, &record.CredentialID, &record.Kind, &record.ResourceID, &record.ArtifactKey, &record.ArtifactName,
		&record.Position, &record.CenterMS, &record.BeforeMS, &record.AfterMS, &record.Mute, &record.ArtifactID,
		&record.ArtifactSize, &record.ArtifactMtime, &record.ArtifactMode, &record.CreatedAt, &record.ExpiresAt)
	if errors.Is(err, sql.ErrNoRows) {
		return MCPMediaGrantRecord{}, ErrMCPMediaGrantNotFound
	}
	if err != nil {
		return MCPMediaGrantRecord{}, fmt.Errorf("get mcp media grant: %w", err)
	}
	return record, nil
}
