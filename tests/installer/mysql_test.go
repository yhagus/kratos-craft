package installer_test

import (
	"context"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/yhagus/kratos-craft/tests/support"
)

// A MySQL project ships MySQL migrations, Compose service and settings,
// compiles with its feature suite from the shared checksums, and serves
// liveness while its database is unreachable.
func TestMySQLProject(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "ledger")
	out, err := exec.Command(support.BuildInstaller(t), dir, "--yes", "--no-git", "--no-install", "--module", "example.org/ledger", "--db", "mysql", "--orm", "gorm").CombinedOutput()
	if err != nil {
		t.Fatalf("create: %v\n%s", err, out)
	}
	if !strings.Contains(string(out), "db=mysql orm=gorm") {
		t.Errorf("review lacks db=mysql orm=gorm: %s", out)
	}
	for name, unwanted := range map[string]string{"compose.yaml": "postgres", "go.mod": "jackc/pgx", "README.md": "PostgreSQL"} {
		data, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil || strings.Contains(string(data), unwanted) {
			t.Errorf("%s mentions %s: %v", name, unwanted, err)
		}
	}

	checkOffline(t, dir)
}

// checkOffline vets and builds the project in dir from its shared checksums,
// then checks that it serves liveness while its database is unreachable.
func checkOffline(t *testing.T, dir string) {
	t.Helper()
	env := append(os.Environ(), "GOWORK=off", "CGO_ENABLED=0")
	vet := exec.Command("go", "vet", "-mod=readonly", "./...")
	vet.Dir = dir
	vet.Env = env
	if out, err := vet.CombinedOutput(); err != nil {
		t.Fatalf("vet: %v\n%s", err, out)
	}
	binary := filepath.Join(dir, "server.exe")
	build := exec.Command("go", "build", "-mod=readonly", "-o", binary, "./cmd/server")
	build.Dir = dir
	build.Env = env
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build: %v\n%s", err, out)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	run := exec.CommandContext(ctx, binary, "api")
	run.Dir = dir
	run.Env = []string{"APP_ENV=development", "HTTP_ADDR=127.0.0.1:0", "GRPC_ADDR=127.0.0.1:0", "DB_ADDR=127.0.0.1:0"}
	var logs serverLog
	run.Stdout, run.Stderr = &logs, &logs
	if err := run.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() {
		cancel()
		run.Wait()
	}()
	addr := logs.waitAddr(t, ctx, "HTTP")
	for path, want := range map[string]int{"/livez": http.StatusOK, "/readyz": http.StatusServiceUnavailable} {
		for {
			res, err := http.Get("http://" + addr + path)
			if err == nil {
				res.Body.Close()
				if res.StatusCode != want {
					t.Fatalf("%s: %d, want %d", path, res.StatusCode, want)
				}
				break
			}
			if ctx.Err() != nil {
				t.Fatalf("server did not start: %v", err)
			}
			time.Sleep(50 * time.Millisecond)
		}
	}
}
