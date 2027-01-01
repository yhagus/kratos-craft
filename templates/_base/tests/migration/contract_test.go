package migration_test

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"math"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	tc "github.com/testcontainers/testcontainers-go"
	"github.com/testcontainers/testcontainers-go/wait"
)

// shape describes one JSON value a client sends or receives.
type shape struct {
	kind     string // JSON Schema type
	format   string
	enum     []string
	nullable bool
	items    *shape
	fields   map[string]shape // a name ending in "?" may be absent
}

func object(fields map[string]shape) *shape { return &shape{kind: "object", fields: fields} }
func arrayOf(item shape) shape              { return shape{kind: "array", items: &item} }
func oneOf(values ...string) shape          { return shape{kind: "string", enum: values} }

// The bodies of the HTTP contract, written by hand. Never derive them from the
// API description or the Protobuf types: the test compares both with these.
var (
	text         = shape{kind: "string"}
	nullableText = shape{kind: "string", nullable: true}
	email        = shape{kind: "string", format: "email"}
	id           = shape{kind: "string", format: "uuid"}
	instant      = shape{kind: "string", format: "date-time"}
	integer      = shape{kind: "integer"}
	boolean      = shape{kind: "boolean"}

	permissions = arrayOf(oneOf(
		"users:read", "users:create", "users:update", "users:delete",
		"roles:read", "roles:create", "roles:update", "roles:delete",
		"sessions:read", "sessions:revoke",
	))
	userView = object(map[string]shape{
		"id": id, "email": email, "name": text, "emailVerified": boolean,
		"roles":       arrayOf(*object(map[string]shape{"id": id, "name": text})),
		"permissions": permissions, "createdAt": instant, "updatedAt": instant,
	})
	roleView = object(map[string]shape{
		"id": id, "name": text, "description": text, "permissions": permissions,
		"isSystem": boolean, "createdAt": instant, "updatedAt": instant,
	})
	sessionViews = arrayOf(*object(map[string]shape{
		"id": id, "userAgent": nullableText, "ip": nullableText, "createdAt": instant,
		"lastUsedAt": instant, "expiresAt": instant, "current": boolean,
	}))
	roleViews = arrayOf(*roleView)
	tokenPair = object(map[string]shape{
		"accessToken": text, "refreshToken": text, "expiresIn": integer, "tokenType": oneOf("Bearer"),
	})
	loginResult = object(map[string]shape{
		"accessToken": text, "refreshToken": text, "expiresIn": integer, "tokenType": oneOf("Bearer"), "user": *userView,
	})
	userPage = object(map[string]shape{
		"items": arrayOf(*userView), "total": integer, "page": integer, "limit": integer,
	})
	healthy = object(map[string]shape{"status": oneOf("ok")})

	problem = object(map[string]shape{
		"statusCode": integer,
		"errorCode": oneOf(
			"VALIDATION_FAILED", "BAD_REQUEST", "AUTH_UNAUTHENTICATED", "AUTH_INVALID_CREDENTIALS",
			"AUTH_INVALID_REFRESH_TOKEN", "AUTH_INVALID_TOKEN", "AUTH_INVALID_CURRENT_PASSWORD",
			"AUTH_EMAIL_NOT_VERIFIED", "AUTH_FORBIDDEN", "NOT_FOUND", "USER_EMAIL_TAKEN",
			"USER_CANNOT_DELETE_SELF", "ROLE_NAME_TAKEN", "ROLE_PROTECTED", "CONFLICT", "RATE_LIMITED",
			"INTERNAL_ERROR", "SERVICE_UNAVAILABLE",
		),
		"message":  text,
		"details?": arrayOf(*object(map[string]shape{"field": text, "errors": arrayOf(text)})),
	})
)

// operation is what the HTTP contract promises for one operation. Every
// failure answers with problem.
type operation struct {
	method, path string
	public       bool
	query        map[string]shape // every query parameter is optional
	request      *shape           // nil when the operation takes no body
	status       int              // of a successful reply
	reply        *shape           // nil when the reply is empty
	cookie       bool             // the reply sets or clears the refresh cookie
}

