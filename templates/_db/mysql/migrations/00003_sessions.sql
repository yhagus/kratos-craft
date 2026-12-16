-- +goose Up
CREATE TABLE sessions (
    id CHAR(36) CHARACTER SET ascii COLLATE ascii_general_ci PRIMARY KEY,
    user_id CHAR(36) CHARACTER SET ascii COLLATE ascii_general_ci NOT NULL,
    user_agent TEXT,
    ip TEXT,
    created_at DATETIME(6) NOT NULL,
    last_used_at DATETIME(6) NOT NULL,
    expires_at DATETIME(6) NOT NULL,
    revoked_at DATETIME(6),
    refresh_digest VARBINARY(32) UNIQUE CHECK (length(refresh_digest) = 32),
    CHECK ((revoked_at IS NULL) = (refresh_digest IS NOT NULL)),
    INDEX sessions_user_idx (user_id, created_at DESC),
    FOREIGN KEY (user_id) REFERENCES users(id) ON DELETE CASCADE
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_bin;

-- +goose Down
DROP TABLE sessions;
