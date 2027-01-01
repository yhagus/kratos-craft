package mail_test

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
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
	"github.com/moby/moby/client"
	tc "github.com/testcontainers/testcontainers-go"
	"github.com/testcontainers/testcontainers-go/wait"

	"example.com/starter/internal/conf"
	"example.com/starter/tests/support"
)

const (
	// accountPassword is the password of every account register creates.
	accountPassword = "correct-horse"
	outboxKey       = "6c0f3e1a9b2d4c58e7f0a1b2c3d4e5f60718293a4b5c6d7e8f90a1b2c3d4e5f6"
	webAppURL       = "http://web.acme.internal"
	// deliveryLimit bounds each wait for mail or for the state of its event. A
	// machine under load can fail an attempt, and the first retry comes after
	// 10 seconds, so it leaves room for one.
	deliveryLimit = 30 * time.Second
)

// suite holds real database, Redis and Mailpit instances, a migrated
// database and a built server binary configured through the environment.
type suite struct {
	state   *support.State
	binary  string
	redis   tc.Container
	mailpit mailpit
}

// setup starts the infrastructure, seeds the user role that registration
// assigns and raises the throttles, so scenarios that mail many accounts stay
// clear of them. The migration suite covers the default limits.
func setup(t *testing.T) *suite {
	t.Helper()
	ctx := t.Context()
	db := support.StartDatabase(t)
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
	for key, value := range db.Env {
		t.Setenv(key, value)
	}
	for key, value := range map[string]string{
		"APP_ENV": "test", "REDIS_ADDR": redisAddr,
		"JWT_SECRET": "test-only-generated-project-outbox-suite", "OUTBOX_ENCRYPTION_KEY": outboxKey,
		"OUTBOX_DISPATCH_INTERVAL": "1s", "SMTP_ADDR": smtpAddr, "WEB_APP_URL": webAppURL, "CORS_ORIGINS": webAppURL,
		"MAIL_FROM":        "Starter <no-reply@acme.internal>",
		"SEED_ADMIN_EMAIL": "admin@acme.internal", "SEED_ADMIN_PASSWORD": "test-admin-secret",
		"AUTH_THROTTLE_REGISTER": "1000/1m", "AUTH_THROTTLE_LOGIN": "1000/1m",
		"AUTH_THROTTLE_MAIL": "1000/1m", "AUTH_THROTTLE_RESET": "1000/1m",
	} {
		t.Setenv(key, value)
	}
	t.Chdir("../..")
	for _, target := range []string{"db-migrate", "db-seed"} {
		if out, err := exec.CommandContext(ctx, "make", target).CombinedOutput(); err != nil {
			t.Fatalf("%s: %v %s", target, err, out)
		}
	}
	binary := filepath.Join(t.TempDir(), "server.exe")
	if out, err := exec.CommandContext(ctx, "go", "build", "-o", binary, "./cmd/server").CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	cfg, err := conf.Load()
	if err != nil {
		t.Fatal(err)
	}
	return &suite{state: support.OpenState(t, cfg), binary: binary, redis: redis, mailpit: mailpit{container: mp, url: apiURL}}
}

