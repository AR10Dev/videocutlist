package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"

	"videocutlist/internal/db/migrations"

	_ "modernc.org/sqlite"
)

// DatabaseURL keeps Windows drive letters in the SQLite URI path, not the host.
func DatabaseURL(absolutePath string) url.URL {
	path := "/" + strings.TrimPrefix(filepath.ToSlash(absolutePath), "/")
	return url.URL{Scheme: "file", Path: path}
}

type rowsQueryer interface {
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
}

type rowScanner interface{ Scan(...any) error }

func rollbackTransaction(tx *sql.Tx, operation string, err *error) {
	if rollbackErr := tx.Rollback(); rollbackErr != nil && !errors.Is(rollbackErr, sql.ErrTxDone) {
		*err = errors.Join(*err, fmt.Errorf("%s: %w", operation, rollbackErr))
	}
}

func closeRows(rows *sql.Rows, operation string, err *error) {
	if closeErr := rows.Close(); closeErr != nil {
		*err = errors.Join(*err, fmt.Errorf("%s: %w", operation, closeErr))
	}
}

const busyTimeoutMS = "5000"

func OpenDatabase(ctx context.Context, path string) (*sql.DB, error) {
	if path == "" {
		return nil, errors.New("database path is required")
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		return nil, fmt.Errorf("create database directory: %w", err)
	}
	absolutePath, err := filepath.Abs(path)
	if err != nil {
		return nil, fmt.Errorf("resolve database path: %w", err)
	}
	dsn := DatabaseURL(absolutePath)
	dsn.RawQuery = "_foreign_keys=on&_busy_timeout=" + busyTimeoutMS
	db, err := sql.Open("sqlite", dsn.String())
	if err != nil {
		return nil, fmt.Errorf("open database: %w", err)
	}
	db.SetMaxOpenConns(1)
	if err := migrations.Apply(ctx, db); err != nil {
		return nil, errors.Join(err, db.Close())
	}
	return db, nil
}
