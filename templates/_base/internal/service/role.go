package service

import (
	"context"
	"slices"

	"google.golang.org/protobuf/types/known/timestamppb"

	v1 "example.com/starter/api/role/v1"
	"example.com/starter/internal/biz"
)

type RoleService struct {
	v1.UnimplementedRoleServiceServer
	Roles biz.RoleUseCase
}

type PermissionService struct {
	v1.UnimplementedPermissionServiceServer
}

func (*PermissionService) ListPermissions(context.Context, *v1.ListPermissionsRequest) (*v1.ListPermissionsResponse, error) {
	items := biz.Permissions()
	slices.Sort(items)
	return &v1.ListPermissionsResponse{Items: items}, nil
}

func roleView(r biz.Role) *v1.RoleView {
	return &v1.RoleView{Id: r.ID, Name: r.Name, Description: r.Description, Permissions: r.Permissions, IsSystem: r.IsSystem, CreatedAt: timestamppb.New(r.CreatedAt), UpdatedAt: timestamppb.New(r.UpdatedAt)}
}

func (s *RoleService) ListRoles(ctx context.Context, _ *v1.ListRolesRequest) (*v1.ListRolesResponse, error) {
	roles, err := s.Roles.Store.Roles(ctx, "")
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
	roles, err := s.Roles.Store.Roles(ctx, in.Id)
	if err != nil {
		return nil, err
	}
	return roleView(roles[0]), nil
}

func (s *RoleService) CreateRole(ctx context.Context, in *v1.CreateRoleRequest) (*v1.RoleView, error) {
	role, err := s.Roles.Create(ctx, in.Name, in.Description, in.Permissions.GetValues())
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
	role, err := s.Roles.Update(ctx, in.Id, patch)
	if err != nil {
		return nil, err
	}
	return roleView(role), nil
}

func (s *RoleService) DeleteRole(ctx context.Context, in *v1.DeleteRoleRequest) (*v1.DeleteRoleResponse, error) {
	if err := s.Roles.Delete(ctx, in.Id); err != nil {
		return nil, err
	}
	return &v1.DeleteRoleResponse{}, nil
}
