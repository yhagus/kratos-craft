-- name: DeleteUserTokens :exec
DELETE FROM verification_tokens WHERE user_id = $1 AND purpose = $2;

-- name: InsertToken :exec
INSERT INTO verification_tokens (digest, user_id, purpose, expires_at) VALUES ($1, $2, $3, $4);

-- name: FindToken :one
SELECT digest, user_id, purpose, expires_at FROM verification_tokens
WHERE digest = $1 AND purpose = $2;

-- Deleting and returning in one statement lets only one redeemer win.
-- name: TakeToken :one
DELETE FROM verification_tokens WHERE digest = $1 AND purpose = $2
RETURNING digest, user_id, purpose, expires_at;

-- name: CountActiveToken :one
SELECT count(*) FROM verification_tokens WHERE digest = $1 AND purpose = $2 AND expires_at > $3;
