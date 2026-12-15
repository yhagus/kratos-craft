package service

import (
	"context"
	"slices"

	"google.golang.org/protobuf/types/known/timestamppb"

	v1 "example.com/starter/api/role/v1"
	"example.com/starter/internal/biz"
)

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
