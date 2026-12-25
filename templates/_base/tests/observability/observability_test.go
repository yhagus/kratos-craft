package observability_test

import (
	"bytes"
	"encoding/hex"
	"encoding/json"
	"io"
	"maps"
	"net"
	"net/http"
	"net/http/httptest"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	tc "github.com/testcontainers/testcontainers-go"
	"github.com/testcontainers/testcontainers-go/wait"
	collectortrace "go.opentelemetry.io/proto/otlp/collector/trace/v1"
	commonv1 "go.opentelemetry.io/proto/otlp/common/v1"
	tracev1 "go.opentelemetry.io/proto/otlp/trace/v1"
	"google.golang.org/protobuf/proto"

	"example.com/starter/internal/conf"
	"example.com/starter/tests/support"
)

const (
	outboxKey    = "6c0f3e1a9b2d4c58e7f0a1b2c3d4e5f60718293a4b5c6d7e8f90a1b2c3d4e5f6"
	metricsToken = "test-only-metrics-scrape-credential"
	// incoming is a W3C trace context whose trace the server must continue.
	incomingTrace  = "4bf92f3577b34da6a3ce929d0e0e4736"
	incomingParent = "00-" + incomingTrace + "-00f067aa0ba902b7-01"
)

// TestObservability drives HTTP, gRPC and background traffic through the
// built server and checks what an operator sees: correlated logs, exported
// traces and the restricted metrics endpoint.
func TestObservability(t *testing.T) {
	s := setup(t)
	binary := s.binary

	t.Run("exported signals", func(t *testing.T) {
		collector := newCollector(t)
		// Spans are only exported by the shutdown flush, which proves that
		// stopping the process drains pending telemetry.
		p := start(t, binary, "OTEL_EXPORTER_OTLP_ENDPOINT="+collector.url, "OTEL_BSP_SCHEDULE_DELAY=600000",
			"METRICS_ENABLED=true", "METRICS_TOKEN="+metricsToken)

		res := p.get(t, "/livez", "X-Request-ID", "req-http-1", "traceparent", incomingParent)
		if got := res.Header.Get("X-Request-ID"); got != "req-http-1" {
			t.Errorf("X-Request-ID = %q, want %q", got, "req-http-1")
		}
		for _, sent := range []string{"", "has spaces", strings.Repeat("x", 129)} {
			got := p.get(t, "/livez", "X-Request-ID", sent).Header.Get("X-Request-ID")
			if got == "" || got == sent {
				t.Errorf("X-Request-ID for %q = %q, want a generated identifier", sent, got)
			}
		}
		p.get(t, "/no-such-route")
		if rpcEnabled {
			if got := liveRPC(t, p.rpcAddr, "req-rpc-1"); got != "req-rpc-1" {
				t.Errorf("gRPC x-request-id = %q, want %q", got, "req-rpc-1")
			}
		}
		event := s.register(t, p)
		waitFor(t, "delivery attempt", func() bool {
			return strings.Contains(p.scrape(t, "Bearer "+metricsToken), `jobs_total{job="outbox_delivery"`)
		})

		// Liveness polling adds to the HTTP probe counts, so those lines are
		// matched without their value.
		metrics := p.scrape(t, "Bearer "+metricsToken)
		for _, want := range []string{
			`server_requests_total{code="200",operation="/api.health.v1.HealthService/Live",outcome="success",transport="http"} `,
			`server_requests_total{code="404",operation="unmatched",outcome="client_error",transport="http"} 1`,
			`server_request_duration_seconds_bucket{operation="/api.health.v1.HealthService/Live",transport="http",le="+Inf"} `,
			`job_duration_seconds_count{job="outbox_delivery"} 1`,
		} {
			if !strings.Contains(metrics, want) {
				t.Errorf("metrics lack %s\n%s", want, metrics)
			}
		}
		if rpcEnabled && !strings.Contains(metrics, `server_requests_total{code="OK",operation="/api.health.v1.HealthService/Live",outcome="success",transport="grpc"} 1`) {
			t.Errorf("metrics lack the gRPC request\n%s", metrics)
		}
		// SMTP is unreachable in this suite, so the attempt is rescheduled.
		if !strings.Contains(metrics, `jobs_total{job="outbox_delivery",outcome="pending"} 1`) {
			t.Errorf("metrics lack the rescheduled delivery\n%s", metrics)
		}

		if n := collector.count(); n != 0 {
			t.Errorf("collector received %d exports before shutdown, want the shutdown flush only", n)
		}
		logs := p.shutdown(t)
		spans := collector.spans()
		httpSpan := find(t, spans, "/api.health.v1.HealthService/Live", tracev1.Span_SPAN_KIND_SERVER, "req-http-1")
		if got := hex.EncodeToString(httpSpan.TraceId); got != incomingTrace {
			t.Errorf("HTTP span trace = %s, want the incoming %s", got, incomingTrace)
		}
		if got := attr(httpSpan, "http.response.status_code"); got != "200" {
			t.Errorf("HTTP span status attribute = %q, want 200", got)
		}
		if rpcEnabled {
			rpcSpan := find(t, spans, "/api.health.v1.HealthService/Live", tracev1.Span_SPAN_KIND_SERVER, "req-rpc-1")
			if got := attr(rpcSpan, "rpc.grpc.status_code"); got != "0" {
				t.Errorf("gRPC span status attribute = %q, want 0", got)
			}
		}
		job := find(t, spans, "outbox.deliver", tracev1.Span_SPAN_KIND_CONSUMER, "")
		if got := attr(job, "outbox.event_id"); got != event {
			t.Errorf("job span event = %q, want %q", got, event)
		}

		for _, want := range []string{
			"request_id=req-http-1",
			"trace_id=" + incomingTrace,
			"trace_id=" + hex.EncodeToString(job.TraceId),
		} {
			if !strings.Contains(logs, want) {
				t.Errorf("logs lack %s\n%s", want, logs)
			}
		}
		if rpcEnabled && !strings.Contains(logs, "request_id=req-rpc-1") {
			t.Errorf("logs lack the gRPC request ID\n%s", logs)
		}
		if strings.Contains(logs, metricsToken) {
			t.Error("logs contain the metrics token")
		}
	})

	t.Run("metrics restrictions", func(t *testing.T) {
		p := start(t, binary, "METRICS_ENABLED=true", "METRICS_TOKEN="+metricsToken, "METRICS_ALLOWED_NETWORKS=10.0.0.0/8")
		for _, tc := range []struct {
			name, authorization, forwarded string
			want                           int
		}{
			{"token", "Bearer " + metricsToken, "", http.StatusOK},
			{"no token outside allowed networks", "", "", http.StatusForbidden},
			{"wrong token", "Bearer wrong-" + metricsToken, "", http.StatusForbidden},
		} {
			if got := p.metricsStatus(t, tc.authorization, tc.forwarded); got != tc.want {
				t.Errorf("%s: /metrics = %d, want %d", tc.name, got, tc.want)
			}
		}
		p.shutdown(t)

		p = start(t, binary, "METRICS_ENABLED=true", "METRICS_TOKEN=", "METRICS_ALLOWED_NETWORKS=127.0.0.0/8,::1/128")
		if got := p.metricsStatus(t, "", ""); got != http.StatusOK {
			t.Errorf("loopback scrape: /metrics = %d, want 200", got)
		}
		// A local reverse proxy makes every client look like loopback.
		if got := p.metricsStatus(t, "", "203.0.113.7"); got != http.StatusForbidden {
			t.Errorf("proxied scrape: /metrics = %d, want 403", got)
		}
		p.shutdown(t)
	})

	t.Run("disabled", func(t *testing.T) {
		collector := newCollector(t)
		p := start(t, binary, "OTEL_EXPORTER_OTLP_ENDPOINT=", "METRICS_ENABLED=false", "METRICS_TOKEN="+metricsToken)
		if got := p.metricsStatus(t, "Bearer "+metricsToken, ""); got != http.StatusNotFound {
			t.Errorf("/metrics = %d, want 404", got)
		}
		res := p.get(t, "/livez", "X-Request-ID", "req-quiet-1")
		if got := res.Header.Get("X-Request-ID"); got != "req-quiet-1" {
			t.Errorf("X-Request-ID = %q, want %q", got, "req-quiet-1")
		}
		logs := p.shutdown(t)
		if !strings.Contains(logs, "request_id=req-quiet-1") {
			t.Errorf("logs lack the request ID\n%s", logs)
		}
		if n := collector.count(); n != 0 {
			t.Errorf("collector received %d exports with export disabled", n)
		}
	})

	t.Run("unreachable backend", func(t *testing.T) {
		p := start(t, binary, "OTEL_EXPORTER_OTLP_ENDPOINT=http://"+deadAddr(t))
		p.get(t, "/livez")
		begin := time.Now()
		p.shutdown(t)
		if elapsed := time.Since(begin); elapsed > 10*time.Second {
			t.Errorf("shutdown took %s with an unreachable collector", elapsed)
		}
	})

	// The last scenarios run without a database: this one stops it.
	t.Run("internal errors are logged, not returned", func(t *testing.T) {
		p := start(t, binary)
		// Without its database the server cannot register anyone, a failure
		// no client can act on, so only the logs may explain it.
		if err := s.db.Container.Stop(t.Context(), nil); err != nil {
			t.Fatal(err)
		}
		status, body := p.post(t, "/api/v1/auth/register", `{"email":"late@example.test","password":"correct-horse","name":"Late"}`,
			"X-Request-ID", "req-broken-1")
		var got map[string]any
		if err := json.Unmarshal(body, &got); err != nil {
			t.Fatalf("register body %s: %v", body, err)
		}
		want := map[string]any{"statusCode": float64(500), "errorCode": "INTERNAL_ERROR", "message": "Internal server error"}
		if status != http.StatusInternalServerError || !maps.Equal(got, want) {
			t.Errorf("register without a database = %d %v, want 500 %v", status, got, want)
		}
		var logged []string
		for line := range strings.Lines(p.shutdown(t)) {
			if strings.Contains(line, `msg="internal error"`) {
				logged = append(logged, line)
			}
		}
		if len(logged) != 1 || !strings.Contains(logged[0], "request_id=req-broken-1") || !strings.Contains(logged[0], "error=") {
			t.Errorf("internal error log lines = %q, want one with the request ID and the cause", logged)
		}
	})

	// A stop signal must interrupt the outbox dispatcher's work on the
	// unreachable database. A database call may take 10 seconds to give up,
	// so a slower stop means the server waited for one.
	t.Run("stops while the database is down", func(t *testing.T) {
		p := start(t, binary)
		time.Sleep(time.Second) // lets the first dispatch reach for the database
		begin := time.Now()
		p.shutdown(t)
		if elapsed := time.Since(begin); elapsed > 5*time.Second {
			t.Errorf("shutdown took %s without a database, want under 5s", elapsed)
		}
	})
}

