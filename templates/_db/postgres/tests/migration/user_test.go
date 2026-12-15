package migration_test

import (
	"encoding/json"
	"strings"
	"testing"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"

	v1 "example.com/starter/api/auth/v1"
)

func testUsers(t *testing.T, base string, conn *grpc.ClientConn, admin *v1.LoginResponse, adminSession string) {
	token := admin.AccessToken
	ctx := metadata.AppendToOutgoingContext(t.Context(), "authorization", "Bearer "+token)
	users := v1.NewUserServiceClient(conn)
	auth := v1.NewAuthServiceClient(conn)
	sessions := v1.NewSessionServiceClient(conn)
	check := func(err error, want codes.Code) {
		t.Helper()
		if status.Code(err) != want {
			t.Fatalf("want %v, got %v", want, err)
		}
	}
	body := `{"email":" Member@Example.Test ","name":" Demo Name ","password":"test-secret","emailVerified":true,"roleIds":["` + admin.User.Roles[0].Id + `"]}`
	b, _ := apiHTTP(t, base, "POST", "users", body, token, 201, "")
	var u v1.UserView
	if protojson.Unmarshal(b, &u) != nil || u.Email != "member@example.test" || u.Name != "Demo Name" || !u.EmailVerified || len(u.Roles) != 1 || len(u.Permissions) != 10 {
		t.Fatalf("created user: %s", b)
	}
	path := "users/" + u.Id
	apiHTTP(t, base, "POST", "users", body, token, 409, "USER_EMAIL_TAKEN")
	_, err := users.CreateUser(ctx, &v1.CreateUserRequest{Email: u.Email, Name: u.Name, Password: "test-secret"})
	check(err, codes.AlreadyExists)
	apiHTTP(t, base, "GET", "users/bad-id", "", token, 400, "BAD_REQUEST")
	apiHTTP(t, base, "DELETE", "users/"+strings.ToUpper(admin.User.Id), "", token, 409, "USER_CANNOT_DELETE_SELF")
	apiHTTP(t, base, "GET", "users?limit=101", "", token, 400, "VALIDATION_FAILED")
	_, err = users.ListUsers(ctx, &v1.ListUsersRequest{Page: proto.Int32(0)})
	check(err, codes.InvalidArgument)
	b, _ = apiHTTP(t, base, "GET", "users?search=%20Mo%20Na%20", "", token, 200, "")
	var list v1.ListUsersResponse
	if protojson.Unmarshal(b, &list) != nil || list.Total != 1 || list.Page != 1 || list.Limit != 20 || len(list.Items) != 1 || !proto.Equal(&u, list.Items[0]) {
		t.Fatalf("search: %s", b)
	}
	page, err := users.ListUsers(ctx, &v1.ListUsersRequest{Search: "MeMbEr@", Page: proto.Int32(2), Limit: proto.Int32(1)})
	if err != nil || page.Total != 1 || len(page.Items) != 0 {
		t.Fatalf("page: %v %v", page, err)
	}
	apiHTTP(t, base, "PATCH", path, `{"name":"wrong","roleIds":["`+adminSession+`"]}`, token, 400, "VALIDATION_FAILED")
	_, err = users.UpdateUser(ctx, &v1.UpdateUserRequest{Id: u.Id, RoleIds: &v1.RoleIds{Values: []string{adminSession}}})
	check(err, codes.InvalidArgument)
	got, err := users.GetUser(ctx, &v1.GetUserRequest{Id: u.Id})
	if err != nil || !proto.Equal(&u, got) {
		t.Fatalf("invalid update persisted: %v %v", got, err)
	}
	login := func(password string) *v1.LoginResponse {
		t.Helper()
		l, err := auth.Login(t.Context(), &v1.LoginRequest{Email: u.Email, Password: password})
		if err != nil {
			t.Fatal(err)
		}
		return l
	}
	first := login("test-secret")
	member := metadata.AppendToOutgoingContext(t.Context(), "authorization", "Bearer "+first.AccessToken)
	renamed, err := users.UpdateUser(ctx, &v1.UpdateUserRequest{Id: u.Id, Name: proto.String("Renamed")})
	if err != nil || len(renamed.Roles) != 1 || renamed.Name != "Renamed" {
		t.Fatalf("omitted roles: %v %v", renamed, err)
	}
	apiHTTP(t, base, "GET", "users", "", first.AccessToken, 200, "")
	apiHTTP(t, base, "PATCH", path, `{"roleIds":[]}`, token, 200, "")
	apiHTTP(t, base, "GET", "users", "", first.AccessToken, 403, "AUTH_FORBIDDEN")
	_, err = users.GetUser(member, &v1.GetUserRequest{Id: u.Id})
	check(err, codes.PermissionDenied)
	apiHTTP(t, base, "GET", path+"/sessions", "", first.AccessToken, 403, "AUTH_FORBIDDEN")
	_, err = sessions.ListUserSessions(member, &v1.ListUserSessionsRequest{Id: u.Id})
	check(err, codes.PermissionDenied)
	authHTTP(t, base, "PATCH", "me", `{"name":" Self "}`, first.AccessToken, 200, "")
	me, err := auth.UpdateProfile(member, &v1.UpdateProfileRequest{Name: " Changed "})
	if err != nil || me.Name != "Changed" || len(me.Roles) != 0 {
		t.Fatalf("profile: %v %v", me, err)
	}
	devices, err := sessions.ListUserSessions(ctx, &v1.ListUserSessionsRequest{Id: u.Id})
	if err != nil || len(devices.Items) != 1 || devices.Items[0].Current {
		t.Fatalf("sessions: %v %v", devices, err)
	}
	apiHTTP(t, base, "DELETE", path+"/sessions/"+adminSession, "", token, 404, "NOT_FOUND")
	_, err = sessions.RevokeUserSession(ctx, &v1.RevokeUserSessionRequest{Id: u.Id, SessionId: adminSession})
	check(err, codes.NotFound)
	apiHTTP(t, base, "DELETE", path+"/sessions/"+devices.Items[0].Id, "", token, 204, "")
	_, err = auth.GetProfile(member, &v1.GetProfileRequest{})
	check(err, codes.Unauthenticated)
	second := login("test-secret")
	third := login("test-secret")
	b, _ = apiHTTP(t, base, "GET", path+"/sessions", "", token, 200, "")
	var active []struct {
		Id      string
		Current bool
	}
	if json.Unmarshal(b, &active) != nil || len(active) != 2 || active[0].Current {
		t.Fatalf("devices: %s", b)
	}
	// If login commits first it must be revoked. If the update wins, old credentials must fail.
	type attempt struct {
		result *v1.LoginResponse
		err    error
	}
	concurrent := make(chan attempt, 1)
	go func() {
		l, err := auth.Login(t.Context(), &v1.LoginRequest{Email: u.Email, Password: "test-secret"})
		concurrent <- attempt{l, err}
	}()
	_, err = users.UpdateUser(ctx, &v1.UpdateUserRequest{Id: u.Id, Password: proto.String("changed-secret")})
	check(err, codes.OK)
	oldSessions := []*v1.LoginResponse{second, third}
	a := <-concurrent
	if a.err != nil {
		check(a.err, codes.Unauthenticated)
	} else {
		oldSessions = append(oldSessions, a.result)
	}
	for _, old := range oldSessions {
		authHTTP(t, base, "GET", "me", "", old.AccessToken, 401, "AUTH_UNAUTHENTICATED")
		_, err = auth.Refresh(t.Context(), &v1.RefreshRequest{RefreshToken: &old.RefreshToken})
		check(err, codes.Unauthenticated)
	}
	final := login("changed-secret")
	apiHTTP(t, base, "DELETE", path, "", token, 204, "")
	authHTTP(t, base, "GET", "me", "", final.AccessToken, 401, "AUTH_UNAUTHENTICATED")
	_, err = users.GetUser(ctx, &v1.GetUserRequest{Id: u.Id})
	check(err, codes.NotFound)
}
