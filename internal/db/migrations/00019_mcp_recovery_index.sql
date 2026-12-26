-- +goose Up
CREATE INDEX jobs_mcp_recovery ON jobs (credential_id, created_at DESC, id DESC) WHERE credential_id IS NOT NULL;

-- +goose Down
DROP INDEX jobs_mcp_recovery;
