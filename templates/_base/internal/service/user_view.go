package service

import (
	"google.golang.org/protobuf/types/known/timestamppb"

	v1 "example.com/starter/api/auth/v1"
	"example.com/starter/internal/biz"
)

func UserView(p biz.Profile) *v1.UserView {
	out := &v1.UserView{Id: p.ID, Name: p.Name, Email: p.Email, EmailVerified: p.EmailVerified, CreatedAt: timestamppb.New(p.CreatedAt), UpdatedAt: timestamppb.New(p.UpdatedAt), Permissions: p.Permissions}
	for _, r := range p.Roles {
		out.Roles = append(out.Roles, &v1.UserView_Role{Id: r.ID, Name: r.Name})
	}
	return out
}
