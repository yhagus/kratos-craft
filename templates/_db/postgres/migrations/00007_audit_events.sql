-- +goose Up
-- Security events for investigation. Rows outlive the users, sessions and
-- roles they name, so identifiers carry no foreign keys. Details hold only
-- safe values such as permission names and role IDs, never credentials.
CREATE TABLE audit_events (
    id uuid PRIMARY KEY,
    occurred_at timestamptz NOT NULL,
    action text NOT NULL,
    outcome text NOT NULL CHECK (outcome IN ('success', 'failure')),
    reason text,
    actor_id uuid,
    session_id uuid,
    target_type text,
    target_id text,
    ip text,
    request_id text,
    trace_id text,
    details jsonb NOT NULL DEFAULT '{}'
);
CREATE INDEX audit_events_occurred_idx ON audit_events (occurred_at);
CREATE INDEX audit_events_actor_idx ON audit_events (actor_id, occurred_at);
CREATE INDEX audit_events_target_idx ON audit_events (target_type, target_id, occurred_at);

-- +goose Down
DROP TABLE audit_events;
