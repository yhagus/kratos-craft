-- name: InsertRole :exec
INSERT INTO roles (id, name, description, is_system) VALUES ($1, $2, $3, $4);

-- Lists travel as one JSON array parameter, expanded with
-- jsonb_array_elements_text, because database/sql has no array type.
-- name: GrantPermissions :exec
INSERT INTO role_permissions (role_id, permission)
SELECT sqlc.arg(role_id)::uuid, jsonb_array_elements_text(sqlc.arg(permissions)::jsonb);

-- name: RevokePermissions :exec
DELETE FROM role_permissions WHERE role_id = $1;

-- Roles lists every role, or only the given one, once per permission.
-- name: Roles :many
SELECT r.id, r.name, r.description, r.is_system, r.created_at, r.updated_at, rp.permission
FROM roles r
LEFT JOIN role_permissions rp ON rp.role_id = r.id
WHERE sqlc.narg(id)::uuid IS NULL OR r.id = sqlc.narg(id)::uuid
ORDER BY r.name, rp.permission;

-- name: LockRole :one
SELECT id, name, description, is_system, created_at, updated_at FROM roles WHERE id = $1 FOR UPDATE;

-- name: RolePermissions :many
SELECT permission FROM role_permissions WHERE role_id = $1 ORDER BY permission;

-- name: UpdateRole :exec
UPDATE roles SET name = $2, description = $3, updated_at = now() WHERE id = $1;

-- name: DeleteRole :exec
DELETE FROM roles WHERE id = $1;

-- name: InsertSystemRole :execrows
INSERT INTO roles (id, name, is_system) VALUES ($1, $2, $3) ON CONFLICT (name) DO NOTHING;

-- name: LockSystemRole :one
SELECT id FROM roles WHERE name = $1 AND is_system FOR UPDATE;
