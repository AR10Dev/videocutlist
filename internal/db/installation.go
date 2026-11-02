package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
)

// InstallationStore persists the opaque identity of this database installation.
type InstallationStore struct{ db *sql.DB }

func NewInstallationStore(db *sql.DB) (*InstallationStore, error) {
	if db == nil {
		return nil, errors.New("installation database is required")
	}
	return &InstallationStore{db: db}, nil
}

// GetOrCreate preserves the first identity stored for this database.
func (s *InstallationStore) GetOrCreate(ctx context.Context, candidate string) (string, error) {
	_, err := s.db.ExecContext(ctx, `INSERT OR IGNORE INTO installation_identity (singleton, installation_id) VALUES (1, ?)`, candidate)
	if err != nil {
		return "", fmt.Errorf("persist installation identity: %w", err)
	}
	return s.get(ctx)
}

// Reidentify replaces the database identity after an operator clones the database.
func (s *InstallationStore) Reidentify(ctx context.Context, identity string) (string, error) {
	_, err := s.db.ExecContext(ctx, `INSERT INTO installation_identity (singleton, installation_id) VALUES (1, ?)
		ON CONFLICT(singleton) DO UPDATE SET installation_id = excluded.installation_id`, identity)
	if err != nil {
		return "", fmt.Errorf("reidentify installation: %w", err)
	}
	return s.get(ctx)
}

func (s *InstallationStore) get(ctx context.Context) (string, error) {
	var identity string
	if err := s.db.QueryRowContext(ctx, `SELECT installation_id FROM installation_identity WHERE singleton = 1`).Scan(&identity); err != nil {
		return "", fmt.Errorf("read installation identity: %w", err)
	}
	return identity, nil
}
