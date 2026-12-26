package projects

import (
	"context"
	"encoding/json/v2"

	store "videocutlist/internal/db"
	jobmodel "videocutlist/internal/jobs/model"
	"videocutlist/internal/projects/model"
)

type StoreRepository struct{ Store *store.ProjectStore }

func (p StoreRepository) List(ctx context.Context, cursor string, limit int) ([]ProjectSummary, *string, error) {
	items, next, err := p.Store.List(ctx, cursor, limit)
	if err != nil {
		return nil, nil, err
	}
	summaries := make([]ProjectSummary, len(items))
	for i, item := range items {
		summaries[i] = ProjectSummary{ID: item.ID, Name: item.Name, Revision: item.Revision, UpdatedAt: item.UpdatedAt}
	}
	return summaries, next, nil
}
func (p StoreRepository) Get(ctx context.Context, id string) (ProjectRecord, error) {
	record, err := p.Store.Get(ctx, id)
	if err != nil {
		return ProjectRecord{}, err
	}
	return decodeProjectRecord(record)
}
func (p StoreRepository) Revision(ctx context.Context, id string, revision int64) (ProjectRecord, error) {
	record, err := p.Store.Revision(ctx, id, revision)
	if err != nil {
		return ProjectRecord{}, err
	}
	return decodeProjectRecord(record)
}

func (p StoreRepository) Save(ctx context.Context, id string, revision int64, document model.Document) (ProjectRecord, error) {
	documentJSON, err := encodeProjectDocument(document)
	if err != nil {
		return ProjectRecord{}, err
	}
	record, err := p.Store.Save(ctx, id, revision, documentJSON)
	if err != nil {
		return ProjectRecord{}, err
	}
	return decodeProjectRecord(record)
}

func (p StoreRepository) LookupCommand(ctx context.Context, command jobmodel.CommandAdmission) (Project, bool, error) {
	record, found, err := p.Store.LookupCommand(ctx, command)
	if err != nil || !found {
		return Project{}, found, err
	}
	decoded, err := decodeProjectRecord(record)
	if err != nil {
		return Project{}, false, err
	}
	return Project{ID: record.ID, Document: decoded.Document, Revision: decoded.Revision, UpdatedAt: decoded.UpdatedAt}, true, nil
}

func (p StoreRepository) SaveCommand(ctx context.Context, id string, revision int64, document model.Document, command jobmodel.CommandAdmission) (Project, bool, error) {
	documentJSON, err := encodeProjectDocument(document)
	if err != nil {
		return Project{}, false, err
	}
	record, replayed, err := p.Store.SaveCommand(ctx, id, revision, documentJSON, command)
	if err != nil {
		return Project{}, false, err
	}
	decoded, err := decodeProjectRecord(record)
	if err != nil {
		return Project{}, false, err
	}
	return Project{ID: record.ID, Document: decoded.Document, Revision: decoded.Revision, UpdatedAt: decoded.UpdatedAt}, replayed, nil
}

func encodeProjectDocument(document model.Document) (string, error) {
	data, err := json.Marshal(document)
	if err != nil {
		return "", err
	}
	return string(data), nil
}

func decodeProjectRecord(record store.ProjectRecord) (ProjectRecord, error) {
	var document model.Document
	if err := json.Unmarshal([]byte(record.DocumentJSON), &document); err != nil {
		return ProjectRecord{}, err
	}
	return ProjectRecord{Document: document, Revision: record.Revision, UpdatedAt: record.UpdatedAt}, nil
}
