package migration_test

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"slices"
	"testing"

	khttp "github.com/go-kratos/kratos/v3/transport/http"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials/insecure"
	grpcHealth "google.golang.org/grpc/health/grpc_health_v1"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"

	authv1 "example.com/starter/api/auth/v1"
	v1 "example.com/starter/api/role/v1"
	"example.com/starter/internal/biz"
	"example.com/starter/internal/conf"
	"example.com/starter/internal/data"
	"example.com/starter/internal/server"
	"example.com/starter/internal/service"
)

func testRoles(t *testing.T, base string, conn *grpc.ClientConn, token string) {
	t.Helper()
	ctx := metadata.AppendToOutgoingContext(t.Context(), "authorization", "Bearer "+token)
	rpc := v1.NewRoleServiceClient(conn)
	apiHTTP(t, base, "GET", "roles", "", "", 401, "AUTH_UNAUTHENTICATED")
	b, _ := apiHTTP(t, base, "GET", "permissions", "", token, 200, "")
	var catalog []string
	grants, err := v1.NewPermissionServiceClient(conn).ListPermissions(ctx, &v1.ListPermissionsRequest{})
	if err != nil || json.Unmarshal(b, &catalog) != nil || len(catalog) != 10 || !slices.IsSorted(catalog) || !slices.Equal(catalog, grants.Items) {
		t.Fatalf("permission catalog: %s %v", b, err)
	}
	for _, body := range []string{`{"name":"A","permissions":[]}`, `{"name":"reader"}`, `{"name":"reader","permissions":["bogus"]}`} {
		apiHTTP(t, base, "POST", "roles", body, token, 400, "VALIDATION_FAILED")
	}
	b, _ = apiHTTP(t, base, "POST", "roles", `{"name":" reader ","description":" View ","permissions":["roles:read"]}`, token, 201, "")
	var role v1.RoleView
	if protojson.Unmarshal(b, &role) != nil || role.Name != "reader" || role.Description != "View" || role.IsSystem || role.CreatedAt == nil || role.UpdatedAt == nil {
		t.Fatalf("create: %s", b)
	}
	read, err := rpc.GetRole(ctx, &v1.GetRoleRequest{Id: role.Id})
	if err != nil || !proto.Equal(read, &role) {
		t.Fatalf("get: %v %v", read, err)
	}
	_, err = rpc.CreateRole(ctx, &v1.CreateRoleRequest{Name: "reader", Permissions: &v1.Permissions{}})
	if status.Code(err) != codes.AlreadyExists {
		t.Fatalf("duplicate: %v", err)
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
		_, err = rpc.DeleteRole(ctx, &v1.DeleteRoleRequest{Id: system})
		if status.Code(err) != codes.FailedPrecondition {
			t.Fatalf("system delete: %v", err)
		}
	}
	admin, err := rpc.UpdateRole(ctx, &v1.UpdateRoleRequest{Id: list[0].Id, Permissions: &v1.Permissions{}})
	if err != nil || !slices.Equal(admin.Permissions, catalog) {
		t.Fatalf("admin grants: %v %v", admin, err)
	}
	apiHTTP(t, base, "PATCH", "roles/"+role.Id, `{"name":"reviewer"}`, token, 200, "")
	b, _ = apiHTTP(t, base, "GET", "roles/"+role.Id, "", token, 200, "")
	if protojson.Unmarshal(b, &role) != nil || role.Name != "reviewer" || !slices.Equal(role.Permissions, []string{"roles:read"}) {
		t.Fatalf("patch: %s", b)
	}
	member := testCurrentGrants(t, base, conn, token, role.Id)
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
}

