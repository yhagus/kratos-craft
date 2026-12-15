package data

import (
	"context"
	"time"

	"example.com/starter/internal/biz"
	"example.com/starter/internal/data/sqlcdb"
)

// WithOutboxTransaction runs fn in a transaction whose recorded events commit
// or roll back with it. Producers that also change business rows embed
// outboxWriter in their own transactional writer instead.
func (s *Store) WithOutboxTransaction(ctx context.Context, fn func(biz.OutboxWriter) error) error {
	return s.inTx(ctx, func(q *sqlcdb.Queries) error {
		return fn(outboxWriter{q})
	})
}

type outboxWriter struct{ q *sqlcdb.Queries }

func (w outboxWriter) InsertOutboxEvent(ctx context.Context, r biz.OutboxRecord) error {
	event := sqlcdb.InsertOutboxEventParams{ID: r.ID, Kind: r.Kind, Payload: r.Ciphertext, CreatedAt: r.CreatedAt}
	if !r.ExpiresAt.IsZero() {
		event.ExpiresAt = &r.ExpiresAt
	}
	return w.q.InsertOutboxEvent(ctx, event)
}

func (s *Store) TakeDueOutboxEvents(ctx context.Context, now, stale time.Time, limit int) ([]string, error) {
	var ids []string
	err := s.inTx(ctx, func(q *sqlcdb.Queries) error {
		var err error
		ids, err = q.LockDueOutboxEvents(ctx, sqlcdb.LockDueOutboxEventsParams{Now: now, Stale: &stale, ClaimExpiry: &now, Limit: int32(limit)})
		if err != nil || len(ids) == 0 {
			return err
		}
		return q.MarkOutboxEventsQueued(ctx, sqlcdb.MarkOutboxEventsQueuedParams{QueuedAt: &now, Now: now, Ids: ids})
	})
	return ids, err
}

func (s *Store) ReleaseOutboxEvents(ctx context.Context, ids []string) error {
	return s.q.ReleaseOutboxEvents(ctx, ids)
}

func (s *Store) ClaimOutboxEvent(ctx context.Context, id string, c biz.OutboxClaim) (biz.OutboxRecord, bool, error) {
	var row sqlcdb.ClaimedOutboxEventRow
	claimed := false
	err := s.inTx(ctx, func(q *sqlcdb.Queries) error {
		n, err := q.ClaimOutboxEvent(ctx, sqlcdb.ClaimOutboxEventParams{ID: id, Token: &c.Token, ClaimedUntil: &c.Until,
			Now: c.Now, ClaimExpiry: &c.Now})
		if err != nil || n == 0 {
			return err
		}
		claimed = true
		row, err = q.ClaimedOutboxEvent(ctx, id)
		return err
	})
	if err != nil || !claimed {
		return biz.OutboxRecord{}, false, err
	}
	r := biz.OutboxRecord{ID: row.ID, Kind: row.Kind, Ciphertext: row.Payload, Attempts: int(row.Attempts), CreatedAt: row.CreatedAt}
	if row.ExpiresAt != nil {
		r.ExpiresAt = *row.ExpiresAt
	}
	return r, true, nil
}

// FinishOutboxEvent keeps the payload of an event due for retry and erases
// it in every final state.
func (s *Store) FinishOutboxEvent(ctx context.Context, id, token string, f biz.OutboxFinish) (bool, error) {
	var finished int64
	var err error
	if f.State == biz.OutboxPending {
		finished, err = s.q.RetryOutboxEvent(ctx, sqlcdb.RetryOutboxEventParams{ID: id, Token: &token,
			RetryAt: f.RetryAt, LastError: optional(f.Error), At: f.At})
	} else {
		finished, err = s.q.CloseOutboxEvent(ctx, sqlcdb.CloseOutboxEventParams{ID: id, Token: &token,
			State: string(f.State), LastError: optional(f.Error), At: f.At})
	}
	return finished == 1, err
}

func (s *Store) PurgeOutboxEvents(ctx context.Context, cutoff time.Time) error {
	return s.q.PurgeOutboxEvents(ctx, cutoff)
}