// pause freezes a container, so its clients wait for answers, until resume
// or the end of t.
func pause(t *testing.T, c tc.Container) (resume func()) {
	t.Helper()
	docker, err := tc.NewDockerClientWithOpts(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := docker.ContainerPause(t.Context(), c.GetContainerID(), client.ContainerPauseOptions{}); err != nil {
		docker.Close()
		t.Fatal(err)
	}
	ctx := context.WithoutCancel(t.Context()) // Cleanup runs after t's context ends.
	resume = sync.OnceFunc(func() {
		defer docker.Close()
		if _, err := docker.ContainerUnpause(ctx, c.GetContainerID(), client.ContainerUnpauseOptions{}); err != nil {
			t.Errorf("resume container: %v", err)
		}
	})
	t.Cleanup(resume)
	return resume
}

// newAddress returns an email address no account uses yet.
func newAddress() string { return "ada-" + uuid.NewString() + "@example.test" }

// register signs up an account for addr through api and returns the outbox
// event of its verification mail.
func (s *suite) register(t *testing.T, api *process, addr, name string) string {
	t.Helper()
	body, err := json.Marshal(map[string]string{"email": addr, "password": accountPassword, "name": name})
	if err != nil {
		t.Fatal(err)
	}
	call(t, "POST", api.auth()+"/register", string(body), 201, "", nil)
	return s.state.LatestOutboxEvent(t)
}

// resend requests a new verification link for addr through api and returns
// the outbox event of its mail.
func (s *suite) resend(t *testing.T, api *process, addr string) string {
	t.Helper()
	call(t, "POST", api.auth()+"/email/resend", `{"email":"`+addr+`"}`, 202, "", nil)
	return s.state.LatestOutboxEvent(t)
}

// forgot requests a password reset link for addr through api and returns
// the outbox event of its mail.
func (s *suite) forgot(t *testing.T, api *process, addr string) string {
	t.Helper()
	call(t, "POST", api.auth()+"/password/forgot", `{"email":"`+addr+`"}`, 202, "", nil)
	return s.state.LatestOutboxEvent(t)
}

// eventState returns the event's delivery state, empty when it is absent.
func (s *suite) eventState(t *testing.T, id string) string {
	t.Helper()
	e, _ := s.state.OutboxEvent(t, id)
	return e.State
}

func (s *suite) updatedAt(t *testing.T, id string) time.Time {
	t.Helper()
	e, ok := s.state.OutboxEvent(t, id)
	if !ok {
		t.Fatalf("event %s missing", id)
	}
	return e.UpdatedAt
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
	e, ok := s.state.OutboxEvent(t, id)
	if !ok {
		t.Fatalf("event %s missing", id)
	}
	return row{State: e.State, Attempts: e.Attempts, LastError: e.LastError, Erased: e.Payload == nil,
		Backoff: e.AvailableAt.Sub(e.UpdatedAt)}
}

// waitRow polls the event until done accepts its state.
func (s *suite) waitRow(t *testing.T, id string, done func(row) bool) row {
	t.Helper()
	deadline := time.Now().Add(deliveryLimit)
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
	s.state.MakeOutboxDue(t, id)
}

// waitState waits until the event reaches state.
func (s *suite) waitState(t *testing.T, id, state string) {
	t.Helper()
	s.waitRow(t, id, func(r row) bool { return r.State == state })
}

// waitMail waits until Mailpit captured want messages for the event, and
// fails on more.
func (s *suite) waitMail(t *testing.T, id string, want int) []message {
	t.Helper()
	deadline := time.Now().Add(deliveryLimit)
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

// checkNoMail runs after a request that must not queue a message. These
// cases are serial, so only the request can add an event. A fresh delivery
// proves the worker and inbox are active before we check the recipient.
func (s *suite) checkNoMail(t *testing.T, api *process, before int64, addr string, want int) {
	t.Helper()
	if after := s.state.OutboxCount(t); after != before {
		t.Fatalf("unexpected outbox change for %s: %d events before, %d after", addr, before, after)
	}
	id := s.register(t, api, newAddress(), "Delivery probe")
	s.waitDelivered(t, id)
	s.waitMail(t, id, 1)
	s.waitMailTo(t, addr, want)
}

// waitMailTo waits until Mailpit captured want messages for the address, and
// fails on more.
func (s *suite) waitMailTo(t *testing.T, addr string, want int) []message {
	t.Helper()
	deadline := time.Now().Add(deliveryLimit)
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
	deadline := time.Now().Add(deliveryLimit)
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
	return s.state.TokenExpiry(t, addr, "email_verification")
}

// mailpit reads captured mail and injects SMTP failures through Mailpit's API.
type mailpit struct {
	container tc.Container
	url       string
}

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
	cmd *exec.Cmd
	out *support.ServerLog
	// addr is where the API answers, known once waitHealthy returns.
	addr   string
	exited chan error
	// done closes once the process has exited.
	done chan struct{}
}

// start runs the server in mode, empty for the combined process, with the
// suite environment plus env.
func start(t *testing.T, binary, mode string, env ...string) *process {
	t.Helper()
	var args []string
	if mode != "" {
		args = append(args, mode)
	}
	p := &process{out: &support.ServerLog{}, exited: make(chan error, 1), done: make(chan struct{})}
	p.cmd = exec.Command(binary, args...)
	p.cmd.Env = append(p.cmd.Environ(), support.AnyPort...)
	p.cmd.Env = append(p.cmd.Env, env...)
	p.cmd.Stdout, p.cmd.Stderr = p.out, p.out
	if err := p.cmd.Start(); err != nil {
		t.Fatal(err)
	}
	go func() {
		p.exited <- p.cmd.Wait()
		close(p.done)
	}()
	t.Cleanup(func() {
		select {
		case <-p.done:
		default:
			p.stop()
		}
	})
	return p
}

// loopbackProxy returns a loopback address that forwards every connection to
// target until t ends. Start the programs that use it afterwards, so they end
// first.
func loopbackProxy(t *testing.T, target string) string {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	var connections sync.WaitGroup
	connections.Go(func() {
		for {
			client, err := listener.Accept()
			if err != nil {
				return // the cleanup closed the listener
			}
			connections.Go(func() { forward(client, target) })
		}
	})
	t.Cleanup(func() {
		_ = listener.Close()
		connections.Wait()
	})
	return listener.Addr().String()
}

// forward copies between client and target until either side closes. A failed
// dial closes client, which its owner reports as a lost connection.
func forward(client net.Conn, target string) {
	defer client.Close()
	server, err := net.Dial("tcp", target)
	if err != nil {
		return
	}
	defer server.Close()
	go func() {
		_, _ = io.Copy(server, client)
		_ = server.Close()
	}()
	_, _ = io.Copy(client, server)
}

func (p *process) logs() string { return p.out.String() }

// auth is the base URL of the process's authentication API.
func (p *process) auth() string { return "http://" + p.addr + "/api/v1/auth" }

func (p *process) waitHealthy(t *testing.T) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for {
		p.addr = p.out.Addr("HTTP")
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
	_ = p.cmd.Process.Kill()
	<-p.done
}

// stop ends a process the test left running: SIGTERM first, so a
// coverage-instrumented server writes its counters, then a kill.
func (p *process) stop() {
	_ = p.cmd.Process.Signal(syscall.SIGTERM)
	select {
	case <-p.done:
	case <-time.After(10 * time.Second):
		_ = p.cmd.Process.Kill()
		<-p.done
	}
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
