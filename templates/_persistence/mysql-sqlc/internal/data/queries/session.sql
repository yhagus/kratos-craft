-- name: InsertSession :exec
INSERT INTO sessions (id, user_id, user_agent, ip, created_at, last_used_at, expires_at, revoked_at, refresh_digest)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?);

-- name: CountActiveSession :one
SELECT count(*) FROM sessions
WHERE id = ? AND user_id = ? AND revoked_at IS NULL AND expires_at > CURRENT_TIMESTAMP(6);

-- name: ActiveSessions :many
SELECT id, user_id, user_agent, ip, created_at, last_used_at, expires_at, revoked_at FROM sessions
WHERE user_id = ? AND revoked_at IS NULL AND expires_at > CURRENT_TIMESTAMP(6)
ORDER BY created_at DESC, id DESC;

-- name: RevokeSession :execrows
UPDATE sessions SET revoked_at = CURRENT_TIMESTAMP(6), refresh_digest = NULL
WHERE id = ? AND user_id = ? AND revoked_at IS NULL;

-- MySQL has no RETURNING: the stores lock the live sessions they revoke,
-- then revoke them by ID in the same transaction.
-- name: LockUserSessions :many
SELECT id FROM sessions WHERE user_id = ? AND revoked_at IS NULL FOR UPDATE;

-- name: LockOtherSessions :many
SELECT id FROM sessions
WHERE user_id = sqlc.arg(user_id) AND id <> sqlc.arg(except_id) AND revoked_at IS NULL
FOR UPDATE;

-- LockSpentSession locks the live session that once issued the digest.
-- name: LockSpentSession :one
SELECT id FROM sessions
WHERE id = (SELECT session_id FROM spent_refresh_tokens WHERE digest = ?) AND revoked_at IS NULL
FOR UPDATE;

-- name: RevokeSessions :exec
UPDATE sessions SET revoked_at = CURRENT_TIMESTAMP(6), refresh_digest = NULL
WHERE id IN (sqlc.slice(ids));

-- name: LockSessionByRefresh :one
SELECT id, user_id, user_agent, ip, created_at, last_used_at, expires_at, revoked_at, refresh_digest
FROM sessions WHERE refresh_digest = ? FOR UPDATE;

-- name: InsertSpentRefresh :exec
INSERT INTO spent_refresh_tokens (session_id, digest) VALUES (?, ?);

-- name: UpdateSessionRefresh :exec
UPDATE sessions SET refresh_digest = ?, last_used_at = ?, expires_at = ? WHERE id = ?;
