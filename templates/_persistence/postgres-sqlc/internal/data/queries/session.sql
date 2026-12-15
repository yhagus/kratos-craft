-- name: InsertSession :exec
INSERT INTO sessions (id, user_id, user_agent, ip, created_at, last_used_at, expires_at, revoked_at, refresh_digest)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9);

-- name: CountActiveSession :one
SELECT count(*) FROM sessions
WHERE id = $1 AND user_id = $2 AND revoked_at IS NULL AND expires_at > now();

-- name: ActiveSessions :many
SELECT id, user_id, user_agent, ip, created_at, last_used_at, expires_at, revoked_at FROM sessions
WHERE user_id = $1 AND revoked_at IS NULL AND expires_at > now()
ORDER BY created_at DESC, id DESC;

-- name: RevokeSession :execrows
UPDATE sessions SET revoked_at = now(), refresh_digest = NULL
WHERE id = $1 AND user_id = $2 AND revoked_at IS NULL;

-- name: RevokeUserSessions :many
UPDATE sessions SET revoked_at = now(), refresh_digest = NULL
WHERE user_id = $1 AND revoked_at IS NULL
RETURNING id;

-- name: RevokeOtherSessions :many
UPDATE sessions SET revoked_at = now(), refresh_digest = NULL
WHERE user_id = sqlc.arg(user_id) AND id <> sqlc.arg(except_id) AND revoked_at IS NULL
RETURNING id;

-- name: LockSessionByRefresh :one
SELECT id, user_id, user_agent, ip, created_at, last_used_at, expires_at, revoked_at, refresh_digest
FROM sessions WHERE refresh_digest = $1 FOR UPDATE;

-- RevokeSpentSession revokes the session that once issued the digest.
-- name: RevokeSpentSession :one
UPDATE sessions SET revoked_at = now(), refresh_digest = NULL
WHERE id = (SELECT session_id FROM spent_refresh_tokens WHERE digest = $1) AND revoked_at IS NULL
RETURNING id;

-- name: InsertSpentRefresh :exec
INSERT INTO spent_refresh_tokens (session_id, digest) VALUES ($1, $2);

-- name: UpdateSessionRefresh :exec
UPDATE sessions SET refresh_digest = $2, last_used_at = $3, expires_at = $4 WHERE id = $1;
