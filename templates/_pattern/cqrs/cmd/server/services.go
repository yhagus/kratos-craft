package main

import (
	"example.com/starter/internal/biz"
	"example.com/starter/internal/data"
	"example.com/starter/internal/service"
)

// newUserServices builds the user and role services on CQRS command and
// query handlers sharing one repository and store. Ending sessions goes
// through auth.
func newUserServices(store *data.Store, auth *biz.AuthUsecase, audit *biz.Auditor) (*service.UserService, *service.RoleService) {
	users := &service.UserService{Commands: biz.NewUserCommands(store, auth, audit), Queries: biz.NewUserQueries(store)}
	roles := &service.RoleService{Commands: biz.NewRoleCommands(store, audit), Queries: biz.NewRoleQueries(store)}
	return users, roles
}
