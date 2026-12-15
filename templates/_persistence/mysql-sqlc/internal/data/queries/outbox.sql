-- name: InsertOutboxEvent :exec
INSERT INTO outbox_events (id, kind, payload, state, available_at, expires_at, created_at, updated_at)
VALUES (sqlc.arg(id), sqlc.arg(kind), sqlc.arg(payload), 'pending', sqlc.arg(created_at), sqlc.narg(expires_at), sqlc.arg(created_at), sqlc.arg(created_at));

-- SKIP LOCKED lets several dispatchers share the backlog without blocking.
-- A time compared with a nullable column is its own parameter, because
-- sqlc types each parameter after its column.
-- name: LockDueOutboxEvents :many
SELECT id FROM outbox_events
WHERE (state = 'pending' AND available_at <= sqlc.arg(now))
   OR (state = 'queued' AND queued_at < sqlc.arg(stale))
   OR (state = 'processing' AND claimed_until < sqlc.arg(claim_expiry))
ORDER BY available_at
LIMIT ?
FOR UPDATE SKIP LOCKED;

-- name: MarkOutboxEventsQueued :exec
UPDATE outbox_events
SET state = 'queued', queued_at = sqlc.arg(queued_at), claim_token = NULL, claimed_until = NULL, updated_at = sqlc.arg(now)
WHERE id IN (sqlc.slice(ids));

-- name: ReleaseOutboxEvents :exec
UPDATE outbox_events SET state = 'pending', queued_at = NULL, updated_at = CURRENT_TIMESTAMP(6)
WHERE state = 'queued' AND id IN (sqlc.slice(ids));

-- A single conditional update decides the race between duplicate tasks. It
-- always changes the state or the attempts, so the affected row count is
-- the number of rows it matched.
-- name: ClaimOutboxEvent :execrows
UPDATE outbox_events
SET state = 'processing', claim_token = sqlc.arg(token), claimed_until = sqlc.arg(claimed_until),
    attempts = attempts + 1, updated_at = sqlc.arg(now)
WHERE id = sqlc.arg(id) AND available_at <= sqlc.arg(now)
  AND (state IN ('pending', 'queued') OR (state = 'processing' AND claimed_until < sqlc.arg(claim_expiry)));

-- name: ClaimedOutboxEvent :one
SELECT id, kind, payload, attempts, expires_at, created_at FROM outbox_events WHERE id = ?;

-- RetryOutboxEvent returns a claimed event to the backlog, keeping its payload.
-- name: RetryOutboxEvent :execrows
UPDATE outbox_events
SET state = 'pending', available_at = sqlc.arg(retry_at), last_error = sqlc.narg(last_error),
    claim_token = NULL, claimed_until = NULL, queued_at = NULL, updated_at = sqlc.arg(at)
WHERE id = sqlc.arg(id) AND claim_token = sqlc.arg(token) AND state = 'processing';

-- CloseOutboxEvent records a final state and erases the payload.
-- name: CloseOutboxEvent :execrows
UPDATE outbox_events
SET state = sqlc.arg(state), payload = NULL, last_error = sqlc.narg(last_error),
    claim_token = NULL, claimed_until = NULL, queued_at = NULL, updated_at = sqlc.arg(at)
WHERE id = sqlc.arg(id) AND claim_token = sqlc.arg(token) AND state = 'processing';

-- name: PurgeOutboxEvents :exec
DELETE FROM outbox_events
WHERE state NOT IN ('pending', 'queued', 'processing') AND updated_at < ?;