// operations lists the whole HTTP API by operationId, the name client
// generators use. Describe a new operation here and in configs/openapi.yaml.
var operations = map[string]operation{
	"HealthService_Live":   {method: "GET", path: "/livez", public: true, status: 200, reply: healthy},
	"HealthService_Check":  {method: "GET", path: "/health", public: true, status: 200, reply: healthy},
	"HealthService_Check2": {method: "GET", path: "/readyz", public: true, status: 200, reply: healthy},

	"AuthService_Register": {method: "POST", path: "/api/v1/auth/register", public: true, status: 201, reply: userView,
		request: object(map[string]shape{"email": email, "password": text, "name": text})},
	"AuthService_VerifyEmail": {method: "POST", path: "/api/v1/auth/email/verify", public: true, status: 204,
		request: object(map[string]shape{"token": text})},
	"AuthService_ResendVerification": {method: "POST", path: "/api/v1/auth/email/resend", public: true, status: 202,
		request: object(map[string]shape{"email": email})},
	"AuthService_ForgotPassword": {method: "POST", path: "/api/v1/auth/password/forgot", public: true, status: 202,
		request: object(map[string]shape{"email": email})},
	"AuthService_ResetPassword": {method: "POST", path: "/api/v1/auth/password/reset", public: true, status: 204,
		request: object(map[string]shape{"token": text, "password": text})},
	"AuthService_ChangePassword": {method: "POST", path: "/api/v1/auth/password/change", status: 204,
		request: object(map[string]shape{"currentPassword": text, "newPassword": text})},
	"AuthService_Login": {method: "POST", path: "/api/v1/auth/login", public: true, status: 200, reply: loginResult, cookie: true,
		request: object(map[string]shape{"email": email, "password": text})},
	"AuthService_Refresh": {method: "POST", path: "/api/v1/auth/refresh", public: true, status: 200, reply: tokenPair, cookie: true,
		request: object(map[string]shape{"refreshToken?": text})},
	"AuthService_Logout":     {method: "POST", path: "/api/v1/auth/logout", status: 204, cookie: true},
	"AuthService_GetProfile": {method: "GET", path: "/api/v1/auth/me", status: 200, reply: userView},
	"AuthService_UpdateProfile": {method: "PATCH", path: "/api/v1/auth/me", status: 200, reply: userView,
		request: object(map[string]shape{"name": text})},

	"SessionService_ListMySessions":      {method: "GET", path: "/api/v1/auth/sessions", status: 200, reply: &sessionViews},
	"SessionService_RevokeMySession":     {method: "DELETE", path: "/api/v1/auth/sessions/{id}", status: 204},
	"SessionService_RevokeOtherSessions": {method: "DELETE", path: "/api/v1/auth/sessions", status: 204},
	"SessionService_ListUserSessions":    {method: "GET", path: "/api/v1/users/{id}/sessions", status: 200, reply: &sessionViews},
	"SessionService_RevokeUserSession":   {method: "DELETE", path: "/api/v1/users/{id}/sessions/{sessionId}", status: 204},

	"UserService_ListUsers": {method: "GET", path: "/api/v1/users", status: 200, reply: userPage,
		query: map[string]shape{"page": integer, "limit": integer, "search": text}},
	"UserService_GetUser": {method: "GET", path: "/api/v1/users/{id}", status: 200, reply: userView},
	"UserService_CreateUser": {method: "POST", path: "/api/v1/users", status: 201, reply: userView,
		request: object(map[string]shape{"email": email, "password": text, "name": text, "roleIds?": arrayOf(id), "emailVerified?": boolean})},
	"UserService_UpdateUser": {method: "PATCH", path: "/api/v1/users/{id}", status: 200, reply: userView,
		request: object(map[string]shape{"email?": email, "password?": text, "name?": text, "roleIds?": arrayOf(id), "emailVerified?": boolean})},
	"UserService_DeleteUser": {method: "DELETE", path: "/api/v1/users/{id}", status: 204},

	"RoleService_ListRoles": {method: "GET", path: "/api/v1/roles", status: 200, reply: &roleViews},
	"RoleService_GetRole":   {method: "GET", path: "/api/v1/roles/{id}", status: 200, reply: roleView},
	"RoleService_CreateRole": {method: "POST", path: "/api/v1/roles", status: 201, reply: roleView,
		request: object(map[string]shape{"name": text, "description?": text, "permissions": permissions})},
	"RoleService_UpdateRole": {method: "PATCH", path: "/api/v1/roles/{id}", status: 200, reply: roleView,
		request: object(map[string]shape{"name?": text, "description?": text, "permissions?": permissions})},
	"RoleService_DeleteRole":            {method: "DELETE", path: "/api/v1/roles/{id}", status: 204},
	"PermissionService_ListPermissions": {method: "GET", path: "/api/v1/permissions", status: 200, reply: &permissions},
}

