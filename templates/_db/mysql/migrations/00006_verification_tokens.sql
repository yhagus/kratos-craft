-- +goose Up
-- Single-use tokens mailed to prove mailbox ownership. Only SHA-256 digests
-- are stored; issuing a token replaces the user's others of the same purpose.
CREATE TABLE verification_tokens (
    digest VARBINARY(32) PRIMARY KEY CHECK (length(digest) = 32),
    user_id CHAR(36) CHARACTER SET ascii COLLATE ascii_general_ci NOT NULL,
    purpose VARCHAR(32) NOT NULL CHECK (purpose IN ('email_verification', 'password_reset')),
    expires_at DATETIME(6) NOT NULL,
    created_at DATETIME(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6),
    INDEX verification_tokens_user_purpose_idx (user_id, purpose),
    FOREIGN KEY (user_id) REFERENCES users(id) ON DELETE CASCADE
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_bin;

-- +goose Down
DROP TABLE verification_tokens;