// suite is a migrated and seeded database, Redis and the built server.
type suite struct {
	binary string
	db     support.Database
	state  *support.State
}

// register signs an account up through p and returns the outbox event of
// its verification mail.
func (s *suite) register(t *testing.T, p *process) string {
	t.Helper()
	status, body := p.post(t, "/api/v1/auth/register", `{"email":"ada@example.test","password":"correct-horse","name":"Ada"}`)
	if status != http.StatusCreated {
		t.Fatalf("register = %d %s, want 201", status, body)
	}
	return s.state.LatestOutboxEvent(t)
}

// setup starts the database and Redis, migrates and seeds, and builds the
// server.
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
	for key, value := range db.Env {
		t.Setenv(key, value)
	}
	for key, value := range map[string]string{
		"APP_ENV": "test", "REDIS_ADDR": redisAddr,
		"JWT_SECRET": "test-only-generated-project-observability-suite", "OUTBOX_ENCRYPTION_KEY": outboxKey,
		"OUTBOX_DISPATCH_INTERVAL": "1s", "SMTP_ADDR": deadAddr(t), "LOG_LEVEL": "debug",
	} {
		t.Setenv(key, value)
	}
	t.Chdir("../..")
	if out, err := exec.CommandContext(ctx, "make", "db-migrate").CombinedOutput(); err != nil {
		t.Fatalf("migrate: %v %s", err, out)
	}
	// Seeding creates the user role that registration assigns.
	seed := exec.CommandContext(ctx, "make", "db-seed")
	seed.Env = append(seed.Environ(), "SEED_ADMIN_EMAIL=admin@acme.internal", "SEED_ADMIN_PASSWORD=test-admin-secret")
	if out, err := seed.CombinedOutput(); err != nil {
		t.Fatalf("seed: %v %s", err, out)
	}
	binary := filepath.Join(t.TempDir(), "server.exe")
	if out, err := exec.CommandContext(ctx, "go", "build", "-o", binary, "./cmd/server").CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	cfg, err := conf.Load()
	if err != nil {
		t.Fatal(err)
	}
	return &suite{binary: binary, db: db, state: support.OpenState(t, cfg)}
}

