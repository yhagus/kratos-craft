package main

import (
	"example.com/starter/internal/biz"
	"example.com/starter/internal/data"
	"example.com/starter/internal/service"
)

// newUserServices builds the user and role services on CQRS command and
// query handlers sharing one repository and store. Ending sessions goes
// through auth.
func newUserServices(store *data.Store, auth *biz.AuthUseCase, audit *biz.Auditor) (*service.UserService, *service.RoleService) {
	repo := data.NewUserRepo(store)
	users := &service.UserService{Commands: biz.NewUserCommands(repo, auth, audit), Queries: biz.NewUserQueries(repo)}
	roles := &service.RoleService{Commands: biz.NewRoleCommands(store, audit), Queries: biz.NewRoleQueries(store)}
	return users, roles
}
