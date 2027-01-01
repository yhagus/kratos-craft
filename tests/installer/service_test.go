package installer_test

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"testing"
	"time"

	generated "github.com/yhagus/kratos-craft/templates/_base/tests/support"
	"github.com/yhagus/kratos-craft/tests/support"
)

// Let the server bind its own ports. Read them with the same synchronized
// log reader that the generated feature suites use.
type serverLog struct{ generated.ServerLog }

func (l *serverLog) waitAddr(t *testing.T, ctx context.Context, transport string) string {
	t.Helper()
	for {
		if addr := l.Addr(transport); addr != "" {
			return addr
		}
		select {
		case <-ctx.Done():
			t.Fatalf("waiting for %s listener: %v\n%s", transport, ctx.Err(), l.String())
		case <-time.After(25 * time.Millisecond):
		}
	}
}

func TestStandaloneService(t *testing.T) {
	parent := t.TempDir()
	create := exec.Command(support.BuildInstaller(t), "billing-api", "--yes", "--no-git", "--no-install", "--module", "example.org/acme/accounts")
	create.Dir = parent
	if out, err := create.CombinedOutput(); err != nil {
		t.Fatalf("create: %v\n%s", err, out)
	}
	dir := filepath.Join(parent, "billing-api")
	contents, err := os.ReadFile(filepath.Join(dir, "go.mod"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(string(contents), "module example.org/acme/accounts\n") {
		t.Fatalf("unexpected go.mod: %s", contents)
	}
	main, err := os.ReadFile(filepath.Join(dir, "cmd", "server", "main.go"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(main), `"billing-api"`) {
		t.Fatalf("missing application name: %s", main)
	}

	binary := filepath.Join(dir, "server.exe")
	build := exec.Command("go", "build", "-mod=readonly", "-o", binary, "./cmd/server")
	build.Dir = dir
	build.Env = append(os.Environ(), "GOWORK=off", "CGO_ENABLED=0")
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("standalone build: %v\n%s", err, out)
	}

	const jwt = "b06192ceb489f99f9ece6d40928dd448c3586c4642b02b347ceba70b40ff9ee3"
	credentials := []string{"JWT_SECRET=" + jwt, "OUTBOX_ENCRYPTION_KEY=fff80767a763047985c08028be3f4c7a488a049aee555e67d098934c15933163", "DB_PASSWORD=One-private-password"}
	// Production refuses the development defaults in configs/config.yaml, so
	// production runs replace them with deployment values.
	deployment := []string{"DB_SSLMODE=require", "WEB_APP_URL=https://app.acme.internal", "CORS_ORIGINS=https://app.acme.internal", "SMTP_ADDR=smtp.acme.internal:587", "MAIL_FROM=Accounts <no-reply@acme.internal>"}
	for _, tc := range []struct{ key, value string }{
		{"APP_ENV", "private-invalid"},
		{"JWT_SECRET", ""},
		{"JWT_SECRET", "private-short"},
		{"JWT_SECRET", "0123456789abcdef0123456789abcdef"},
		{"JWT_SECRET", "replace-me-with-an-actual-random-secret"},
		{"OUTBOX_ENCRYPTION_KEY", "invalid-private-key"},
		{"OUTBOX_ENCRYPTION_KEY", jwt},
		{"OUTBOX_ENCRYPTION_KEY", strings.Repeat("01", 32)},
		{"DB_PASSWORD", "postgres"},
		{"CSRF_ENABLED", "private-invalid"},
		{"TRUST_PROXY", "private-invalid"},
		{"CORS_ORIGINS", "private-invalid"},
		{"AUTH_THROTTLE_LOGIN", "private-invalid"},
		{"THROTTLE_LIMIT", "0"},
		{"REQUEST_TIMEOUT", "0s"},
		{"REQUEST_TIMEOUT", "1500ms"},
		{"LOG_LEVEL", "private-invalid"},
		{"HTTP_ADDR", "private-invalid"},
		{"DB_SSLMODE", "disable"},
		{"WEB_APP_URL", "http://localhost:3000"},
		{"CORS_ORIGINS", "https://app.acme.internal,http://127.0.0.1:3000"},
		{"SMTP_ADDR", "127.0.0.1:1025"},
		{"MAIL_FROM", "Starter <no-reply@example.test>"},
		{"SEED_ADMIN_EMAIL", "admin@example.test"},
	} {
		t.Run("reject "+tc.key, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
			defer cancel()
			cmd := exec.CommandContext(ctx, binary)
			cmd.Dir = dir
			cmd.Env = append([]string{"APP_ENV=production", "HTTP_ADDR=127.0.0.1:0", "GRPC_ADDR=127.0.0.1:0"}, credentials...)
			cmd.Env = append(cmd.Env, deployment...)
			cmd.Env = append(cmd.Env, "DB_ADDR=db.acme.internal:5432")
			cmd.Env = append(cmd.Env, tc.key+"="+tc.value)
			out, err := cmd.CombinedOutput()
			if err == nil || ctx.Err() != nil || !strings.Contains(string(out), tc.key) || strings.Contains(string(out), "private") || strings.Contains(string(out), jwt) {
				t.Fatalf("expected safe startup rejection, got %v: %s", err, out)
			}
		})
	}
	for _, mode := range []string{"development", "test", "production"} {
		t.Run(mode, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
			defer cancel()
			run := exec.CommandContext(ctx, binary)
			run.Dir = dir
			run.Env = []string{"APP_ENV=" + mode, "DB_ADDR=127.0.0.1:0", "GRPC_ADDR=127.0.0.1:0"}
			if mode == "development" {
				if err := os.WriteFile(filepath.Join(dir, ".env"), []byte("HTTP_ADDR=127.0.0.1:0\nGRPC_ADDR=invalid\nLOG_LEVEL=debug\n"), 0600); err != nil {
					t.Fatal(err)
				}
			} else {
				run.Env = append(run.Env, "HTTP_ADDR=127.0.0.1:0")
				run.Env = append(run.Env, credentials...)
			}
			if mode == "production" {
				run.Env = append(run.Env, deployment...)
			}
			var logs serverLog
			run.Stderr = &logs
			run.Stdout = &logs
			if err := run.Start(); err != nil {
				t.Fatal(err)
			}
			defer func() {
				if run.ProcessState == nil {
					cancel()
					run.Wait()
				}
			}()
			addr := logs.waitAddr(t, ctx, "HTTP")
			grpcAddr := logs.waitAddr(t, ctx, "gRPC")
			req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://"+addr+"/health", nil)
			if err != nil {
				t.Fatal(err)
			}
			for {
				res, err := http.DefaultClient.Do(req)
				if err == nil {
					defer res.Body.Close()
					var health struct{ ErrorCode string }
					if err := json.NewDecoder(res.Body).Decode(&health); err != nil {
						t.Fatal(err)
					}
					if res.StatusCode != 503 || health.ErrorCode != "SERVICE_UNAVAILABLE" {
						t.Fatalf("health: %d %+v", res.StatusCode, health)
					}
					break
				}
				if ctx.Err() != nil {
					t.Fatalf("health: %v", err)
				}
				time.Sleep(50 * time.Millisecond)
			}

			for path, want := range map[string]int{"/livez": 200, "/readyz": 503} {
				req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://"+addr+path, nil)
				if err != nil {
					t.Fatal(err)
				}
				res, err := http.DefaultClient.Do(req)
				if err != nil {
					t.Fatal(err)
				}
				res.Body.Close()
				if res.StatusCode != want {
					t.Errorf("%s: got %d, want %d", path, res.StatusCode, want)
				}
			}
			if mode == "development" {
				source, err := filepath.Abs("testdata/client.go")
				if err != nil {
					t.Fatal(err)
				}
				client := exec.CommandContext(ctx, "go", "run", "-mod=readonly", source, grpcAddr)
				client.Dir = dir
				if out, err := client.CombinedOutput(); err != nil {
					t.Fatalf("grpc: %v %s", err, out)
				}
			}
			for path, marker := range map[string]string{"/docs": "swagger-ui-bundle.js", "/docs/swagger-initializer.js": "/openapi.json", "/openapi.json": `"/health"`} {
				req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://"+addr+path, nil)
				if err != nil {
					t.Fatal(err)
				}
				res, err := http.DefaultClient.Do(req)
				if err != nil {
					t.Fatal(err)
				}
				body, err := io.ReadAll(res.Body)
				res.Body.Close()
				if err != nil {
					t.Fatal(err)
				}
				if mode == "production" {
					if res.StatusCode != 404 {
						t.Errorf("production exposed %s: %d", path, res.StatusCode)
					}
					continue
				}
				if res.StatusCode != 200 || !bytes.Contains(body, []byte(marker)) || (path == "/openapi.json" && !json.Valid(body)) {
					t.Errorf("invalid %s: %d %.300s", path, res.StatusCode, body)
				}
			}
			if runtime.GOOS == "windows" {
				return
			}
			if mode == "production" {
				drainRequest(t, run, addr)
			} else if err := run.Process.Signal(syscall.SIGTERM); err != nil {
				t.Fatal(err)
			}
			if err := run.Wait(); err != nil {
				t.Fatalf("shutdown: %v %s", err, logs.String())
			}
			if strings.Contains(logs.String(), jwt) || strings.Contains(logs.String(), "private") {
				t.Fatalf("credentials in logs: %s", logs.String())
			}
			switch mode {
			case "development":
				if !strings.Contains(logs.String(), "level=DEBUG") || !strings.Contains(logs.String(), "environment=development") {
					t.Fatalf("development logs: %s", logs.String())
				}
			case "test":
				if strings.Contains(logs.String(), "DEBUG") || !strings.Contains(logs.String(), "environment=test") {
					t.Fatalf("test logs: %s", logs.String())
				}
			case "production":
				for line := range strings.Lines(logs.String()) {
					if !json.Valid([]byte(line)) {
						t.Fatalf("non-JSON production log: %s", line)
					}
				}
				if !strings.Contains(logs.String(), `"environment":"production"`) {
					t.Fatal(logs.String())
				}
			}
		})
	}
}

