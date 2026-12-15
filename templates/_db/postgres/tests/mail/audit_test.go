package mail_test

import (
	"encoding/json"
	"io"
	"net/http"
	"os/exec"
	"strings"
	"testing"
	"time"
)

// auditRow is one stored audit event, with absent values as empty strings.
type auditRow struct {
	Action, Outcome, Reason, Actor, Session, TargetType, Target, IP, RequestID, TraceID, Details string
}

// TestAudit drives every audited event family through the running API in
// the text and JSON log formats, then checks the stored records and the log
// lines for their outcomes and for the absence of credentials.
func TestAudit(t *testing.T) {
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

	for _, mode := range []string{"test", "production"} {
		t.Run(mode, func(t *testing.T) {
			t.Setenv("APP_ENV", mode)
			var since time.Time
			if err := s.db.QueryRowContext(t.Context(), "SELECT now()").Scan(&since); err != nil {
				t.Fatal(err)
			}
			api := start(t, s.binary, "api")
			worker := start(t, s.binary, "worker")
			api.waitHealthy(t)
			base := "http://" + api.addr + "/api/v1"
			auth := base + "/auth"
			addr := mode + "-owner@example.test"
			first, second, third := "first-"+mode+"-secret", "second-"+mode+"-secret", "third-"+mode+"-secret"
			requestID := "audit-" + mode
			const traceID = "4bf92f3577b34da6a3ce929d0e0e4736"

			// Authentication: failures, a correlated success and refresh reuse.
			var owner struct{ ID string }
			call(t, "POST", auth+"/register", `{"email":"`+addr+`","password":"`+first+`","name":"Owner"}`, 201, "", &owner)
			verifyToken := s.verificationToken(t, addr, 1)
			call(t, "POST", auth+"/email/verify", `{"token":"`+verifyToken+`"}`, 204, "", nil)
			call(t, "POST", auth+"/login", `{"email":"`+addr+`","password":"wrong-`+mode+`-secret"}`, 401, "AUTH_INVALID_CREDENTIALS", nil)
			call(t, "POST", auth+"/login", `{"email":"nobody-`+mode+`@example.test","password":"`+first+`"}`, 401, "AUTH_INVALID_CREDENTIALS", nil)
			credentials := `{"email":"` + addr + `","password":"` + first + `"}`
			var reused, current login
			send(t, "POST", auth+"/login", credentials, http.Header{
				"X-Request-Id": {requestID},
				"Traceparent":  {"00-" + traceID + "-00f067aa0ba902b7-01"},
			}, 200, &reused)
			call(t, "POST", auth+"/login", credentials, 200, "", &current)
			var rotated login
			call(t, "POST", auth+"/refresh", `{"refreshToken":"`+reused.RefreshToken+`"}`, 200, "", &rotated)
			call(t, "POST", auth+"/refresh", `{"refreshToken":"`+reused.RefreshToken+`"}`, 401, "AUTH_INVALID_REFRESH_TOKEN", nil)

			// Password change and reset, then sign-out.
			do(t, "POST", auth+"/password/change", `{"currentPassword":"wrong-`+mode+`-secret","newPassword":"`+second+`"}`, current.AccessToken, 400, "AUTH_INVALID_CURRENT_PASSWORD", nil)
			do(t, "POST", auth+"/password/change", `{"currentPassword":"`+first+`","newPassword":"`+second+`"}`, current.AccessToken, 204, "", nil)
			do(t, "POST", auth+"/logout", "", current.AccessToken, 204, "", nil)
			call(t, "POST", auth+"/password/forgot", `{"email":"`+addr+`"}`, 202, "", nil)
			resetToken := s.resetToken(t, addr, 1)
			call(t, "POST", auth+"/password/reset", `{"token":"`+resetToken+`","password":"`+third+`"}`, 204, "", nil)
			call(t, "POST", auth+"/password/reset", `{"token":"`+resetToken+`","password":"`+first+`"}`, 400, "AUTH_INVALID_TOKEN", nil)

			// Administration: roles, user management and session revocation.
			var admin struct {
				AccessToken, RefreshToken string
				User                      struct{ ID string }
			}
			call(t, "POST", auth+"/login", `{"email":"admin@example.test","password":"test-admin-secret"}`, 200, "", &admin)
			var role struct{ ID string }
			do(t, "POST", base+"/roles", `{"name":"auditor-`+mode+`","permissions":["users:read"]}`, admin.AccessToken, 201, "", &role)
			do(t, "PATCH", base+"/roles/"+role.ID, `{"permissions":["users:read","roles:read"]}`, admin.AccessToken, 200, "", nil)
			managedAddr := mode + "-managed@example.test"
			var managed struct{ ID string }
			do(t, "POST", base+"/users", `{"email":"`+managedAddr+`","name":"Managed","password":"`+first+`","emailVerified":true}`, admin.AccessToken, 201, "", &managed)
			do(t, "PATCH", base+"/users/"+managed.ID, `{"roleIds":["`+role.ID+`"],"password":"`+second+`"}`, admin.AccessToken, 200, "", nil)
			var member login
			call(t, "POST", auth+"/login", `{"email":"`+managedAddr+`","password":"`+second+`"}`, 200, "", &member)
			do(t, "POST", base+"/roles", `{"name":"intruder-`+mode+`","permissions":[]}`, member.AccessToken, 403, "AUTH_FORBIDDEN", nil)
			var sessions []struct{ ID string }
			do(t, "GET", base+"/users/"+managed.ID+"/sessions", "", admin.AccessToken, 200, "", &sessions)
			if len(sessions) != 1 {
				t.Fatalf("managed user has %d sessions, want 1", len(sessions))
			}
			do(t, "DELETE", base+"/users/"+managed.ID+"/sessions/"+sessions[0].ID, "", admin.AccessToken, 204, "", nil)
			do(t, "DELETE", base+"/users/"+admin.User.ID, "", admin.AccessToken, 409, "USER_CANNOT_DELETE_SELF", nil)
			do(t, "DELETE", base+"/users/"+managed.ID, "", admin.AccessToken, 204, "", nil)
			do(t, "DELETE", base+"/roles/"+role.ID, "", admin.AccessToken, 204, "", nil)

			api.shutdown(t)
			worker.shutdown(t)
			rows := s.auditRows(t, since)
			want := []auditRow{
				{Action: "auth.login", Outcome: "failure", Reason: "AUTH_INVALID_CREDENTIALS", TargetType: "user", Target: owner.ID},
				{Action: "auth.login", Outcome: "failure", Reason: "AUTH_INVALID_CREDENTIALS"},
				{Action: "auth.login", Outcome: "success", Actor: owner.ID, TargetType: "user", Target: owner.ID, RequestID: requestID, TraceID: traceID},
				{Action: "auth.refresh", Outcome: "success", Actor: owner.ID},
				{Action: "auth.refresh_reuse", Outcome: "failure", Reason: "AUTH_INVALID_REFRESH_TOKEN", TargetType: "session"},
				{Action: "password.change", Outcome: "failure", Reason: "AUTH_INVALID_CURRENT_PASSWORD", Actor: owner.ID, TargetType: "user", Target: owner.ID},
				{Action: "password.change", Outcome: "success", Actor: owner.ID, TargetType: "user", Target: owner.ID},
				{Action: "session.revoke", Outcome: "success", Actor: owner.ID, TargetType: "session"},
				{Action: "password.reset_request", Outcome: "success", TargetType: "user", Target: owner.ID},
				{Action: "password.reset", Outcome: "success", TargetType: "user", Target: owner.ID},
				{Action: "password.reset", Outcome: "failure", Reason: "AUTH_INVALID_TOKEN"},
				{Action: "role.create", Outcome: "success", Actor: admin.User.ID, TargetType: "role", Target: role.ID},
				{Action: "role.update", Outcome: "success", Actor: admin.User.ID, TargetType: "role", Target: role.ID},
				{Action: "user.create", Outcome: "success", Actor: admin.User.ID, TargetType: "user", Target: managed.ID},
				{Action: "user.update", Outcome: "success", Actor: admin.User.ID, TargetType: "user", Target: managed.ID},
				{Action: "auth.access_denied", Outcome: "failure", Reason: "AUTH_FORBIDDEN", Actor: managed.ID},
				{Action: "session.revoke", Outcome: "success", Actor: admin.User.ID, TargetType: "session", Target: sessions[0].ID},
				{Action: "user.delete", Outcome: "failure", Reason: "USER_CANNOT_DELETE_SELF", Actor: admin.User.ID, TargetType: "user", Target: admin.User.ID},
				{Action: "user.delete", Outcome: "success", Actor: admin.User.ID, TargetType: "user", Target: managed.ID},
				{Action: "role.delete", Outcome: "success", Actor: admin.User.ID, TargetType: "role", Target: role.ID},
			}
			logs := api.logs()
			for _, w := range want {
				got, ok := findAudit(rows, w)
				if !ok {
					t.Errorf("no stored audit event matching %+v in\n%+v", w, rows)
					continue
				}
				if got.IP != "127.0.0.1" {
					t.Errorf("%s %s recorded IP %q, want 127.0.0.1", w.Action, w.Outcome, got.IP)
				}
				if !auditLogged(t, logs, mode, w) {
					t.Errorf("no %s log line for %s %s", mode, w.Action, w.Outcome)
				}
			}
			if r, _ := findAudit(rows, auditRow{Action: "user.update", Target: managed.ID}); !strings.Contains(r.Details, role.ID) {
				t.Errorf("user.update details %s lack the assigned role", r.Details)
			}
			if r, _ := findAudit(rows, auditRow{Action: "role.update", Target: role.ID}); !strings.Contains(r.Details, "roles:read") {
				t.Errorf("role.update details %s lack the granted permission", r.Details)
			}
			success, _ := findAudit(rows, auditRow{Action: "auth.login", Outcome: "success", RequestID: requestID})
			if r, _ := findAudit(rows, auditRow{Action: "auth.refresh_reuse"}); success.Session == "" || r.Target != success.Session {
				t.Errorf("refresh reuse revoked session %q, want the reused login's %q", r.Target, success.Session)
			}

			var stored strings.Builder
			for _, r := range rows {
				stored.WriteString(strings.Join([]string{r.Reason, r.Actor, r.Session, r.Target, r.RequestID, r.TraceID, r.Details}, " "))
			}
			sensitive := []string{first, second, third, "wrong-" + mode + "-secret", "test-admin-secret",
				verifyToken, resetToken, webAppURL + "/reset-password", webAppURL + "/verify-email", "Bearer "}
			for _, l := range []login{reused, current, rotated, member} {
				sensitive = append(sensitive, l.AccessToken, l.RefreshToken)
			}
			sensitive = append(sensitive, admin.AccessToken, admin.RefreshToken)
			requireRedacted(t, logs+worker.logs(), sensitive...)
			requireRedacted(t, stored.String(), sensitive...)
		})
	}
}

