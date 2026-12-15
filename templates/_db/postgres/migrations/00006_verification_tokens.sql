-- +goose Up
-- Single-use tokens mailed to prove mailbox ownership. Only SHA-256 digests
-- are stored; issuing a token replaces the user's others of the same purpose.
CREATE TABLE verification_tokens (
    digest bytea PRIMARY KEY CHECK (octet_length(digest) = 32),
    user_id uuid NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    purpose text NOT NULL CHECK (purpose IN ('email_verification', 'password_reset')),
    expires_at timestamptz NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX verification_tokens_user_purpose_idx ON verification_tokens (user_id, purpose);

-- +goose Down
DROP TABLE verification_tokens;
