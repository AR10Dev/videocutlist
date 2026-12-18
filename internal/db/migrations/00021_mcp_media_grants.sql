-- +goose Up
CREATE TABLE mcp_media_grants (
    verifier TEXT PRIMARY KEY CHECK (length(verifier) = 64),
    credential_id TEXT NOT NULL,
    kind TEXT NOT NULL CHECK (kind IN ('preview', 'export')),
    resource_id TEXT NOT NULL,
    artifact_key TEXT NOT NULL,
    artifact_name TEXT NOT NULL,
    position INTEGER NOT NULL,
    center_ms INTEGER NOT NULL,
    before_ms INTEGER NOT NULL,
    after_ms INTEGER NOT NULL,
    mute INTEGER NOT NULL CHECK (mute IN (0, 1)),
    artifact_id TEXT NOT NULL,
    artifact_size INTEGER NOT NULL CHECK (artifact_size > 0),
    artifact_mtime INTEGER NOT NULL,
    artifact_mode INTEGER NOT NULL,
    created_at TEXT NOT NULL,
    expires_at TEXT NOT NULL,
    FOREIGN KEY (credential_id) REFERENCES mcp_credentials (id) ON DELETE CASCADE
);
CREATE INDEX mcp_media_grants_expiry ON mcp_media_grants (expires_at);

-- +goose Down
DROP TABLE mcp_media_grants;
