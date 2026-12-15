package installer_test

import (
	"context"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/yhagus/kratos-craft/tests/support"
)

// An HTTP-only project keeps its Protobuf definitions and HTTP API but links
// no gRPC server, so it cannot open a gRPC listener.
func TestHTTPOnlyService(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "notes")
	out, err := exec.Command(support.BuildInstaller(t), dir, "--yes", "--no-git", "--no-install", "--module", "example.org/notes", "--transport", "http").CombinedOutput()
	if err != nil {
		t.Fatalf("create: %v\n%s", err, out)
	}
	if !strings.Contains(string(out), "transport=http") {
		t.Errorf("review lacks transport=http: %s", out)
	}
	for _, name := range []string{"api/auth/v1/auth.proto", "api/auth/v1/auth_http.pb.go", "internal/server/openapi.swagger.json"} {
		if _, err := os.Stat(filepath.Join(dir, name)); err != nil {
			t.Errorf("missing %s: %v", name, err)
		}
	}
	if _, err := os.Stat(filepath.Join(dir, "internal/server/grpc.go")); !os.IsNotExist(err) {
		t.Errorf("internal/server/grpc.go generated: %v", err)
	}
	for name, unwanted := range map[string]string{"configs/config.yaml": "GRPC_ADDR", "README.md": "gRPC server"} {
		data, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil || strings.Contains(string(data), unwanted) {
			t.Errorf("%s mentions %s: %v", name, unwanted, err)
		}
	}

	deps := exec.Command("go", "list", "-mod=readonly", "-deps", "./cmd/server")
	deps.Dir = dir
	deps.Env = append(os.Environ(), "GOWORK=off")
	list, err := deps.CombinedOutput()
	if err != nil {
		t.Fatalf("go list: %v\n%s", err, list)
	}
	if strings.Contains(string(list), "github.com/go-kratos/kratos/v3/transport/grpc\n") {
		t.Error("server links the Kratos gRPC transport")
	}

	binary := filepath.Join(dir, "server.exe")
	build := exec.Command("go", "build", "-mod=readonly", "-o", binary, "./cmd/server")
	build.Dir = dir
	build.Env = append(os.Environ(), "GOWORK=off", "CGO_ENABLED=0")
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build: %v\n%s", err, out)
	}
	addr, rpcAddr := freeAddr(t), freeAddr(t)
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	run := exec.CommandContext(ctx, binary, "api")
	run.Dir = dir
	run.Env = []string{"APP_ENV=development", "HTTP_ADDR=" + addr, "GRPC_ADDR=" + rpcAddr, "DB_ADDR=127.0.0.1:0"}
	if err := run.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() {
		cancel()
		run.Wait()
	}()
	for {
		res, err := http.Get("http://" + addr + "/livez")
		if err == nil {
			res.Body.Close()
			if res.StatusCode != http.StatusOK {
				t.Fatalf("/livez: %d", res.StatusCode)
			}
			break
		}
		if ctx.Err() != nil {
			t.Fatalf("server did not start: %v", err)
		}
		time.Sleep(50 * time.Millisecond)
	}
	if conn, err := net.DialTimeout("tcp", rpcAddr, time.Second); err == nil {
		conn.Close()
		t.Errorf("%s accepts connections", rpcAddr)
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
