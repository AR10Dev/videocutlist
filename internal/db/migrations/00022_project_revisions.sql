-- +goose Up
CREATE TABLE project_revisions (
    project_id TEXT NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
    revision INTEGER NOT NULL,
    document_json TEXT NOT NULL,
    updated_at TEXT NOT NULL,
    PRIMARY KEY (project_id, revision)
);

-- +goose StatementBegin
CREATE TRIGGER retain_project_revision AFTER UPDATE OF revision ON projects
WHEN NEW.revision > OLD.revision
BEGIN
    INSERT INTO project_revisions VALUES (OLD.id, OLD.revision, OLD.document_json, OLD.updated_at);
    DELETE FROM project_revisions WHERE project_id = NEW.id AND revision < NEW.revision - 25;
END;
-- +goose StatementEnd

-- +goose Down
DROP TRIGGER retain_project_revision;
DROP TABLE project_revisions;