// testContract compares the running API and its published description with
// operations, each on its own, so the two cannot agree on the same mistake.
func testContract(t *testing.T, binary string) {
	mailpit, err := tc.Run(t.Context(), "axllent/mailpit:v1.28", tc.WithExposedPorts("1025/tcp", "8025/tcp"),
		tc.WithWaitStrategy(wait.ForHTTP("/livez").WithPort("8025/tcp")))
	tc.CleanupContainer(t, mailpit)
	if err != nil {
		t.Fatal(err)
	}
	smtp, err := mailpit.PortEndpoint(t.Context(), "1025/tcp", "")
	if err != nil {
		t.Fatal(err)
	}
	inbox, err := mailpit.PortEndpoint(t.Context(), "8025/tcp", "http")
	if err != nil {
		t.Fatal(err)
	}
	addr, _, _ := startServer(t, binary, "SMTP_ADDR="+smtp, "EMAIL_VERIFICATION_ENABLED=true", "THROTTLE_LIMIT=100000",
		"AUTH_THROTTLE_LOGIN=1000/1m", "AUTH_THROTTLE_REGISTER=1000/1m", "AUTH_THROTTLE_MAIL=1000/1m", "AUTH_THROTTLE_RESET=1000/1m")
	base := "http://" + addr
	t.Run("published description", func(t *testing.T) { testDescription(t, base) })
	t.Run("live responses", func(t *testing.T) { testResponses(t, base, inbox) })
}

// apiClient sends requests to a running API and checks every reply against
// operations.
type apiClient struct {
	base string
	// called holds the operations that answered successfully.
	called map[string]bool
}

// request holds what one call sends besides its operation.
type request struct {
	params []string // path parameters in order
	query  string
	token  string
	body   string
	cookie *http.Cookie
}

func (c *apiClient) send(t *testing.T, name string, in request) (*http.Response, []byte) {
	t.Helper()
	op, ok := operations[name]
	if !ok {
		t.Fatalf("unknown operation %s", name)
	}
	path := op.path
	for _, param := range in.params {
		open, end := strings.Index(path, "{"), strings.Index(path, "}")
		path = path[:open] + param + path[end+1:]
	}
	var headers []string
	if in.token != "" {
		headers = append(headers, "Authorization", "Bearer "+in.token)
	}
	if in.cookie != nil {
		headers = append(headers, "Cookie", in.cookie.Name+"="+in.cookie.Value)
	}
	return send(t, op.method, c.base+path+in.query, in.body, headers...)
}

// ok requires the promised successful reply and returns its decoded body and
// its cookie, nil when the operation sets none.
func (c *apiClient) ok(t *testing.T, name string, in request) (any, *http.Cookie) {
	t.Helper()
	res, body := c.send(t, name, in)
	op := operations[name]
	c.called[name] = true
	if res.StatusCode != op.status {
		t.Fatalf("%s = %d %s, want %d", name, res.StatusCode, body, op.status)
	}
	cookies := res.Cookies()
	if !op.cookie && len(cookies) != 0 || op.cookie && len(cookies) != 1 {
		t.Fatalf("%s set %d cookies", name, len(cookies))
	}
	var cookie *http.Cookie
	if op.cookie {
		cookie = cookies[0]
		if cookie.Name != "refresh_token" || cookie.Path != "/api/v1/auth" || !cookie.HttpOnly || cookie.SameSite != http.SameSiteStrictMode {
			t.Errorf("%s set cookie %v", name, cookie)
		}
	}
	if op.reply == nil {
		if len(body) != 0 {
			t.Errorf("%s replied %s, want an empty body", name, body)
		}
		return nil, cookie
	}
	return decode(t, name, res, body, *op.reply), cookie
}

