package service

import (
	"context"

	v1 "example.com/starter/api/auth/v1"
	"example.com/starter/internal/biz"
)

// UpdateProfile renames the signed-in user through the user operations.
func (s *AuthService) UpdateProfile(ctx context.Context, in *v1.UpdateProfileRequest) (*v1.UserView, error) {
	p, err := s.Users.Commands.Update.Handle(ctx, biz.UpdateUser{ID: Current(ctx).Profile.ID, Patch: biz.UserPatch{Name: &in.Name}})
	if err != nil {
		return nil, err
	}
	return UserView(p), nil
}
