package data

import (
	"context"
	"errors"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"

	"example.com/starter/internal/biz"
)

// outboxEvent is one mail awaiting delivery. Payload holds the ciphertext
// until the delivery finishes, then null.
type outboxEvent struct {
	ID           string          `bson:"_id"`
	Kind         string          `bson:"kind"`
	Payload      []byte          `bson:"payload"`
	State        biz.OutboxState `bson:"state"`
	Attempts     int             `bson:"attempts"`
	AvailableAt  time.Time       `bson:"availableAt"`
	QueuedAt     *time.Time      `bson:"queuedAt"`
	ClaimToken   *string         `bson:"claimToken"`
	ClaimedUntil *time.Time      `bson:"claimedUntil"`
	LastError    *string         `bson:"lastError"`
	ExpiresAt    *time.Time      `bson:"expiresAt"`
	CreatedAt    time.Time       `bson:"createdAt"`
	UpdatedAt    time.Time       `bson:"updatedAt"`
}

// WithOutboxTransaction runs fn in a transaction whose recorded events commit
// or roll back with it. Producers that also change business documents embed
// outboxWriter in their own transactional writer instead.
func (s *Store) WithOutboxTransaction(ctx context.Context, fn func(biz.OutboxWriter) error) error {
	return s.transaction(ctx, func(ctx context.Context) error {
		return fn(outboxWriter{tx{s, ctx}})
	})
}

type outboxWriter struct{ tx }

func (w outboxWriter) InsertOutboxEvent(ctx context.Context, r biz.OutboxRecord) error {
	row := outboxEvent{ID: r.ID, Kind: r.Kind, Payload: r.Ciphertext, State: biz.OutboxPending,
		AvailableAt: r.CreatedAt, CreatedAt: r.CreatedAt, UpdatedAt: r.CreatedAt}
	if !r.ExpiresAt.IsZero() {
		row.ExpiresAt = &r.ExpiresAt
	}
	_, err := w.collection(outboxEventsCollection).InsertOne(w.in(ctx), row)
	return err
}

// unfinished lists the states whose events still await delivery.
var unfinished = bson.A{biz.OutboxPending, biz.OutboxQueued, biz.OutboxProcessing}

// due matches the events to hand to the queue: pending ones whose time has
// come, and queued or claimed ones whose handoff or claim went stale.
func due(now, stale time.Time) bson.D {
	return bson.D{{Key: "$or", Value: bson.A{
		bson.D{{Key: "state", Value: biz.OutboxPending}, {Key: "availableAt", Value: bson.D{{Key: "$lte", Value: now}}}},
		bson.D{{Key: "state", Value: biz.OutboxQueued}, {Key: "queuedAt", Value: bson.D{{Key: "$lt", Value: stale}}}},
		bson.D{{Key: "state", Value: biz.OutboxProcessing}, {Key: "claimedUntil", Value: bson.D{{Key: "$lt", Value: now}}}},
	}}}
}

// TakeDueOutboxEvents marks up to limit due events queued. Dispatchers that
// take the same events conflict, and the retry skips what the winner took.
func (s *Store) TakeDueOutboxEvents(ctx context.Context, now, stale time.Time, limit int) ([]string, error) {
	var ids []string
	err := s.transaction(ctx, func(ctx context.Context) error {
		ids = nil
		events := s.collection(outboxEventsCollection)
		cursor, err := events.Find(ctx, due(now, stale), options.Find().
			SetProjection(bson.D{{Key: "_id", Value: 1}}).SetSort(bson.D{{Key: "availableAt", Value: 1}}).SetLimit(int64(limit)))
		if err != nil {
			return err
		}
		var rows []struct {
			ID string `bson:"_id"`
		}
		if err := cursor.All(ctx, &rows); err != nil || len(rows) == 0 {
			return err
		}
		taken := make([]string, len(rows))
		for i, row := range rows {
			taken[i] = row.ID
		}
		_, err = events.UpdateMany(ctx, bson.D{{Key: "_id", Value: bson.D{{Key: "$in", Value: taken}}}},
			bson.D{{Key: "$set", Value: bson.D{
				{Key: "state", Value: biz.OutboxQueued}, {Key: "queuedAt", Value: now},
				{Key: "claimToken", Value: nil}, {Key: "claimedUntil", Value: nil}, {Key: "updatedAt", Value: now},
			}}})
		if err != nil {
			return err
		}
		ids = taken
		return nil
	})
	return ids, err
}

