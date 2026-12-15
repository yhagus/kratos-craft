package mail_test

import (
	"bytes"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/google/uuid"
	tc "github.com/testcontainers/testcontainers-go"
	"github.com/testcontainers/testcontainers-go/modules/postgres"
	"github.com/testcontainers/testcontainers-go/wait"

	"example.com/starter/internal/biz"
	"example.com/starter/internal/conf"
	"example.com/starter/internal/data"
)

const (
	outboxKey = "6c0f3e1a9b2d4c58e7f0a1b2c3d4e5f60718293a4b5c6d7e8f90a1b2c3d4e5f6"
	webAppURL = "http://web.test"
	recipient = "ada@example.test"
)

// suite holds real PostgreSQL, Redis and Mailpit instances, a migrated
// database and a built server binary configured through the environment.
type suite struct {
	db        *sql.DB
	store     *data.Store
	outbox    *biz.Outbox
	cfg       *conf.Config
	binary    string
	redis     tc.Container
	redisAddr string
	mailpit   mailpit
}

func setup(t *testing.T) *suite {
	t.Helper()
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
	mp, err := tc.Run(ctx, "axllent/mailpit:v1.28", tc.WithExposedPorts("1025/tcp", "8025/tcp"),
		tc.WithCmdArgs("--enable-chaos"), tc.WithWaitStrategy(wait.ForHTTP("/livez").WithPort("8025/tcp")))
	if err != nil {
		t.Fatal(err)
	}
	tc.CleanupContainer(t, mp)
	smtpAddr, err := mp.PortEndpoint(ctx, "1025/tcp", "")
	if err != nil {
		t.Fatal(err)
	}
	apiURL, err := mp.PortEndpoint(ctx, "8025/tcp", "http")
	if err != nil {
		t.Fatal(err)
	}
	for key, value := range map[string]string{
		"APP_ENV": "test", "DB_ADDR": pgAddr, "DB_PASSWORD": "test-pg-secret", "DB_NAME": "starter",
		"DB_USER": "starter", "DB_SSLMODE": "disable", "REDIS_ADDR": redisAddr,
		"JWT_SECRET": "test-only-generated-project-outbox-suite", "OUTBOX_ENCRYPTION_KEY": outboxKey,
		"OUTBOX_DISPATCH_INTERVAL": "1s", "SMTP_ADDR": smtpAddr, "WEB_APP_URL": webAppURL,
		"MAIL_FROM": "Starter <no-reply@example.test>",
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
	return &suite{db: pool, store: store, outbox: outbox, cfg: cfg, binary: binary,
		redis: redis, redisAddr: redisAddr, mailpit: mailpit{url: apiURL}}
}

// record commits a password-changed mail addressed to recipient with name
// as the only content that varies.
func (s *suite) record(t *testing.T, name string) string {
	t.Helper()
	return s.recordMail(t, biz.NewMail(biz.MailPasswordChanged, biz.MailPayload{To: recipient, Name: name}, time.Time{}))
}

func (s *suite) recordMail(t *testing.T, m biz.OutboxMessage) string {
	t.Helper()
	var id string
	err := s.store.WithOutboxTransaction(t.Context(), func(w biz.OutboxWriter) error {
		var err error
		id, err = s.outbox.Record(t.Context(), w, m)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return id
}

// issueToken stores a single-use token for a new user and returns it, so the
// worker's link check accepts mail that carries it.
func (s *suite) issueToken(t *testing.T, purpose biz.TokenPurpose) string {
	t.Helper()
	id := uuid.NewString()
	_, err := s.db.ExecContext(t.Context(), "INSERT INTO users(id, email, name, password_digest) VALUES ($1, $2, 'Holder', 'unused')", id, id+"@example.test")
	if err != nil {
		t.Fatal(err)
	}
	var token string
	err = s.store.WithAccountTransaction(t.Context(), func(w biz.AccountWriter) error {
		token, _, err = biz.IssueToken(t.Context(), w, id, purpose, time.Hour)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return token
}

func (s *suite) state(t *testing.T, id string) string {
	t.Helper()
	var state string
	err := s.db.QueryRowContext(t.Context(), "SELECT state FROM outbox_events WHERE id=$1", id).Scan(&state)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		t.Fatal(err)
	}
	return state
}

func (s *suite) updatedAt(t *testing.T, id string) time.Time {
	t.Helper()
	var at time.Time
	if err := s.db.QueryRowContext(t.Context(), "SELECT updated_at FROM outbox_events WHERE id=$1", id).Scan(&at); err != nil {
		t.Fatal(err)
	}
	return at
}

// row is the stored delivery state of one event.
type row struct {
	State     string
	Attempts  int
	LastError string
	Erased    bool
	// Backoff is how long after the last attempt finished the next one is due,
	// slightly less than the delay counted from the start of the attempt.
	Backoff time.Duration
}

func (s *suite) row(t *testing.T, id string) row {
	t.Helper()
	var r row
	var lastError sql.NullString
	var available, updated time.Time
	err := s.db.QueryRowContext(t.Context(), `SELECT state, attempts, last_error, payload IS NULL, available_at, updated_at
		FROM outbox_events WHERE id=$1`, id).Scan(&r.State, &r.Attempts, &lastError, &r.Erased, &available, &updated)
	if err != nil {
		t.Fatal(err)
	}
	r.LastError = lastError.String
	r.Backoff = available.Sub(updated)
	return r
}

// waitRow polls the event until done accepts its state.
func (s *suite) waitRow(t *testing.T, id string, done func(row) bool) row {
	t.Helper()
	deadline := time.Now().Add(20 * time.Second)
	for {
		r := s.row(t, id)
		if done(r) {
			return r
		}
		if time.Now().After(deadline) {
			t.Fatalf("event %s stuck at %+v", id, r)
		}
		time.Sleep(200 * time.Millisecond)
	}
}

// waitDelivered waits until the event is delivered with its sensitive content erased.
func (s *suite) waitDelivered(t *testing.T, id string) {
	t.Helper()
	r := s.waitRow(t, id, func(r row) bool { return r.State != "pending" && r.State != "queued" && r.State != "processing" })
	if r.State != "delivered" || !r.Erased {
		t.Fatalf("event %s finished as %+v, want delivered and erased", id, r)
	}
}

// due makes a pending retry due now instead of after its backoff.
func (s *suite) due(t *testing.T, id string) {
	t.Helper()
	if _, err := s.db.ExecContext(t.Context(), "UPDATE outbox_events SET available_at=now() WHERE id=$1 AND state='pending'", id); err != nil {
		t.Fatal(err)
	}
}

// waitMail waits until Mailpit captured want messages for the event, and
// fails on more.
func (s *suite) waitMail(t *testing.T, id string, want int) []message {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for {
		got := s.mailpit.forEvent(t, id)
		if len(got) > want {
			t.Fatalf("mail for %s = %d, want %d", id, len(got), want)
		}
		if len(got) == want {
			return got
		}
		if time.Now().After(deadline) {
			t.Fatalf("mail for %s = %d, want %d", id, len(got), want)
		}
		time.Sleep(100 * time.Millisecond)
	}
}

// waitMailTo waits until Mailpit captured want messages for the address, and
// fails on more.
func (s *suite) waitMailTo(t *testing.T, addr string, want int) []message {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for {
		got := s.mailpit.forRecipient(t, addr)
		if len(got) > want || len(got) < want && time.Now().After(deadline) {
			t.Fatalf("mail to %s = %d, want %d", addr, len(got), want)
		}
		if len(got) == want {
			return got
		}
		time.Sleep(100 * time.Millisecond)
	}
}

// verificationToken waits for the n-th verification mail to addr and
// returns the token from its link.
func (s *suite) verificationToken(t *testing.T, addr string, n int) string {
	t.Helper()
	return s.linkToken(t, addr, n, "/verify-email")
}

// resetToken waits for the n-th password reset mail to addr and returns the
// token from its link.
func (s *suite) resetToken(t *testing.T, addr string, n int) string {
	t.Helper()
	return s.linkToken(t, addr, n, "/reset-password")
}

// linkToken waits for the n-th mail to addr that links to the web application
// page at path and returns the token from that link. Mail of other kinds is
// skipped, because concurrent workers may deliver it in either order.
func (s *suite) linkToken(t *testing.T, addr string, n int, path string) string {
	t.Helper()
	prefix := webAppURL + path + "?token="
	deadline := time.Now().Add(10 * time.Second)
	var links []message
	for {
		links = slices.DeleteFunc(s.mailpit.forRecipient(t, addr), func(m message) bool {
			return !strings.Contains(m.Text, prefix)
		})
		if len(links) > n {
			t.Fatalf("%s mail to %s = %d, want %d", path, addr, len(links), n)
		}
		if len(links) == n {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("%s mail to %s = %d, want %d", path, addr, len(links), n)
		}
		time.Sleep(100 * time.Millisecond)
	}
	msg := links[n-1]
	_, rest, found := strings.Cut(msg.Text, prefix)
	token, _, _ := strings.Cut(rest, "\n")
	token = strings.TrimSpace(token)
	if !found || token == "" || !strings.Contains(msg.HTML, prefix+token) {
		t.Fatalf("mail %q lacks a %s link:\n%s", msg.Subject, prefix, msg.Text)
	}
	return token
}

// tokenExpiry returns when the pending verification link for addr expires.
func (s *suite) tokenExpiry(t *testing.T, addr string) time.Time {
	t.Helper()
	return s.pendingExpiry(t, addr, biz.PurposeEmailVerification)
}

// pendingExpiry returns when addr's pending single-use token with purpose expires.
func (s *suite) pendingExpiry(t *testing.T, addr string, purpose biz.TokenPurpose) time.Time {
	t.Helper()
	var at time.Time
	err := s.db.QueryRowContext(t.Context(), `SELECT expires_at FROM verification_tokens
		JOIN users ON users.id = user_id WHERE email = $1 AND purpose = $2`, addr, string(purpose)).Scan(&at)
	if err != nil {
		t.Fatal(err)
	}
	return at
}

// mailpit reads captured mail and injects SMTP failures through Mailpit's API.
type mailpit struct{ url string }

type message struct {
	ID        string
	MessageID string
	Subject   string
	From      address
	To        []address
	Text      string
	HTML      string
}

type address struct{ Name, Address string }

func (m mailpit) forEvent(t *testing.T, id string) []message {
	t.Helper()
	var list struct{ Messages []message }
	m.call(t, "GET", "/api/v1/messages?limit=1000", nil, &list)
	var found []message
	for _, summary := range list.Messages {
		if strings.Contains(summary.MessageID, id) {
			var full message
			m.call(t, "GET", "/api/v1/message/"+summary.ID, nil, &full)
			found = append(found, full)
		}
	}
	return found
}

// forRecipient returns the captured messages addressed to addr, oldest first.
func (m mailpit) forRecipient(t *testing.T, addr string) []message {
	t.Helper()
	var list struct{ Messages []message }
	m.call(t, "GET", "/api/v1/messages?limit=1000", nil, &list)
	var found []message
	for _, summary := range slices.Backward(list.Messages) {
		if len(summary.To) == 1 && summary.To[0].Address == addr {
			var full message
			m.call(t, "GET", "/api/v1/message/"+summary.ID, nil, &full)
			found = append(found, full)
		}
	}
	return found
}

// failRecipients makes Mailpit answer RCPT TO with code, or accept again for 0.
func (m mailpit) failRecipients(t *testing.T, code int) {
	t.Helper()
	trigger := map[string]int{"ErrorCode": 451, "Probability": 0}
	if code != 0 {
		trigger = map[string]int{"ErrorCode": code, "Probability": 100}
	}
	m.call(t, "PUT", "/api/v1/chaos", map[string]any{"Recipient": trigger}, nil)
}

func (m mailpit) call(t *testing.T, method, path string, body, out any) {
	t.Helper()
	var payload bytes.Buffer
	if body != nil {
		if err := json.NewEncoder(&payload).Encode(body); err != nil {
			t.Fatal(err)
		}
	}
	req, err := http.NewRequestWithContext(t.Context(), method, m.url+path, &payload)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		t.Fatalf("mailpit %s %s = %d", method, path, res.StatusCode)
	}
	if out != nil {
		if err := json.NewDecoder(res.Body).Decode(out); err != nil {
			t.Fatal(err)
		}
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

// requireRedacted fails when logs contain any of the sensitive values.
func requireRedacted(t *testing.T, logs string, sensitive ...string) {
	t.Helper()
	for _, value := range sensitive {
		if strings.Contains(logs, value) {
			t.Errorf("logs contain %q\n%s", value, logs)
		}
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
