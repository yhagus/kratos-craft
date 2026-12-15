package service

import (
	"context"

	v1 "example.com/starter/api/role/v1"
	"example.com/starter/internal/biz"
)

// RoleService maps the role API to role commands and queries.
type RoleService struct {
	v1.UnimplementedRoleServiceServer
	Commands biz.RoleCommands
	Queries  biz.RoleQueries
}

func (s *RoleService) ListRoles(ctx context.Context, _ *v1.ListRolesRequest) (*v1.ListRolesResponse, error) {
	roles, err := s.Queries.List.Handle(ctx, biz.ListRoles{})
	if err != nil {
		return nil, err
	}
	out := &v1.ListRolesResponse{}
	for _, role := range roles {
		out.Items = append(out.Items, roleView(role))
	}
	return out, nil
}

func (s *RoleService) GetRole(ctx context.Context, in *v1.GetRoleRequest) (*v1.RoleView, error) {
	role, err := s.Queries.Get.Handle(ctx, biz.GetRole{ID: in.Id})
	if err != nil {
		return nil, err
	}
	return roleView(role), nil
}

func (s *RoleService) CreateRole(ctx context.Context, in *v1.CreateRoleRequest) (*v1.RoleView, error) {
	role, err := s.Commands.Create.Handle(ctx, biz.CreateRole{Name: in.Name, Description: in.Description, Permissions: in.Permissions.GetValues()})
	if err != nil {
		return nil, err
	}
	return roleView(role), nil
}

func (s *RoleService) UpdateRole(ctx context.Context, in *v1.UpdateRoleRequest) (*v1.RoleView, error) {
	patch := biz.RolePatch{Name: in.Name, Description: in.Description}
	if in.Permissions != nil {
		patch.Permissions = &in.Permissions.Values
	}
	role, err := s.Commands.Update.Handle(ctx, biz.UpdateRole{ID: in.Id, Patch: patch})
	if err != nil {
		return nil, err
	}
	return roleView(role), nil
}

func (s *RoleService) DeleteRole(ctx context.Context, in *v1.DeleteRoleRequest) (*v1.DeleteRoleResponse, error) {
	if err := s.Commands.Delete.Handle(ctx, biz.DeleteRole{ID: in.Id}); err != nil {
		return nil, err
	}
	return &v1.DeleteRoleResponse{}, nil
}