func (s *Store) ReleaseOutboxEvents(ctx context.Context, ids []string) error {
	_, err := s.collection(outboxEventsCollection).UpdateMany(ctx,
		bson.D{{Key: "_id", Value: bson.D{{Key: "$in", Value: ids}}}, {Key: "state", Value: biz.OutboxQueued}},
		bson.D{{Key: "$set", Value: bson.D{{Key: "state", Value: biz.OutboxPending}, {Key: "queuedAt", Value: nil}}}})
	return err
}

// ClaimOutboxEvent claims a due event for one attempt. The single
// conditional update decides the race between duplicate tasks.
func (s *Store) ClaimOutboxEvent(ctx context.Context, id string, c biz.OutboxClaim) (biz.OutboxRecord, bool, error) {
	filter := bson.D{{Key: "_id", Value: id}, {Key: "availableAt", Value: bson.D{{Key: "$lte", Value: c.Now}}},
		{Key: "$or", Value: bson.A{
			bson.D{{Key: "state", Value: bson.D{{Key: "$in", Value: bson.A{biz.OutboxPending, biz.OutboxQueued}}}}},
			bson.D{{Key: "state", Value: biz.OutboxProcessing}, {Key: "claimedUntil", Value: bson.D{{Key: "$lt", Value: c.Now}}}},
		}}}
	update := bson.D{
		{Key: "$set", Value: bson.D{
			{Key: "state", Value: biz.OutboxProcessing}, {Key: "claimToken", Value: c.Token},
			{Key: "claimedUntil", Value: c.Until}, {Key: "updatedAt", Value: c.Now},
		}},
		{Key: "$inc", Value: bson.D{{Key: "attempts", Value: 1}}},
	}
	var row outboxEvent
	err := s.collection(outboxEventsCollection).FindOneAndUpdate(ctx, filter, update, returnAfter).Decode(&row)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return biz.OutboxRecord{}, false, nil
	}
	if err != nil {
		return biz.OutboxRecord{}, false, err
	}
	r := biz.OutboxRecord{ID: row.ID, Kind: row.Kind, Ciphertext: row.Payload, Attempts: row.Attempts, CreatedAt: row.CreatedAt}
	if row.ExpiresAt != nil {
		r.ExpiresAt = *row.ExpiresAt
	}
	return r, true, nil
}

func (s *Store) FinishOutboxEvent(ctx context.Context, id, token string, f biz.OutboxFinish) (bool, error) {
	changes := bson.D{
		{Key: "state", Value: f.State}, {Key: "claimToken", Value: nil}, {Key: "claimedUntil", Value: nil},
		{Key: "queuedAt", Value: nil}, {Key: "updatedAt", Value: f.At}, {Key: "lastError", Value: nil},
	}
	if f.Error != "" {
		changes[len(changes)-1].Value = f.Error
	}
	if f.State == biz.OutboxPending {
		changes = append(changes, bson.E{Key: "availableAt", Value: f.RetryAt})
	} else {
		changes = append(changes, bson.E{Key: "payload", Value: nil})
	}
	result, err := s.collection(outboxEventsCollection).UpdateOne(ctx,
		bson.D{{Key: "_id", Value: id}, {Key: "claimToken", Value: token}, {Key: "state", Value: biz.OutboxProcessing}},
		bson.D{{Key: "$set", Value: changes}})
	if err != nil {
		return false, err
	}
	return result.MatchedCount == 1, nil
}

func (s *Store) PurgeOutboxEvents(ctx context.Context, cutoff time.Time) error {
	_, err := s.collection(outboxEventsCollection).DeleteMany(ctx, bson.D{
		{Key: "state", Value: bson.D{{Key: "$nin", Value: unfinished}}},
		{Key: "updatedAt", Value: bson.D{{Key: "$lt", Value: cutoff}}},
	})
	return err
}
