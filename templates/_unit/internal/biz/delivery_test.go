package biz

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"testing"
	"testing/synctest"
	"time"
)

// mailServer stands in for the external mail provider: it takes delay to
// answer each send with err.
type mailServer struct {
	delay time.Duration
	err   error
	sends int
}

func (m *mailServer) Send(context.Context, OutboxEvent) error {
	m.sends++
	time.Sleep(m.delay)
	return m.err
}

// attemptDelivery runs one attempt of an event whose content expires at
// expiresAt and returns its outcome.
func attemptDelivery(t *testing.T, server *mailServer, attempts int, expiresAt time.Time) OutboxFinish {
	t.Helper()
	outbox, err := NewOutbox(bytes.Repeat([]byte{7}, 32))
	if err != nil {
		t.Fatal(err)
	}
	worker := OutboxWorker{Outbox: outbox, Sender: server, Logger: slog.New(slog.DiscardHandler)}
	event := OutboxRecord{ID: "event", Ciphertext: outbox.seal("event", []byte("hello")), Attempts: attempts, ExpiresAt: expiresAt}
	return worker.attempt(t.Context(), event, time.Now().UTC())
}

// The pause doubles after every failure, counted from the end of the
// attempt, and the fifth failure is final. The clock is synctest's, so the
// test takes no real time.
func TestDeliveryBackoff(t *testing.T) {
	for _, tc := range []struct {
		attempts int
		state    OutboxState
		reason   string
		pause    time.Duration
	}{
		{1, "pending", "send_failed", 10 * time.Second},
		{2, "pending", "send_failed", 20 * time.Second},
		{3, "pending", "send_failed", 40 * time.Second},
		{4, "pending", "send_failed", 80 * time.Second},
		{5, "failed", "attempts_exhausted", 0},
	} {
		t.Run(fmt.Sprintf("attempt %d", tc.attempts), func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				server := &mailServer{delay: 3 * time.Second, err: errors.New("connection refused")}
				got := attemptDelivery(t, server, tc.attempts, time.Time{})
				if got.State != tc.state || got.Error != tc.reason {
					t.Errorf("attempt ended %s (%s), want %s (%s)", got.State, got.Error, tc.state, tc.reason)
				}
				var pause time.Duration
				if !got.RetryAt.IsZero() {
					pause = time.Until(got.RetryAt)
				}
				if pause != tc.pause {
					t.Errorf("next attempt in %s, want %s", pause, tc.pause)
				}
			})
		})
	}
}

// Retrying stops at once when the content is worthless or the provider
// rejects it for good.
func TestDeliveryStops(t *testing.T) {
	now := time.Now()
	for _, tc := range []struct {
		name      string
		err       error
		expiresAt time.Time
		sends     int
		want      OutboxFinish
	}{
		{"delivered", nil, now.Add(time.Hour), 1, OutboxFinish{State: "delivered"}},
		{"expired link", nil, now.Add(-time.Second), 0, OutboxFinish{State: "expired", Error: "expired"}},
		{"replaced link", fmt.Errorf("verification: %w", ErrStale), time.Time{}, 1, OutboxFinish{State: "expired", Error: "superseded"}},
		{"rejected recipient", fmt.Errorf("smtp 550: %w", ErrUndeliverable), time.Time{}, 1, OutboxFinish{State: "failed", Error: "undeliverable"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			server := &mailServer{err: tc.err}
			if got := attemptDelivery(t, server, 1, tc.expiresAt); got != tc.want {
				t.Errorf("attempt = %+v, want %+v", got, tc.want)
			}
			if server.sends != tc.sends {
				t.Errorf("sent %d times, want %d", server.sends, tc.sends)
			}
		})
	}
}
