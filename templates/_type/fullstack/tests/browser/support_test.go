//go:build unix

package browser_test

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	tc "github.com/testcontainers/testcontainers-go"
	"github.com/testcontainers/testcontainers-go/wait"

	"example.com/starter/tests/support"
)

const (
	// results holds what failed specs leave behind, a directory per group.
	results = "web/test-results"

	adminEmail    = "admin@acme.internal"
	adminPassword = "test-admin-secret"

	// startLimit is how long a server may take to answer its first request.
	startLimit = 30 * time.Second
	// stopLimit is how long a process may take to end before it is killed.
	stopLimit = 10 * time.Second
	// cleanupTime is kept free before the timeout of go test, which ends the
	// process without cleaning up.
	cleanupTime = 30 * time.Second
)

// app is the web application, served from a fresh static build, with what the
// API needs to run: a migrated and seeded database, Redis and Mailpit.
type app struct {
	// ctx ends when the run is interrupted or about to time out.
	ctx        context.Context
	server     string // the built server binary
	apiPort    *port
	webURL     string
	apiURL     string
	mailpitURL string
}

// setup checks the web tools first, then starts the infrastructure, builds
// both applications and serves the web build. The browser treats localhost and
// 127.0.0.1 as different sites, so both origins use localhost.
func setup(t *testing.T) *app {
	t.Helper()
	a := &app{ctx: interruptible(t)}
	// pnpm installs outdated dependencies before it runs a script by default.
	t.Setenv("pnpm_config_verify_deps_before_run", "error")
	a.run(t, "sh", "scripts/web-tools.sh", "The browser tests", "chromium")
	if err := os.RemoveAll(results); err != nil {
		t.Fatal(err)
	}

	db := support.StartDatabase(t)
	redis, err := tc.Run(a.ctx, "redis:7-alpine", tc.WithExposedPorts("6379/tcp"), tc.WithWaitStrategy(wait.ForLog("Ready to accept connections")))
	tc.CleanupContainer(t, redis)
	if err != nil {
		t.Fatal(err)
	}
	redisAddr, err := redis.Endpoint(a.ctx, "")
	if err != nil {
		t.Fatal(err)
	}
	mailpit, err := tc.Run(a.ctx, "axllent/mailpit:v1.28", tc.WithExposedPorts("1025/tcp", "8025/tcp"),
		tc.WithWaitStrategy(wait.ForHTTP("/livez").WithPort("8025/tcp")))
	tc.CleanupContainer(t, mailpit)
	if err != nil {
		t.Fatal(err)
	}
	smtpAddr, err := mailpit.PortEndpoint(a.ctx, "1025/tcp", "")
	if err != nil {
		t.Fatal(err)
	}
	if a.mailpitURL, err = mailpit.PortEndpoint(a.ctx, "8025/tcp", "http"); err != nil {
		t.Fatal(err)
	}

	webPort := reservePort(t)
	a.apiPort = reservePort(t)
	a.webURL, a.apiURL = "http://localhost:"+webPort.number, "http://localhost:"+a.apiPort.number
	for key, value := range db.Env {
		t.Setenv(key, value)
	}
	// Both optional protections are on whatever the project's defaults are,
	// and no throttle stops the many requests from one address.
	for key, value := range map[string]string{
		"APP_ENV": "test", "REDIS_ADDR": redisAddr, "SMTP_ADDR": smtpAddr,
		"JWT_SECRET":            "test-only-generated-project-browser-suite",
		"OUTBOX_ENCRYPTION_KEY": "91c4e7a05d3b8f2619e0c7d4a5b6382f70e1d2c3b4a5968778695a4b3c2d1e0f",
		"WEB_APP_URL":           a.webURL, "CORS_ORIGINS": a.webURL,
		"SEED_ADMIN_EMAIL": adminEmail, "SEED_ADMIN_PASSWORD": adminPassword,
		"EMAIL_VERIFICATION_ENABLED": "true", "CSRF_ENABLED": "true",
		"THROTTLE_LIMIT": "100000", "AUTH_THROTTLE_REGISTER": "1000/1m", "AUTH_THROTTLE_LOGIN": "1000/1m",
		"AUTH_THROTTLE_MAIL": "1000/1m", "AUTH_THROTTLE_RESET": "1000/1m",
	} {
		t.Setenv(key, value)
	}
	a.run(t, "make", "db-migrate")
	a.run(t, "make", "db-seed")
	a.server = filepath.Join(t.TempDir(), "server")
	a.run(t, "go", "build", "-o", a.server, "./cmd/server")
	a.serveWeb(t, webPort)
	return a
}

// serveWeb builds the web application for the address of the API and serves
// the result until t ends. It removes the earlier build first, so a failed one
// cannot leave it in place, and its own at the end, because nobody should
// deploy files that call the API of a finished test.
func (a *app) serveWeb(t *testing.T, on *port) {
	t.Helper()
	removeBuild := func() {
		if err := os.RemoveAll("web/.output"); err != nil {
			t.Error(err)
		}
	}
	removeBuild()
	t.Cleanup(removeBuild)
	t.Setenv("NUXT_PUBLIC_API_BASE_URL", a.apiURL)
	a.run(t, "pnpm", "--dir", "web", "build")

	on.release(t)
	var log buffer
	server := start(t, &log, []string{"HOST=127.0.0.1"}, "pnpm", "--dir", "web", "serve:static", on.number)
	a.waitUntilServed(t, server, &log, a.webURL)
}

