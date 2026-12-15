package mail_test

import (
	"bytes"
	"database/sql"
	"encoding/hex"
	"errors"
	"net"
	"net/http"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/moby/moby/client"
	tc "github.com/testcontainers/testcontainers-go"
	"github.com/testcontainers/testcontainers-go/modules/postgres"
	"github.com/testcontainers/testcontainers-go/wait"

	"example.com/starter/internal/biz"
	"example.com/starter/internal/conf"
	"example.com/starter/internal/data"
)

const outboxKey = "6c0f3e1a9b2d4c58e7f0a1b2c3d4e5f60718293a4b5c6d7e8f90a1b2c3d4e5f6"

// TestOutbox drives committed delivery requests through the API, worker and
// combined processes against real PostgreSQL and Redis.
func TestOutbox(t *testing.T) {
	ctx := t.Context()
	pg, err := postgres.Run(ctx, "postgres:16-alpine",
		postgres.WithUsername("starter"),
		postgres.WithDatabase("starter"),
		postgres.WithPassword("test-pg-secret"),
		postgres.BasicWaitStrategies(),
	)
	if err != nil {
		t.Fatal(err)
	}
	tc.CleanupContainer(t, pg)
	pgAddr, err := pg.Endpoint(ctx, "")
	if err != nil {
		t.Fatal(err)
	}
	redis, err := tc.Run(ctx, "redis:7-alpine", tc.WithExposedPorts("6379/tcp"), tc.WithWaitStrategy(wait.ForLog("Ready to accept connections")))
	if err != nil {
		t.Fatal(err)
	}
	tc.CleanupContainer(t, redis)
	redisAddr, err := redis.Endpoint(ctx, "")
	if err != nil {
		t.Fatal(err)
	}
	for key, value := range map[string]string{
		"APP_ENV": "test", "DB_ADDR": pgAddr, "DB_PASSWORD": "test-pg-secret", "DB_NAME": "starter",
		"DB_USER": "starter", "DB_SSLMODE": "disable", "REDIS_ADDR": redisAddr,
		"JWT_SECRET": "test-only-generated-project-outbox-suite", "OUTBOX_ENCRYPTION_KEY": outboxKey,
		"OUTBOX_DISPATCH_INTERVAL": "1s",
	} {
		t.Setenv(key, value)
	}
	t.Chdir("../..")
	if out, err := exec.CommandContext(ctx, "make", "db-migrate").CombinedOutput(); err != nil {
		t.Fatalf("migrate: %v %s", err, out)
	}
	binary := filepath.Join(t.TempDir(), "server.exe")
	if out, err := exec.CommandContext(ctx, "go", "build", "-o", binary, "./cmd/server").CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}

	cfg, err := conf.Load()
	if err != nil {
		t.Fatal(err)
	}
	pool, err := data.Open(cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { pool.Close() })
	store, err := data.NewStore(pool)
	if err != nil {
		t.Fatal(err)
	}
	key, _ := hex.DecodeString(outboxKey)
	outbox, err := biz.NewOutbox(key)
	if err != nil {
		t.Fatal(err)
	}
	ev := events{db: pool, store: store, outbox: outbox}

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
		if state := ev.state(t, id); state != "" {
			t.Fatalf("rolled back event persisted with state %q", state)
		}
	})

	t.Run("payload is encrypted at rest", func(t *testing.T) {
		id := ev.record(t, "plain-text-reset-link")
		var payload []byte
		if err := pool.QueryRowContext(ctx, "SELECT payload FROM outbox_events WHERE id=$1", id).Scan(&payload); err != nil {
			t.Fatal(err)
		}
		if len(payload) == 0 || bytes.Contains(payload, []byte("plain-text-reset-link")) {
			t.Fatalf("payload stored as %q, want ciphertext", payload)
		}
	})

	t.Run("concurrent claims are exclusive", func(t *testing.T) {
		id := ev.record(t, "claim")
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
	pending := ev.record(t, "api only")
	api.waitHealthy(t)
	time.Sleep(2500 * time.Millisecond)
	if state := ev.state(t, pending); state != "pending" {
		t.Fatalf("api-only process changed event state to %q", state)
	}

	worker := start(t, binary, "worker")
	t.Run("worker delivers events committed before it started", func(t *testing.T) {
		ev.waitDelivered(t, pending)
		worker.waitDeliveries(t, pending, 1)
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
		id := ev.record(t, "during outage")
		time.Sleep(3 * time.Second)
		state := ev.state(t, id)
		if _, err := docker.ContainerUnpause(ctx, redis.GetContainerID(), client.ContainerUnpauseOptions{}); err != nil {
			t.Fatal(err)
		}
		if state == "delivered" {
			t.Fatal("event delivered while the queue was unavailable")
		}
		ev.waitDelivered(t, id)
		worker.waitDeliveries(t, id, 1)
	})

	t.Run("duplicate claims deliver once", func(t *testing.T) {
		queue := data.NewQueue(redisAddr)
		defer queue.Close()
		id := ev.record(t, "duplicate")
		var wg sync.WaitGroup
		for range 8 {
			wg.Go(func() {
				if err := queue.Enqueue(ctx, id); err != nil {
					t.Error(err)
				}
			})
		}
		wg.Wait()
		ev.waitDelivered(t, id)
		delivered := ev.updatedAt(t, id)
		for range 3 {
			if err := queue.Enqueue(ctx, id); err != nil {
				t.Fatal(err)
			}
		}
		time.Sleep(2 * time.Second)
		worker.waitDeliveries(t, id, 1)
		if !ev.updatedAt(t, id).Equal(delivered) {
			t.Fatal("replayed task changed a completed event")
		}
	})

	t.Run("worker restart resumes dispatch", func(t *testing.T) {
		worker.kill(t)
		id := ev.record(t, "after crash")
		time.Sleep(1500 * time.Millisecond)
		if state := ev.state(t, id); state != "pending" {
			t.Fatalf("state without worker = %q, want pending", state)
		}
		restarted := start(t, binary, "worker")
		ev.waitDelivered(t, id)
		restarted.waitDeliveries(t, id, 1)
		restarted.shutdown(t)
	})

	api.shutdown(t)
	t.Run("combined process serves and delivers", func(t *testing.T) {
		combined := start(t, binary, "")
		combined.waitHealthy(t)
		id := ev.record(t, "combined")
		ev.waitDelivered(t, id)
		combined.waitDeliveries(t, id, 1)
		combined.shutdown(t)
		if strings.Contains(combined.logs(), "combined") || strings.Contains(combined.logs(), outboxKey) {
			t.Fatal("worker logged sensitive content")
		}
	})
}

type events struct {
	db     *sql.DB
	store  *data.Store
	outbox *biz.Outbox
}

func (e events) record(t *testing.T, payload string) string {
	t.Helper()
	var id string
	err := e.store.WithOutboxTransaction(t.Context(), func(w biz.OutboxWriter) error {
		var err error
		id, err = e.outbox.Record(t.Context(), w, biz.OutboxMessage{Kind: "test", Payload: []byte(payload), ExpiresAt: time.Now().Add(time.Hour)})
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func (e events) state(t *testing.T, id string) string {
	t.Helper()
	var state string
	err := e.db.QueryRowContext(t.Context(), "SELECT state FROM outbox_events WHERE id=$1", id).Scan(&state)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		t.Fatal(err)
	}
	return state
}

func (e events) updatedAt(t *testing.T, id string) time.Time {
	t.Helper()
	var at time.Time
	if err := e.db.QueryRowContext(t.Context(), "SELECT updated_at FROM outbox_events WHERE id=$1", id).Scan(&at); err != nil {
		t.Fatal(err)
	}
	return at
}

// waitDelivered waits until the event is delivered with its sensitive content erased.
func (e events) waitDelivered(t *testing.T, id string) {
	t.Helper()
	deadline := time.Now().Add(20 * time.Second)
	for {
		var state string
		var erased bool
		err := e.db.QueryRowContext(t.Context(), "SELECT state, payload IS NULL FROM outbox_events WHERE id=$1", id).Scan(&state, &erased)
		if err != nil {
			t.Fatal(err)
		}
		if state == "delivered" {
			if !erased {
				t.Fatal("delivered event kept its payload")
			}
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("event %s state = %q, want delivered", id, state)
		}
		time.Sleep(200 * time.Millisecond)
	}
}

type process struct {
	cmd    *exec.Cmd
	out    *syncBuffer
	addr   string
	exited chan error
}

func start(t *testing.T, binary, mode string) *process {
	t.Helper()
	var args []string
	if mode != "" {
		args = append(args, mode)
	}
	p := &process{out: &syncBuffer{}, exited: make(chan error, 1)}
	p.cmd = exec.Command(binary, args...)
	p.addr = freeAddr(t)
	p.cmd.Env = append(p.cmd.Environ(), "HTTP_ADDR="+p.addr, "GRPC_ADDR="+freeAddr(t))
	p.cmd.Stdout, p.cmd.Stderr = p.out, p.out
	if err := p.cmd.Start(); err != nil {
		t.Fatal(err)
	}
	go func() { p.exited <- p.cmd.Wait() }()
	t.Cleanup(func() {
		if p.cmd.ProcessState == nil {
			p.cmd.Process.Kill()
			<-p.exited
		}
	})
	return p
}

func (p *process) logs() string { return p.out.String() }

func (p *process) waitHealthy(t *testing.T) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for {
		res, err := http.Get("http://" + p.addr + "/health")
		if err == nil {
			res.Body.Close()
			if res.StatusCode == http.StatusOK {
				return
			}
		}
		if time.Now().After(deadline) {
			t.Fatalf("server never became healthy: %v\n%s", err, p.logs())
		}
		time.Sleep(100 * time.Millisecond)
	}
}

// waitDeliveries waits until the process has handed the event to its sender
// want times, and fails on more.
func (p *process) waitDeliveries(t *testing.T, id string, want int) {
	t.Helper()
	line := "event_id=" + id
	deadline := time.Now().Add(10 * time.Second)
	for {
		got := 0
		for _, l := range strings.Split(p.logs(), "\n") {
			if strings.Contains(l, `msg="outbox event accepted without a mail transport"`) && strings.Contains(l, line) {
				got++
			}
		}
		if got > want {
			t.Fatalf("deliveries of %s = %d, want %d\n%s", id, got, want, p.logs())
		}
		if got == want {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("deliveries of %s = %d, want %d\n%s", id, got, want, p.logs())
		}
		time.Sleep(100 * time.Millisecond)
	}
}

func (p *process) kill(t *testing.T) {
	t.Helper()
	p.cmd.Process.Kill()
	<-p.exited
}

// shutdown stops the process with SIGTERM and requires a clean exit.
func (p *process) shutdown(t *testing.T) {
	t.Helper()
	if err := p.cmd.Process.Signal(syscall.SIGTERM); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-p.exited:
		if err != nil {
			t.Fatalf("shutdown: %v\n%s", err, p.logs())
		}
	case <-time.After(20 * time.Second):
		t.Fatalf("process did not stop\n%s", p.logs())
	}
}

func freeAddr(t *testing.T) string {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	return l.Addr().String()
}

type syncBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *syncBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *syncBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}
