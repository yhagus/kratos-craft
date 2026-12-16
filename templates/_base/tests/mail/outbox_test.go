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
	"github.com/testcontainers/testcontainers-go/wait"

	"example.com/starter/internal/biz"
	"example.com/starter/internal/data"
)

// TestOutbox drives mail that registrations queue through the API, worker
// and combined processes against a real database, Redis and Mailpit.
func TestOutbox(t *testing.T) {
	ctx := t.Context()
	s := setup(t)
	allowAccounts(t)
	store, outbox, binary, redis, redisAddr := s.store, s.outbox, s.binary, s.redis, s.redisAddr
	api := start(t, binary, "api")
	api.waitHealthy(t)

	// No request fails after queuing its mail, so the store's transaction is
	// driven directly to prove that a failed business write takes its mail
	// with it.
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
		if state := s.eventState(t, id); state != "" {
			t.Fatalf("rolled back event persisted with state %q", state)
		}
	})

	t.Run("payload is encrypted at rest", func(t *testing.T) {
		id := s.register(t, api, newAddress(), "plain-text-name")
		e, _ := s.state.OutboxEvent(t, id)
		payload := e.Payload
		if len(payload) == 0 || bytes.Contains(payload, []byte("plain-text-name")) {
			t.Fatalf("payload stored as %q, want ciphertext", payload)
		}
	})

	// Racing claims on one event need workers that pick it at the same
	// instant, which no process schedule produces reliably, so the claims go
	// to the store directly.
	t.Run("concurrent claims are exclusive", func(t *testing.T) {
		id := s.register(t, api, newAddress(), "Ada")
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

	pending := s.register(t, api, newAddress(), "Ada")
	time.Sleep(2500 * time.Millisecond)
	if state := s.eventState(t, pending); state != "pending" {
		t.Fatalf("api-only process changed event state to %q", state)
	}

	worker := start(t, binary, "worker")
	t.Run("worker delivers events committed before it started", func(t *testing.T) {
		s.waitDelivered(t, pending)
		s.waitMail(t, pending, 1)
	})

	t.Run("queue outage after commit", func(t *testing.T) {
		// The API throttles registrations in Redis, so an API process with a
		// Redis of its own keeps accepting them while the worker's queue is
		// down.
		throttle, err := tc.Run(ctx, "redis:7-alpine", tc.WithExposedPorts("6379/tcp"), tc.WithWaitStrategy(wait.ForLog("Ready to accept connections")))
		if err != nil {
			t.Fatal(err)
		}
		tc.CleanupContainer(t, throttle)
		throttleAddr, err := throttle.Endpoint(ctx, "")
		if err != nil {
			t.Fatal(err)
		}
		writer := start(t, binary, "api", "REDIS_ADDR="+throttleAddr)
		writer.waitHealthy(t)
		docker, err := tc.NewDockerClientWithOpts(ctx)
		if err != nil {
			t.Fatal(err)
		}
		defer docker.Close()
		if _, err := docker.ContainerPause(ctx, redis.GetContainerID(), client.ContainerPauseOptions{}); err != nil {
			t.Fatal(err)
		}
		id := s.register(t, writer, newAddress(), "Ada")
		time.Sleep(3 * time.Second)
		state := s.eventState(t, id)
		if _, err := docker.ContainerUnpause(ctx, redis.GetContainerID(), client.ContainerUnpauseOptions{}); err != nil {
			t.Fatal(err)
		}
		if state == "delivered" {
			t.Fatal("event delivered while the queue was unavailable")
		}
		s.waitDelivered(t, id)
		s.waitMail(t, id, 1)
	})

	// A queue may hand a task out more than once; replaying the event's
	// task directly stands in for that redelivery.
	t.Run("duplicate claims deliver once", func(t *testing.T) {
		queue := data.NewQueue(redisAddr)
		defer queue.Close()
		id := s.register(t, api, newAddress(), "Ada")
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
		id := s.register(t, api, newAddress(), "Ada")
		time.Sleep(1500 * time.Millisecond)
		if state := s.eventState(t, id); state != "pending" {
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
		addr := newAddress()
		id := s.register(t, combined, addr, "combined-name")
		s.waitDelivered(t, id)
		s.waitMail(t, id, 1)
		combined.shutdown(t)
		if strings.Contains(combined.logs(), "combined-name") || strings.Contains(combined.logs(), addr) || strings.Contains(combined.logs(), outboxKey) {
			t.Fatal("worker logged sensitive content")
		}
	})
}
