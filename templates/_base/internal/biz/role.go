package biz

import (
	"context"

	"github.com/google/uuid"
)

type Role struct {
	ID          string
	Name        string
	Description string
	IsSystem    bool
	Permissions []string
}

type RoleWriter interface {
	InsertRole(context.Context, Role) error
	Grant(context.Context, string, []string) error
}

type RoleStore interface {
	WithRoleTransaction(context.Context, func(RoleWriter) error) error
}

type RoleUseCase struct{ Store RoleStore }

func (uc RoleUseCase) Create(ctx context.Context, name string, permissions []string) (Role, error) {
	id, err := uuid.NewV7()
	if err != nil {
		return Role{}, err
	}
	role := Role{ID: id.String(), Name: name, Permissions: permissions}
	err = uc.Store.WithRoleTransaction(ctx, func(tx RoleWriter) error {
		if err := tx.InsertRole(ctx, role); err != nil {
			return err
		}
		return tx.Grant(ctx, role.ID, role.Permissions)
	})
	if err != nil {
		return Role{}, err
	}
	return role, nil
}