// fail requires an error reply with the given code and, for a validation
// failure, one detail per field.
func (c *apiClient) fail(t *testing.T, name string, in request, status int, code string, fields ...string) {
	t.Helper()
	res, body := c.send(t, name, in)
	requireProblem(t, name, res, body, status, code, fields...)
}

func requireProblem(t *testing.T, name string, res *http.Response, body []byte, status int, code string, fields ...string) {
	t.Helper()
	if res.StatusCode != status {
		t.Fatalf("%s = %d %s, want %d", name, res.StatusCode, body, status)
	}
	got := decode(t, name, res, body, *problem).(map[string]any)
	if got["statusCode"] != float64(status) || got["errorCode"] != code {
		t.Errorf("%s failed with %s, want %d %s", name, body, status, code)
	}
	var reported []string
	if details, ok := got["details"].([]any); ok {
		for _, detail := range details {
			reported = append(reported, detail.(map[string]any)["field"].(string))
		}
	}
	if !slices.Equal(reported, fields) {
		t.Errorf("%s reported fields %v, want %v", name, reported, fields)
	}
}

// decode returns the JSON body, which must have the wanted shape.
func decode(t *testing.T, name string, res *http.Response, body []byte, want shape) any {
	t.Helper()
	if got := res.Header.Get("Content-Type"); got != "application/json" {
		t.Errorf("%s Content-Type = %q", name, got)
	}
	var value any
	if err := json.Unmarshal(body, &value); err != nil {
		t.Fatalf("%s: %v in %s", name, err, body)
	}
	if err := checkValue("body", value, want); err != nil {
		t.Fatalf("%s: %v", name, err)
	}
	return value
}

// checkValue reports how a decoded JSON value differs from want.
func checkValue(at string, value any, want shape) error {
	if value == nil {
		if want.nullable {
			return nil
		}
		return fmt.Errorf("%s is null", at)
	}
	mismatch := fmt.Errorf("%s = %v, want %s %s", at, value, want.kind, want.format)
	var errs []error
	switch want.kind {
	case "object":
		got, ok := value.(map[string]any)
		if !ok {
			return mismatch
		}
		expected := map[string]bool{}
		for key, field := range want.fields {
			name, optional := strings.CutSuffix(key, "?")
			expected[name] = true
			if child, ok := got[name]; ok {
				errs = append(errs, checkValue(at+"."+name, child, field))
			} else if !optional {
				errs = append(errs, fmt.Errorf("%s.%s is missing", at, name))
			}
		}
		for name := range got {
			if !expected[name] {
				errs = append(errs, fmt.Errorf("%s.%s is unexpected", at, name))
			}
		}
	case "array":
		got, ok := value.([]any)
		if !ok {
			return mismatch
		}
		for i, item := range got {
			errs = append(errs, checkValue(at+"."+strconv.Itoa(i), item, *want.items))
		}
	case "integer":
		if got, ok := value.(float64); !ok || got != math.Trunc(got) {
			return mismatch
		}
	case "boolean":
		if _, ok := value.(bool); !ok {
			return mismatch
		}
	case "string":
		got, ok := value.(string)
		if !ok || want.enum != nil && !slices.Contains(want.enum, got) {
			return mismatch
		}
		var err error
		switch want.format {
		case "uuid":
			err = uuid.Validate(got)
		case "date-time":
			_, err = time.Parse(time.RFC3339Nano, got)
		}
		if err != nil {
			return fmt.Errorf("%s: %w", at, err)
		}
	default:
		return fmt.Errorf("%s: unsupported shape %q", at, want.kind)
	}
	return errors.Join(errs...)
}

// field returns the string stored under name in a decoded object.
func field(t *testing.T, value any, name string) string {
	t.Helper()
	got, ok := value.(map[string]any)[name].(string)
	if !ok || got == "" {
		t.Fatalf("no %s in %v", name, value)
	}
	return got
}