// collector is an OTLP/HTTP trace receiver.
type collector struct {
	url string

	mu       sync.Mutex
	requests []*collectortrace.ExportTraceServiceRequest
}

func newCollector(t *testing.T) *collector {
	t.Helper()
	c := &collector{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, err := io.ReadAll(r.Body)
		req := &collectortrace.ExportTraceServiceRequest{}
		if r.URL.Path != "/v1/traces" || err != nil || proto.Unmarshal(body, req) != nil {
			http.Error(w, "bad export", http.StatusBadRequest)
			return
		}
		c.mu.Lock()
		c.requests = append(c.requests, req)
		c.mu.Unlock()
		out, _ := proto.Marshal(&collectortrace.ExportTraceServiceResponse{})
		w.Header().Set("Content-Type", "application/x-protobuf")
		_, _ = w.Write(out)
	}))
	t.Cleanup(srv.Close)
	c.url = srv.URL
	return c
}

func (c *collector) count() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return len(c.requests)
}

func (c *collector) spans() []*tracev1.Span {
	c.mu.Lock()
	defer c.mu.Unlock()
	var spans []*tracev1.Span
	for _, req := range c.requests {
		for _, rs := range req.ResourceSpans {
			for _, ss := range rs.ScopeSpans {
				spans = append(spans, ss.Spans...)
			}
		}
	}
	return spans
}

