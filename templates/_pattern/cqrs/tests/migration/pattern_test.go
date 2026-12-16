package migration_test

import (
	"context"

	"example.com/starter/internal/biz"
)

// createRole creates a role through the pattern's write path, so the shared
// suite can check its transaction without a running server.
func createRole(ctx context.Context, store biz.RoleRepo, name string, permissions []string) (biz.Role, error) {
	return biz.CreateRoleHandler{Repo: store}.Handle(ctx, biz.CreateRole{Name: name, Permissions: permissions})
}
