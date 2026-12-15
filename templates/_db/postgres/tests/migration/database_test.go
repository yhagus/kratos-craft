package migration_test

import (
	"context"
	"net"
	"net/http"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"example.com/starter/internal/biz"
	"example.com/starter/internal/conf"
	"example.com/starter/internal/data"

	"github.com/testcontainers/testcontainers-go/modules/postgres"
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
	checkFreshServer(t)
	status("pending")
	run("db-migrate")
	run("db-migrate")
	status("applied")
	run("db-rollback")
	status("pending")
	run("db-migrate")
	status("applied")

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
	if _, err := roles.Create(t.Context(), "auditor", []string{"users:read", "users:read"}); err == nil {
		t.Fatal("duplicate grant accepted")
	}
	if _, err := roles.Create(t.Context(), "auditor", []string{"users:read"}); err != nil {
		t.Fatalf("failed write left a role behind: %v", err)
	}
	if _, err := roles.Create(t.Context(), "auditor", nil); err == nil {
		t.Fatal("duplicate role accepted")
	}
}

func checkFreshServer(t *testing.T) {
	binary := filepath.Join(t.TempDir(), "server.exe")
	if out, err := exec.CommandContext(t.Context(), "go", "build", "-o", binary, "./cmd/server").CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := listener.Addr().String()
	listener.Close()
	t.Setenv("HTTP_ADDR", addr)
	t.Setenv("GRPC_ADDR", "127.0.0.1:0")
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, binary)
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { cancel(); cmd.Wait() }()
	req, err := http.NewRequestWithContext(ctx, "GET", "http://"+addr+"/health", nil)
	if err != nil {
		t.Fatal(err)
	}
	for ctx.Err() == nil {
		res, err := http.DefaultClient.Do(req)
		if err == nil {
			res.Body.Close()
			if res.StatusCode != 200 {
				t.Fatalf("health before migration: %s", res.Status)
			}
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatal("server did not start")
}