func testResponses(t *testing.T, base, inbox string) {
	c := &apiClient{base: base, called: map[string]bool{}}
	const (
		member   = "contract@example.test"
		password = "first-password"
		changed  = "second-password"
		reset    = "third-password"
	)
	unknown := uuid.NewString()
	login := func(address, password string) (string, *http.Cookie) {
		t.Helper()
		body, cookie := c.ok(t, "AuthService_Login", request{body: `{"email":"` + address + `","password":"` + password + `"}`})
		if cookie.Value != field(t, body, "refreshToken") || cookie.MaxAge != 30*24*60*60 {
			t.Fatalf("login cookie = %v, want the refresh token for 30 days", cookie)
		}
		return field(t, body, "accessToken"), cookie
	}

	for _, name := range []string{"HealthService_Live", "HealthService_Check", "HealthService_Check2"} {
		c.ok(t, name, request{})
	}
	res, body := send(t, "GET", base+"/api/v1/nowhere", "")
	requireProblem(t, "unknown route", res, body, 404, "NOT_FOUND")

	// Registration, verification and recovery.
	registration := request{body: `{"email":"` + member + `","password":"` + password + `","name":"Contract"}`}
	c.ok(t, "AuthService_Register", registration)
	c.fail(t, "AuthService_Register", registration, 409, "USER_EMAIL_TAKEN")
	c.fail(t, "AuthService_Register", request{}, 400, "VALIDATION_FAILED", "email", "name", "password")
	c.fail(t, "AuthService_Register", request{body: "{"}, 400, "BAD_REQUEST")
	c.fail(t, "AuthService_Login", request{body: `{"email":"` + member + `","password":"` + password + `"}`}, 403, "AUTH_EMAIL_NOT_VERIFIED")
	verification := request{body: `{"token":"` + mailedToken(t, inbox, member, "/verify-email") + `"}`}
	c.ok(t, "AuthService_VerifyEmail", verification)
	c.fail(t, "AuthService_VerifyEmail", verification, 400, "AUTH_INVALID_TOKEN")
	for _, address := range []string{member, "nobody@example.test"} {
		c.ok(t, "AuthService_ResendVerification", request{body: `{"email":"` + address + `"}`})
		c.ok(t, "AuthService_ForgotPassword", request{body: `{"email":"` + address + `"}`})
	}

	// Sessions and the refresh cookie.
	c.fail(t, "AuthService_Login", request{body: `{"email":"` + member + `","password":"wrong-password"}`}, 401, "AUTH_INVALID_CREDENTIALS")
	first, cookie := login(member, password)
	pair, rotated := c.ok(t, "AuthService_Refresh", request{cookie: cookie})
	if rotated.Value == cookie.Value || rotated.Value != field(t, pair, "refreshToken") || rotated.MaxAge != 30*24*60*60 {
		t.Errorf("refresh cookie = %v, want a rotated token for 30 days", rotated)
	}
	c.ok(t, "AuthService_Refresh", request{body: `{"refreshToken":"` + rotated.Value + `"}`})
	c.fail(t, "AuthService_Refresh", request{}, 401, "AUTH_INVALID_REFRESH_TOKEN")
	c.ok(t, "AuthService_GetProfile", request{token: first})
	c.fail(t, "AuthService_GetProfile", request{}, 401, "AUTH_UNAUTHENTICATED")
	c.ok(t, "AuthService_UpdateProfile", request{token: first, body: `{"name":"Renamed"}`})
	login(member, password)
	sessions, _ := c.ok(t, "SessionService_ListMySessions", request{token: first})
	if len(sessions.([]any)) != 2 {
		t.Fatalf("sessions = %v, want 2", sessions)
	}
	c.ok(t, "SessionService_RevokeMySession", request{token: first, params: []string{field(t, sessions.([]any)[0], "id")}})
	c.fail(t, "SessionService_RevokeMySession", request{token: first, params: []string{unknown}}, 404, "NOT_FOUND")
	c.ok(t, "SessionService_RevokeOtherSessions", request{token: first})
	c.fail(t, "AuthService_ChangePassword", request{token: first, body: `{"currentPassword":"wrong-password","newPassword":"` + changed + `"}`}, 400, "AUTH_INVALID_CURRENT_PASSWORD")
	c.ok(t, "AuthService_ChangePassword", request{token: first, body: `{"currentPassword":"` + password + `","newPassword":"` + changed + `"}`})
	recovery := request{body: `{"token":"` + mailedToken(t, inbox, member, "/reset-password") + `","password":"` + reset + `"}`}
	c.ok(t, "AuthService_ResetPassword", recovery)
	c.fail(t, "AuthService_ResetPassword", recovery, 400, "AUTH_INVALID_TOKEN")
	second, _ := login(member, reset)
	c.fail(t, "RoleService_ListRoles", request{token: second}, 403, "AUTH_FORBIDDEN")
	if _, cleared := c.ok(t, "AuthService_Logout", request{token: second}); cleared.Value != "" || cleared.MaxAge >= 0 {
		t.Errorf("logout cookie = %v, want it cleared", cleared)
	}

	// Roles, users and their sessions, as the seeded administrator.
	admin, _ := login("admin@example.test", "test-admin-secret")
	granted, _ := c.ok(t, "PermissionService_ListPermissions", request{token: admin})
	if len(granted.([]any)) != 10 {
		t.Errorf("permissions = %v, want all 10", granted)
	}
	role, _ := c.ok(t, "RoleService_CreateRole", request{token: admin, body: `{"name":"contract-reader","permissions":["users:read"]}`})
	roleID := []string{field(t, role, "id")}
	c.fail(t, "RoleService_CreateRole", request{token: admin, body: `{"name":"contract-reader","permissions":[]}`}, 409, "ROLE_NAME_TAKEN")
	c.fail(t, "RoleService_CreateRole", request{token: admin, body: `{"name":"other","permissions":["users:fly"]}`}, 400, "VALIDATION_FAILED", "permissions")
	c.ok(t, "RoleService_GetRole", request{token: admin, params: roleID})
	c.fail(t, "RoleService_GetRole", request{token: admin, params: []string{"not-a-uuid"}}, 400, "BAD_REQUEST")
	c.ok(t, "RoleService_ListRoles", request{token: admin})
	c.ok(t, "RoleService_UpdateRole", request{token: admin, params: roleID, body: `{"description":"Reads users","permissions":["users:read","roles:read"]}`})

	created, _ := c.ok(t, "UserService_CreateUser", request{token: admin,
		body: `{"email":"managed@example.test","name":"Managed","password":"` + password + `","emailVerified":true,"roleIds":["` + roleID[0] + `"]}`})
	userID := []string{field(t, created, "id")}
	c.ok(t, "UserService_GetUser", request{token: admin, params: userID})
	c.fail(t, "UserService_GetUser", request{token: admin, params: []string{unknown}}, 404, "NOT_FOUND")
	c.ok(t, "UserService_UpdateUser", request{token: admin, params: userID, body: `{"name":"Still managed","roleIds":[]}`})
	page, _ := c.ok(t, "UserService_ListUsers", request{token: admin, query: "?page=1&limit=1&search=managed"})
	if got := page.(map[string]any); got["total"] != 1.0 || got["page"] != 1.0 || got["limit"] != 1.0 || len(got["items"].([]any)) != 1 {
		t.Errorf("user page = %v, want the managed user on a page of 1", got)
	}
	c.fail(t, "UserService_ListUsers", request{token: admin, query: "?limit=101&sort=name"}, 400, "VALIDATION_FAILED", "limit", "sort")
	login("managed@example.test", password)
	devices, _ := c.ok(t, "SessionService_ListUserSessions", request{token: admin, params: userID})
	if len(devices.([]any)) != 1 {
		t.Fatalf("managed sessions = %v, want 1", devices)
	}
	c.ok(t, "SessionService_RevokeUserSession", request{token: admin, params: []string{userID[0], field(t, devices.([]any)[0], "id")}})
	devices, _ = c.ok(t, "SessionService_ListUserSessions", request{token: admin, params: userID})
	if len(devices.([]any)) != 0 {
		t.Errorf("managed sessions = %v, want an empty array", devices)
	}
	c.ok(t, "UserService_DeleteUser", request{token: admin, params: userID})
	c.ok(t, "RoleService_DeleteRole", request{token: admin, params: roleID})

	for name := range operations {
		if !c.called[name] {
			t.Errorf("%s was never called successfully", name)
		}
	}
}

