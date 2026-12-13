package main

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log"
	"net/url"
	"os"
	"path/filepath"

	"videocutlist/internal/db"
	exporter "videocutlist/internal/export"
	jobqueue "videocutlist/internal/jobs"
	"videocutlist/internal/settings"
)

func runExportOwnershipCommand(ctx context.Context, command string) (runErr error) {
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	path, err := filepath.Abs(cfg.DatabasePath)
	if err != nil {
		return err
	}
	// Maintenance must use an existing installation, without creating or migrating its database.
	dsn := (&url.URL{Scheme: "file", Path: path, RawQuery: "mode=ro"}).String()
	database, err := sql.Open("sqlite", dsn)
	if err != nil {
		return err
	}
	defer func() { runErr = errors.Join(runErr, database.Close()) }()
	var installationID string
	if err := database.QueryRowContext(ctx, `SELECT installation_id FROM installation_identity WHERE singleton = 1`).Scan(&installationID); err != nil {
		return fmt.Errorf("read existing installation identity: %w", err)
	}
	if installationID == "" {
		return errors.New("existing installation identity is empty")
	}
	storage, err := store.NewJobStorage(database)
	if err != nil {
		return err
	}
	jobs, err := jobqueue.NewJobsStore(storage)
	if err != nil {
		return err
	}
	artifacts := exporter.NewArtifactStore(installationID)
	logger := log.New(os.Stdout, "", 0)
	if command == "export-backup-proof" {
		return artifacts.CaptureBackupProof(ctx, jobs, cfg.Destinations, logger)
	}
	return artifacts.RestoreOwnership(ctx, jobs, cfg.Destinations, logger)
}
