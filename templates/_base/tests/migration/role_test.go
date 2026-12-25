package migration_test

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	grpcHealth "google.golang.org/grpc/health/grpc_health_v1"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"

	authv1 "example.com/starter/api/auth/v1"
	v1 "example.com/starter/api/role/v1"
	"example.com/starter/internal/conf"
	"example.com/starter/tests/support"
)

func testRoles(t *testing.T, base string, conn *grpc.ClientConn, token string) {
	t.Helper()
	ctx := metadata.AppendToOutgoingContext(t.Context(), "authorization", "Bearer "+token)
	rpc := v1.NewRoleServiceClient(conn)
	apiHTTP(t, base, "GET", "roles", "", "", 401, "AUTH_UNAUTHENTICATED")
	b, _ := apiHTTP(t, base, "GET", "permissions", "", token, 200, "")
	var catalog []string
	if json.Unmarshal(b, &catalog) != nil || len(catalog) != 10 || !slices.IsSorted(catalog) {
		t.Fatalf("permission catalog: %s", b)
	}
	if rpcEnabled {
		grants, err := v1.NewPermissionServiceClient(conn).ListPermissions(ctx, &v1.ListPermissionsRequest{})
		if err != nil || !slices.Equal(catalog, grants.Items) {
			t.Fatalf("RPC permission catalog: %v %v", grants, err)
		}
	}
	for _, body := range []string{`{"name":"A","permissions":[]}`, `{"name":"reader"}`, `{"name":"reader","permissions":["bogus"]}`, `{"name":"reader","permissions":["roles:read","roles:read"]}`} {
		apiHTTP(t, base, "POST", "roles", body, token, 400, "VALIDATION_FAILED")
	}
	b, _ = apiHTTP(t, base, "POST", "roles", `{"name":" reader ","description":" View ","permissions":["roles:read"]}`, token, 201, "")
	var role v1.RoleView
	if protojson.Unmarshal(b, &role) != nil || role.Name != "reader" || role.Description != "View" || role.IsSystem || role.CreatedAt == nil || role.UpdatedAt == nil {
		t.Fatalf("create: %s", b)
	}
	if rpcEnabled {
		read, err := rpc.GetRole(ctx, &v1.GetRoleRequest{Id: role.Id})
		if err != nil || !proto.Equal(read, &role) {
			t.Fatalf("get: %v %v", read, err)
		}
		_, err = rpc.CreateRole(ctx, &v1.CreateRoleRequest{Name: "reader", Permissions: &v1.Permissions{}})
		if status.Code(err) != codes.AlreadyExists {
			t.Fatalf("duplicate: %v", err)
		}
	} else {
		apiHTTP(t, base, "POST", "roles", `{"name":"reader","permissions":[]}`, token, 409, "ROLE_NAME_TAKEN")
	}
	b, _ = apiHTTP(t, base, "GET", "roles", "", token, 200, "")
	var list []struct {
		Id, Name string
		IsSystem bool
	}
	if json.Unmarshal(b, &list) != nil || len(list) != 3 || list[0].Name != "admin" || !list[0].IsSystem || list[1].Name != "reader" || list[2].Name != "user" {
		t.Fatalf("list: %s", b)
	}
	for _, system := range []string{list[0].Id, list[2].Id} {
		apiHTTP(t, base, "PATCH", "roles/"+system, `{"name":"rename"}`, token, 409, "ROLE_PROTECTED")
		if !rpcEnabled {
			apiHTTP(t, base, "DELETE", "roles/"+system, "", token, 409, "ROLE_PROTECTED")
		} else if _, err := rpc.DeleteRole(ctx, &v1.DeleteRoleRequest{Id: system}); status.Code(err) != codes.FailedPrecondition {
			t.Fatalf("system delete: %v", err)
		}
	}
	admin := &v1.RoleView{}
	if rpcEnabled {
		var err error
		if admin, err = rpc.UpdateRole(ctx, &v1.UpdateRoleRequest{Id: list[0].Id, Permissions: &v1.Permissions{}}); err != nil {
			t.Fatal(err)
		}
	} else {
		b, _ = apiHTTP(t, base, "PATCH", "roles/"+list[0].Id, `{"permissions":[]}`, token, 200, "")
		if err := protojson.Unmarshal(b, admin); err != nil {
			t.Fatal(err)
		}
	}
	if !slices.Equal(admin.Permissions, catalog) {
		t.Fatalf("admin grants: %v", admin)
	}
	apiHTTP(t, base, "PATCH", "roles/"+role.Id, `{"name":"reviewer"}`, token, 200, "")
	b, _ = apiHTTP(t, base, "GET", "roles/"+role.Id, "", token, 200, "")
	if protojson.Unmarshal(b, &role) != nil || role.Name != "reviewer" || !slices.Equal(role.Permissions, []string{"roles:read"}) {
		t.Fatalf("patch: %s", b)
	}
	member := testCurrentGrants(t, base, conn, token, role.Id, list[2].Id)
	b, _ = apiHTTP(t, base, "DELETE", "roles/"+role.Id, "", token, 204, "")
	if len(b) != 0 {
		t.Fatal("delete returned a body")
	}
	apiHTTP(t, base, "GET", "roles/"+role.Id, "", token, 404, "NOT_FOUND")
	apiHTTP(t, base, "GET", "roles", "", member, 403, "AUTH_FORBIDDEN")
	b, _ = authHTTP(t, base, "GET", "me", "", member, 200, "")
	var profile authv1.UserView
	if protojson.Unmarshal(b, &profile) != nil || len(profile.Roles) != 1 || profile.Roles[0].Name != "user" || !slices.Equal(profile.Permissions, []string{"users:read"}) {
		t.Fatalf("deleted membership: %s", b)
	}
	authHTTP(t, base, "POST", "logout", "", member, 204, "")
	testRoleRollback(t, base, conn, token)
	if rpcEnabled {
		testUndeclaredRPC(t, conn, token)
	}
}

