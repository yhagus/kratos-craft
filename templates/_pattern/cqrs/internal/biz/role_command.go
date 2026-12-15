package biz

import "context"

// RoleCommands groups the handlers of the operations that change roles.
type RoleCommands struct {
	Create CreateRoleHandler
	Update UpdateRoleHandler
	Delete DeleteRoleHandler
}

// NewRoleCommands builds the role command handlers on one store.
func NewRoleCommands(store RoleStore, audit *Auditor) RoleCommands {
	return RoleCommands{
		Create: CreateRoleHandler{Store: store, Audit: audit},
		Update: UpdateRoleHandler{Store: store, Audit: audit},
		Delete: DeleteRoleHandler{Store: store, Audit: audit},
	}
}

// CreateRole asks for a role granting Permissions.
type CreateRole struct {
	Name, Description string
	Permissions       []string
}

// CreateRoleHandler creates roles.
type CreateRoleHandler struct {
	Store RoleStore
	Audit *Auditor
}

// Handle stores the role with its grants in one transaction and returns it
// as saved. It fails with UnknownPermission for a grant outside the
// catalog.
func (h CreateRoleHandler) Handle(ctx context.Context, cmd CreateRole) (_ Role, err error) {
	event := AuditEvent{Action: AuditRoleCreate, TargetType: TargetRole, Details: map[string]any{"name": cmd.Name, "permissions": cmd.Permissions}}
	defer func() { h.Audit.Result(ctx, event, err) }()
	role, err := newRole(cmd.Name, cmd.Description, cmd.Permissions)
	if err != nil {
		return Role{}, err
	}
	event.TargetID = role.ID
	return insertRole(ctx, h.Store, role)
}

// UpdateRole asks to change the fields Patch sets on the role with ID.
type UpdateRole struct {
	ID    string
	Patch RolePatch
}

// UpdateRoleHandler updates roles.
type UpdateRoleHandler struct {
	Store RoleStore
	Audit *Auditor
}

// Handle applies the change in one transaction and returns the saved role.
// It fails with RoleProtected when renaming a system role.
func (h UpdateRoleHandler) Handle(ctx context.Context, cmd UpdateRole) (_ Role, err error) {
	event := AuditEvent{Action: AuditRoleUpdate, TargetType: TargetRole, TargetID: cmd.ID, Details: rolePatchDetails(cmd.Patch)}
	defer func() { h.Audit.Result(ctx, event, err) }()
	return updateRole(ctx, h.Store, cmd.ID, cmd.Patch)
}

// DeleteRole asks to delete the role with ID.
type DeleteRole struct{ ID string }

// DeleteRoleHandler deletes roles.
type DeleteRoleHandler struct {
	Store RoleStore
	Audit *Auditor
}

// Handle deletes the role. It fails with RoleProtected for a system role.
func (h DeleteRoleHandler) Handle(ctx context.Context, cmd DeleteRole) (err error) {
	event := AuditEvent{Action: AuditRoleDelete, TargetType: TargetRole, TargetID: cmd.ID}
	defer func() { h.Audit.Result(ctx, event, err) }()
	return deleteRole(ctx, h.Store, cmd.ID)
}
