package server

import "example.com/starter/internal/service"

// Services holds the application services that every transport serves. To add
// a service, add its field here, construct it in cmd/server/main.go and
// register it in NewHTTPServer and, in dual-transport projects, NewGRPCServer.
type Services struct {
	Health *service.HealthService
	Auth   *service.AuthService
	Users  *service.UserService
	Roles  *service.RoleService
}
