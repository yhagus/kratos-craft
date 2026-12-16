-- An empty search matches every user.
-- name: CountUsers :one
SELECT count(*) FROM users
WHERE sqlc.arg(search)::text = ''
   OR strpos(lower(email), lower(sqlc.arg(search))) > 0
   OR strpos(lower(name), lower(sqlc.arg(search))) > 0;

-- name: ListUsers :many
SELECT id, email, name, email_verified, created_at, updated_at FROM users
WHERE sqlc.arg(search)::text = ''
   OR strpos(lower(email), lower(sqlc.arg(search))) > 0
   OR strpos(lower(name), lower(sqlc.arg(search))) > 0
ORDER BY email
LIMIT sqlc.arg(row_limit)::bigint OFFSET sqlc.arg(row_offset)::bigint;

-- name: UserProfile :one
SELECT id, email, name, email_verified, created_at, updated_at FROM users WHERE id = $1;

-- name: UserRoles :many
SELECT ur.user_id, r.id, r.name
FROM user_roles ur
JOIN roles r ON r.id = ur.role_id
WHERE ur.user_id IN (SELECT jsonb_array_elements_text(sqlc.arg(user_id_list)::jsonb)::uuid)
ORDER BY r.name;

-- name: UserPermissions :many
SELECT DISTINCT ur.user_id, rp.permission
FROM user_roles ur
JOIN role_permissions rp USING (role_id)
WHERE ur.user_id IN (SELECT jsonb_array_elements_text(sqlc.arg(user_id_list)::jsonb)::uuid)
ORDER BY rp.permission;

-- name: UserByEmail :one
SELECT id, email, name, password_digest, email_verified, created_at, updated_at FROM users WHERE email = $1;

-- name: LockUserByEmail :one
SELECT id, email, name, password_digest, email_verified, created_at, updated_at FROM users WHERE email = $1 FOR UPDATE;

-- name: LockUser :one
SELECT id, email, name, password_digest, email_verified, created_at, updated_at FROM users WHERE id = $1 FOR UPDATE;

-- ShareUser blocks password changes and deletion until the transaction ends.
-- name: ShareUser :one
SELECT id, email, name, password_digest, email_verified, created_at, updated_at FROM users WHERE id = $1 FOR SHARE;

-- name: InsertUser :exec
INSERT INTO users (id, email, name, password_digest, email_verified) VALUES ($1, $2, $3, $4, $5);

-- name: InsertSeedUser :execrows
INSERT INTO users (id, email, name, password_digest, email_verified) VALUES ($1, $2, $3, $4, $5)
ON CONFLICT (email) DO NOTHING;

-- Null arguments keep the current value.
-- name: UpdateUser :execrows
UPDATE users SET
    email = coalesce(sqlc.narg(email), email),
    name = coalesce(sqlc.narg(name), name),
    email_verified = coalesce(sqlc.narg(email_verified), email_verified),
    password_digest = coalesce(sqlc.narg(password_digest), password_digest),
    updated_at = now()
WHERE id = sqlc.arg(id);

-- name: SetPasswordDigest :exec
UPDATE users SET password_digest = $2, updated_at = now() WHERE id = $1;

-- name: MarkEmailVerified :exec
UPDATE users SET email_verified = true, updated_at = now() WHERE id = $1;

-- VerifyAdministrator verifies the address only if it already holds the role.
-- name: VerifyAdministrator :execrows
UPDATE users SET email_verified = true, updated_at = now()
WHERE email = $1 AND id IN (SELECT user_id FROM user_roles WHERE role_id = $2);

-- name: DeleteUser :exec
DELETE FROM users WHERE id = $1;

-- name: InsertUserRole :exec
INSERT INTO user_roles (user_id, role_id) VALUES ($1, $2);

-- FOR KEY SHARE keeps the roles from being deleted before the commit. The
-- row count tells the caller which roles were missing.
-- name: AddUserRoles :execrows
INSERT INTO user_roles (user_id, role_id)
SELECT sqlc.arg(user_id)::uuid, id FROM roles
WHERE id IN (SELECT jsonb_array_elements_text(sqlc.arg(role_id_list)::jsonb)::uuid)
FOR KEY SHARE;

-- name: AddUserRoleByName :execrows
INSERT INTO user_roles (user_id, role_id)
SELECT sqlc.arg(user_id)::uuid, id FROM roles WHERE name = sqlc.arg(role_name) FOR KEY SHARE;

-- name: RemoveUserRoles :exec
DELETE FROM user_roles WHERE user_id = $1;
