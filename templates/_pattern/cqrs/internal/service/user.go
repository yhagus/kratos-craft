package service

import (
	"context"

	v1 "example.com/starter/api/auth/v1"
	"example.com/starter/internal/biz"
)

// UserService maps the user API to user commands and queries.
type UserService struct {
	v1.UnimplementedUserServiceServer
	Commands biz.UserCommands
	Queries  biz.UserQueries
}

func (s *UserService) CreateUser(ctx context.Context, in *v1.CreateUserRequest) (*v1.UserView, error) {
	p, err := s.Commands.Create.Handle(ctx, biz.CreateUser{
		User:     biz.User{Email: in.Email, Name: in.Name, EmailVerified: in.EmailVerified},
		Password: in.Password,
		RoleIDs:  in.RoleIds.GetValues(),
	})
	if err != nil {
		return nil, err
	}
	return UserView(p), nil
}

func (s *UserService) UpdateUser(ctx context.Context, in *v1.UpdateUserRequest) (*v1.UserView, error) {
	patch := biz.UserPatch{Email: in.Email, Name: in.Name, EmailVerified: in.EmailVerified}
	if in.RoleIds != nil {
		patch.RoleIDs = &in.RoleIds.Values
	}
	p, err := s.Commands.Update.Handle(ctx, biz.UpdateUser{ID: in.Id, Patch: patch, Password: in.Password})
	if err != nil {
		return nil, err
	}
	return UserView(p), nil
}

func (s *UserService) GetUser(ctx context.Context, in *v1.GetUserRequest) (*v1.UserView, error) {
	p, err := s.Queries.Get.Handle(ctx, biz.GetUser{ID: in.Id})
	if err != nil {
		return nil, err
	}
	return UserView(p), nil
}

func (s *UserService) ListUsers(ctx context.Context, in *v1.ListUsersRequest) (*v1.ListUsersResponse, error) {
	page, limit := in.GetPage(), in.GetLimit()
	result, err := s.Queries.List.Handle(ctx, biz.ListUsers{Search: in.Search, Offset: int(page-1) * int(limit), Limit: int(limit)})
	if err != nil {
		return nil, err
	}
	out := &v1.ListUsersResponse{Page: page, Limit: limit, Total: int32(result.Total)}
	for _, p := range result.Items {
		out.Items = append(out.Items, UserView(p))
	}
	return out, nil
}

func (s *UserService) DeleteUser(ctx context.Context, in *v1.DeleteUserRequest) (*v1.DeleteUserResponse, error) {
	if err := s.Commands.Delete.Handle(ctx, biz.DeleteUser{ActorID: Current(ctx).Profile.ID, ID: in.Id}); err != nil {
		return nil, err
	}
	return &v1.DeleteUserResponse{}, nil
}

func (s *AuthService) UpdateProfile(ctx context.Context, in *v1.UpdateProfileRequest) (*v1.UserView, error) {
	p, err := s.Users.Commands.Update.Handle(ctx, biz.UpdateUser{ID: Current(ctx).Profile.ID, Patch: biz.UserPatch{Name: &in.Name}})
	if err != nil {
		return nil, err
	}
	return UserView(p), nil
}
