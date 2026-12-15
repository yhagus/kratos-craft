package installer_test

import (
	"context"
	"encoding/json"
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
	if !strings.HasPrefix(string(contents), "module example.org/acme/accounts\n") || !strings.Contains(string(contents), "github.com/go-kratos/kratos/v3 v3.0.0") {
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

	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := listener.Addr().String()
	listener.Close()
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	run := exec.CommandContext(ctx, binary)
	run.Dir = dir
	run.Env = append(os.Environ(), "PATH=", "HTTP_ADDR="+addr, "GRPC_ADDR=127.0.0.1:0")
	run.Stderr = os.Stderr
	if err := run.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { cancel(); run.Wait() }()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://"+addr+"/health", nil)
	if err != nil {
		t.Fatal(err)
	}
	for {
		res, err := http.DefaultClient.Do(req)
		if err == nil {
			defer res.Body.Close()
			var health struct{ Status string }
			if err := json.NewDecoder(res.Body).Decode(&health); err != nil {
				t.Fatal(err)
			}
			if res.StatusCode != 200 || health.Status != "ok" {
				t.Fatalf("health: %d %+v", res.StatusCode, health)
			}
			return
		}
		if ctx.Err() != nil {
			t.Fatalf("health: %v", err)
		}
		time.Sleep(50 * time.Millisecond)
	}
}
