package mail_test

import (
	"context"
	"io"
	"log/slog"
	"strings"
	"testing"
	"time"

	"example.com/starter/internal/biz"
	"example.com/starter/internal/mail"
)

// TestMail delivers outbox mail over SMTP through a real worker process into
// Mailpit, injecting SMTP failures with Mailpit's chaos triggers.
func TestMail(t *testing.T) {
	s := setup(t)
	worker := start(t, s.binary, "worker")
	expires := time.Now().Add(time.Hour)

	t.Run("templates render text and HTML", func(t *testing.T) {
		tests := []struct {
			kind, token, subject, link string
		}{
			{biz.MailVerifyEmail, "verify-token-1", "Verify your email address", webAppURL + "/verify-email?token=verify-token-1"},
			{biz.MailResetPassword, "reset-token-1", "Reset your password", webAppURL + "/reset-password?token=reset-token-1"},
			{biz.MailPasswordChanged, "", "Your password was changed", ""},
		}
		for _, tt := range tests {
			t.Run(tt.kind, func(t *testing.T) {
				id := s.recordMail(t, biz.NewMail(tt.kind, biz.MailPayload{To: recipient, Name: "Ada <Lovelace>", Token: tt.token}, expires))
				s.waitDelivered(t, id)
				m := s.waitMail(t, id, 1)[0]
				if m.Subject != tt.subject {
					t.Errorf("Subject = %q, want %q", m.Subject, tt.subject)
				}
				if len(m.To) != 1 || m.To[0].Address != recipient {
					t.Errorf("To = %+v, want %s", m.To, recipient)
				}
				if m.From.Address != "no-reply@example.test" {
					t.Errorf("From = %+v, want no-reply@example.test", m.From)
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

	t.Run("expired link is never sent", func(t *testing.T) {
		id := s.recordMail(t, biz.NewMail(biz.MailVerifyEmail, biz.MailPayload{To: recipient, Name: "Ada", Token: "expired-token"}, time.Now().Add(-time.Second)))
		r := s.waitRow(t, id, func(r row) bool { return r.State == "expired" })
		if !r.Erased || r.LastError != "expired" {
			t.Fatalf("expired event = %+v, want erased with reason expired", r)
		}
		s.waitMail(t, id, 0)
	})

	t.Run("transient failures back off and stop after five attempts", func(t *testing.T) {
		s.mailpit.failRecipients(t, 451)
		defer s.mailpit.failRecipients(t, 0)
		id := s.recordMail(t, biz.NewMail(biz.MailResetPassword, biz.MailPayload{To: recipient, Name: "Ada", Token: "retry-token"}, expires))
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
		id := s.recordMail(t, biz.NewMail(biz.MailVerifyEmail, biz.MailPayload{To: recipient, Name: "Ada", Token: "recover-token"}, expires))
		s.waitRow(t, id, func(r row) bool { return r.Attempts == 1 && r.State == "pending" })
		s.mailpit.failRecipients(t, 0)
		s.due(t, id)
		s.waitDelivered(t, id)
		s.waitMail(t, id, 1)
	})

	t.Run("rejected recipient fails without retry", func(t *testing.T) {
		s.mailpit.failRecipients(t, 550)
		defer s.mailpit.failRecipients(t, 0)
		id := s.record(t, "Ada")
		r := s.waitRow(t, id, func(r row) bool { return r.State == "failed" })
		if r.Attempts != 1 || r.LastError != "undeliverable" || !r.Erased {
			t.Fatalf("rejected event = %+v, want one attempt, reason undeliverable, erased payload", r)
		}
	})

	t.Run("superseded link is never sent", func(t *testing.T) {
		sender := newSender(s, linkCheck(func(kind, token string) bool { return token != "old-token" }))
		w := &biz.OutboxWorker{Store: s.store, Outbox: s.outbox, Sender: sender, Logger: slog.New(slog.NewTextHandler(io.Discard, nil))}
		worker.kill(t) // Deliver in this test so the process cannot race the checked sender.
		stale := s.recordMail(t, biz.NewMail(biz.MailVerifyEmail, biz.MailPayload{To: recipient, Name: "Ada", Token: "old-token"}, expires))
		current := s.recordMail(t, biz.NewMail(biz.MailVerifyEmail, biz.MailPayload{To: recipient, Name: "Ada", Token: "new-token"}, expires))
		for _, id := range []string{stale, current} {
			if err := w.Deliver(t.Context(), id); err != nil {
				t.Fatal(err)
			}
		}
		if r := s.row(t, stale); r.State != "expired" || r.LastError != "superseded" || !r.Erased {
			t.Errorf("superseded event = %+v, want expired, superseded and erased", r)
		}
		s.waitMail(t, stale, 0)
		s.waitDelivered(t, current)
		s.waitMail(t, current, 1)
	})

	requireRedacted(t, worker.logs(), recipient, "token-1", "retry-token", "recover-token", "Lovelace")
}

func newSender(s *suite, links mail.LinkChecker) *mail.SMTPSender {
	return &mail.SMTPSender{Addr: s.cfg.SmtpAddr, From: s.cfg.MailFrom, WebAppURL: s.cfg.WebAppUrl, Links: links}
}

type linkCheck func(kind, token string) bool

func (f linkCheck) LinkValid(_ context.Context, kind, token string) (bool, error) {
	return f(kind, token), nil
}
