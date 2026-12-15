package biz

import "context"

// RoleReader is the read side of RoleStore that role queries need.
type RoleReader interface {
	Roles(context.Context, string) ([]Role, error)
}

// RoleQueries groups the handlers of the operations that read roles.
type RoleQueries struct {
	List ListRolesHandler
	Get  GetRoleHandler
}

// NewRoleQueries builds the role query handlers on one reader.
func NewRoleQueries(reader RoleReader) RoleQueries {
	return RoleQueries{List: ListRolesHandler{Roles: reader}, Get: GetRoleHandler{Roles: reader}}
}

// ListRoles asks for every role.
type ListRoles struct{}

// ListRolesHandler lists roles.
type ListRolesHandler struct{ Roles RoleReader }

// Handle returns every role.
func (h ListRolesHandler) Handle(ctx context.Context, _ ListRoles) ([]Role, error) {
	return h.Roles.Roles(ctx, "")
}

// GetRole asks for the role with ID.
type GetRole struct{ ID string }

// GetRoleHandler reads single roles.
type GetRoleHandler struct{ Roles RoleReader }

// Handle returns the role, or the reader's not-found error.
func (h GetRoleHandler) Handle(ctx context.Context, q GetRole) (Role, error) {
	roles, err := h.Roles.Roles(ctx, q.ID)
	if err != nil {
		return Role{}, err
	}
	return roles[0], nil
}
