package migration_test

import (
	"encoding/json"
	"io"
	"net/http"
	"strconv"
	"strings"
	"testing"

	"github.com/moby/moby/client"
	tc "github.com/testcontainers/testcontainers-go"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"

	v1 "example.com/starter/api/auth/v1"
)

const (
	trustedOrigin = "https://app.example.test"
	hostileOrigin = "https://evil.example.test"
	adminLogin    = `{"email":"admin@example.test","password":"test-admin-secret"}`
	wrongLogin    = `{"email":"admin@example.test","password":"wrong-password"}`
	badRefresh    = `{"refreshToken":"not-a-real-token"}`
)

// send issues one HTTP request with header name/value pairs and returns the
// response with its body already read.
func send(t *testing.T, method, url, body string, headers ...string) (*http.Response, []byte) {
	t.Helper()
	req, err := http.NewRequestWithContext(t.Context(), method, url, strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	for i := 0; i+1 < len(headers); i += 2 {
		req.Header.Set(headers[i], headers[i+1])
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	b, err := io.ReadAll(res.Body)
	if err != nil {
		t.Fatal(err)
	}
	return res, b
}

// expect checks a response status and, when code is set, its errorCode.
func expect(t *testing.T, res *http.Response, body []byte, want int, code string) {
	t.Helper()
	var p struct{ ErrorCode string }
	_ = json.Unmarshal(body, &p) // a body without errorCode leaves it empty
	if res.StatusCode != want || p.ErrorCode != code && code != "" {
		t.Fatalf("%s %s = %d %q, want %d %q", res.Request.Method, res.Request.URL.Path, res.StatusCode, p.ErrorCode, want, code)
	}
}

func rpcAuth(t *testing.T, rpcAddr string) v1.AuthServiceClient {
	t.Helper()
	conn, err := grpc.NewClient(rpcAddr, grpc.WithTransportCredentials(insecure.NewCredentials()))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { conn.Close() })
	return v1.NewAuthServiceClient(conn)
}

func testSecurity(t *testing.T, binary string, redis tc.Container) {
	flush := func(t *testing.T) {
		t.Helper()
		if code, _, err := redis.Exec(t.Context(), []string{"redis-cli", "FLUSHDB"}); err != nil || code != 0 {
			t.Fatal("failed to clear Redis")
		}
	}

	t.Run("browser requests", func(t *testing.T) {
		flush(t)
		addr, rpcAddr, _ := startServer(t, binary, "CORS_ORIGINS="+trustedOrigin)
		base := "http://" + addr

		res, _ := send(t, "GET", base+"/livez", "")
		for name, want := range map[string]string{
			"X-Content-Type-Options":  "nosniff",
			"X-Frame-Options":         "DENY",
			"Referrer-Policy":         "no-referrer",
			"Content-Security-Policy": "default-src 'none'; frame-ancestors 'none'",
		} {
			if got := res.Header.Get(name); got != want {
				t.Errorf("%s = %q, want %q", name, got, want)
			}
		}
		if got := res.Header.Get("Strict-Transport-Security"); got != "" {
			t.Errorf("Strict-Transport-Security = %q outside production", got)
		}

		res, _ = send(t, "OPTIONS", base+"/api/v1/auth/login", "", "Origin", trustedOrigin, "Access-Control-Request-Method", "POST", "Access-Control-Request-Headers", "content-type")
		if res.StatusCode != http.StatusNoContent || res.Header.Get("Access-Control-Allow-Origin") != trustedOrigin || res.Header.Get("Access-Control-Allow-Credentials") != "true" || !strings.Contains(res.Header.Get("Access-Control-Allow-Methods"), "POST") {
			t.Errorf("trusted preflight = %d %v", res.StatusCode, res.Header)
		}
		res, _ = send(t, "OPTIONS", base+"/api/v1/auth/login", "", "Origin", hostileOrigin, "Access-Control-Request-Method", "POST")
		if got := res.Header.Get("Access-Control-Allow-Origin"); got != "" {
			t.Errorf("untrusted preflight allowed %q", got)
		}

		res, body := send(t, "POST", base+"/api/v1/auth/login", adminLogin, "Origin", hostileOrigin, "Sec-Fetch-Site", "cross-site")
		expect(t, res, body, 403, "AUTH_FORBIDDEN")
		res, body = send(t, "POST", base+"/api/v1/auth/login", adminLogin, "Origin", trustedOrigin, "Sec-Fetch-Site", "cross-site")
		expect(t, res, body, 200, "")
		if res.Header.Get("Access-Control-Allow-Origin") != trustedOrigin || len(res.Cookies()) != 1 || res.Cookies()[0].Name != "refresh_token" {
			t.Errorf("trusted login lacks CORS or cookie: %v", res.Header)
		}
		var login struct{ AccessToken string }
		if err := json.Unmarshal(body, &login); err != nil {
			t.Fatal(err)
		}
		res, body = send(t, "POST", base+"/api/v1/auth/login", adminLogin, "Origin", base, "Sec-Fetch-Site", "same-origin")
		expect(t, res, body, 200, "")
		res, body = send(t, "POST", base+"/api/v1/auth/login", adminLogin)
		expect(t, res, body, 200, "")
		res, body = send(t, "GET", base+"/api/v1/auth/me", "", "Authorization", "Bearer "+login.AccessToken, "Origin", hostileOrigin, "Sec-Fetch-Site", "cross-site")
		expect(t, res, body, 200, "")

		if rpcEnabled {
			ctx := metadata.AppendToOutgoingContext(t.Context(), "origin", hostileOrigin, "sec-fetch-site", "cross-site")
			if _, err := rpcAuth(t, rpcAddr).Login(ctx, &v1.LoginRequest{Email: "admin@example.test", Password: "test-admin-secret"}); err != nil {
				t.Errorf("native RPC login: %v", err)
			}
		}
	})

	t.Run("CSRF disabled at runtime", func(t *testing.T) {
		flush(t)
		addr, _, _ := startServer(t, binary, "CORS_ORIGINS="+trustedOrigin, "CSRF_ENABLED=false")
		res, body := send(t, "POST", "http://"+addr+"/api/v1/auth/login", adminLogin, "Origin", hostileOrigin, "Sec-Fetch-Site", "cross-site")
		expect(t, res, body, 200, "")
	})

	t.Run("default login limit ignores spoofed proxy headers", func(t *testing.T) {
		flush(t)
		addr, rpcAddr, _ := startServer(t, binary)
		base := "http://" + addr
		for i := range 10 {
			res, body := send(t, "POST", base+"/api/v1/auth/login", wrongLogin, "X-Forwarded-For", "203.0.113."+strconv.Itoa(i+1))
			expect(t, res, body, 401, "AUTH_INVALID_CREDENTIALS")
		}
		res, body := send(t, "POST", base+"/api/v1/auth/login", adminLogin, "X-Forwarded-For", "198.51.100.7")
		expect(t, res, body, 429, "RATE_LIMITED")
		if rpcEnabled {
			_, err := rpcAuth(t, rpcAddr).Login(t.Context(), &v1.LoginRequest{Email: "admin@example.test", Password: "test-admin-secret"})
			if status.Code(err) != codes.ResourceExhausted {
				t.Errorf("RPC login after limit: %v, want ResourceExhausted", err)
			}
		}
		res, body = send(t, "POST", base+"/api/v1/auth/refresh", badRefresh)
		expect(t, res, body, 401, "AUTH_INVALID_REFRESH_TOKEN")
	})

	t.Run("default registration and resend limits", func(t *testing.T) {
		flush(t)
		addr, rpcAddr, _ := startServer(t, binary)
		base := "http://" + addr + "/api/v1/auth"
		register := func(n int) string {
			return `{"email":"throttled` + strconv.Itoa(n) + `@example.test","password":"test-user-secret","name":"Throttled"}`
		}
		for i := range 3 {
			res, body := send(t, "POST", base+"/register", register(i))
			expect(t, res, body, 201, "")
		}
		if rpcEnabled {
			rpc := rpcAuth(t, rpcAddr)
			if _, err := rpc.Register(t.Context(), &v1.RegisterRequest{Email: "throttled-rpc@example.test", Password: "test-user-secret", Name: "RPC"}); err != nil {
				t.Fatalf("RPC register: %v", err)
			}
			_, err := rpc.Register(t.Context(), &v1.RegisterRequest{Email: "Throttled0@example.test", Password: "test-user-secret", Name: "Again"})
			if status.Code(err) != codes.AlreadyExists {
				t.Errorf("RPC duplicate register: %v, want AlreadyExists", err)
			}
		} else {
			res, body := send(t, "POST", base+"/register", register(3))
			expect(t, res, body, 201, "")
			res, body = send(t, "POST", base+"/register", register(0))
			expect(t, res, body, 409, "USER_EMAIL_TAKEN")
		}
		res, body := send(t, "POST", base+"/register", register(4))
		expect(t, res, body, 429, "RATE_LIMITED")
		if rpcEnabled {
			_, err := rpcAuth(t, rpcAddr).Register(t.Context(), &v1.RegisterRequest{Email: "throttled5@example.test", Password: "test-user-secret", Name: "RPC"})
			if status.Code(err) != codes.ResourceExhausted {
				t.Errorf("RPC register after limit: %v, want ResourceExhausted", err)
			}
		}

		resend := func(email string) {
			t.Helper()
			res, body := send(t, "POST", base+"/email/resend", `{"email":"`+email+`"}`)
			expect(t, res, body, 202, "")
		}
		resend("throttled0@example.test")
		resend("nobody@example.test")
		if rpcEnabled {
			if _, err := rpcAuth(t, rpcAddr).ResendVerification(t.Context(), &v1.ResendVerificationRequest{Email: "admin@example.test"}); err != nil {
				t.Fatalf("RPC resend: %v", err)
			}
		} else {
			resend("admin@example.test")
		}
		res, body = send(t, "POST", base+"/email/resend", `{"email":"throttled1@example.test"}`)
		expect(t, res, body, 429, "RATE_LIMITED")
		if rpcEnabled {
			_, err := rpcAuth(t, rpcAddr).ResendVerification(t.Context(), &v1.ResendVerificationRequest{Email: "throttled1@example.test"})
			if status.Code(err) != codes.ResourceExhausted {
				t.Errorf("RPC resend after limit: %v, want ResourceExhausted", err)
			}
		}
		res, body = send(t, "POST", base+"/email/verify", `{"token":"not-a-real-token"}`)
		expect(t, res, body, 400, "AUTH_INVALID_TOKEN")
		if rpcEnabled {
			_, err := rpcAuth(t, rpcAddr).VerifyEmail(t.Context(), &v1.VerifyEmailRequest{Token: "not-a-real-token"})
			if status.Code(err) != codes.InvalidArgument {
				t.Errorf("RPC verify with unknown token: %v, want InvalidArgument", err)
			}
		}
	})

	t.Run("default password recovery limits", func(t *testing.T) {
		flush(t)
		addr, rpcAddr, _ := startServer(t, binary)
		base := "http://" + addr + "/api/v1/auth"
		forgot := func(email string) {
			t.Helper()
			res, body := send(t, "POST", base+"/password/forgot", `{"email":"`+email+`"}`)
			expect(t, res, body, 202, "")
		}
		forgot("admin@example.test")
		forgot("nobody@example.test")
		if rpcEnabled {
			if _, err := rpcAuth(t, rpcAddr).ForgotPassword(t.Context(), &v1.ForgotPasswordRequest{Email: "nobody-rpc@example.test"}); err != nil {
				t.Fatalf("RPC forgot: %v", err)
			}
		} else {
			forgot("nobody-http@example.test")
		}
		res, body := send(t, "POST", base+"/password/forgot", `{"email":"admin@example.test"}`)
		expect(t, res, body, 429, "RATE_LIMITED")
		if rpcEnabled {
			_, err := rpcAuth(t, rpcAddr).ForgotPassword(t.Context(), &v1.ForgotPasswordRequest{Email: "admin@example.test"})
			if status.Code(err) != codes.ResourceExhausted {
				t.Errorf("RPC forgot after limit: %v, want ResourceExhausted", err)
			}
		}

		const badReset = `{"token":"not-a-real-token","password":"another-secret"}`
		for range 9 {
			res, body := send(t, "POST", base+"/password/reset", badReset)
			expect(t, res, body, 400, "AUTH_INVALID_TOKEN")
		}
		if rpcEnabled {
			_, err := rpcAuth(t, rpcAddr).ResetPassword(t.Context(), &v1.ResetPasswordRequest{Token: "not-a-real-token", Password: "another-secret"})
			if status.Code(err) != codes.InvalidArgument {
				t.Errorf("RPC reset with unknown token: %v, want InvalidArgument", err)
			}
		} else {
			res, body := send(t, "POST", base+"/password/reset", badReset)
			expect(t, res, body, 400, "AUTH_INVALID_TOKEN")
		}
		res, body = send(t, "POST", base+"/password/reset", badReset)
		expect(t, res, body, 429, "RATE_LIMITED")
		if rpcEnabled {
			_, err := rpcAuth(t, rpcAddr).ResetPassword(t.Context(), &v1.ResetPasswordRequest{Token: "not-a-real-token", Password: "another-secret"})
			if status.Code(err) != codes.ResourceExhausted {
				t.Errorf("RPC reset after limit: %v, want ResourceExhausted", err)
			}

			rpc := rpcAuth(t, rpcAddr)
			login, err := rpc.Login(t.Context(), &v1.LoginRequest{Email: "admin@example.test", Password: "test-admin-secret"})
			if err != nil {
				t.Fatalf("RPC login: %v", err)
			}
			bearer := metadata.AppendToOutgoingContext(t.Context(), "authorization", "Bearer "+login.AccessToken)
			_, err = rpc.ChangePassword(bearer, &v1.ChangePasswordRequest{CurrentPassword: "wrong-password", NewPassword: "another-secret"})
			if status.Code(err) != codes.InvalidArgument {
				t.Errorf("RPC change with wrong password: %v, want InvalidArgument", err)
			}
			_, err = rpc.ChangePassword(t.Context(), &v1.ChangePasswordRequest{CurrentPassword: "test-admin-secret", NewPassword: "another-secret"})
			if status.Code(err) != codes.Unauthenticated {
				t.Errorf("RPC anonymous change: %v, want Unauthenticated", err)
			}
		}
	})

	t.Run("global limit", func(t *testing.T) {
		flush(t)
		addr, _, _ := startServer(t, binary, "THROTTLE_LIMIT=3", "THROTTLE_TTL=1m")
		base := "http://" + addr
		for range 3 {
			res, body := send(t, "POST", base+"/api/v1/auth/refresh", badRefresh)
			expect(t, res, body, 401, "AUTH_INVALID_REFRESH_TOKEN")
		}
		res, body := send(t, "POST", base+"/api/v1/auth/refresh", badRefresh)
		expect(t, res, body, 429, "RATE_LIMITED")
		res, body = send(t, "GET", base+"/health", "")
		expect(t, res, body, 200, "")
	})

	t.Run("trusted proxy", func(t *testing.T) {
		flush(t)
		addr, _, _ := startServer(t, binary, "TRUST_PROXY=true", "AUTH_THROTTLE_LOGIN=1/1m")
		base := "http://" + addr
		res, body := send(t, "POST", base+"/api/v1/auth/login", wrongLogin, "X-Forwarded-For", "203.0.113.10, 10.0.0.1")
		expect(t, res, body, 401, "AUTH_INVALID_CREDENTIALS")
		res, body = send(t, "POST", base+"/api/v1/auth/login", adminLogin, "X-Forwarded-For", "203.0.113.10")
		expect(t, res, body, 429, "RATE_LIMITED")
		res, body = send(t, "POST", base+"/api/v1/auth/login", adminLogin, "X-Forwarded-For", "203.0.113.20")
		expect(t, res, body, 200, "")
		var login struct{ AccessToken string }
		if err := json.Unmarshal(body, &login); err != nil {
			t.Fatal(err)
		}
		res, body = send(t, "GET", base+"/api/v1/auth/sessions", "", "Authorization", "Bearer "+login.AccessToken, "X-Forwarded-For", "203.0.113.20")
		expect(t, res, body, 200, "")
		var sessions []struct {
			IP      string
			Current bool
		}
		if err := json.Unmarshal(body, &sessions); err != nil {
			t.Fatal(err)
		}
		current := 0
		for _, s := range sessions {
			if !s.Current {
				continue
			}
			current++
			if s.IP != "203.0.113.20" {
				t.Errorf("session ip = %q, want forwarded client 203.0.113.20", s.IP)
			}
		}
		if current != 1 {
			t.Errorf("got %d current sessions, want exactly one", current)
		}
	})

	t.Run("redis outage", func(t *testing.T) {
		flush(t)
		addr, _, _ := startServer(t, binary)
		base := "http://" + addr
		docker, err := tc.NewDockerClientWithOpts(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		defer docker.Close()
		if _, err := docker.ContainerPause(t.Context(), redis.GetContainerID(), client.ContainerPauseOptions{}); err != nil {
			t.Fatal(err)
		}
		defer func() {
			if _, err := docker.ContainerUnpause(t.Context(), redis.GetContainerID(), client.ContainerUnpauseOptions{}); err != nil {
				t.Fatal(err)
			}
		}()
		res, body := send(t, "POST", base+"/api/v1/auth/login", adminLogin)
		expect(t, res, body, 503, "SERVICE_UNAVAILABLE")
		res, body = send(t, "POST", base+"/api/v1/auth/refresh", badRefresh)
		expect(t, res, body, 401, "AUTH_INVALID_REFRESH_TOKEN")
	})
}