// send posts body with extra headers, checks the status and decodes the body into out.
func send(t *testing.T, method, url, body string, header http.Header, want int, out any) {
	t.Helper()
	req, err := http.NewRequestWithContext(t.Context(), method, url, strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	req.Header = header
	req.Header.Set("Content-Type", "application/json")
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	data, err := io.ReadAll(res.Body)
	if err != nil || res.StatusCode != want {
		t.Fatalf("%s %s = %d %s, want %d", method, req.URL.Path, res.StatusCode, data, want)
	}
	if err := json.Unmarshal(data, out); err != nil {
		t.Fatal(err)
	}
}

// auditRows returns the audit events stored since since, oldest first.
func (s *suite) auditRows(t *testing.T, since time.Time) []auditRow {
	t.Helper()
	rows, err := s.db.QueryContext(t.Context(), `SELECT action, outcome, coalesce(reason, ''),
		coalesce(actor_id::text, ''), coalesce(session_id::text, ''), coalesce(target_type, ''),
		coalesce(target_id, ''), coalesce(ip, ''), coalesce(request_id, ''), coalesce(trace_id, ''), details::text
		FROM audit_events WHERE occurred_at >= $1 ORDER BY occurred_at, id`, since)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var out []auditRow
	for rows.Next() {
		var r auditRow
		if err := rows.Scan(&r.Action, &r.Outcome, &r.Reason, &r.Actor, &r.Session, &r.TargetType,
			&r.Target, &r.IP, &r.RequestID, &r.TraceID, &r.Details); err != nil {
			t.Fatal(err)
		}
		out = append(out, r)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return out
}

// findAudit returns the first row agreeing with every non-empty field of want.
func findAudit(rows []auditRow, want auditRow) (auditRow, bool) {
	for _, r := range rows {
		if matches(want.Action, r.Action) && matches(want.Outcome, r.Outcome) && matches(want.Reason, r.Reason) &&
			matches(want.Actor, r.Actor) && matches(want.TargetType, r.TargetType) && matches(want.Target, r.Target) &&
			matches(want.RequestID, r.RequestID) && matches(want.TraceID, r.TraceID) {
			return r, true
		}
	}
	return auditRow{}, false
}

func matches(want, got string) bool { return want == "" || want == got }

// auditLogged reports whether logs hold an audit line for w's action and
// outcome: a JSON object in production, a key=value line otherwise.
func auditLogged(t *testing.T, logs, mode string, w auditRow) bool {
	t.Helper()
	for line := range strings.Lines(logs) {
		if mode != "production" {
			if strings.Contains(line, "msg=audit") && strings.Contains(line, "action="+w.Action+" ") && strings.Contains(line, "outcome="+w.Outcome) {
				return true
			}
			continue
		}
		var entry struct{ Msg, Action, Outcome, Reason string }
		if json.Unmarshal([]byte(line), &entry) == nil && entry.Msg == "audit" && entry.Action == w.Action && entry.Outcome == w.Outcome && entry.Reason == w.Reason {
			return true
		}
	}
	return false
}