func testCurrentGrants(t *testing.T, base string, conn *grpc.ClientConn, admin, roleID, userRoleID string) string {
	t.Helper()
	ctx := metadata.AppendToOutgoingContext(t.Context(), "authorization", "Bearer "+admin)
	b, _ := apiHTTP(t, base, "GET", "users?search=other@example.test", "", admin, 200, "")
	var found authv1.ListUsersResponse
	if protojson.Unmarshal(b, &found) != nil || len(found.Items) != 1 {
		t.Fatalf("find role member: %s", b)
	}
	membership := `{"emailVerified":true,"roleIds":["` + roleID + `","` + userRoleID + `"]}`
	if !rpcEnabled {
		apiHTTP(t, base, "PATCH", "users/"+found.Items[0].Id, membership, admin, 200, "")
	} else if _, err := authv1.NewUserServiceClient(conn).UpdateUser(ctx, &authv1.UpdateUserRequest{Id: found.Items[0].Id, EmailVerified: proto.Bool(true), RoleIds: &authv1.RoleIds{Values: []string{roleID, userRoleID}}}); err != nil {
		t.Fatal(err)
	}
	login := signIn(t, base, authv1.NewAuthServiceClient(conn), "other@example.test", "test-admin-secret")
	if !slices.Equal(login.User.Permissions, []string{"roles:read", "users:read"}) {
		t.Fatalf("union: %v", login.User.Permissions)
	}
	token := login.AccessToken
	member := metadata.AppendToOutgoingContext(t.Context(), "authorization", "Bearer "+token)
	rpc := v1.NewRoleServiceClient(conn)
	apiHTTP(t, base, "GET", "roles", "", token, 200, "")
	apiHTTP(t, base, "DELETE", "roles/"+roleID, "", token, 403, "AUTH_FORBIDDEN")
	apiHTTP(t, base, "PATCH", "roles/"+roleID, `{"permissions":[]}`, admin, 200, "")
	if rpcEnabled {
		if _, err := rpc.ListRoles(member, &v1.ListRolesRequest{}); status.Code(err) != codes.PermissionDenied {
			t.Fatalf("stale grant: %v", err)
		}
		if _, err := rpc.UpdateRole(ctx, &v1.UpdateRoleRequest{Id: roleID, Permissions: &v1.Permissions{Values: []string{"roles:read"}}}); err != nil {
			t.Fatal(err)
		}
		if _, err := rpc.ListRoles(member, &v1.ListRolesRequest{}); err != nil {
			t.Fatal(err)
		}
	} else {
		apiHTTP(t, base, "GET", "roles", "", token, 403, "AUTH_FORBIDDEN")
		apiHTTP(t, base, "PATCH", "roles/"+roleID, `{"permissions":["roles:read"]}`, admin, 200, "")
		apiHTTP(t, base, "GET", "roles", "", token, 200, "")
	}
	return token
}

