package store

import (
	"context"
	"database/sql"
	"encoding/json/v2"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"time"

	"videocutlist/internal/library/media/index"
)

var ErrMediaNotFound = index.ErrNotFound

type MediaStore struct{ db *sql.DB }

func NewMediaStore(db *sql.DB) (*MediaStore, error) {
	if db == nil {
		return nil, errors.New("media database is required")
	}
	return &MediaStore{db: db}, nil
}

func (s *MediaStore) Sync(ctx context.Context, alias string, records []index.Record) (err error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer rollbackTransaction(tx, "rollback media sync", &err)
	now := time.Now().UTC().Format(time.RFC3339Nano)
	if _, err := tx.ExecContext(ctx, `UPDATE media SET available = 0, updated_at = ? WHERE root_alias = ?`, now, alias); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE media_folders SET available = 0 WHERE root_alias = ?`, alias); err != nil {
		return err
	}
	type storedFolder struct{ parent, label string }
	folders := make(map[string]storedFolder)
	for _, record := range records {
		relative := filepath.ToSlash(record.RelativePath)
		parentID := ""
		start := 0
		for i := range len(relative) {
			if relative[i] != '/' {
				continue
			}
			id := index.FolderID(alias, relative[:i])
			folders[id] = storedFolder{parent: parentID, label: relative[start:i]}
			parentID = id
			start = i + 1
		}
		metadata, err := json.Marshal(record.Metadata)
		if err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, `
INSERT INTO media (id, root_alias, relative_path, parent_folder_id, size_bytes, mtime_ns, metadata_json, available, created_at, updated_at)
VALUES (?, ?, ?, ?, ?, ?, ?, 1, ?, ?)
ON CONFLICT(root_alias, relative_path) DO UPDATE SET
 id=excluded.id, parent_folder_id=excluded.parent_folder_id,
 size_bytes=excluded.size_bytes, mtime_ns=excluded.mtime_ns,
 metadata_json=excluded.metadata_json, available=1, updated_at=excluded.updated_at`,
			record.ID, alias, record.RelativePath, parentID, record.SizeBytes, record.MtimeNS, string(metadata), now, now)
		if err != nil {
			return err
		}
	}
	for id, folder := range folders {
		if _, err := tx.ExecContext(ctx, `
INSERT INTO media_folders (id, root_alias, parent_folder_id, label, available)
VALUES (?, ?, ?, ?, 1)
ON CONFLICT(id) DO UPDATE SET
 root_alias=excluded.root_alias, parent_folder_id=excluded.parent_folder_id,
 label=excluded.label, available=1`,
			id, alias, folder.parent, folder.label); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func (s *MediaStore) RemoveRoots(ctx context.Context, aliases []string) (err error) {
	if len(aliases) == 0 {
		return nil
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer rollbackTransaction(tx, "rollback media root removal", &err)
	now := time.Now().UTC().Format(time.RFC3339Nano)
	for _, alias := range aliases {
		if _, err := tx.ExecContext(ctx, `UPDATE media SET available = 0, updated_at = ? WHERE root_alias = ?`, now, alias); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `UPDATE media_folders SET available = 0 WHERE root_alias = ?`, alias); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func (s *MediaStore) ReconcileRoots(ctx context.Context, configured map[string]string) error {
	rows, err := s.db.QueryContext(ctx, `SELECT DISTINCT root_alias FROM media WHERE available = 1`)
	if err != nil {
		return err
	}
	var removed []string
	for rows.Next() {
		var alias string
		if err := rows.Scan(&alias); err != nil {
			_ = rows.Close()
			return err
		}
		if _, ok := configured[alias]; !ok {
			removed = append(removed, alias)
		}
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		return err
	}
	if err := rows.Close(); err != nil {
		return err
	}
	return s.RemoveRoots(ctx, removed)
}

const availableMedia = `SELECT id, root_alias, relative_path, size_bytes, mtime_ns, metadata_json FROM media WHERE available = 1`

func (s *MediaStore) Get(ctx context.Context, id string) (index.Record, error) {
	row := s.db.QueryRowContext(ctx, availableMedia+` AND id = ?`, id)
	record, err := scanMedia(row)
	if errors.Is(err, sql.ErrNoRows) {
		return index.Record{}, ErrMediaNotFound
	}
	return record, err
}

func (s *MediaStore) Browse(ctx context.Context, folderID, cursor string, limit int) (folders []index.Folder, items []index.Record, next string, err error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, nil, "", err
	}
	defer rollbackTransaction(tx, "rollback media browse", &err)

	folderRows, err := tx.QueryContext(ctx, `
SELECT id, label FROM media_folders
WHERE available = 1 AND parent_folder_id = ?
ORDER BY id`, folderID)
	if err != nil {
		return nil, nil, "", err
	}
	defer closeRows(folderRows, "close media folder rows", &err)
	for folderRows.Next() {
		var folder index.Folder
		if err = folderRows.Scan(&folder.ID, &folder.Label); err != nil {
			return nil, nil, "", err
		}
		folders = append(folders, folder)
	}
	if err = folderRows.Err(); err != nil {
		return nil, nil, "", err
	}

	items, next, err = mediaPage(ctx, tx, limit, "browse", ` AND parent_folder_id = ? AND id > ? ORDER BY id`, folderID, cursor)
	if err != nil {
		return nil, nil, "", err
	}
	if err = tx.Commit(); err != nil {
		return nil, nil, "", err
	}
	return folders, items, next, nil
}

func (s *MediaStore) List(ctx context.Context, cursor string, limit int) ([]index.Record, string, error) {
	return mediaPage(ctx, s.db, limit, "list", ` AND id > ? ORDER BY id`, cursor)
}

func mediaPage(ctx context.Context, db rowsQueryer, limit int, operation, filter string, args ...any) (items []index.Record, next string, err error) {
	if limit <= 0 {
		limit = 100
	}
	limit = min(limit, 500)
	rows, err := db.QueryContext(ctx, availableMedia+filter+` LIMIT ?`, append(args, limit+1)...)
	if err != nil {
		return nil, "", err
	}
	defer closeRows(rows, "close media "+operation+" rows", &err)
	for rows.Next() {
		if len(items) == limit {
			return items, items[limit-1].ID, nil
		}
		record, err := scanMedia(rows)
		if err != nil {
			return nil, "", err
		}
		items = append(items, record)
	}
	if err := rows.Err(); err != nil {
		return nil, "", err
	}
	return items, "", nil
}

func scanMedia(row rowScanner) (index.Record, error) {
	var record index.Record
	var metadataJSON string
	if err := row.Scan(&record.ID, &record.RootAlias, &record.RelativePath, &record.SizeBytes, &record.MtimeNS, &metadataJSON); err != nil {
		return index.Record{}, err
	}
	if err := json.Unmarshal([]byte(metadataJSON), &record.Metadata); err != nil {
		return index.Record{}, fmt.Errorf("decode media metadata: %w", err)
	}
	record.Name = fileName(record.RelativePath)
	return record, nil
}

func fileName(relative string) string {
	if _, name, ok := strings.CutLast(relative, "/"); ok {
		return name
	}
	return relative
}

var _ index.Catalog = (*MediaStore)(nil)
