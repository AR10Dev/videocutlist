package migrations

import (
	"context"
	"database/sql"
	"embed"
	"errors"
	"fmt"
	"io/fs"

	"github.com/pressly/goose/v3"
)

//go:embed *.sql
var schema embed.FS

func Apply(ctx context.Context, db *sql.DB) error {
	var legacy bool
	if err := db.QueryRowContext(ctx, `SELECT EXISTS (
		SELECT 1 FROM sqlite_master WHERE type = 'table' AND name NOT LIKE 'sqlite_%'
	) AND NOT EXISTS (
		SELECT 1 FROM sqlite_master WHERE type = 'table' AND name = 'goose_db_version'
	)`).Scan(&legacy); err != nil {
		return fmt.Errorf("inspect database schema: %w", err)
	}
	if legacy {
		return errors.New("unsupported pre-Goose database: keep the original files, back them up and use a new database path; see docs/runbooks/upgrade.md for project transfer")
	}
	// WAL persists in the file header, so enable it only after recognizing the database.
	if _, err := db.ExecContext(ctx, "PRAGMA journal_mode = WAL"); err != nil {
		return fmt.Errorf("enable WAL: %w", err)
	}
	return apply(ctx, db, schema)
}

func apply(ctx context.Context, db *sql.DB, migrations fs.FS) error {
	provider, err := goose.NewProvider(goose.DialectSQLite3, db, migrations)
	if err != nil {
		return fmt.Errorf("create migration provider: %w", err)
	}
	if _, err := provider.Up(ctx); err != nil {
		return fmt.Errorf("apply schema migrations: %w", err)
	}
	return nil
}
