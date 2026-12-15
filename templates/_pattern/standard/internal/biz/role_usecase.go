package biz

import "context"

type RoleUseCase struct {
	Store RoleStore
	Audit *Auditor
}

func (uc RoleUseCase) Create(ctx context.Context, name, description string, permissions []string) (_ Role, err error) {
	event := AuditEvent{Action: AuditRoleCreate, TargetType: TargetRole, Details: map[string]any{"name": name, "permissions": permissions}}
	defer func() { uc.Audit.Result(ctx, event, err) }()
	role, err := newRole(name, description, permissions)
	if err != nil {
		return Role{}, err
	}
	event.TargetID = role.ID
	return insertRole(ctx, uc.Store, role)
}

func (uc RoleUseCase) Update(ctx context.Context, id string, patch RolePatch) (_ Role, err error) {
	event := AuditEvent{Action: AuditRoleUpdate, TargetType: TargetRole, TargetID: id, Details: rolePatchDetails(patch)}
	defer func() { uc.Audit.Result(ctx, event, err) }()
	return updateRole(ctx, uc.Store, id, patch)
}

func (uc RoleUseCase) Delete(ctx context.Context, id string) (err error) {
	event := AuditEvent{Action: AuditRoleDelete, TargetType: TargetRole, TargetID: id}
	defer func() { uc.Audit.Result(ctx, event, err) }()
	return deleteRole(ctx, uc.Store, id)
}
