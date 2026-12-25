package mail_test

import (
	"bytes"
	"net/http"
	"testing"
	"time"

	tc "github.com/testcontainers/testcontainers-go"
	"github.com/testcontainers/testcontainers-go/wait"
)

// testOutbox follows mail that registrations record from the database change
// that commits it, through the API, worker and combined processes, to
// Mailpit. Delivery is at-least-once: these scenarios cover repeated handoffs
// and a crash before sending, where one event must still mean one mail.
func testOutbox(t *testing.T, s *suite) {
	ctx := t.Context()
	api := start(t, s.binary, "api")
	api.waitHealthy(t)

	t.Run("payload is encrypted at rest", func(t *testing.T) {
		addr := newAddress()
		id := s.register(t, api, addr, "plain-text-name")
		e, _ := s.state.OutboxEvent(t, id)
		if len(e.Payload) == 0 || bytes.Contains(e.Payload, []byte("plain-text-name")) || bytes.Contains(e.Payload, []byte(addr)) {
			t.Fatalf("payload stored as %q, want ciphertext", e.Payload)
		}
	})

	// The account and its mail commit together or not at all, whichever of
	// the two writes fails. The retried address proves it: a leftover account
	// would refuse it and a leftover event would mail it twice.
	var retried []string
	for _, tt := range []struct {
		name  string
		fault func(*testing.T) (lift func())
	}{
		{"registration that fails after recording its mail leaves neither", s.state.BreakProfiles},
		{"registration that cannot record its mail leaves neither", s.state.RefuseMail},
	} {
		t.Run(tt.name, func(t *testing.T) {
			addr := newAddress()
			before := s.register(t, api, newAddress(), "Ada")
			lift := tt.fault(t)
			status := attempt(ctx, api.auth()+"/register", `{"email":"`+addr+`","password":"`+accountPassword+`","name":"Ada"}`)
			lift()
			if status != http.StatusInternalServerError {
				t.Fatalf("register = %d, want 500", status)
			}
			if after := s.state.LatestOutboxEvent(t); after != before {
				t.Errorf("failed registration left outbox event %s", after)
			}
			s.register(t, api, addr, "Ada")
			retried = append(retried, addr)
		})
	}

	t.Run("events wait for a worker process", func(t *testing.T) {
		pending := s.register(t, api, newAddress(), "Ada")
		time.Sleep(2500 * time.Millisecond)
		if state := s.eventState(t, pending); state != "pending" {
			t.Fatalf("api-only process changed event state to %q", state)
		}
		worker := start(t, s.binary, "worker")
		s.waitDelivered(t, pending)
		s.waitMail(t, pending, 1)
		for _, addr := range retried {
			s.waitMailTo(t, addr, 1)
		}
		worker.shutdown(t)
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
		writer := start(t, s.binary, "api", "REDIS_ADDR="+throttleAddr)
		writer.waitHealthy(t)
		worker := start(t, s.binary, "worker")
		s.waitDelivered(t, s.register(t, api, newAddress(), "Ada")) // The worker is up.
		resume := pause(t, s.redis)
		id := s.register(t, writer, newAddress(), "Ada")
		time.Sleep(3 * time.Second)
		state := s.eventState(t, id)
		resume()
		if state == "delivered" {
			t.Fatal("event delivered while the queue was unavailable")
		}
		s.waitDelivered(t, id)
		s.waitMail(t, id, 1)
		worker.shutdown(t)
	})

	t.Run("repeated handoffs of a finished event deliver once", func(t *testing.T) {
		s.deliverRepeatedHandoffs(t, api, 0)
	})
	t.Run("repeated handoffs to racing workers deliver once", func(t *testing.T) {
		s.deliverRepeatedHandoffs(t, api, 2)
	})

	t.Run("event of a crashed worker is delivered once its claim ends", func(t *testing.T) {
		resume := pause(t, s.mailpit.container)
		crashed := start(t, s.binary, "worker")
		id := s.register(t, api, newAddress(), "Ada")
		s.waitState(t, id, "processing")
		crashed.kill(t)
		resume()

		// The later event passes through a whole dispatch round, which must
		// leave the claimed one alone.
		later := s.register(t, api, newAddress(), "Ada")
		successor := start(t, s.binary, "worker")
		s.waitDelivered(t, later)
		if r := s.row(t, id); r.State != "processing" || r.Attempts != 1 {
			t.Fatalf("event under a live claim = %+v, want it untouched after one attempt", r)
		}

		s.state.ExpireClaim(t, id)
		s.waitDelivered(t, id)
		successor.shutdown(t)
		s.waitMail(t, id, 1)
		if r := s.row(t, id); r.Attempts != 2 {
			t.Errorf("recovered event took %d attempts, want 2", r.Attempts)
		}
	})

	api.shutdown(t)
	t.Run("combined process serves and delivers", func(t *testing.T) {
		combined := start(t, s.binary, "")
		combined.waitHealthy(t)
		addr := newAddress()
		id := s.register(t, combined, addr, "combined-name")
		s.waitDelivered(t, id)
		s.waitMail(t, id, 1)
		combined.shutdown(t)
		requireRedacted(t, combined.logs(), "combined-name", addr, outboxKey)
	})
}

// deliverRepeatedHandoffs queues one event three times, as a dispatcher does
// that believes the queue lost it, and requires a single attempt and mail.
// Without racers one worker takes the tasks in turn, the later ones after
// the event finished. Racers are extra workers that take the tasks while the
// first claim is still sending.
func (s *suite) deliverRepeatedHandoffs(t *testing.T, api *process, racers int) {
	t.Helper()
	// Mailpit is frozen, so its first mail keeps the only slot of this worker
	// busy while its dispatcher goes on filling the queue.
	resume := pause(t, s.mailpit.container)
	workers := []*process{start(t, s.binary, "worker", "WORKER_CONCURRENCY=1")}
	blocker := s.register(t, api, newAddress(), "Ada")
	s.waitState(t, blocker, "processing")
	id := s.register(t, api, newAddress(), "Ada")
	s.waitState(t, id, "queued")
	for range 2 {
		handedOff := s.updatedAt(t, id)
		s.state.LoseHandoff(t, id)
		s.waitRow(t, id, func(row) bool { return s.updatedAt(t, id).After(handedOff) })
	}
	// The queue is first in, first out: a worker that reaches the last event
	// has taken every task of the repeated one.
	last := s.register(t, api, newAddress(), "Ada")
	s.waitState(t, last, "queued")
	for range racers {
		workers = append(workers, start(t, s.binary, "worker"))
	}
	if racers > 0 {
		s.waitState(t, last, "processing")
	}
	resume()
	s.waitDelivered(t, blocker)
	s.waitDelivered(t, last)
	for _, w := range workers {
		w.shutdown(t) // Lets running deliveries finish.
	}
	s.waitDelivered(t, id)
	s.waitMail(t, id, 1)
	if r := s.row(t, id); r.Attempts != 1 {
		t.Errorf("event handed off three times took %d attempts, want 1", r.Attempts)
	}
}