// find returns the span with name and kind whose request.id is requestID,
// or any such span when requestID is empty.
func find(t *testing.T, spans []*tracev1.Span, name string, kind tracev1.Span_SpanKind, requestID string) *tracev1.Span {
	t.Helper()
	var seen []string
	for _, s := range spans {
		if s.Name == name && s.Kind == kind && (requestID == "" || attr(s, "request.id") == requestID) {
			return s
		}
		seen = append(seen, s.Kind.String()+" "+s.Name+" "+attr(s, "request.id"))
	}
	t.Fatalf("no %s span %q for request %q in %v", kind, name, requestID, seen)
	return nil
}

// attr returns the span attribute key as text.
func attr(s *tracev1.Span, key string) string {
	for _, kv := range s.Attributes {
		if kv.Key == key {
			if v, ok := kv.Value.Value.(*commonv1.AnyValue_IntValue); ok {
				return strconv.FormatInt(v.IntValue, 10)
			}
			return kv.Value.GetStringValue()
		}
	}
	return ""
}

type process struct {
	cmd     *exec.Cmd
	out     *syncBuffer
	addr    string
	rpcAddr string
	exited  chan error
	// done closes once the process has exited.
	done chan struct{}
}

// start runs the server with the suite environment plus env and waits until
// it is live.
func start(t *testing.T, binary string, env ...string) *process {
	t.Helper()
	p := &process{out: &syncBuffer{}, exited: make(chan error, 1), done: make(chan struct{}), addr: freeAddr(t), rpcAddr: freeAddr(t)}
	p.cmd = exec.Command(binary)
	p.cmd.Env = append(p.cmd.Environ(), "HTTP_ADDR="+p.addr, "GRPC_ADDR="+p.rpcAddr)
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
		if t.Failed() {
			t.Logf("server log:\n%s", p.out.String())
		}
	})
	waitFor(t, "liveness", func() bool {
		res, err := http.Get("http://" + p.addr + "/livez")
		if err != nil {
			return false
		}
		res.Body.Close()
		return res.StatusCode == http.StatusOK
	})
	return p
}

