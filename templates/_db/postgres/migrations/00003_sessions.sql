-- +goose Up
CREATE TABLE sessions (
    id uuid PRIMARY KEY,
    user_id uuid NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    user_agent text,
    ip text,
    created_at timestamptz NOT NULL,
    last_used_at timestamptz NOT NULL,
    expires_at timestamptz NOT NULL,
    revoked_at timestamptz,
    refresh_digest bytea UNIQUE CHECK (octet_length(refresh_digest) = 32),
    CHECK ((revoked_at IS NULL) = (refresh_digest IS NOT NULL))
);
CREATE INDEX sessions_user_idx ON sessions(user_id, created_at DESC);

-- +goose Down
DROP TABLE sessions;
