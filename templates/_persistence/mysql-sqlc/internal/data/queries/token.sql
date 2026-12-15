-- name: DeleteUserTokens :exec
DELETE FROM verification_tokens WHERE user_id = ? AND purpose = ?;

-- name: InsertToken :exec
INSERT INTO verification_tokens (digest, user_id, purpose, expires_at) VALUES (?, ?, ?, ?);

-- name: FindToken :one
SELECT digest, user_id, purpose, expires_at FROM verification_tokens
WHERE digest = ? AND purpose = ?;

-- The row lock lets only one redeemer win: the others wait, then find it
-- deleted.
-- name: LockToken :one
SELECT digest, user_id, purpose, expires_at FROM verification_tokens
WHERE digest = ? AND purpose = ? FOR UPDATE;

-- name: DeleteToken :exec
DELETE FROM verification_tokens WHERE digest = ?;

-- name: CountActiveToken :one
SELECT count(*) FROM verification_tokens WHERE digest = ? AND purpose = ? AND expires_at > ?;