// get sends a GET with the header name/value pairs, skipping empty values.
func (p *process) get(t *testing.T, path string, headers ...string) *http.Response {
	t.Helper()
	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, "http://"+p.addr+path, nil)
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i+1 < len(headers); i += 2 {
		if headers[i+1] != "" {
			req.Header.Set(headers[i], headers[i+1])
		}
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = io.Copy(io.Discard, res.Body)
	res.Body.Close()
	return res
}

// post sends a JSON POST with the header name/value pairs and returns the
// status and body.
func (p *process) post(t *testing.T, path, body string, headers ...string) (int, []byte) {
	t.Helper()
	req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, "http://"+p.addr+path, strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	for i := 0; i+1 < len(headers); i += 2 {
		req.Header.Set(headers[i], headers[i+1])
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	data, err := io.ReadAll(res.Body)
	if err != nil {
		t.Fatal(err)
	}
	return res.StatusCode, data
}

func (p *process) metricsRequest(t *testing.T, authorization, forwarded string) (int, string) {
	t.Helper()
	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, "http://"+p.addr+"/metrics", nil)
	if err != nil {
		t.Fatal(err)
	}
	if authorization != "" {
		req.Header.Set("Authorization", authorization)
	}
	if forwarded != "" {
		req.Header.Set("X-Forwarded-For", forwarded)
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	body, err := io.ReadAll(res.Body)
	if err != nil {
		t.Fatal(err)
	}
	return res.StatusCode, string(body)
}

func (p *process) metricsStatus(t *testing.T, authorization, forwarded string) int {
	t.Helper()
	code, _ := p.metricsRequest(t, authorization, forwarded)
	return code
}

func (p *process) scrape(t *testing.T, authorization string) string {
	t.Helper()
	code, body := p.metricsRequest(t, authorization, "")
	if code != http.StatusOK {
		t.Fatalf("/metrics = %d: %s", code, body)
	}
	return body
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

// shutdown stops the process with SIGTERM, requires a clean exit and returns
// its logs.
func (p *process) shutdown(t *testing.T) string {
	t.Helper()
	if err := p.cmd.Process.Signal(syscall.SIGTERM); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-p.exited:
		if err != nil {
			t.Fatalf("shutdown: %v\n%s", err, p.out.String())
		}
	case <-time.After(30 * time.Second):
		t.Fatalf("process did not stop\n%s", p.out.String())
	}
	return p.out.String()
}

func waitFor(t *testing.T, what string, done func() bool) {
	t.Helper()
	for deadline := time.Now().Add(20 * time.Second); !done(); time.Sleep(100 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s", what)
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

// deadAddr returns a local address where nothing answers: it hangs up on every
// connection until the test ends. Holding the port matters. Another program
// can take a port that is merely free, and a client then waits for its reply.
func deadAddr(t *testing.T) string {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { l.Close() })
	go func() {
		for {
			conn, err := l.Accept()
			if err != nil {
				return
			}
			conn.Close()
		}
	}()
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
