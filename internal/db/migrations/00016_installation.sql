-- +goose Up
CREATE TABLE installation_identity (
    singleton INTEGER PRIMARY KEY CHECK (singleton = 1),
    installation_id TEXT NOT NULL UNIQUE CHECK (length(installation_id) = 37)
);

-- +goose Down
DROP TABLE installation_identity;
