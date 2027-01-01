package installer_test

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/yhagus/kratos-craft/tests/support"
)

// An operation whose policy a developer forgot is denied to everyone, signed
// in or not, while declared operations keep working. The generated feature
// suite covers the same rule over gRPC.
func TestUndeclaredPolicy(t *testing.T) {
	requireDocker(t)
	dir := filepath.Join(t.TempDir(), "ledger")
	if out, err := exec.Command(support.BuildInstaller(t), dir, "--yes", "--no-git", "--no-install", "--transport", "http").CombinedOutput(); err != nil {
		t.Fatalf("create: %v\n%s", err, out)
	}
	const route = `    option (google.api.http) = {get: "/api/v1/auth/me"};` + "\n"
	replaceInProject(t, dir, "api/auth/v1/auth.proto", route+"    option (api.policy.v1.access) = {authenticated: true};\n", route)

	s := startCompose(t, dir, map[string]string{"postgres": "5432", "redis": "6379"})
	env := append(os.Environ(), "GOWORK=off", "HTTP_ADDR=127.0.0.1:0", "DB_ADDR="+s.ports["postgres"], "REDIS_ADDR="+s.ports["redis"])
	binary := filepath.Join(t.TempDir(), "server.exe")
	for _, args := range [][]string{{"make", "generate"}, {"make", "db-migrate"}, {"make", "db-seed"}, {"go", "build", "-o", binary, "./cmd/server"}} {
		cmd := exec.Command(args[0], args[1:]...)
		cmd.Dir, cmd.Env = dir, env
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("%v: %v\n%s", args, err, out)
		}
	}
	run := exec.Command(binary, "api")
	run.Dir, run.Env = dir, env
	var logs serverLog
	run.Stdout, run.Stderr = &logs, &logs
	if err := run.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = run.Process.Kill()
		_ = run.Wait() // reports the kill
	})
	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	defer cancel()
	base := "http://" + logs.waitAddr(t, ctx, "HTTP")
	waitStatus(t, base+"/readyz", http.StatusOK, time.Minute)

	token := login(t, dir, base)
	for _, tc := range []struct {
		name, path, token string
		status            int
		code              string
	}{
		{"declared operation, signed in", "sessions", token, http.StatusOK, ""},
		{"undeclared operation, anonymous", "me", "", http.StatusUnauthorized, "AUTH_UNAUTHENTICATED"},
		{"undeclared operation, signed in", "me", token, http.StatusForbidden, "AUTH_FORBIDDEN"},
	} {
		req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, base+"/api/v1/auth/"+tc.path, nil)
		if err != nil {
			t.Fatal(err)
		}
		if tc.token != "" {
			req.Header.Set("Authorization", "Bearer "+tc.token)
		}
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		var body struct{ ErrorCode string }
		if tc.code != "" {
			err = json.NewDecoder(res.Body).Decode(&body)
		}
		res.Body.Close()
		if err != nil || res.StatusCode != tc.status || body.ErrorCode != tc.code {
			t.Errorf("%s: GET %s = %d %q (%v), want %d %q", tc.name, tc.path, res.StatusCode, body.ErrorCode, err, tc.status, tc.code)
		}
	}
}
