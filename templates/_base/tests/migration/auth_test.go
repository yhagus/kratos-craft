package migration_test

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"strings"
	"testing"

	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
	tc "github.com/testcontainers/testcontainers-go"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"

	v1 "example.com/starter/api/auth/v1"
)

func authHTTP(t *testing.T, base, method, path, body, token string, want int, code string, cookies ...*http.Cookie) ([]byte, []*http.Cookie) {
	t.Helper()
	return apiHTTP(t, base, method, "auth/"+path, body, token, want, code, cookies...)
}

func apiHTTP(t *testing.T, base, method, path, body, token string, want int, code string, cookies ...*http.Cookie) ([]byte, []*http.Cookie) {
	t.Helper()
	req, err := http.NewRequestWithContext(t.Context(), method, base+"/api/v1/"+path, strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	for _, cookie := range cookies {
		req.AddCookie(cookie)
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	b, err := io.ReadAll(res.Body)
	if err != nil || res.StatusCode != want {
		t.Fatalf("%s status %d, want %d: %v", path, res.StatusCode, want, err)
	}
	if code != "" {
		var p struct{ ErrorCode string }
		if json.Unmarshal(b, &p) != nil || p.ErrorCode != code {
			t.Fatalf("%s expected %s", path, code)
		}
	}
	return b, res.Cookies()
}

func testAuth(t *testing.T, base, rpcAddr string, redis tc.Container) (string, []string) {
	ctx := t.Context()
	conn, err := grpc.NewClient(rpcAddr, grpc.WithTransportCredentials(insecure.NewCredentials()))
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	rpc := v1.NewAuthServiceClient(conn)
	for _, email := range []string{"unknown@example.test", "admin@example.test"} {
		authHTTP(t, base, "POST", "login", `{"email":"`+email+`","password":"wrong-password"}`, "", 401, "AUTH_INVALID_CREDENTIALS")
	}
	b, cookies := authHTTP(t, base, "POST", "login", `{"email":" ADMIN@Example.Test ","password":"test-admin-secret"}`, "", 200, "")
	var login v1.LoginResponse
	if protojson.Unmarshal(b, &login) != nil || login.User.GetEmail() != "admin@example.test" || len(login.User.Permissions) != 10 || !login.User.EmailVerified || len(login.User.Roles) != 1 || login.User.Roles[0].Name != "admin" || login.AccessToken == "" || login.RefreshToken == "" || login.TokenType != "Bearer" || login.ExpiresIn != 900 {
		t.Fatal("invalid login response")
	}
	claims := jwt.MapClaims{}
	_, err = jwt.ParseWithClaims(login.AccessToken, claims, func(*jwt.Token) (any, error) { return []byte(os.Getenv("JWT_SECRET")), nil }, jwt.WithValidMethods([]string{"HS256"}))
	sid, _ := claims["sid"].(string)
	if err != nil || claims["sub"] != login.User.Id || uuid.Validate(sid) != nil || claims["exp"].(float64)-claims["iat"].(float64) != 900 {
		t.Fatal("invalid access token")
	}
	if len(cookies) != 1 || cookies[0].Name != "refresh_token" || cookies[0].Value != login.RefreshToken || cookies[0].Path != "/api/v1/auth" || !cookies[0].HttpOnly || cookies[0].SameSite != http.SameSiteStrictMode || cookies[0].MaxAge != 2592000 {
		t.Fatal("invalid refresh cookie")
	}
	bearer := metadata.AppendToOutgoingContext(ctx, "authorization", "Bearer "+login.AccessToken)
	if rpcEnabled {
		view, err := rpc.GetProfile(bearer, &v1.GetProfileRequest{})
		if err != nil || !proto.Equal(view, login.User) {
			t.Fatalf("RPC profile mismatch: %v", err)
		}
	}
	testRoles(t, base, conn, login.AccessToken)
	testUsers(t, base, conn, &login, sid)
	second := signIn(t, base, rpc, "admin@example.test", "test-admin-secret")
	if second.AccessToken == login.AccessToken {
		t.Fatal("second login reused the access token")
	}
	testDeviceList(t, base, login.AccessToken, sid)
	if !rpcEnabled {
		authHTTP(t, base, "POST", "logout", "", login.AccessToken, 204, "")
	} else if _, err := rpc.Logout(bearer, &v1.LogoutRequest{}); err != nil {
		t.Fatal(err)
	}
	authHTTP(t, base, "POST", "refresh", `{"refreshToken":"`+login.RefreshToken+`"}`, "", 401, "AUTH_INVALID_REFRESH_TOKEN")
	if code, _, err := redis.Exec(ctx, []string{"redis-cli", "FLUSHDB"}); err != nil || code != 0 {
		t.Fatal("failed to clear Redis")
	}
	for _, bad := range []string{"", "bad", login.AccessToken, second.AccessToken + "x"} {
		authHTTP(t, base, "GET", "me", "", bad, 401, "AUTH_UNAUTHENTICATED")
	}
	authHTTP(t, base, "GET", "me", "", second.AccessToken, 200, "")
	b, cookies = authHTTP(t, base, "POST", "logout", "", second.AccessToken, 204, "")
	if len(b) != 0 || len(cookies) != 1 || cookies[0].MaxAge >= 0 || cookies[0].Value != "" {
		t.Fatal("logout did not clear cookie")
	}
	if rpcEnabled {
		revoked := metadata.AppendToOutgoingContext(ctx, "authorization", "Bearer "+second.AccessToken)
		if _, err := rpc.GetProfile(revoked, &v1.GetProfileRequest{}); status.Code(err) != codes.Unauthenticated {
			t.Fatalf("RPC accepted logged-out session: %v", err)
		}
	}
	third := signIn(t, base, rpc, "admin@example.test", "test-admin-secret")
	testRotation(t, base, rpc)
	testRevocation(t, base, rpc, v1.NewSessionServiceClient(conn), third.AccessToken)
	return third.AccessToken, []string{"wrong-password", "test-admin-secret", login.AccessToken, login.RefreshToken, second.AccessToken, second.RefreshToken, third.AccessToken, third.RefreshToken}
}

// signIn logs in over gRPC when the project serves it, otherwise over HTTP.
func signIn(t *testing.T, base string, rpc v1.AuthServiceClient, email, password string) *v1.LoginResponse {
	t.Helper()
	login, code := tryLogin(t.Context(), base, rpc, email, password)
	if code != codes.OK {
		t.Fatalf("login %s: %v", email, code)
	}
	return login
}

// tryLogin logs in like signIn but reports failure as a gRPC code instead of
// failing the test, so goroutines can call it.
func tryLogin(ctx context.Context, base string, rpc v1.AuthServiceClient, email, password string) (*v1.LoginResponse, codes.Code) {
	if rpcEnabled {
		login, err := rpc.Login(ctx, &v1.LoginRequest{Email: email, Password: password})
		return login, status.Code(err)
	}
	body, err := json.Marshal(map[string]string{"email": email, "password": password})
	if err != nil {
		return nil, codes.Internal
	}
	login := &v1.LoginResponse{}
	return login, post(ctx, base+"/api/v1/auth/login", string(body), login)
}

// tryRefresh rotates a refresh token over gRPC when the project serves it,
// otherwise over HTTP, and reports failure as a gRPC code.
func tryRefresh(ctx context.Context, base string, rpc v1.AuthServiceClient, token string) (*v1.TokenPair, codes.Code) {
	if rpcEnabled {
		pair, err := rpc.Refresh(ctx, &v1.RefreshRequest{RefreshToken: &token})
		return pair, status.Code(err)
	}
	body, err := json.Marshal(map[string]string{"refreshToken": token})
	if err != nil {
		return nil, codes.Internal
	}
	pair := &v1.TokenPair{}
	return pair, post(ctx, base+"/api/v1/auth/refresh", string(body), pair)
}

// post sends a JSON body and decodes a successful reply into out. It maps
// 401 to codes.Unauthenticated and other failures to codes.Unknown.
func post(ctx context.Context, url, body string, out proto.Message) codes.Code {
	req, err := http.NewRequestWithContext(ctx, "POST", url, strings.NewReader(body))
	if err != nil {
		return codes.Internal
	}
	req.Header.Set("Content-Type", "application/json")
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		return codes.Unavailable
	}
	defer res.Body.Close()
	b, err := io.ReadAll(res.Body)
	switch {
	case err != nil:
		return codes.Unavailable
	case res.StatusCode == http.StatusUnauthorized:
		return codes.Unauthenticated
	case res.StatusCode != http.StatusOK || protojson.Unmarshal(b, out) != nil:
		return codes.Unknown
	}
	return codes.OK
}
