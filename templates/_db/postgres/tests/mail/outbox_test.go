package mail_test

import (
	"bytes"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/moby/moby/client"
	tc "github.com/testcontainers/testcontainers-go"

	"example.com/starter/internal/biz"
	"example.com/starter/internal/data"
)

// TestOutbox drives committed delivery requests through the API, worker and
// combined processes against real PostgreSQL, Redis and Mailpit.
func TestOutbox(t *testing.T) {
	ctx := t.Context()
	s := setup(t)
	pool, store, outbox, binary, redis, redisAddr := s.db, s.store, s.outbox, s.binary, s.redis, s.redisAddr

	t.Run("rollback discards the delivery request", func(t *testing.T) {
		var id string
		failed := errors.New("business write failed")
		err := store.WithOutboxTransaction(ctx, func(w biz.OutboxWriter) error {
			var err error
			if id, err = outbox.Record(ctx, w, biz.OutboxMessage{Kind: "test", Payload: []byte("secret link")}); err != nil {
				return err
			}
			return failed
		})
		if !errors.Is(err, failed) || id == "" {
			t.Fatalf("WithOutboxTransaction() = %v, want %v after recording", err, failed)
		}
		if state := s.state(t, id); state != "" {
			t.Fatalf("rolled back event persisted with state %q", state)
		}
	})

	t.Run("payload is encrypted at rest", func(t *testing.T) {
		id := s.record(t, "plain-text-reset-link")
		var payload []byte
		if err := pool.QueryRowContext(ctx, "SELECT payload FROM outbox_events WHERE id=$1", id).Scan(&payload); err != nil {
			t.Fatal(err)
		}
		if len(payload) == 0 || bytes.Contains(payload, []byte("plain-text-reset-link")) {
			t.Fatalf("payload stored as %q, want ciphertext", payload)
		}
	})

	t.Run("concurrent claims are exclusive", func(t *testing.T) {
		id := s.record(t, "claim")
		var wg sync.WaitGroup
		var mu sync.Mutex
		claimed := 0
		for range 8 {
			wg.Go(func() {
				now := time.Now()
				_, ok, err := store.ClaimOutboxEvent(ctx, id, biz.OutboxClaim{Token: uuid.NewString(), Now: now, Until: now.Add(time.Minute)})
				if err != nil {
					t.Error(err)
				}
				if ok {
					mu.Lock()
					claimed++
					mu.Unlock()
				}
			})
		}
		wg.Wait()
		if claimed != 1 {
			t.Fatalf("claims won = %d, want 1", claimed)
		}
	})

	api := start(t, binary, "api")
	pending := s.record(t, "api only")
	api.waitHealthy(t)
	time.Sleep(2500 * time.Millisecond)
	if state := s.state(t, pending); state != "pending" {
		t.Fatalf("api-only process changed event state to %q", state)
	}

	worker := start(t, binary, "worker")
	t.Run("worker delivers events committed before it started", func(t *testing.T) {
		s.waitDelivered(t, pending)
		s.waitMail(t, pending, 1)
	})

	t.Run("queue outage after commit", func(t *testing.T) {
		docker, err := tc.NewDockerClientWithOpts(ctx)
		if err != nil {
			t.Fatal(err)
		}
		defer docker.Close()
		if _, err := docker.ContainerPause(ctx, redis.GetContainerID(), client.ContainerPauseOptions{}); err != nil {
			t.Fatal(err)
		}
		id := s.record(t, "during outage")
		time.Sleep(3 * time.Second)
		state := s.state(t, id)
		if _, err := docker.ContainerUnpause(ctx, redis.GetContainerID(), client.ContainerUnpauseOptions{}); err != nil {
			t.Fatal(err)
		}
		if state == "delivered" {
			t.Fatal("event delivered while the queue was unavailable")
		}
		s.waitDelivered(t, id)
		s.waitMail(t, id, 1)
	})

	t.Run("duplicate claims deliver once", func(t *testing.T) {
		queue := data.NewQueue(redisAddr)
		defer queue.Close()
		id := s.record(t, "duplicate")
		var wg sync.WaitGroup
		for range 8 {
			wg.Go(func() {
				if err := queue.Enqueue(ctx, id); err != nil {
					t.Error(err)
				}
			})
		}
		wg.Wait()
		s.waitDelivered(t, id)
		delivered := s.updatedAt(t, id)
		for range 3 {
			if err := queue.Enqueue(ctx, id); err != nil {
				t.Fatal(err)
			}
		}
		time.Sleep(2 * time.Second)
		s.waitMail(t, id, 1)
		if !s.updatedAt(t, id).Equal(delivered) {
			t.Fatal("replayed task changed a completed event")
		}
	})

	t.Run("worker restart resumes dispatch", func(t *testing.T) {
		worker.kill(t)
		id := s.record(t, "after crash")
		time.Sleep(1500 * time.Millisecond)
		if state := s.state(t, id); state != "pending" {
			t.Fatalf("state without worker = %q, want pending", state)
		}
		restarted := start(t, binary, "worker")
		s.waitDelivered(t, id)
		s.waitMail(t, id, 1)
		restarted.shutdown(t)
	})

	api.shutdown(t)
	t.Run("combined process serves and delivers", func(t *testing.T) {
		combined := start(t, binary, "")
		combined.waitHealthy(t)
		id := s.record(t, "combined")
		s.waitDelivered(t, id)
		s.waitMail(t, id, 1)
		combined.shutdown(t)
		if strings.Contains(combined.logs(), "combined") || strings.Contains(combined.logs(), outboxKey) {
			t.Fatal("worker logged sensitive content")
		}
	})
}
