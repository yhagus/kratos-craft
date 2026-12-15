package data

import (
	"context"

	"example.com/starter/internal/biz"
	"example.com/starter/internal/data/sqlcdb"
)

func (s *Store) WithRoleTransaction(ctx context.Context, fn func(biz.RoleWriter) error) error {
	return s.inTx(ctx, func(q *sqlcdb.Queries) error {
		return fn(roleWriter{ctx, q})
	})
}

// roleWriter keeps the transaction's context because some biz.RoleWriter
// methods take none.
type roleWriter struct {
	ctx context.Context
	q   *sqlcdb.Queries
}

func (w roleWriter) InsertRole(ctx context.Context, r biz.Role) error {
	return roleWriteError(w.q.InsertRole(ctx, sqlcdb.InsertRoleParams{ID: r.ID, Name: r.Name, Description: r.Description, IsSystem: r.IsSystem}))
}

func (w roleWriter) Grant(ctx context.Context, id string, permissions []string) error {
	for _, p := range permissions {
		if err := w.q.GrantPermission(ctx, sqlcdb.GrantPermissionParams{RoleID: id, Permission: p}); err != nil {
			return err
		}
	}
	return nil
}

func (w roleWriter) ReplaceGrants(id string, permissions []string) error {
	if err := w.q.RevokePermissions(w.ctx, id); err != nil {
		return err
	}
	return w.Grant(w.ctx, id, permissions)
}

func (s *Store) Roles(ctx context.Context, id string) ([]biz.Role, error) {
	rows, err := s.q.Roles(ctx, sqlcdb.RolesParams{ID: optional(id)})
	if err != nil {
		return nil, err
	}
	// Rows arrive ordered by role, once per permission.
	var roles []biz.Role
	for _, row := range rows {
		if len(roles) == 0 || roles[len(roles)-1].ID != row.ID {
			roles = append(roles, biz.Role{ID: row.ID, Name: row.Name, Description: row.Description, IsSystem: row.IsSystem, CreatedAt: row.CreatedAt, UpdatedAt: row.UpdatedAt})
		}
		if row.Permission != nil {
			r := &roles[len(roles)-1]
			r.Permissions = append(r.Permissions, *row.Permission)
		}
	}
	if id != "" && len(roles) == 0 {
		return nil, biz.Failure("NOT_FOUND")
	}
	return roles, nil
}

func roleWriteError(err error) error {
	if uniqueViolation(err) {
		return biz.Failure("ROLE_NAME_TAKEN")
	}
	return err
}

func (w roleWriter) LockedRole(id string) (biz.Role, error) {
	row, err := w.q.LockRole(w.ctx, id)
	if err != nil {
		return biz.Role{}, notFound(err)
	}
	grants, err := w.q.RolePermissions(w.ctx, id)
	return biz.Role{ID: row.ID, Name: row.Name, Description: row.Description, IsSystem: row.IsSystem, Permissions: grants, CreatedAt: row.CreatedAt, UpdatedAt: row.UpdatedAt}, err
}

func (w roleWriter) UpdateRole(r biz.Role) error {
	return roleWriteError(w.q.UpdateRole(w.ctx, sqlcdb.UpdateRoleParams{ID: r.ID, Name: r.Name, Description: r.Description}))
}

func (w roleWriter) DeleteRole(id string) error {
	return w.q.DeleteRole(w.ctx, id)
}
