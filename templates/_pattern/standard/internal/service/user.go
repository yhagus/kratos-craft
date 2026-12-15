package service

import (
	"context"

	v1 "example.com/starter/api/auth/v1"
	"example.com/starter/internal/biz"
)

type UserService struct {
	v1.UnimplementedUserServiceServer
	Usecase biz.UserUsecase
}

func (s *UserService) CreateUser(ctx context.Context, in *v1.CreateUserRequest) (*v1.UserView, error) {
	p, err := s.Usecase.Create(ctx, biz.User{Email: in.Email, Name: in.Name, EmailVerified: in.EmailVerified}, in.Password, in.RoleIds.GetValues())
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
	p, err := s.Usecase.Update(ctx, in.Id, patch, in.Password)
	if err != nil {
		return nil, err
	}
	return UserView(p), nil
}

func (s *UserService) GetUser(ctx context.Context, in *v1.GetUserRequest) (*v1.UserView, error) {
	p, err := s.Usecase.Repo.Profile(ctx, in.Id)
	if err != nil {
		return nil, err
	}
	return UserView(p), nil
}

func (s *UserService) ListUsers(ctx context.Context, in *v1.ListUsersRequest) (*v1.ListUsersResponse, error) {
	page, limit := in.GetPage(), in.GetLimit()
	items, total, err := s.Usecase.Repo.ListUsers(ctx, in.Search, int(page-1)*int(limit), int(limit))
	if err != nil {
		return nil, err
	}
	out := &v1.ListUsersResponse{Page: page, Limit: limit, Total: int32(total)}
	for _, p := range items {
		out.Items = append(out.Items, UserView(p))
	}
	return out, nil
}

func (s *UserService) DeleteUser(ctx context.Context, in *v1.DeleteUserRequest) (*v1.DeleteUserResponse, error) {
	if err := s.Usecase.Delete(ctx, Current(ctx).Profile.ID, in.Id); err != nil {
		return nil, err
	}
	return &v1.DeleteUserResponse{}, nil
}

func (s *AuthService) UpdateProfile(ctx context.Context, in *v1.UpdateProfileRequest) (*v1.UserView, error) {
	p, err := s.Users.Usecase.Update(ctx, Current(ctx).Profile.ID, biz.UserPatch{Name: &in.Name}, nil)
	if err != nil {
		return nil, err
	}
	return UserView(p), nil
}
