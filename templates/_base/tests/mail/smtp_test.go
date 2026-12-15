package mail_test

import (
	"strings"
	"testing"
	"time"

	"example.com/starter/internal/biz"
)

// TestMail delivers mail that public requests queue over SMTP through a real
// worker process into Mailpit, injecting SMTP failures with Mailpit's chaos
// triggers.
func TestMail(t *testing.T) {
	s := setup(t)
	allowAccounts(t)
	api := start(t, s.binary, "api")
	// Verification links this process mails expire after a second, before the
	// worker starts.
	shortLived := start(t, s.binary, "api", "EMAIL_VERIFICATION_TTL=1s")
	api.waitHealthy(t)
	shortLived.waitHealthy(t)
	// sensitive collects what the worker must never log.
	sensitive := []string{"Lovelace"}

	// Mail queued before the worker runs waits for it, so the worker meets
	// these events only once their links expired or were replaced.
	expiredAddr, replacedAddr := newAddress(), newAddress()
	expired := s.register(t, shortLived, expiredAddr, "Ada")
	expiresAt := time.Now().Add(time.Second)
	shortLived.shutdown(t)
	replaced := s.register(t, api, replacedAddr, "Ada")
	current := s.resend(t, api, replacedAddr)
	time.Sleep(time.Until(expiresAt) + 100*time.Millisecond)
	worker := start(t, s.binary, "worker")
	sensitive = append(sensitive, expiredAddr, replacedAddr)

	t.Run("expired link is never sent", func(t *testing.T) {
		r := s.waitRow(t, expired, func(r row) bool { return r.State == "expired" })
		if !r.Erased || r.LastError != "expired" {
			t.Fatalf("expired event = %+v, want erased with reason expired", r)
		}
		s.waitMail(t, expired, 0)
	})

	t.Run("superseded link is never sent", func(t *testing.T) {
		r := s.waitRow(t, replaced, func(r row) bool { return r.State == "expired" })
		if r.LastError != "superseded" || !r.Erased {
			t.Errorf("superseded event = %+v, want expired, superseded and erased", r)
		}
		s.waitMail(t, replaced, 0)
		s.waitDelivered(t, current)
		s.waitMail(t, current, 1)
		sensitive = append(sensitive, s.verificationToken(t, replacedAddr, 1))
	})

	t.Run("templates render text and HTML", func(t *testing.T) {
		addr := newAddress()
		sensitive = append(sensitive, addr)
		verify := s.register(t, api, addr, "Ada <Lovelace>")
		verifyToken := s.verificationToken(t, addr, 1)
		call(t, "POST", api.auth()+"/email/verify", `{"token":"`+verifyToken+`"}`, 204, "", nil)
		reset := s.forgot(t, api, addr)
		resetToken := s.resetToken(t, addr, 1)
		var session struct{ AccessToken string }
		call(t, "POST", api.auth()+"/login", `{"email":"`+addr+`","password":"`+accountPassword+`"}`, 200, "", &session)
		do(t, "POST", api.auth()+"/password/change", `{"currentPassword":"`+accountPassword+`","newPassword":"another-horse"}`,
			session.AccessToken, 204, "", nil)
		changed := s.state.LatestOutboxEvent(t)
		sensitive = append(sensitive, verifyToken, resetToken)

		tests := []struct {
			kind, id, subject, link string
		}{
			{biz.MailVerifyEmail, verify, "Verify your email address", webAppURL + "/verify-email?token=" + verifyToken},
			{biz.MailResetPassword, reset, "Reset your password", webAppURL + "/reset-password?token=" + resetToken},
			{biz.MailPasswordChanged, changed, "Your password was changed", ""},
		}
		for _, tt := range tests {
			t.Run(tt.kind, func(t *testing.T) {
				s.waitDelivered(t, tt.id)
				m := s.waitMail(t, tt.id, 1)[0]
				if m.Subject != tt.subject {
					t.Errorf("Subject = %q, want %q", m.Subject, tt.subject)
				}
				if len(m.To) != 1 || m.To[0].Address != addr {
					t.Errorf("To = %+v, want %s", m.To, addr)
				}
				if m.From.Address != "no-reply@acme.internal" {
					t.Errorf("From = %+v, want no-reply@acme.internal", m.From)
				}
				if !strings.Contains(m.Text, "Ada <Lovelace>") || !strings.Contains(m.HTML, "Ada &lt;Lovelace&gt;") {
					t.Errorf("name missing or unescaped\ntext: %s\nhtml: %s", m.Text, m.HTML)
				}
				if tt.link != "" {
					if !strings.Contains(m.Text, tt.link) || !strings.Contains(m.HTML, `href="`+tt.link+`"`) {
						t.Errorf("link %s missing\ntext: %s\nhtml: %s", tt.link, m.Text, m.HTML)
					}
				}
			})
		}
	})

	t.Run("transient failures back off and stop after five attempts", func(t *testing.T) {
		s.mailpit.failRecipients(t, 451)
		defer s.mailpit.failRecipients(t, 0)
		addr := newAddress()
		sensitive = append(sensitive, addr)
		id := s.register(t, api, addr, "Ada")
		for attempt, backoff := range []time.Duration{10, 20, 40, 80} {
			r := s.waitRow(t, id, func(r row) bool { return r.Attempts == attempt+1 && r.State == "pending" })
			if r.Backoff.Round(time.Second) != backoff*time.Second || r.LastError != "send_failed" || r.Erased {
				t.Fatalf("after attempt %d = %+v, want retry in %ds keeping the payload", attempt+1, r, backoff)
			}
			s.due(t, id)
		}
		r := s.waitRow(t, id, func(r row) bool { return r.State == "failed" })
		if r.Attempts != biz.MaxDeliveryAttempts || r.LastError != "attempts_exhausted" || !r.Erased {
			t.Fatalf("exhausted event = %+v, want 5 attempts, sanitized reason and erased payload", r)
		}
		s.waitMail(t, id, 0)
	})

	t.Run("delivery recovers after an SMTP outage", func(t *testing.T) {
		s.mailpit.failRecipients(t, 451)
		addr := newAddress()
		sensitive = append(sensitive, addr)
		id := s.register(t, api, addr, "Ada")
		s.waitRow(t, id, func(r row) bool { return r.Attempts == 1 && r.State == "pending" })
		s.mailpit.failRecipients(t, 0)
		s.due(t, id)
		s.waitDelivered(t, id)
		s.waitMail(t, id, 1)
		sensitive = append(sensitive, s.verificationToken(t, addr, 1))
	})

	t.Run("rejected recipient fails without retry", func(t *testing.T) {
		s.mailpit.failRecipients(t, 550)
		defer s.mailpit.failRecipients(t, 0)
		addr := newAddress()
		sensitive = append(sensitive, addr)
		id := s.register(t, api, addr, "Ada")
		r := s.waitRow(t, id, func(r row) bool { return r.State == "failed" })
		if r.Attempts != 1 || r.LastError != "undeliverable" || !r.Erased {
			t.Fatalf("rejected event = %+v, want one attempt, reason undeliverable, erased payload", r)
		}
	})

	requireRedacted(t, worker.logs(), sensitive...)
}
