package biz

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"github.com/google/uuid"
)

const (
	// MaxDeliveryAttempts bounds how often a worker tries one event.
	MaxDeliveryAttempts = 5
	// FirstRetryDelay doubles after every failed attempt.
	FirstRetryDelay = 10 * time.Second
	// DeliveryTimeout bounds one attempt. It stays well below ClaimLease so an
	// attempt never outlives its claim.
	DeliveryTimeout = time.Minute
	// ClaimLease is how long a claimed or queued event waits before the
	// dispatcher assumes its worker or queue entry was lost and hands it off again.
	ClaimLease = 5 * time.Minute
	// OutboxRetention keeps finished events, including sanitized failure
	// metadata, before the dispatcher deletes them.
	OutboxRetention = 7 * 24 * time.Hour

	dispatchBatch = 100
	purgeInterval = time.Hour
)

var (
	// ErrUndeliverable tells the worker that retrying cannot succeed, for
	// example an unknown kind or a rejected recipient. The event fails at once.
	ErrUndeliverable = errors.New("outbox event undeliverable")
	// ErrStale tells the worker the content was superseded, for example by a
	// newer verification link. The event expires without delivery.
	ErrStale = errors.New("outbox event stale")
)

// OutboxClaim identifies one worker's exclusive hold on an event until Until.
type OutboxClaim struct {
	Token      string
	Now, Until time.Time
}

// OutboxFinish records the outcome of a claimed attempt. Every state but
// OutboxPending erases the payload. A pending outcome retries at RetryAt.
type OutboxFinish struct {
	State   OutboxState
	RetryAt time.Time
	// Error is a sanitized failure code, never provider text or content.
	Error string
	At    time.Time
}

// OutboxStore persists outbox delivery state. Implementations must make
// TakeDueOutboxEvents and ClaimOutboxEvent safe across processes.
type OutboxStore interface {
	// TakeDueOutboxEvents marks up to limit events queued and returns their IDs:
	// pending events due by now, and queued or claimed events idle since stale.
	TakeDueOutboxEvents(ctx context.Context, now, stale time.Time, limit int) ([]string, error)
	// ReleaseOutboxEvents returns queued events to pending after a failed handoff.
	ReleaseOutboxEvents(ctx context.Context, ids []string) error
	// ClaimOutboxEvent claims a due, unfinished event and counts the attempt.
	// It reports false when the event is finished, claimed elsewhere or missing.
	ClaimOutboxEvent(ctx context.Context, id string, claim OutboxClaim) (OutboxRecord, bool, error)
	// FinishOutboxEvent applies f if token still holds the claim and reports whether it did.
	FinishOutboxEvent(ctx context.Context, id, token string, f OutboxFinish) (bool, error)
	// PurgeOutboxEvents deletes finished events last changed before cutoff.
	PurgeOutboxEvents(ctx context.Context, cutoff time.Time) error
}

// Queue hands an event ID to background workers. Only the ID travels.
type Queue interface {
	Enqueue(ctx context.Context, id string) error
}

// OutboxEvent is a claimed event with its decrypted payload. The worker
// clears Payload after Send returns.
type OutboxEvent struct {
	ID        string
	Kind      string
	Payload   []byte
	Attempt   int
	CreatedAt time.Time
}

// Sender delivers one event. An error schedules another attempt unless it
// wraps ErrUndeliverable or ErrStale. Error text is logged, so it must not
// include payload content.
type Sender interface {
	Send(context.Context, OutboxEvent) error
}

// OutboxDispatcher hands due events to the queue and recovers events whose
// handoff or worker was lost.
type OutboxDispatcher struct {
	Store    OutboxStore
	Queue    Queue
	Interval time.Duration
	Logger   *slog.Logger
}

// Run dispatches every Interval until ctx is done, then returns nil.
func (d *OutboxDispatcher) Run(ctx context.Context) error {
	ticker := time.NewTicker(d.Interval)
	defer ticker.Stop()
	var purged time.Time
	for {
		now := time.Now().UTC()
		if err := d.dispatch(ctx, now); err != nil && ctx.Err() == nil {
			d.Logger.Warn("outbox dispatch failed", "error", err)
		}
		if now.Sub(purged) >= purgeInterval {
			if err := d.Store.PurgeOutboxEvents(ctx, now.Add(-OutboxRetention)); err != nil && ctx.Err() == nil {
				d.Logger.Warn("outbox purge failed", "error", err)
			} else {
				purged = now
			}
		}
		select {
		case <-ctx.Done():
			return nil
		case <-ticker.C:
		}
	}
}

