-- +goose Up
CREATE TABLE outbox_events (
    id uuid PRIMARY KEY,
    kind text NOT NULL,
    payload bytea,
    state text NOT NULL DEFAULT 'pending'
        CHECK (state IN ('pending', 'queued', 'processing', 'delivered', 'expired', 'failed')),
    attempts integer NOT NULL DEFAULT 0,
    available_at timestamptz NOT NULL,
    queued_at timestamptz,
    claim_token uuid,
    claimed_until timestamptz,
    last_error text,
    expires_at timestamptz,
    created_at timestamptz NOT NULL,
    updated_at timestamptz NOT NULL,
    CHECK (payload IS NOT NULL OR state IN ('delivered', 'expired', 'failed'))
);
CREATE INDEX outbox_events_unfinished_idx ON outbox_events (available_at)
    WHERE state IN ('pending', 'queued', 'processing');
CREATE INDEX outbox_events_finished_idx ON outbox_events (updated_at)
    WHERE state IN ('delivered', 'expired', 'failed');

-- +goose Down
DROP TABLE outbox_events;
