-- +goose Up
CREATE TABLE outbox_events (
    id CHAR(36) CHARACTER SET ascii COLLATE ascii_general_ci PRIMARY KEY,
    kind VARCHAR(255) NOT NULL,
    payload BLOB,
    state VARCHAR(16) NOT NULL DEFAULT 'pending'
        CHECK (state IN ('pending', 'queued', 'processing', 'delivered', 'expired', 'failed')),
    attempts INT NOT NULL DEFAULT 0,
    available_at DATETIME(6) NOT NULL,
    queued_at DATETIME(6),
    claim_token CHAR(36) CHARACTER SET ascii COLLATE ascii_general_ci,
    claimed_until DATETIME(6),
    last_error TEXT,
    expires_at DATETIME(6),
    created_at DATETIME(6) NOT NULL,
    updated_at DATETIME(6) NOT NULL,
    CHECK (payload IS NOT NULL OR state IN ('delivered', 'expired', 'failed')),
    -- MySQL lacks partial indexes, so the state leads instead.
    INDEX outbox_events_state_available_idx (state, available_at),
    INDEX outbox_events_state_updated_idx (state, updated_at)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_bin;

-- +goose Down
DROP TABLE outbox_events;
