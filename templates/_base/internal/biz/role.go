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

// Permissions returns the permission catalog roles grant from.
func Permissions() []string {
	return []string{
		"users:read", "users:create", "users:update", "users:delete",
		"roles:read", "roles:create", "roles:update", "roles:delete",
		"sessions:read", "sessions:revoke",
	}
}

type RoleWriter interface {
	LockedRole(string) (Role, error)
	UpdateRole(Role) error
	DeleteRole(string) error
	ReplaceGrants(string, []string) error
	InsertRole(context.Context, Role) error
	Grant(context.Context, string, []string) error
}

type RoleRepo interface {
	Roles(context.Context, string) ([]Role, error)
	WithRoleTransaction(context.Context, func(RoleWriter) error) error
}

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

// newRole validates the grants of a role to create and gives it a new
// UUIDv7.
func newRole(name, description string, permissions []string) (Role, error) {
	if err := validateGrants(permissions); err != nil {
		return Role{}, err
	}
	id, err := uuid.NewV7()
	if err != nil {
		return Role{}, err
	}
	return Role{ID: id.String(), Name: name, Description: description, Permissions: permissions}, nil
}

// insertRole stores role with its grants in one transaction and returns it
// as saved.
func insertRole(ctx context.Context, repo RoleRepo, role Role) (Role, error) {
	err := repo.WithRoleTransaction(ctx, func(tx RoleWriter) error {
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

// updateRole applies patch to the role with the given ID in one
// transaction. System roles keep their names, and the admin role keeps
// every permission.
func updateRole(ctx context.Context, repo RoleRepo, id string, patch RolePatch) (Role, error) {
	if patch.Permissions != nil {
		if err := validateGrants(*patch.Permissions); err != nil {
			return Role{}, err
		}
	}
	var saved Role
	err := repo.WithRoleTransaction(ctx, func(tx RoleWriter) error {
		r, err := tx.LockedRole(id)
		if err != nil {
			return err
		}
		if patch.Name != nil {
			if r.IsSystem && *patch.Name != r.Name {
				return RoleProtected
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

// deleteRole removes the role with the given ID unless it is a system role.
func deleteRole(ctx context.Context, repo RoleRepo, id string) error {
	return repo.WithRoleTransaction(ctx, func(tx RoleWriter) error {
		r, err := tx.LockedRole(id)
		if err != nil {
			return err
		}
		if r.IsSystem {
			return RoleProtected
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
