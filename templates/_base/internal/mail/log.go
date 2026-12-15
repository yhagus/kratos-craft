// Package mail delivers outbox events to recipients.
package mail

import (
	"context"
	"log/slog"

	"example.com/starter/internal/biz"
)

// LogSender accepts every event and logs its ID and kind, never its content.
// It stands in until an SMTP transport is configured.
type LogSender struct{ Logger *slog.Logger }

func (s LogSender) Send(ctx context.Context, e biz.OutboxEvent) error {
	s.Logger.InfoContext(ctx, "outbox event accepted without a mail transport", "event_id", e.ID, "kind", e.Kind)
	return nil
}