// mailedToken waits for the mail to address that links to the web page at
// path and returns the token from its link.
func mailedToken(t *testing.T, inbox, address, path string) string {
	t.Helper()
	link := regexp.MustCompile(regexp.QuoteMeta(path) + `\?token=([\w-]+)`)
	for deadline := time.Now().Add(20 * time.Second); time.Now().Before(deadline); time.Sleep(200 * time.Millisecond) {
		_, body := send(t, "GET", inbox+"/api/v1/search?query="+url.QueryEscape("to:"+address), "")
		var found struct{ Messages []struct{ ID string } }
		if err := json.Unmarshal(body, &found); err != nil {
			t.Fatal(err)
		}
		for _, summary := range found.Messages {
			_, body := send(t, "GET", inbox+"/api/v1/message/"+summary.ID, "")
			var message struct{ Text string }
			if err := json.Unmarshal(body, &message); err != nil {
				t.Fatal(err)
			}
			if match := link.FindStringSubmatch(message.Text); match != nil {
				return match[1]
			}
		}
	}
	t.Fatalf("no mail to %s links to %s", address, path)
	return ""
}

// description is the part of an OpenAPI 2 document client generators read.
type description struct {
	Swagger             string
	Security            []map[string][]string
	SecurityDefinitions map[string]struct{ Type, In, Name string }
	Definitions         map[string]schema
	Paths               map[string]map[string]struct {
		OperationID string
		Security    *[]map[string][]string
		Parameters  []parameter
		Responses   map[string]struct {
			Description string
			Schema      *schema
			Headers     map[string]struct{ Type string }
		}
	}
}

