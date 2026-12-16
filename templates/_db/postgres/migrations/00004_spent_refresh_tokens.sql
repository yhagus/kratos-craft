-- +goose Up
CREATE TABLE spent_refresh_tokens (
    digest bytea PRIMARY KEY CHECK (octet_length(digest) = 32),
    session_id uuid NOT NULL REFERENCES sessions(id) ON DELETE CASCADE
);
CREATE INDEX spent_refresh_session_idx ON spent_refresh_tokens(session_id);

-- +goose Down
DROP TABLE spent_refresh_tokens;
