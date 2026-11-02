// Package store persists project documents in SQLite through database/sql.
package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"videocutlist/internal/jobs/model"
)

var (
	ErrProjectNotFound  = errors.New("project not found")
	ErrRevisionConflict = errors.New("project revision conflict")
)

type ProjectRecord struct {
	ID           string
	Revision     int64
	DocumentJSON string
	CreatedAt    time.Time
	UpdatedAt    time.Time
}

type ProjectSummary struct {
	ID        string
	Name      string
	Revision  int64
	UpdatedAt time.Time
}

type ProjectStore struct{ db *sql.DB }

func NewProjectStore(db *sql.DB) (*ProjectStore, error) {
	if db == nil {
		return nil, errors.New("project database is required")
	}
	return &ProjectStore{db: db}, nil
}

func (s *ProjectStore) List(ctx context.Context, cursor string, limit int) (projects []ProjectSummary, next *string, err error) {
	if limit <= 0 {
		limit = 50
	}
	if limit > 100 {
		limit = 100
	}
	rows, err := s.db.QueryContext(ctx, `SELECT id, revision, document_json, updated_at FROM projects WHERE id > ? ORDER BY id LIMIT ?`, cursor, limit+1)
	if err != nil {
		return nil, nil, err
	}
	rowsClosed := false
	closeRows := func() error {
		if rowsClosed {
			return nil
		}
		rowsClosed = true
		return rows.Close()
	}
	defer func() {
		if closeErr := closeRows(); closeErr != nil {
			err = errors.Join(err, fmt.Errorf("close project list rows: %w", closeErr))
		}
	}()
	projects = []ProjectSummary{}
	for rows.Next() {
		var summary ProjectSummary
		var documentJSON, updated string
		if err := rows.Scan(&summary.ID, &summary.Revision, &documentJSON, &updated); err != nil {
			return nil, nil, err
		}
		var document struct {
			Name string `json:"name"`
		}
		if err := json.Unmarshal([]byte(documentJSON), &document); err != nil {
			return nil, nil, fmt.Errorf("decode project: %w", err)
		}
		summary.Name = document.Name
		if summary.UpdatedAt, err = time.Parse(time.RFC3339Nano, updated); err != nil {
			return nil, nil, err
		}
		if len(projects) == limit {
			nextID := projects[len(projects)-1].ID
			if closeErr := closeRows(); closeErr != nil {
				return nil, nil, fmt.Errorf("close project list rows: %w", closeErr)
			}
			return projects, &nextID, nil
		}
		projects = append(projects, summary)
	}
	if err := rows.Err(); err != nil {
		return nil, nil, err
	}
	if closeErr := closeRows(); closeErr != nil {
		return nil, nil, fmt.Errorf("close project list rows: %w", closeErr)
	}
	return projects, nil, nil
}

func (s *ProjectStore) Get(ctx context.Context, id string) (ProjectRecord, error) {
	row := s.db.QueryRowContext(ctx, `SELECT id, revision, document_json, created_at, updated_at
FROM projects WHERE id = ?`, id)
	record, err := scanProject(row)
	if errors.Is(err, sql.ErrNoRows) {
		return ProjectRecord{}, ErrProjectNotFound
	}
	return record, err
}

// Save creates at revision zero and otherwise conditionally increments revision.
// The mutation and returned row share one transaction so a successful save can
// never report another writer's revision or fail after the write committed.
func (s *ProjectStore) Save(ctx context.Context, id string, expectedRevision int64, documentJSON string) (record ProjectRecord, err error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return ProjectRecord{}, err
	}
	defer func() {
		if rollbackErr := tx.Rollback(); rollbackErr != nil && !errors.Is(rollbackErr, sql.ErrTxDone) {
			err = errors.Join(err, fmt.Errorf("rollback project save: %w", rollbackErr))
		}
	}()
	record, err = s.SaveTx(ctx, tx, id, expectedRevision, documentJSON)
	if err != nil {
		return ProjectRecord{}, err
	}
	return record, tx.Commit()
}

