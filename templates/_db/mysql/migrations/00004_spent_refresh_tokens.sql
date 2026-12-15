-- +goose Up
CREATE TABLE spent_refresh_tokens (
    digest VARBINARY(32) PRIMARY KEY CHECK (length(digest) = 32),
    session_id CHAR(36) CHARACTER SET ascii COLLATE ascii_general_ci NOT NULL,
    INDEX spent_refresh_session_idx (session_id),
    FOREIGN KEY (session_id) REFERENCES sessions(id) ON DELETE CASCADE
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_bin;

-- +goose Down
DROP TABLE spent_refresh_tokens;
