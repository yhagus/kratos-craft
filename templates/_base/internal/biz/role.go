package biz

import (
	"context"
	"slices"
	"time"

	"github.com/google/uuid"
)

type Role struct {
	CreatedAt, UpdatedAt time.Time
	ID                   string
	Name                 string
	Description          string
	IsSystem             bool
	Permissions          []string
}

type RoleWriter interface {
	LockedRole(string) (Role, error)
	UpdateRole(Role) error
	DeleteRole(string) error
	ReplaceGrants(string, []string) error
	InsertRole(context.Context, Role) error
	Grant(context.Context, string, []string) error
}

type RoleStore interface {
	Roles(context.Context, string) ([]Role, error)
	WithRoleTransaction(context.Context, func(RoleWriter) error) error
}

type RoleUseCase struct {
	Store RoleStore
	Audit *Auditor
}

func (uc RoleUseCase) Create(ctx context.Context, name, description string, permissions []string) (_ Role, err error) {
	event := AuditEvent{Action: AuditRoleCreate, TargetType: TargetRole, Details: map[string]any{"name": name, "permissions": permissions}}
	defer func() { uc.Audit.Result(ctx, event, err) }()
	if err := validateGrants(permissions); err != nil {
		return Role{}, err
	}
	id, err := uuid.NewV7()
	if err != nil {
		return Role{}, err
	}
	event.TargetID = id.String()
	role := Role{ID: id.String(), Name: name, Description: description, Permissions: permissions}
	err = uc.Store.WithRoleTransaction(ctx, func(tx RoleWriter) error {
		if err := tx.InsertRole(ctx, role); err != nil {
			return err
		}
		if err := tx.Grant(ctx, role.ID, role.Permissions); err != nil {
			return err
		}
		saved, err := tx.LockedRole(role.ID)
		role = saved
		return err
	})
	if err != nil {
		return Role{}, err
	}
	return role, nil
}

const UnknownPermission Failure = "UNKNOWN_PERMISSION"

func validateGrants(grants []string) error {
	catalog := Permissions()
	for _, p := range grants {
		if !slices.Contains(catalog, p) {
			return UnknownPermission
		}
	}
	return nil
}

type RolePatch struct {
	Name, Description *string
	Permissions       *[]string
}

func (uc RoleUseCase) Update(ctx context.Context, id string, patch RolePatch) (_ Role, err error) {
	event := AuditEvent{Action: AuditRoleUpdate, TargetType: TargetRole, TargetID: id, Details: rolePatchDetails(patch)}
	defer func() { uc.Audit.Result(ctx, event, err) }()
	var saved Role
	if patch.Permissions != nil {
		if err := validateGrants(*patch.Permissions); err != nil {
			return Role{}, err
		}
	}
	err = uc.Store.WithRoleTransaction(ctx, func(tx RoleWriter) error {
		r, err := tx.LockedRole(id)
		if err != nil {
			return err
		}
		if patch.Name != nil {
			if r.IsSystem && *patch.Name != r.Name {
				return Failure("ROLE_PROTECTED")
			}
			r.Name = *patch.Name
		}
		if patch.Description != nil {
			r.Description = *patch.Description
		}
		if err := tx.UpdateRole(r); err != nil {
			return err
		}
		if patch.Permissions != nil {
			grants := *patch.Permissions
			if r.IsSystem && r.Name == "admin" {
				grants = Permissions()
			}
			if err := tx.ReplaceGrants(id, grants); err != nil {
				return err
			}
		}
		saved, err = tx.LockedRole(id)
		return err
	})
	return saved, err
}

func (uc RoleUseCase) Delete(ctx context.Context, id string) (err error) {
	event := AuditEvent{Action: AuditRoleDelete, TargetType: TargetRole, TargetID: id}
	defer func() { uc.Audit.Result(ctx, event, err) }()
	return uc.Store.WithRoleTransaction(ctx, func(tx RoleWriter) error {
		r, err := tx.LockedRole(id)
		if err != nil {
			return err
		}
		if r.IsSystem {
			return Failure("ROLE_PROTECTED")
		}
		return tx.DeleteRole(id)
	})
}

// rolePatchDetails lists the changes patch requests for the audit trail.
func rolePatchDetails(patch RolePatch) map[string]any {
	details := map[string]any{}
	if patch.Name != nil {
		details["name"] = *patch.Name
	}
	if patch.Description != nil {
		details["description_changed"] = true
	}
	if patch.Permissions != nil {
		details["permissions"] = *patch.Permissions
	}
	return details
}