// SaveTx persists a project mutation inside the supplied transaction without
// committing it. The caller owns the transaction boundary.
func (s *ProjectStore) SaveTx(ctx context.Context, tx *sql.Tx, id string, expectedRevision int64, documentJSON string) (record ProjectRecord, err error) {
	if tx == nil || id == "" || expectedRevision < 0 {
		return ProjectRecord{}, errors.New("project transaction, id, and revision are required")
	}
	now := time.Now().UTC().Format(time.RFC3339Nano)
	if expectedRevision == 0 {
		if _, err := tx.ExecContext(ctx, `INSERT INTO projects
(id, revision, document_json, created_at, updated_at) VALUES (?, 1, ?, ?, ?)`, id, documentJSON, now, now); err != nil {
			if _, existingErr := s.getTx(tx, id); existingErr == nil {
				return ProjectRecord{}, ErrRevisionConflict
			} else if !errors.Is(existingErr, ErrProjectNotFound) {
				return ProjectRecord{}, existingErr
			}
			return ProjectRecord{}, fmt.Errorf("create project: %w", err)
		}
	} else {
		result, err := tx.ExecContext(ctx, `UPDATE projects SET revision = revision + 1, document_json = ?, updated_at = ?
WHERE id = ? AND revision = ?`, documentJSON, now, id, expectedRevision)
		if err != nil {
			return ProjectRecord{}, fmt.Errorf("update project: %w", err)
		}
		affected, err := result.RowsAffected()
		if err != nil {
			return ProjectRecord{}, err
		}
		if affected != 1 {
			if _, existingErr := s.getTx(tx, id); existingErr == nil {
				return ProjectRecord{}, ErrRevisionConflict
			} else if !errors.Is(existingErr, ErrProjectNotFound) {
				return ProjectRecord{}, existingErr
			}
			return ProjectRecord{}, ErrProjectNotFound
		}
	}
	return s.getTx(tx, id)
}

// LookupCommand returns a previously committed project command receipt.
func (s *ProjectStore) LookupCommand(ctx context.Context, command model.CommandAdmission) (ProjectRecord, bool, error) {
	receipt, found, err := lookupCommandReceipt(ctx, s.db, command)
	if err != nil || !found {
		return ProjectRecord{}, found, err
	}
	if len(receipt.ResourceIDs) != 1 || receipt.ResourceIDs[0] != command.Target {
		return ProjectRecord{}, false, errors.New("invalid stored project command receipt")
	}
	record, err := s.Get(ctx, receipt.ResourceIDs[0])
	return record, true, err
}

// SaveCommand atomically saves a project revision and its durable command receipt.
func (s *ProjectStore) SaveCommand(ctx context.Context, id string, expectedRevision int64, documentJSON string, command model.CommandAdmission) (record ProjectRecord, replayed bool, err error) {
	if id == "" || command.Target != id {
		return ProjectRecord{}, false, errors.New("project command target must match project ID")
	}
	if err := model.ValidateCommandAdmission(command); err != nil {
		return ProjectRecord{}, false, err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return ProjectRecord{}, false, err
	}
	defer func() {
		if rollbackErr := tx.Rollback(); rollbackErr != nil && !errors.Is(rollbackErr, sql.ErrTxDone) {
			err = errors.Join(err, fmt.Errorf("rollback project command: %w", rollbackErr))
		}
	}()
	receipt, found, err := lookupCommandReceipt(ctx, tx, command)
	if err != nil {
		return ProjectRecord{}, false, err
	}
	if found {
		if len(receipt.ResourceIDs) != 1 || receipt.ResourceIDs[0] != id {
			return ProjectRecord{}, false, errors.New("invalid stored project command receipt")
		}
		record, err = s.getTx(tx, id)
		if err != nil {
			return ProjectRecord{}, false, err
		}
		if err := tx.Commit(); err != nil {
			return ProjectRecord{}, false, err
		}
		return record, true, nil
	}
	record, err = s.SaveTx(ctx, tx, id, expectedRevision, documentJSON)
	if err != nil {
		return ProjectRecord{}, false, err
	}
	if err := insertCommandReceipt(ctx, tx, command, []string{id}); err != nil {
		return ProjectRecord{}, false, err
	}
	if err := tx.Commit(); err != nil {
		return ProjectRecord{}, false, err
	}
	return record, false, nil
}

func (s *ProjectStore) getTx(tx *sql.Tx, id string) (ProjectRecord, error) {
	row := tx.QueryRow(`SELECT id, revision, document_json, created_at, updated_at FROM projects WHERE id = ?`, id)
	record, err := scanProject(row)
	if errors.Is(err, sql.ErrNoRows) {
		return ProjectRecord{}, ErrProjectNotFound
	}
	return record, err
}

func scanProject(row rowScanner) (ProjectRecord, error) {
	var record ProjectRecord
	var created, updated string
	if err := row.Scan(&record.ID, &record.Revision, &record.DocumentJSON, &created, &updated); err != nil {
		return ProjectRecord{}, err
	}
	var err error
	if record.CreatedAt, err = time.Parse(time.RFC3339Nano, created); err != nil {
		return ProjectRecord{}, err
	}
	if record.UpdatedAt, err = time.Parse(time.RFC3339Nano, updated); err != nil {
		return ProjectRecord{}, err
	}
	return record, nil
}
