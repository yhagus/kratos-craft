-- name: InsertOutboxEvent :exec
INSERT INTO outbox_events (id, kind, payload, state, available_at, expires_at, created_at, updated_at)
VALUES (sqlc.arg(id), sqlc.arg(kind), sqlc.arg(payload), 'pending', sqlc.arg(created_at), sqlc.narg(expires_at), sqlc.arg(created_at), sqlc.arg(created_at));

-- SKIP LOCKED lets several dispatchers share the backlog without blocking.
-- name: LockDueOutboxEvents :many
SELECT id FROM outbox_events
WHERE (state = 'pending' AND available_at <= sqlc.arg(now))
   OR (state = 'queued' AND queued_at < sqlc.arg(stale)::timestamptz)
   OR (state = 'processing' AND claimed_until < sqlc.arg(now))
ORDER BY available_at
LIMIT sqlc.arg(row_limit)::bigint
FOR UPDATE SKIP LOCKED;

-- name: MarkOutboxEventsQueued :exec
UPDATE outbox_events
SET state = 'queued', queued_at = sqlc.arg(now)::timestamptz, claim_token = NULL, claimed_until = NULL, updated_at = sqlc.arg(now)
WHERE id IN (SELECT jsonb_array_elements_text(sqlc.arg(id_list)::jsonb)::uuid);

-- name: ReleaseOutboxEvents :exec
UPDATE outbox_events SET state = 'pending', queued_at = NULL, updated_at = now()
WHERE state = 'queued' AND id IN (SELECT jsonb_array_elements_text(sqlc.arg(id_list)::jsonb)::uuid);

-- A single conditional update decides the race between duplicate tasks.
-- name: ClaimOutboxEvent :one
UPDATE outbox_events
SET state = 'processing', claim_token = sqlc.arg(token)::uuid, claimed_until = sqlc.arg(until)::timestamptz,
    attempts = attempts + 1, updated_at = sqlc.arg(now)
WHERE id = sqlc.arg(id) AND available_at <= sqlc.arg(now)
  AND (state IN ('pending', 'queued') OR (state = 'processing' AND claimed_until < sqlc.arg(now)))
RETURNING id, kind, payload, attempts, expires_at, created_at;

-- RetryOutboxEvent returns a claimed event to the backlog, keeping its payload.
-- name: RetryOutboxEvent :execrows
UPDATE outbox_events
SET state = 'pending', available_at = sqlc.arg(retry_at), last_error = sqlc.narg(last_error),
    claim_token = NULL, claimed_until = NULL, queued_at = NULL, updated_at = sqlc.arg(at)
WHERE id = sqlc.arg(id) AND claim_token = sqlc.arg(token)::uuid AND state = 'processing';

-- CloseOutboxEvent records a final state and erases the payload.
-- name: CloseOutboxEvent :execrows
UPDATE outbox_events
SET state = sqlc.arg(state), payload = NULL, last_error = sqlc.narg(last_error),
    claim_token = NULL, claimed_until = NULL, queued_at = NULL, updated_at = sqlc.arg(at)
WHERE id = sqlc.arg(id) AND claim_token = sqlc.arg(token)::uuid AND state = 'processing';

-- name: PurgeOutboxEvents :exec
DELETE FROM outbox_events
WHERE state NOT IN ('pending', 'queued', 'processing') AND updated_at < $1;
