-- name: InsertRole :exec
INSERT INTO roles (id, name, description, is_system) VALUES (?, ?, ?, ?);

-- name: GrantPermission :exec
INSERT INTO role_permissions (role_id, permission) VALUES (?, ?);

-- name: RevokePermissions :exec
DELETE FROM role_permissions WHERE role_id = ?;

-- Roles lists every role, or only the given one, once per permission.
-- name: Roles :many
SELECT r.id, r.name, r.description, r.is_system, r.created_at, r.updated_at, rp.permission
FROM roles r
LEFT JOIN role_permissions rp ON rp.role_id = r.id
WHERE sqlc.narg(id) IS NULL OR r.id = sqlc.narg(id)
ORDER BY r.name, rp.permission;

-- name: LockRole :one
SELECT id, name, description, is_system, created_at, updated_at FROM roles WHERE id = ? FOR UPDATE;

-- name: RolePermissions :many
SELECT permission FROM role_permissions WHERE role_id = ? ORDER BY permission;

-- name: UpdateRole :exec
UPDATE roles SET name = ?, description = ?, updated_at = CURRENT_TIMESTAMP(6) WHERE id = ?;

-- name: DeleteRole :exec
DELETE FROM roles WHERE id = ?;

-- The no-op update reports an existing name as zero affected rows.
-- name: InsertSystemRole :execrows
INSERT INTO roles (id, name, is_system) VALUES (?, ?, ?) ON DUPLICATE KEY UPDATE id = id;

-- name: LockSystemRole :one
SELECT id FROM roles WHERE name = ? AND is_system FOR UPDATE;
