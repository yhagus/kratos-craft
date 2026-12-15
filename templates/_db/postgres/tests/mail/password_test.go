package mail_test

import (
	"context"
	"net/http"
	"os/exec"
	"strings"
	"sync"
	"testing"
	"time"

	"example.com/starter/internal/biz"
)

// TestPasswordRecovery resets passwords through mailed links and changes them
// while signed in, checking which sessions survive each.
func TestPasswordRecovery(t *testing.T) {
	s := setup(t)
	t.Setenv("SEED_ADMIN_EMAIL", "admin@example.test")
	t.Setenv("SEED_ADMIN_PASSWORD", "test-admin-secret")
	if out, err := exec.CommandContext(t.Context(), "make", "db-seed").CombinedOutput(); err != nil {
		t.Fatalf("seed: %v %s", err, out)
	}
	// The migration suite covers the default limits.
	t.Setenv("AUTH_THROTTLE_REGISTER", "1000/1m")
	t.Setenv("AUTH_THROTTLE_LOGIN", "1000/1m")
	t.Setenv("AUTH_THROTTLE_MAIL", "1000/1m")
	t.Setenv("AUTH_THROTTLE_RESET", "1000/1m")
	api := start(t, s.binary, "api")
	worker := start(t, s.binary, "worker")
	api.waitHealthy(t)
	auth := "http://" + api.addr + "/api/v1/auth"
	var secrets []string

	// verified registers addr, follows its verification link and signs in
	// twice, returning both logins. The account then has one mail.
	verified := func(t *testing.T, addr, password string) (first, second login) {
		t.Helper()
		call(t, "POST", auth+"/register", `{"email":"`+addr+`","password":"`+password+`","name":"Owner"}`, 201, "", nil)
		call(t, "POST", auth+"/email/verify", `{"token":"`+s.verificationToken(t, addr, 1)+`"}`, 204, "", nil)
		credentials := `{"email":"` + addr + `","password":"` + password + `"}`
		call(t, "POST", auth+"/login", credentials, 200, "", &first)
		call(t, "POST", auth+"/login", credentials, 200, "", &second)
		secrets = append(secrets, first.AccessToken, first.RefreshToken, second.AccessToken, second.RefreshToken)
		return first, second
	}

	t.Run("reset signs out every device", func(t *testing.T) {
		const addr = "grace@example.test"
		first, second := verified(t, addr, "first-password")
		call(t, "POST", auth+"/password/forgot", `{"email":" Grace@Example.Test "}`, 202, "", nil)
		token := s.resetToken(t, addr, 2)
		secrets = append(secrets, token)
		if until := time.Until(s.pendingExpiry(t, addr, biz.PurposePasswordReset)); until < 59*time.Minute || until > 61*time.Minute {
			t.Errorf("reset link expires in %v, want 1h", until)
		}

		call(t, "POST", auth+"/password/reset", `{"token":"`+token+`","password":"second-password"}`, 204, "", nil)
		call(t, "POST", auth+"/password/reset", `{"token":"`+token+`","password":"third-password"}`, 400, "AUTH_INVALID_TOKEN", nil)
		for _, device := range []login{first, second} {
			do(t, "GET", auth+"/me", "", device.AccessToken, 401, "AUTH_UNAUTHENTICATED", nil)
			call(t, "POST", auth+"/refresh", `{"refreshToken":"`+device.RefreshToken+`"}`, 401, "AUTH_INVALID_REFRESH_TOKEN", nil)
		}
		call(t, "POST", auth+"/login", `{"email":"`+addr+`","password":"first-password"}`, 401, "AUTH_INVALID_CREDENTIALS", nil)
		call(t, "POST", auth+"/login", `{"email":"`+addr+`","password":"second-password"}`, 200, "", nil)
	})

	t.Run("reset proves mailbox ownership", func(t *testing.T) {
		const addr = "lin@example.test"
		call(t, "POST", auth+"/register", `{"email":"`+addr+`","password":"first-password","name":"Lin"}`, 201, "", nil)
		call(t, "POST", auth+"/login", `{"email":"`+addr+`","password":"first-password"}`, 403, "AUTH_EMAIL_NOT_VERIFIED", nil)
		call(t, "POST", auth+"/password/forgot", `{"email":"`+addr+`"}`, 202, "", nil)
		token := s.resetToken(t, addr, 2)
		call(t, "POST", auth+"/password/reset", `{"token":"`+token+`","password":"second-password"}`, 204, "", nil)
		call(t, "POST", auth+"/login", `{"email":"`+addr+`","password":"second-password"}`, 200, "", nil)
	})

	t.Run("unknown address", func(t *testing.T) {
		call(t, "POST", auth+"/password/forgot", `{"email":"nobody@example.test"}`, 202, "", nil)
		time.Sleep(2 * time.Second)
		s.waitMailTo(t, "nobody@example.test", 0)
	})

	t.Run("expired link", func(t *testing.T) {
		const addr = "late@example.test"
		call(t, "POST", auth+"/register", `{"email":"`+addr+`","password":"first-password","name":"Late"}`, 201, "", nil)
		call(t, "POST", auth+"/password/forgot", `{"email":"`+addr+`"}`, 202, "", nil)
		token := s.resetToken(t, addr, 2)
		if _, err := s.db.ExecContext(t.Context(), "UPDATE verification_tokens SET expires_at = now() - interval '1 second' WHERE purpose = 'password_reset'"); err != nil {
			t.Fatal(err)
		}
		call(t, "POST", auth+"/password/reset", `{"token":"`+token+`","password":"second-password"}`, 400, "AUTH_INVALID_TOKEN", nil)
	})

	t.Run("concurrent reuse", func(t *testing.T) {
		const addr = "race@example.test"
		call(t, "POST", auth+"/register", `{"email":"`+addr+`","password":"first-password","name":"Race"}`, 201, "", nil)
		call(t, "POST", auth+"/password/forgot", `{"email":"`+addr+`"}`, 202, "", nil)
		token := s.resetToken(t, addr, 2)
		const attempts = 8
		statuses := make([]int, attempts)
		var wg sync.WaitGroup
		for i := range attempts {
			wg.Go(func() {
				statuses[i] = attempt(t.Context(), auth+"/password/reset", `{"token":"`+token+`","password":"racing-password"}`)
			})
		}
		wg.Wait()
		var won, rejected int
		for _, code := range statuses {
			switch code {
			case http.StatusNoContent:
				won++
			case http.StatusBadRequest:
				rejected++
			}
		}
		if won != 1 || rejected != attempts-1 {
			t.Errorf("concurrent resets = %v, want one 204 and %d 400", statuses, attempts-1)
		}
	})

	t.Run("change keeps only the current device", func(t *testing.T) {
		const addr = "mia@example.test"
		current, other := verified(t, addr, "first-password")
		do(t, "POST", auth+"/password/change", `{"currentPassword":"wrong-password","newPassword":"second-password"}`, current.AccessToken, 400, "AUTH_INVALID_CURRENT_PASSWORD", nil)
		do(t, "GET", auth+"/me", "", other.AccessToken, 200, "", nil)
		call(t, "POST", auth+"/password/change", `{"currentPassword":"first-password","newPassword":"second-password"}`, 401, "AUTH_UNAUTHENTICATED", nil)

		do(t, "POST", auth+"/password/change", `{"currentPassword":"first-password","newPassword":"second-password"}`, current.AccessToken, 204, "", nil)
		do(t, "GET", auth+"/me", "", current.AccessToken, 200, "", nil)
		call(t, "POST", auth+"/refresh", `{"refreshToken":"`+current.RefreshToken+`"}`, 200, "", nil)
		do(t, "GET", auth+"/me", "", other.AccessToken, 401, "AUTH_UNAUTHENTICATED", nil)
		call(t, "POST", auth+"/refresh", `{"refreshToken":"`+other.RefreshToken+`"}`, 401, "AUTH_INVALID_REFRESH_TOKEN", nil)
		call(t, "POST", auth+"/login", `{"email":"`+addr+`","password":"first-password"}`, 401, "AUTH_INVALID_CREDENTIALS", nil)
		call(t, "POST", auth+"/login", `{"email":"`+addr+`","password":"second-password"}`, 200, "", nil)

		notice := s.waitMailTo(t, addr, 2)[1]
		if notice.Subject != "Your password was changed" || strings.Contains(notice.Text, "token=") || strings.Contains(notice.Text, "second-password") {
			t.Errorf("notification = %q:\n%s", notice.Subject, notice.Text)
		}
	})

	t.Run("configured link lifetime", func(t *testing.T) {
		t.Setenv("PASSWORD_RESET_TTL", "2h")
		custom := start(t, s.binary, "api")
		custom.waitHealthy(t)
		const addr = "ttl@example.test"
		call(t, "POST", auth+"/register", `{"email":"`+addr+`","password":"first-password","name":"TTL"}`, 201, "", nil)
		call(t, "POST", "http://"+custom.addr+"/api/v1/auth/password/forgot", `{"email":"`+addr+`"}`, 202, "", nil)
		if until := time.Until(s.pendingExpiry(t, addr, biz.PurposePasswordReset)); until < 119*time.Minute || until > 121*time.Minute {
			t.Errorf("reset link expires in %v, want 2h", until)
		}
		custom.shutdown(t)
	})

	api.shutdown(t)
	worker.shutdown(t)
	requireRedacted(t, api.logs()+worker.logs(), append(secrets, "first-password", "second-password", "racing-password")...)
}

// login holds the credentials one sign-in returned.
type login struct{ AccessToken, RefreshToken string }

// attempt posts body to url and returns the status, or 0 when the request
// fails, so goroutines can call it.
func attempt(ctx context.Context, url, body string) int {
	req, err := http.NewRequestWithContext(ctx, "POST", url, strings.NewReader(body))
	if err != nil {
		return 0
	}
	req.Header.Set("Content-Type", "application/json")
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		return 0
	}
	res.Body.Close()
	return res.StatusCode
}
