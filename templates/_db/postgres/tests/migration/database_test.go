package migration_test

import (
	"bytes"
	"context"
	"encoding/json"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"example.com/starter/internal/biz"
	"example.com/starter/internal/conf"
	"example.com/starter/internal/data"

	"github.com/moby/moby/client"
	tc "github.com/testcontainers/testcontainers-go"
	"github.com/testcontainers/testcontainers-go/modules/postgres"
	"github.com/testcontainers/testcontainers-go/wait"
)

func TestDatabase(t *testing.T) {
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
	t.Cleanup(func() {
		if err := pg.Terminate(context.Background()); err != nil {
			t.Error(err)
		}
	})
	addr, err := pg.Endpoint(ctx, "")
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("APP_ENV", "test")
	t.Setenv("DB_ADDR", addr)
	t.Setenv("DB_PASSWORD", "test-pg-secret")
	t.Setenv("DB_NAME", "starter")
	t.Setenv("DB_USER", "starter")
	t.Setenv("DB_SSLMODE", "disable")
	t.Setenv("JWT_SECRET", "test-only-generated-project-migration-suite")
	t.Setenv("OUTBOX_ENCRYPTION_KEY", "fff80767a763047985c08028be3f4c7a488a049aee555e67d098934c15933163")
	t.Chdir("../..")
	run := func(target string) string {
		t.Helper()
		out, err := exec.CommandContext(ctx, "make", target).CombinedOutput()
		if err != nil {
			t.Fatalf("%s: %v %s", target, err, out)
		}
		return string(out)
	}
	migrations, err := filepath.Glob("migrations/*.sql")
	if err != nil || len(migrations) == 0 {
		t.Fatalf("no migrations: %v", err)
	}
	latest := filepath.Base(migrations[len(migrations)-1])
	status := func(want string) {
		t.Helper()
		out := run("db-status")
		if !strings.Contains(out, want+" "+latest) {
			t.Fatal(out)
		}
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
	t.Setenv("REDIS_ADDR", redisAddr)
	t.Setenv("DOCS_ENABLED", "true")
	checkServer(t, pg, redis, false)
	t.Run("explicit cache", func(t *testing.T) {
		r := data.OpenRedis(redisAddr)
		defer r.Close()
		testCache(t, r)
	})
	status("pending")
	run("db-migrate")
	run("db-migrate")
	status("applied")
	run("db-rollback")
	status("pending")
	run("db-migrate")
	status("applied")

	t.Setenv("SEED_ADMIN_EMAIL", " Admin@Example.Test ")
	t.Setenv("SEED_ADMIN_PASSWORD", "test-admin-secret")
	testSeed(t, run)
	checkServer(t, pg, redis, true)
	t.Run("browser and abuse controls", func(t *testing.T) { testSecurity(t, redis) })

	t.Run("failed grants roll back role", testRoleTransaction)
}

func testRoleTransaction(t *testing.T) {
	cfg, err := conf.Load()
	if err != nil {
		t.Fatal(err)
	}
	pool, err := data.Open(cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	store, err := data.NewStore(pool)
	if err != nil {
		t.Fatal(err)
	}
	roles := biz.RoleUseCase{Store: store}
	if _, err := roles.Create(t.Context(), "auditor", "", []string{"users:read", "users:read"}); err == nil {
		t.Fatal("duplicate grant accepted")
	}
	if _, err := roles.Create(t.Context(), "auditor", "", []string{"users:read"}); err != nil {
		t.Fatalf("failed write left a role behind: %v", err)
	}
	if _, err := roles.Create(t.Context(), "auditor", "", nil); err == nil {
		t.Fatal("duplicate role accepted")
	}
}

func checkServer(t *testing.T, pg, redis tc.Container, seeded bool) {
	// Generous limits keep the shared scenarios clear of throttling; security_test.go covers the defaults.
	addr, rpcAddr, stop := startServer(t, "THROTTLE_LIMIT=100000", "AUTH_THROTTLE_LOGIN=100000/1m")
	ctx, cancel := context.WithTimeout(t.Context(), 45*time.Second)
	defer cancel()
	var secrets []string
	defer func() {
		logs := stop()
		for _, secret := range secrets {
			if secret != "" && strings.Contains(logs, secret) {
				t.Error("server logged credentials")
			}
		}
	}()
	docker, err := tc.NewDockerClientWithOpts(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer docker.Close()
	probe := func(t *testing.T, path string, want int) {
		t.Helper()
		deadline := time.Now().Add(8 * time.Second)
		for {
			req, err := http.NewRequestWithContext(ctx, "GET", "http://"+addr+path, nil)
			if err != nil {
				t.Fatal(err)
			}
			res, err := http.DefaultClient.Do(req)
			if err == nil {
				var body struct{ ErrorCode string }
				if want == 503 && res.StatusCode == 503 {
					err = json.NewDecoder(res.Body).Decode(&body)
				}
				res.Body.Close()
				if res.StatusCode == want && (want != 503 || body.ErrorCode == "SERVICE_UNAVAILABLE") {
					return
				}
				if want == 503 || time.Now().After(deadline) {
					t.Fatalf("%s: want %d, got %d %q %v", path, want, res.StatusCode, body.ErrorCode, err)
				}
			} else if time.Now().After(deadline) {
				t.Fatalf("%s: %v", path, err)
			}
			time.Sleep(100 * time.Millisecond)
		}
	}
	probe(t, "/health", 200)
	probe(t, "/readyz", 200)
	var token string
	if seeded {
		token, secrets = testAuth(t, "http://"+addr, rpcAddr, redis)
	}
	for name, dep := range map[string]tc.Container{"postgres": pg, "redis": redis} {
		t.Run(name+" outage", func(t *testing.T) {
			if _, err := docker.ContainerPause(ctx, dep.GetContainerID(), client.ContainerPauseOptions{}); err != nil {
				t.Fatal(err)
			}
			defer func() {
				if _, err := docker.ContainerUnpause(ctx, dep.GetContainerID(), client.ContainerUnpauseOptions{}); err != nil {
					t.Fatal(err)
				}
			}()
			if seeded {
				authHTTP(t, "http://"+addr, "GET", "me", "", token, 503, "SERVICE_UNAVAILABLE")
				return
			}
			probe(t, "/health", 503)
			probe(t, "/readyz", 503)
			probe(t, "/livez", 200)
			probe(t, "/openapi.json", 200)
		})
		probe(t, "/health", 200)
		probe(t, "/readyz", 200)
	}
}

func testCache(t *testing.T, cache biz.Cache) {
	ctx := t.Context()
	check := func(want string, found bool) {
		t.Helper()
		value, ok, err := cache.Get(ctx, "key")
		if err != nil || ok != found || string(value) != want {
			t.Fatalf("get: %q %t %v", value, ok, err)
		}
	}
	check("", false)
	if err := cache.Set(ctx, "key", []byte("value"), time.Minute); err != nil {
		t.Fatal(err)
	}
	check("value", true)
	if err := cache.Delete(ctx, "key"); err != nil {
		t.Fatal(err)
	}
	check("", false)
	if err := cache.Set(ctx, "key", []byte("temporary"), time.Minute); err != nil {
		t.Fatal(err)
	}
	if err := cache.Expire(ctx, "key", 50*time.Millisecond); err != nil {
		t.Fatal(err)
	}
	time.Sleep(100 * time.Millisecond)
	check("", false)
}

// startServer builds and runs the server with the test environment plus env,
// waits until it is live, and stops it when the test ends. stop ends the
// process early and returns its combined output.
func startServer(t *testing.T, env ...string) (addr, rpcAddr string, stop func() string) {
	t.Helper()
	binary := filepath.Join(t.TempDir(), "server.exe")
	if out, err := exec.CommandContext(t.Context(), "go", "build", "-o", binary, "./cmd/server").CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	addr, rpcAddr = freeAddr(t), freeAddr(t)
	ctx, cancel := context.WithCancel(context.Background())
	cmd := exec.CommandContext(ctx, binary)
	cmd.Env = append(os.Environ(), "HTTP_ADDR="+addr, "GRPC_ADDR="+rpcAddr)
	cmd.Env = append(cmd.Env, env...)
	var logs bytes.Buffer
	cmd.Stdout, cmd.Stderr = &logs, &logs
	if err := cmd.Start(); err != nil {
		cancel()
		t.Fatal(err)
	}
	var once sync.Once
	stop = func() string {
		once.Do(func() {
			cancel()
			cmd.Wait()
		})
		return logs.String()
	}
	t.Cleanup(func() { stop() })
	for deadline := time.Now().Add(15 * time.Second); ; time.Sleep(100 * time.Millisecond) {
		res, err := http.Get("http://" + addr + "/livez")
		if err == nil {
			res.Body.Close()
			if res.StatusCode == http.StatusOK {
				return addr, rpcAddr, stop
			}
		}
		if time.Now().After(deadline) {
			t.Fatalf("server did not start: %v\n%s", err, stop())
		}
	}
}

func freeAddr(t *testing.T) string {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	return listener.Addr().String()
}