func testCurrentGrants(t *testing.T, base string, conn *grpc.ClientConn, admin, roleID string) string {
	cfg, err := conf.Load()
	if err != nil {
		t.Fatal(err)
	}
	pool, err := data.Open(cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	// Assign two roles until user administration is available.
	if _, err = pool.ExecContext(t.Context(), "UPDATE users SET email_verified=true WHERE email='other@example.test'"); err != nil {
		t.Fatal(err)
	}
	if _, err = pool.ExecContext(t.Context(), `INSERT INTO user_roles SELECT users.id,roles.id FROM users CROSS JOIN roles WHERE email='other@example.test' AND roles.name IN ('user','reviewer')`); err != nil {
		t.Fatal(err)
	}
	auth := authv1.NewAuthServiceClient(conn)
	login, err := auth.Login(t.Context(), &authv1.LoginRequest{Email: "other@example.test", Password: "test-admin-secret"})
	if err != nil || !slices.Equal(login.User.Permissions, []string{"roles:read", "users:read"}) {
		t.Fatalf("union: %v", err)
	}
	token := login.AccessToken
	member := metadata.AppendToOutgoingContext(t.Context(), "authorization", "Bearer "+token)
	rpc := v1.NewRoleServiceClient(conn)
	apiHTTP(t, base, "GET", "roles", "", token, 200, "")
	apiHTTP(t, base, "DELETE", "roles/"+roleID, "", token, 403, "AUTH_FORBIDDEN")
	apiHTTP(t, base, "PATCH", "roles/"+roleID, `{"permissions":[]}`, admin, 200, "")
	if _, err := rpc.ListRoles(member, &v1.ListRolesRequest{}); status.Code(err) != codes.PermissionDenied {
		t.Fatalf("stale grant: %v", err)
	}
	ctx := metadata.AppendToOutgoingContext(t.Context(), "authorization", "Bearer "+admin)
	if _, err := rpc.UpdateRole(ctx, &v1.UpdateRoleRequest{Id: roleID, Permissions: &v1.Permissions{Values: []string{"roles:read"}}}); err != nil {
		t.Fatal(err)
	}
	if _, err := rpc.ListRoles(member, &v1.ListRolesRequest{}); err != nil {
		t.Fatal(err)
	}
	testMissingPolicy(t, cfg, admin)
	return token
}

func testMissingPolicy(t *testing.T, cfg *conf.Config, token string) {
	pool, err := data.Open(cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	store, err := data.NewStore(pool)
	if err != nil {
		t.Fatal(err)
	}
	cache := data.OpenRedis(cfg.RedisAddr)
	defer cache.Close()
	auth := &service.AuthService{Auth: &biz.AuthUseCase{Store: store, Cache: cache, Secret: []byte(cfg.JwtSecret)}}
	health := &service.HealthService{}
	roles := &service.RoleService{}
	// Standard gRPC health has a method descriptor without the project's policy extension.
	h := server.NewHTTPServer("127.0.0.1:0", health, auth, roles, false)
	h.Route("/").Handle("GET", "/api/v1/undeclared", func(ctx khttp.Context) error {
		khttp.SetOperation(ctx, grpcHealth.Health_Check_FullMethodName)
		_, err := ctx.Middleware(func(context.Context, any) (any, error) { return nil, nil })(ctx, &grpcHealth.HealthCheckRequest{})
		return err
	})
	ts := httptest.NewServer(h)
	defer ts.Close()
	apiHTTP(t, ts.URL, "GET", "undeclared", "", "", 401, "AUTH_UNAUTHENTICATED")
	apiHTTP(t, ts.URL, "GET", "undeclared", "", token, 403, "AUTH_FORBIDDEN")
	g := server.NewGRPCServer("127.0.0.1:0", health, auth, roles)
	endpoint, err := g.Endpoint()
	if err != nil {
		t.Fatal(err)
	}
	go g.Start(t.Context())
	defer g.Stop(context.Background())
	conn, err := grpc.NewClient(endpoint.Host, grpc.WithTransportCredentials(insecure.NewCredentials()))
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	client := grpcHealth.NewHealthClient(conn)
	if _, err := client.Check(t.Context(), &grpcHealth.HealthCheckRequest{}); status.Code(err) != codes.Unauthenticated {
		t.Fatalf("undeclared: %v", err)
	}
	ctx := metadata.AppendToOutgoingContext(t.Context(), "authorization", "Bearer "+token)
	if _, err := client.Check(ctx, &grpcHealth.HealthCheckRequest{}); status.Code(err) != codes.PermissionDenied {
		t.Fatalf("undeclared: %v", err)
	}
}