// serveAPI runs the API and the worker with the settings of g, on the address
// the web application was built for, until t ends.
func (a *app) serveAPI(t *testing.T, g group) {
	t.Helper()
	var log buffer
	t.Cleanup(func() {
		if !t.Failed() {
			return
		}
		file := filepath.Join(results, g.name, "api.log")
		if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(file, []byte(log.String()), 0o644); err != nil {
			t.Fatal(err)
		}
		t.Logf("API log: %s", file)
	})
	a.apiPort.release(t)
	env := append([]string{"HTTP_ADDR=127.0.0.1:" + a.apiPort.number, "GRPC_ADDR=127.0.0.1:0"}, g.settings...)
	server := start(t, &log, env, a.server)
	a.waitUntilServed(t, server, &log, a.apiURL+"/health")
}

// runSpecs runs the specs of g. Playwright's report is part of the output of t.
func (a *app) runSpecs(t *testing.T, g group) {
	t.Helper()
	specs := start(t, t.Output(), []string{
		"E2E_WEB_URL=" + a.webURL, "E2E_API_URL=" + a.apiURL, "E2E_MAILPIT_URL=" + a.mailpitURL,
		"E2E_ADMIN_EMAIL=" + adminEmail, "E2E_ADMIN_PASSWORD=" + adminPassword,
	}, "pnpm", "--dir", "web", "test:e2e", "--output="+filepath.Base(results)+"/"+g.name, g.specs)
	if err := specs.wait(a.ctx); err != nil {
		t.Errorf("browser specs: %v. Traces of failed specs are in %s/%s", err, results, g.name)
	}
}

// waitUntilServed waits until url answers 200, or fails with the log of the
// server.
func (a *app) waitUntilServed(t *testing.T, server *process, log *buffer, url string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(a.ctx, startLimit)
	defer cancel()
	for {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
		if err != nil {
			t.Fatal(err)
		}
		res, err := http.DefaultClient.Do(req)
		if err == nil {
			res.Body.Close()
			if res.StatusCode == http.StatusOK {
				return
			}
			err = errors.New(res.Status)
		}
		select {
		case <-server.done:
			t.Fatalf("the server for %s ended: %v\n%s", url, server.err, log)
		case <-ctx.Done():
			t.Fatalf("%s: %v, last answer: %v\n%s", url, context.Cause(ctx), err, log)
		case <-time.After(100 * time.Millisecond):
		}
	}
}

// run executes a program to its end and stops the test when it fails.
func (a *app) run(t *testing.T, name string, args ...string) {
	t.Helper()
	var out buffer
	if err := start(t, &out, nil, name, args...).wait(a.ctx); err != nil {
		t.Fatalf("%s %s: %v\n%s", name, strings.Join(args, " "), err, &out)
	}
}

// interruptible returns a context that ends on Ctrl+C, on termination and
// shortly before go test times out. The test then fails and cleans up, instead
// of leaving processes behind.
func interruptible(t *testing.T) context.Context {
	t.Helper()
	ctx, stop := signal.NotifyContext(t.Context(), os.Interrupt, syscall.SIGTERM, syscall.SIGHUP)
	t.Cleanup(stop)
	if deadline, ok := t.Deadline(); ok {
		var cancel context.CancelFunc
		ctx, cancel = context.WithDeadlineCause(ctx, deadline.Add(-cleanupTime), errors.New("go test is about to time out"))
		t.Cleanup(cancel)
	}
	return ctx
}

// process is a program in a process group of its own, so that stopping it
// also stops what it started, such as Node.js below pnpm.
type process struct {
	cmd *exec.Cmd
	// done closes once the whole group has ended. err is the program's result
	// and may be read after that.
	done chan struct{}
	err  error
}

// start runs a program with env added to the environment. It ends with t at
// the latest.
func start(t *testing.T, out io.Writer, env []string, name string, args ...string) *process {
	t.Helper()
	p := &process{cmd: exec.Command(name, args...), done: make(chan struct{})}
	p.cmd.Env = append(p.cmd.Environ(), env...)
	p.cmd.Stdout, p.cmd.Stderr = out, out
	p.cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	p.cmd.WaitDelay = stopLimit // for a child that keeps the output open
	if err := p.cmd.Start(); err != nil {
		t.Fatal(err)
	}
	go func() {
		p.err = p.cmd.Wait()
		p.endGroup()
		close(p.done)
	}()
	t.Cleanup(p.stop)
	return p
}

// wait returns the result of the program, or stops it when ctx ends.
func (p *process) wait(ctx context.Context) error {
	select {
	case <-p.done:
		return p.err
	case <-ctx.Done():
		p.stop()
		return context.Cause(ctx)
	}
}

func (p *process) stop() {
	select {
	case <-p.done:
	default:
		p.endGroup()
		<-p.done
	}
}

// endGroup asks every process of the group to end and kills those that do not.
func (p *process) endGroup() {
	group := -p.cmd.Process.Pid
	deadline := time.Now().Add(stopLimit)
	for err := syscall.Kill(group, syscall.SIGTERM); err == nil; err = syscall.Kill(group, 0) {
		if time.Now().After(deadline) {
			_ = syscall.Kill(group, syscall.SIGKILL)
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// port is a free port that no other process can take before it is released.
type port struct {
	number   string
	listener net.Listener // nil once released
}

func reservePort(t *testing.T) *port {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	_, number, err := net.SplitHostPort(l.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	p := &port{number: number, listener: l}
	t.Cleanup(func() { p.release(t) })
	return p
}

// release frees the port for the server that is about to listen on it.
func (p *port) release(t *testing.T) {
	t.Helper()
	if p.listener == nil {
		return
	}
	if err := p.listener.Close(); err != nil {
		t.Fatal(err)
	}
	p.listener = nil
}

// buffer collects the output of a program that may still be writing.
type buffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *buffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *buffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}
