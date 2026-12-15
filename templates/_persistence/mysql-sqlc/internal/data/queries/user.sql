-- An empty search matches every user.
-- name: CountUsers :one
SELECT count(*) FROM users
WHERE sqlc.arg(search) = ''
   OR POSITION(LOWER(sqlc.arg(search)) IN LOWER(email)) > 0
   OR POSITION(LOWER(sqlc.arg(search)) IN LOWER(name)) > 0;

-- name: ListUsers :many
SELECT id, email, name, email_verified, created_at, updated_at FROM users
WHERE sqlc.arg(search) = ''
   OR POSITION(LOWER(sqlc.arg(search)) IN LOWER(email)) > 0
   OR POSITION(LOWER(sqlc.arg(search)) IN LOWER(name)) > 0
ORDER BY email
LIMIT ? OFFSET ?;

-- name: UserProfile :one
SELECT id, email, name, email_verified, created_at, updated_at FROM users WHERE id = ?;

-- name: UserRoles :many
SELECT ur.user_id, r.id, r.name
FROM user_roles ur
JOIN roles r ON r.id = ur.role_id
WHERE ur.user_id IN (sqlc.slice(user_ids))
ORDER BY r.name;

-- name: UserPermissions :many
SELECT DISTINCT ur.user_id, rp.permission
FROM user_roles ur
JOIN role_permissions rp ON rp.role_id = ur.role_id
WHERE ur.user_id IN (sqlc.slice(user_ids))
ORDER BY rp.permission;

-- name: UserByEmail :one
SELECT id, email, name, password_digest, email_verified, created_at, updated_at FROM users WHERE email = ?;

-- name: LockUserByEmail :one
SELECT id, email, name, password_digest, email_verified, created_at, updated_at FROM users WHERE email = ? FOR UPDATE;

-- name: LockUser :one
SELECT id, email, name, password_digest, email_verified, created_at, updated_at FROM users WHERE id = ? FOR UPDATE;

-- ShareUser blocks password changes and deletion until the transaction ends.
-- name: ShareUser :one
SELECT id, email, name, password_digest, email_verified, created_at, updated_at FROM users WHERE id = ? FOR SHARE;

-- name: InsertUser :exec
INSERT INTO users (id, email, name, password_digest, email_verified) VALUES (?, ?, ?, ?, ?);

-- The no-op update reports an existing email as zero affected rows.
-- name: InsertSeedUser :execrows
INSERT INTO users (id, email, name, password_digest, email_verified) VALUES (?, ?, ?, ?, ?)
ON DUPLICATE KEY UPDATE id = id;

-- Null arguments keep the current value. MySQL counts only changed rows,
-- so callers lock the user first to tell a missing user from an unchanged one.
-- name: UpdateUser :exec
UPDATE users SET
    email = coalesce(sqlc.narg(email), email),
    name = coalesce(sqlc.narg(name), name),
    email_verified = coalesce(sqlc.narg(email_verified), email_verified),
    password_digest = coalesce(sqlc.narg(password_digest), password_digest),
    updated_at = CURRENT_TIMESTAMP(6)
WHERE id = sqlc.arg(id);

-- name: SetPasswordDigest :exec
UPDATE users SET password_digest = ?, updated_at = CURRENT_TIMESTAMP(6) WHERE id = ?;

-- name: MarkEmailVerified :exec
UPDATE users SET email_verified = true, updated_at = CURRENT_TIMESTAMP(6) WHERE id = ?;

-- LockAdministrator locks the account under the email only if it already
-- holds the role.
-- name: LockAdministrator :one
SELECT id FROM users
WHERE email = ? AND id IN (SELECT user_id FROM user_roles WHERE role_id = ?)
FOR UPDATE;

-- name: DeleteUser :exec
DELETE FROM users WHERE id = ?;

-- name: InsertUserRole :exec
INSERT INTO user_roles (user_id, role_id) VALUES (?, ?);

-- FOR SHARE keeps the roles from being deleted before the commit. The row
-- count tells the caller which roles were missing.
-- name: AddUserRoles :execrows
INSERT INTO user_roles (user_id, role_id)
SELECT sqlc.arg(user_id), id FROM roles
WHERE id IN (sqlc.slice(role_ids))
FOR SHARE;

-- name: AddUserRoleByName :execrows
INSERT INTO user_roles (user_id, role_id)
SELECT sqlc.arg(user_id), id FROM roles WHERE name = sqlc.arg(role_name) FOR SHARE;

-- name: RemoveUserRoles :exec
DELETE FROM user_roles WHERE user_id = ?;
