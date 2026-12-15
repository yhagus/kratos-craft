package mail_test

import (
	"encoding/json"
	"io"
	"net/http"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/moby/moby/client"
	tc "github.com/testcontainers/testcontainers-go"
)

// TestRegistration registers accounts and verifies their email addresses
// through the API while a worker delivers the links to Mailpit.
func TestRegistration(t *testing.T) {
	s := setup(t)
	// Seeding creates the user role that registration assigns.
	t.Setenv("SEED_ADMIN_EMAIL", "admin@example.test")
	t.Setenv("SEED_ADMIN_PASSWORD", "test-admin-secret")
	if out, err := exec.CommandContext(t.Context(), "make", "db-seed").CombinedOutput(); err != nil {
		t.Fatalf("seed: %v %s", err, out)
	}
	// Generous limits keep these scenarios clear of throttling; the migration
	// suite covers the defaults.
	t.Setenv("AUTH_THROTTLE_REGISTER", "1000/1m")
	t.Setenv("AUTH_THROTTLE_MAIL", "1000/1m")
	api := start(t, s.binary, "api")
	worker := start(t, s.binary, "worker")
	api.waitHealthy(t)
	auth := "http://" + api.addr + "/api/v1/auth"
	suite := t

	t.Run("register, verify and sign in", func(t *testing.T) {
		var user struct {
			Email, Name   string
			EmailVerified bool
			Roles         []struct{ Name string }
		}
		call(t, "POST", auth+"/register", `{"email":" Grace@Example.Test ","password":"correct-horse","name":"Grace"}`, 201, "", &user)
		if user.Email != "grace@example.test" || user.Name != "Grace" || user.EmailVerified || len(user.Roles) != 1 || user.Roles[0].Name != "user" {
			t.Errorf("registered user = %+v, want unverified grace@example.test with role user", user)
		}
		call(t, "POST", auth+"/register", `{"email":"grace@example.test","password":"another-horse","name":"Imposter"}`, 409, "USER_EMAIL_TAKEN", nil)
		call(t, "POST", auth+"/register", `{"email":"short@example.test","password":"short","name":"Short"}`, 400, "VALIDATION_FAILED", nil)
		login := `{"email":"grace@example.test","password":"correct-horse"}`
		call(t, "POST", auth+"/login", login, 403, "AUTH_EMAIL_NOT_VERIFIED", nil)

		token := s.verificationToken(t, "grace@example.test", 1)
		expiry := s.tokenExpiry(t, "grace@example.test")
		if until := time.Until(expiry); until < 23*time.Hour || until > 25*time.Hour {
			t.Errorf("link expires in %v, want 24h", until)
		}
		call(t, "POST", auth+"/email/verify", `{"token":"`+token+`"}`, 204, "", nil)
		call(t, "POST", auth+"/email/verify", `{"token":"`+token+`"}`, 400, "AUTH_INVALID_TOKEN", nil)
		call(t, "POST", auth+"/login", login, 200, "", nil)

		call(t, "POST", auth+"/email/resend", `{"email":"grace@example.test"}`, 202, "", nil)
		time.Sleep(2 * time.Second)
		s.waitMailTo(t, "grace@example.test", 1)
	})

	t.Run("resend replaces earlier links", func(t *testing.T) {
		call(t, "POST", auth+"/register", `{"email":"lin@example.test","password":"correct-horse","name":"Lin"}`, 201, "", nil)
		first := s.verificationToken(t, "lin@example.test", 1)
		call(t, "POST", auth+"/email/resend", `{"email":" LIN@example.test "}`, 202, "", nil)
		second := s.verificationToken(t, "lin@example.test", 2)
		if first == second {
			t.Fatal("resend mailed the same token")
		}
		call(t, "POST", auth+"/email/verify", `{"token":"`+first+`"}`, 400, "AUTH_INVALID_TOKEN", nil)
		call(t, "POST", auth+"/email/verify", `{"token":"`+second+`"}`, 204, "", nil)
	})

	t.Run("unknown address", func(t *testing.T) {
		call(t, "POST", auth+"/email/resend", `{"email":"nobody@example.test"}`, 202, "", nil)
		call(t, "POST", auth+"/email/verify", `{"token":"not-a-real-token"}`, 400, "AUTH_INVALID_TOKEN", nil)
		time.Sleep(2 * time.Second)
		s.waitMailTo(t, "nobody@example.test", 0)
	})

	t.Run("expired link", func(t *testing.T) {
		call(t, "POST", auth+"/register", `{"email":"late@example.test","password":"correct-horse","name":"Late"}`, 201, "", nil)
		token := s.verificationToken(t, "late@example.test", 1)
		if _, err := s.db.ExecContext(t.Context(), "UPDATE verification_tokens SET expires_at = now() - interval '1 second'"); err != nil {
			t.Fatal(err)
		}
		call(t, "POST", auth+"/email/verify", `{"token":"`+token+`"}`, 400, "AUTH_INVALID_TOKEN", nil)
	})

	t.Run("queue outage after commit", func(t *testing.T) {
		worker.kill(t)
		call(t, "POST", auth+"/register", `{"email":"outage@example.test","password":"correct-horse","name":"Outage"}`, 201, "", nil)
		docker, err := tc.NewDockerClientWithOpts(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		defer docker.Close()
		if _, err := docker.ContainerPause(t.Context(), s.redis.GetContainerID(), client.ContainerPauseOptions{}); err != nil {
			t.Fatal(err)
		}
		worker = start(suite, s.binary, "worker") // Outlives this subtest.
		time.Sleep(3 * time.Second)
		s.waitMailTo(t, "outage@example.test", 0)
		if _, err := docker.ContainerUnpause(t.Context(), s.redis.GetContainerID(), client.ContainerUnpauseOptions{}); err != nil {
			t.Fatal(err)
		}
		token := s.verificationToken(t, "outage@example.test", 1)
		call(t, "POST", auth+"/email/verify", `{"token":"`+token+`"}`, 204, "", nil)
	})

	t.Run("verification disabled", func(t *testing.T) {
		t.Setenv("EMAIL_VERIFICATION_ENABLED", "false")
		relaxed := start(t, s.binary, "api")
		relaxed.waitHealthy(t)
		auth := "http://" + relaxed.addr + "/api/v1/auth"
		call(t, "POST", auth+"/register", `{"email":"eve@example.test","password":"correct-horse","name":"Eve"}`, 201, "", nil)
		var login struct{ AccessToken string }
		call(t, "POST", auth+"/login", `{"email":"eve@example.test","password":"correct-horse"}`, 200, "", &login)
		time.Sleep(2 * time.Second)
		s.waitMailTo(t, "eve@example.test", 0)

		call(t, "POST", auth+"/email/resend", `{"email":"eve@example.test"}`, 202, "", nil)
		token := s.verificationToken(t, "eve@example.test", 1)
		call(t, "POST", auth+"/email/verify", `{"token":"`+token+`"}`, 204, "", nil)
		var profile struct{ EmailVerified bool }
		do(t, "GET", auth+"/me", "", login.AccessToken, 200, "", &profile)
		if !profile.EmailVerified {
			t.Error("profile unverified after following the link")
		}
		relaxed.shutdown(t)
	})

	t.Run("configured link lifetime", func(t *testing.T) {
		t.Setenv("EMAIL_VERIFICATION_TTL", "2h")
		custom := start(t, s.binary, "api")
		custom.waitHealthy(t)
		call(t, "POST", "http://"+custom.addr+"/api/v1/auth/register", `{"email":"ttl@example.test","password":"correct-horse","name":"TTL"}`, 201, "", nil)
		if until := time.Until(s.tokenExpiry(t, "ttl@example.test")); until < time.Hour || until > 3*time.Hour {
			t.Errorf("link expires in %v, want 2h", until)
		}
		custom.shutdown(t)
	})

	api.shutdown(t)
	requireRedacted(t, api.logs()+worker.logs(), "correct-horse")
}

// call sends one anonymous JSON request, checks its status and error code,
// and decodes the body into out.
func call(t *testing.T, method, url, body string, want int, code string, out any) {
	t.Helper()
	do(t, method, url, body, "", want, code, out)
}

// do is call with an optional bearer token.
func do(t *testing.T, method, url, body, bearer string, want int, code string, out any) {
	t.Helper()
	req, err := http.NewRequestWithContext(t.Context(), method, url, strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	if bearer != "" {
		req.Header.Set("Authorization", "Bearer "+bearer)
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	data, err := io.ReadAll(res.Body)
	if err != nil {
		t.Fatal(err)
	}
	var p struct{ ErrorCode string }
	json.Unmarshal(data, &p)
	if res.StatusCode != want || p.ErrorCode != code {
		t.Fatalf("%s %s = %d %s, want %d %s", method, req.URL.Path, res.StatusCode, data, want, code)
	}
	if out != nil {
		if err := json.Unmarshal(data, out); err != nil {
			t.Fatal(err)
		}
	}
}