func drainRequest(t *testing.T, run *exec.Cmd, addr string) {
	t.Helper()
	conn, err := net.DialTimeout("tcp", addr, time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	conn.SetDeadline(time.Now().Add(5 * time.Second))
	// Leave a request body in flight while shutdown closes the listener.
	if _, err := fmt.Fprint(conn, "GET /health HTTP/1.1\r\nHost: localhost\r\nContent-Length: 2\r\n\r\na"); err != nil {
		t.Fatal(err)
	}
	time.Sleep(50 * time.Millisecond)
	if err := run.Process.Signal(syscall.SIGTERM); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(3 * time.Second)
	for {
		probe, err := net.DialTimeout("tcp", addr, time.Second)
		if err != nil {
			break
		}
		probe.Close()
		if time.Now().After(deadline) {
			t.Fatal("listener still accepting requests")
		}
		time.Sleep(10 * time.Millisecond)
	}
	if _, err := fmt.Fprint(conn, "b"); err != nil {
		t.Fatal(err)
	}
	res, err := http.ReadResponse(bufio.NewReader(conn), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	var health struct{ ErrorCode string }
	if err := json.NewDecoder(res.Body).Decode(&health); err != nil || health.ErrorCode != "SERVICE_UNAVAILABLE" {
		t.Fatalf("interrupted health request: %v %v", health, err)
	}
}