func (d *OutboxDispatcher) dispatch(ctx context.Context, now time.Time) error {
	ids, err := d.Store.TakeDueOutboxEvents(ctx, now, now.Add(-ClaimLease), dispatchBatch)
	if err != nil {
		return err
	}
	for i, id := range ids {
		if err := d.Queue.Enqueue(ctx, id); err != nil {
			// Keep the remaining events for the next tick. Detach so shutdown
			// cannot strand them as queued until the lease runs out.
			release, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
			defer cancel()
			if rerr := d.Store.ReleaseOutboxEvents(release, ids[i:]); rerr != nil {
				return errors.Join(err, rerr)
			}
			return err
		}
	}
	return nil
}

// JobRecorder measures finished background jobs.
type JobRecorder interface {
	// RecordJob records one run of job that ended with outcome after elapsed.
	RecordJob(ctx context.Context, job, outcome string, elapsed time.Duration)
}

// DeliveryJob names outbox deliveries for a JobRecorder. Their outcomes are
// the OutboxState the attempt recorded, or skipped (already finished or
// claimed elsewhere), lost (claim expired first) and error (claim unreadable
// or unrecorded).
const DeliveryJob = "outbox_delivery"

// OutboxWorker delivers queued events at least once, guarding against
// concurrent claims and replays of finished events.
type OutboxWorker struct {
	Store  OutboxStore
	Outbox *Outbox
	Sender Sender
	Logger *slog.Logger
	Jobs   JobRecorder // Optional.
}

// Deliver claims the event, sends it and records the outcome. It returns an
// error only when the claim could not be read or recorded; the dispatcher
// recovers such events after ClaimLease.
func (w *OutboxWorker) Deliver(ctx context.Context, id string) error {
	started := time.Now()
	outcome := "error"
	if w.Jobs != nil {
		defer func() { w.Jobs.RecordJob(ctx, DeliveryJob, outcome, time.Since(started)) }()
	}
	now := started.UTC()
	claim := OutboxClaim{Token: uuid.NewString(), Now: now, Until: now.Add(ClaimLease)}
	r, ok, err := w.Store.ClaimOutboxEvent(ctx, id, claim)
	if err != nil {
		return err
	}
	if !ok {
		outcome = "skipped"
		w.Logger.DebugContext(ctx, "outbox event skipped", "event_id", id)
		return nil
	}
	finish := w.attempt(ctx, r, now)
	// Record the outcome even when shutdown cancelled the attempt.
	record, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	finish.At = time.Now().UTC()
	held, err := w.Store.FinishOutboxEvent(record, id, claim.Token, finish)
	if err != nil {
		return err
	}
	attrs := []any{"event_id", id, "kind", r.Kind, "attempt", r.Attempts}
	outcome = string(finish.State)
	switch {
	case !held:
		outcome = "lost"
		w.Logger.WarnContext(ctx, "outbox claim lost before completion", attrs...)
	case finish.State == OutboxDelivered:
		w.Logger.InfoContext(ctx, "outbox event delivered", attrs...)
	case finish.State == OutboxPending:
		w.Logger.WarnContext(ctx, "outbox delivery will retry", append(attrs, "reason", finish.Error, "retry_at", finish.RetryAt)...)
	default:
		w.Logger.WarnContext(ctx, "outbox event "+string(finish.State), append(attrs, "reason", finish.Error)...)
	}
	return nil
}

func (w *OutboxWorker) attempt(ctx context.Context, r OutboxRecord, now time.Time) OutboxFinish {
	if !r.ExpiresAt.IsZero() && !now.Before(r.ExpiresAt) {
		return OutboxFinish{State: OutboxExpired, Error: "expired"}
	}
	payload, err := w.Outbox.open(r.ID, r.Ciphertext)
	if err != nil {
		return OutboxFinish{State: OutboxFailed, Error: "decrypt_failed"}
	}
	defer clear(payload)
	ctx, cancel := context.WithTimeout(ctx, DeliveryTimeout)
	defer cancel()
	err = w.Sender.Send(ctx, OutboxEvent{ID: r.ID, Kind: r.Kind, Payload: payload, Attempt: r.Attempts, CreatedAt: r.CreatedAt})
	switch {
	case err == nil:
		return OutboxFinish{State: OutboxDelivered}
	case errors.Is(err, ErrStale):
		return OutboxFinish{State: OutboxExpired, Error: "superseded"}
	case errors.Is(err, ErrUndeliverable):
		w.Logger.Warn("outbox send rejected", "event_id", r.ID, "error", err)
		return OutboxFinish{State: OutboxFailed, Error: "undeliverable"}
	case r.Attempts >= MaxDeliveryAttempts:
		w.Logger.Warn("outbox send failed", "event_id", r.ID, "error", err)
		return OutboxFinish{State: OutboxFailed, Error: "attempts_exhausted"}
	default:
		w.Logger.Warn("outbox send failed", "event_id", r.ID, "error", err)
		// Count the backoff from the end of the attempt, so a slow server
		// does not shorten the pause before the next one.
		delay := FirstRetryDelay << (r.Attempts - 1)
		return OutboxFinish{State: OutboxPending, Error: "send_failed", RetryAt: time.Now().UTC().Add(delay)}
	}
}
