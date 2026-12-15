package main

import (
	"example.com/starter/internal/biz"
	"example.com/starter/internal/data"
	"example.com/starter/internal/service"
)

// newUserServices builds the user and role services on the Standard use
// cases. Ending sessions goes through auth.
func newUserServices(store *data.Store, auth *biz.AuthUseCase, audit *biz.Auditor) (*service.UserService, *service.RoleService) {
	users := &service.UserService{Usecase: biz.UserUsecase{Repo: data.NewUserRepo(store), Auth: auth, Audit: audit}}
	roles := &service.RoleService{Roles: biz.RoleUseCase{Store: store, Audit: audit}}
	return users, roles
}
