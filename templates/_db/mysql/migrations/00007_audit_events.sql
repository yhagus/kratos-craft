-- +goose Up
-- Security events for investigation. Rows outlive the users, sessions and
-- roles they name, so identifiers carry no foreign keys. Details hold only
-- safe values such as permission names and role IDs, never credentials.
CREATE TABLE audit_events (
    id CHAR(36) CHARACTER SET ascii COLLATE ascii_general_ci PRIMARY KEY,
    occurred_at DATETIME(6) NOT NULL,
    action VARCHAR(255) NOT NULL,
    outcome VARCHAR(16) NOT NULL CHECK (outcome IN ('success', 'failure')),
    reason TEXT,
    actor_id CHAR(36) CHARACTER SET ascii COLLATE ascii_general_ci,
    session_id CHAR(36) CHARACTER SET ascii COLLATE ascii_general_ci,
    target_type VARCHAR(64),
    target_id VARCHAR(255),
    ip TEXT,
    request_id TEXT,
    trace_id TEXT,
    details JSON NOT NULL DEFAULT (JSON_OBJECT()),
    INDEX audit_events_occurred_idx (occurred_at),
    INDEX audit_events_actor_idx (actor_id, occurred_at),
    INDEX audit_events_target_idx (target_type, target_id, occurred_at)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_bin;

-- +goose Down
DROP TABLE audit_events;