// testRoleRollback makes the database refuse a grant, the last write of a
// role change, and checks that the refused changes left nothing behind.
func testRoleRollback(t *testing.T, base string, conn *grpc.ClientConn, token string) {
	t.Helper()
	cfg, err := conf.Load()
	if err != nil {
		t.Fatal(err)
	}
	const (
		create = `{"name":"inspector","permissions":["users:read","sessions:revoke"]}`
		update = `{"name":"renamed","description":"Changed","permissions":["sessions:revoke"]}`
	)
	b, _ := apiHTTP(t, base, "POST", "roles", `{"name":"auditor","description":"Audits","permissions":["users:read"]}`, token, 201, "")
	var auditor v1.RoleView
	if err := protojson.Unmarshal(b, &auditor); err != nil {
		t.Fatal(err)
	}
	path := "roles/" + auditor.Id

	allow := support.OpenState(t, cfg).RefuseGrant(t, "sessions:revoke")
	apiHTTP(t, base, "POST", "roles", create, token, 500, "INTERNAL_ERROR")
	apiHTTP(t, base, "PATCH", path, update, token, 500, "INTERNAL_ERROR")
	if rpcEnabled {
		ctx := metadata.AppendToOutgoingContext(t.Context(), "authorization", "Bearer "+token)
		rpc := v1.NewRoleServiceClient(conn)
		if _, err := rpc.CreateRole(ctx, &v1.CreateRoleRequest{Name: "inspector", Permissions: &v1.Permissions{Values: []string{"users:read", "sessions:revoke"}}}); status.Code(err) != codes.Internal {
			t.Errorf("RPC create with a refused grant: %v, want Internal", err)
		}
		if _, err := rpc.UpdateRole(ctx, &v1.UpdateRoleRequest{Id: auditor.Id, Name: proto.String("renamed"), Permissions: &v1.Permissions{Values: []string{"sessions:revoke"}}}); status.Code(err) != codes.Internal {
			t.Errorf("RPC update with a refused grant: %v, want Internal", err)
		}
	}
	b, _ = apiHTTP(t, base, "GET", "roles", "", token, 200, "")
	if strings.Contains(string(b), `"inspector"`) {
		t.Errorf("refused create left the role behind: %s", b)
	}
	b, _ = apiHTTP(t, base, "GET", path, "", token, 200, "")
	var stored v1.RoleView
	if err := protojson.Unmarshal(b, &stored); err != nil {
		t.Fatal(err)
	}
	if stored.Name != "auditor" || stored.Description != "Audits" || !slices.Equal(stored.Permissions, []string{"users:read"}) {
		t.Errorf("refused update changed the role: %s", b)
	}

	// The same requests succeed once the database accepts the grant.
	allow()
	b, _ = apiHTTP(t, base, "POST", "roles", create, token, 201, "")
	var inspector v1.RoleView
	if err := protojson.Unmarshal(b, &inspector); err != nil {
		t.Fatal(err)
	}
	apiHTTP(t, base, "PATCH", path, update, token, 200, "")
	for _, id := range []string{auditor.Id, inspector.Id} {
		apiHTTP(t, base, "DELETE", "roles/"+id, "", token, 204, "")
	}
}

// testUndeclaredRPC calls the standard gRPC health service, which declares
// no access policy: the server denies it to everyone.
func testUndeclaredRPC(t *testing.T, conn *grpc.ClientConn, token string) {
	t.Helper()
	health := grpcHealth.NewHealthClient(conn)
	if _, err := health.Check(t.Context(), &grpcHealth.HealthCheckRequest{}); status.Code(err) != codes.Unauthenticated {
		t.Errorf("anonymous call without a policy: %v, want Unauthenticated", err)
	}
	ctx := metadata.AppendToOutgoingContext(t.Context(), "authorization", "Bearer "+token)
	if _, err := health.Check(ctx, &grpcHealth.HealthCheckRequest{}); status.Code(err) != codes.PermissionDenied {
		t.Errorf("signed-in call without a policy: %v, want PermissionDenied", err)
	}
}
