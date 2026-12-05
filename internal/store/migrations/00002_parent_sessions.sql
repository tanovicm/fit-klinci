-- Parent login sessions (Phase 2). Parents log in with a one-time code sent to their phone.

-- +goose Up
CREATE TABLE parent_sessions (
    token_hash TEXT PRIMARY KEY,
    parent_id  INTEGER NOT NULL REFERENCES parents(id) ON DELETE CASCADE,
    expires_at TIMESTAMP NOT NULL,
    created_at TIMESTAMP NOT NULL
);
CREATE INDEX parent_sessions_parent_idx ON parent_sessions(parent_id);

-- +goose Down
DROP TABLE parent_sessions;