type parameter struct {
	Name, In, Type, Format string
	Required               bool
	Schema                 *schema
}

type schema struct {
	Ref          string `json:"$ref"`
	Type, Format string
	Nullable     bool `json:"x-nullable"`
	Enum         []string
	Items        *schema
	Properties   map[string]schema
	Required     []string
}

func testDescription(t *testing.T, base string) {
	res, body := send(t, "GET", base+"/openapi.json", "")
	expect(t, res, body, 200, "")
	var doc description
	if err := json.Unmarshal(body, &doc); err != nil {
		t.Fatal(err)
	}
	if doc.Swagger != "2.0" {
		t.Errorf("swagger = %q, want 2.0", doc.Swagger)
	}
	if got := doc.SecurityDefinitions["bearer"]; got.Type != "apiKey" || got.In != "header" || got.Name != "Authorization" {
		t.Errorf("bearer security = %+v, want the Authorization header", got)
	}
	published := map[string]bool{}
	for path, methods := range doc.Paths {
		for method, got := range methods {
			published[got.OperationID] = true
			want, ok := operations[got.OperationID]
			if !ok {
				t.Errorf("%s %s (%s) is published but missing from operations", method, path, got.OperationID)
				continue
			}
			t.Run(got.OperationID, func(t *testing.T) {
				if strings.ToUpper(method) != want.method || path != want.path {
					t.Errorf("published at %s %s, want %s %s", method, path, want.method, want.path)
				}
				security := doc.Security
				if got.Security != nil {
					security = *got.Security
				}
				if _, bearer := slices.Concat(security, []map[string][]string{{}})[0]["bearer"]; bearer == want.public || len(security) > 1 {
					t.Errorf("security = %v, want public %t", security, want.public)
				}
				checkParameters(t, doc, got.Parameters, want)

				success := strconv.Itoa(want.status)
				if statuses := slices.Sorted(maps.Keys(got.Responses)); !slices.Equal(statuses, []string{success, "default"}) {
					t.Fatalf("responses = %v, want %s and default", statuses, success)
				}
				reply, failure := got.Responses[success], got.Responses["default"]
				if reply.Description == "" || failure.Description == "" {
					t.Error("a response has no description")
				}
				if _, ok := reply.Headers["Set-Cookie"]; ok != want.cookie {
					t.Errorf("Set-Cookie described = %t, want %t", ok, want.cookie)
				}
				if failure.Schema == nil {
					t.Error("errors have no schema")
				} else if err := doc.check("error", *failure.Schema, *problem); err != nil {
					t.Error(err)
				}
				switch {
				case (reply.Schema == nil) != (want.reply == nil):
					t.Errorf("reply schema = %+v, want %+v", reply.Schema, want.reply)
				case want.reply != nil:
					if err := doc.check("reply", *reply.Schema, *want.reply); err != nil {
						t.Error(err)
					}
				}
			})
		}
	}
	for name := range operations {
		if !published[name] {
			t.Errorf("%s is not published", name)
		}
	}
}

func checkParameters(t *testing.T, doc description, got []parameter, want operation) {
	t.Helper()
	expected := map[string]bool{}
	for _, segment := range strings.Split(want.path, "/") {
		if name, ok := strings.CutPrefix(segment, "{"); ok {
			expected["path "+strings.TrimSuffix(name, "}")] = true
		}
	}
	for name := range want.query {
		expected["query "+name] = true
	}
	if want.request != nil {
		expected["body body"] = true
	}
	for _, param := range got {
		key := param.In + " " + param.Name
		if !expected[key] {
			t.Errorf("unexpected %s parameter", key)
		}
		delete(expected, key)
		switch param.In {
		case "path":
			if !param.Required || param.Type != "string" || param.Format != "uuid" {
				t.Errorf("%s = %+v, want a required UUID", key, param)
			}
		case "query":
			if param.Required || param.Type != want.query[param.Name].kind {
				t.Errorf("%s = %+v, want an optional %s", key, param, want.query[param.Name].kind)
			}
		case "body":
			if want.request == nil || param.Schema == nil {
				continue
			}
			// An absent body counts as {}, so it suffices without required fields.
			mandatory := false
			for name := range want.request.fields {
				mandatory = mandatory || !strings.HasSuffix(name, "?")
			}
			if param.Required != mandatory {
				t.Errorf("body required = %t, want %t", param.Required, mandatory)
			}
			if err := doc.check("request", *param.Schema, *want.request); err != nil {
				t.Error(err)
			}
		}
	}
	for key := range expected {
		t.Errorf("%s parameter is not published", key)
	}
}

// check reports how a published schema differs from want.
func (d description) check(at string, got schema, want shape) error {
	for range 5 {
		if got.Ref == "" {
			break
		}
		resolved, ok := d.Definitions[strings.TrimPrefix(got.Ref, "#/definitions/")]
		if !ok {
			return fmt.Errorf("%s: unresolved reference %s", at, got.Ref)
		}
		got = resolved
	}
	if got.Type != want.kind || want.format != "" && got.Format != want.format || got.Nullable != want.nullable {
		return fmt.Errorf("%s is %s %q nullable=%t, want %s %q nullable=%t", at, got.Type, got.Format, got.Nullable, want.kind, want.format, want.nullable)
	}
	if !slices.Equal(slices.Sorted(slices.Values(got.Enum)), slices.Sorted(slices.Values(want.enum))) {
		return fmt.Errorf("%s allows %v, want %v", at, got.Enum, want.enum)
	}
	if want.kind == "array" {
		if got.Items == nil {
			return fmt.Errorf("%s has no items", at)
		}
		return d.check(at+"[]", *got.Items, *want.items)
	}
	var errs []error
	expected := map[string]bool{}
	for key, field := range want.fields {
		name, optional := strings.CutSuffix(key, "?")
		expected[name] = true
		property, ok := got.Properties[name]
		if !ok {
			errs = append(errs, fmt.Errorf("%s.%s is not published", at, name))
			continue
		}
		if slices.Contains(got.Required, name) == optional {
			errs = append(errs, fmt.Errorf("%s.%s optional = %t, want %t", at, name, !optional, optional))
		}
		errs = append(errs, d.check(at+"."+name, property, field))
	}
	for name := range got.Properties {
		if !expected[name] {
			errs = append(errs, fmt.Errorf("%s.%s is unexpected", at, name))
		}
	}
	return errors.Join(errs...)
}
