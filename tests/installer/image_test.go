package installer_test

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/yhagus/kratos-craft/tests/support"
)

// persistence lists the database and access pairings whose images are
// smoke-tested. Add a row as each pairing becomes selectable; testdata/outbox.go
// must build against its data package.
var persistence = []struct {
	db, orm string
	// service and port name the Compose database the smoke test publishes
	// to reach the outbox from the host.
	service, port string
	// container is the database address inside the Compose network.
	container string
}{
	{db: "postgres", orm: "gorm", service: "postgres", port: "5432", container: "postgres:5432"},
}

// Dependencies inside the Compose network, shared by every pairing.
var containerAddresses = []string{"REDIS_ADDR=redis:6379", "SMTP_ADDR=mailpit:1025"}

const smokeModule = "example.org/smoke"

// The production image starts the API and the worker as separate containers
// against Compose dependencies, runs explicit migrations and seeding, serves
// a sign-in, delivers mail to Mailpit, stops cleanly on SIGTERM and refuses
// insecure settings.
func TestProductionImage(t *testing.T) {
	requireDocker(t)
	installer := support.BuildInstaller(t)
	for _, p := range persistence {
		t.Run(p.db+"-"+p.orm, func(t *testing.T) {
			t.Parallel()
			dir := generateSmokeProject(t, installer, "local", p.db, p.orm)
			s := startCompose(t, dir, map[string]string{p.service: p.port, "mailpit": "8025"})
			image := "kratos-craft-smoke:" + s.project
			docker(t, dir, "build", "-q", "-t", image, ".")
			t.Cleanup(func() { exec.Command("docker", "rmi", "-f", image).Run() })

			missing, err := exec.Command("docker", "run", "--rm", image).CombinedOutput()
			if err == nil || !strings.Contains(string(missing), "JWT_SECRET") {
				t.Fatalf("started without secrets: %v %s", err, missing)
			}
			env := []string{"--network", s.project + "_default", "--env-file", filepath.Join(dir, ".env"), "-e", "DB_ADDR=" + p.container}
			for _, addr := range containerAddresses {
				env = append(env, "-e", addr)
			}
			insecure, err := exec.Command("docker", append(append([]string{"run", "--rm"}, env...), "-e", "JWT_SECRET=replace-me-with-a-real-secret-value", image)...).CombinedOutput()
			if err == nil || !strings.Contains(string(insecure), "JWT_SECRET") || strings.Contains(string(insecure), "replace-me-with") {
				t.Fatalf("accepted a placeholder secret: %v %s", err, insecure)
			}

			docker(t, dir, append(append([]string{"run", "--rm"}, env...), "--entrypoint", "/app/migrate", image, "up")...)
			docker(t, dir, append(append([]string{"run", "--rm"}, env...), "--entrypoint", "/app/seed", image)...)
			api := s.project + "-api"
			worker := s.project + "-worker"
			docker(t, dir, append(append([]string{"run", "-d", "--name", api, "-p", "127.0.0.1::8000"}, env...), image, "api")...)
			t.Cleanup(func() { exec.Command("docker", "rm", "-f", api).Run() })
			docker(t, dir, append(append([]string{"run", "-d", "--name", worker}, env...), image, "worker")...)
			t.Cleanup(func() { exec.Command("docker", "rm", "-f", worker).Run() })
			base := "http://" + strings.TrimSpace(docker(t, dir, "port", api, "8000"))
			waitStatus(t, base+"/readyz", http.StatusOK, time.Minute)
			signIn(t, dir, base)

			recipient := "smoke-" + s.project + "@example.test"
			record := exec.Command("go", "run", "-mod=readonly", installOutboxHelper(t, dir), recipient)
			record.Dir = dir
			record.Env = append(os.Environ(), "GOWORK=off", "APP_ENV=development", "DB_ADDR="+s.ports[p.service])
			if out, err := record.CombinedOutput(); err != nil {
				t.Fatalf("record mail: %v %s", err, out)
			}
			waitMail(t, "http://"+s.ports["mailpit"], recipient)

			for _, name := range []string{api, worker} {
				docker(t, dir, "stop", "-t", "20", name)
				if code := strings.TrimSpace(docker(t, dir, "inspect", "-f", "{{.State.ExitCode}}", name)); code != "0" {
					t.Errorf("%s exited with %s:\n%s", name, code, docker(t, dir, "logs", name))
				}
			}
		})
	}
}

// Docker development mode runs the application with Air in Compose: it
// becomes ready, migrates and seeds through the container, serves a sign-in
// and rebuilds after a source change.
func TestContainerDevelopment(t *testing.T) {
	requireDocker(t)
	installer := support.BuildInstaller(t)
	for _, p := range persistence {
		t.Run(p.db+"-"+p.orm, func(t *testing.T) {
			t.Parallel()
			dir := generateSmokeProject(t, installer, "docker", p.db, p.orm)
			s := startCompose(t, dir, map[string]string{"app": "8000"})
			base := "http://" + s.ports["app"]
			waitStatus(t, base+"/readyz", http.StatusOK, time.Minute)
			s.compose(t, "exec", "-T", "app", "make", "db-migrate")
			s.compose(t, "exec", "-T", "app", "make", "db-seed")
			signIn(t, dir, base)

			path := filepath.Join(dir, "internal", "service", "health.go")
			source, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			const live, rebuilt = `LiveResponse{Status: "ok"}`, `LiveResponse{Status: "rebuilt"}`
			if !bytes.Contains(source, []byte(live)) {
				t.Fatalf("%s lacks %s", path, live)
			}
			if err := os.WriteFile(path, bytes.Replace(source, []byte(live), []byte(rebuilt), 1), 0644); err != nil {
				t.Fatal(err)
			}
			deadline := time.Now().Add(3 * time.Minute)
			for {
				body, status := get(base + "/livez")
				if status == http.StatusOK && strings.Contains(body, "rebuilt") {
					break
				}
				if time.Now().After(deadline) {
					t.Fatalf("no rebuild after editing %s: %d %s\n%s", path, status, body, s.compose(t, "logs", "app"))
				}
				time.Sleep(500 * time.Millisecond)
			}
		})
	}
}

func requireDocker(t *testing.T) {
	t.Helper()
	if testing.Short() {
		t.Skip("builds and runs containers")
	}
	if out, err := exec.Command("docker", "info").CombinedOutput(); err != nil {
		t.Fatalf("requires a reachable Docker engine (set DOCKER_HOST, or run with -short): %v %.300s", err, out)
	}
}

func generateSmokeProject(t *testing.T, installer, devEnv, db, orm string) string {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "smoke")
	out, err := exec.Command(installer, dir, "--yes", "--no-git", "--no-install", "--module", smokeModule, "--dev-env", devEnv, "--db", db, "--orm", orm).CombinedOutput()
	if err != nil {
		t.Fatalf("create: %v\n%s", err, out)
	}
	return dir
}

// composeStack is one isolated Compose project of a generated project.
type composeStack struct {
	dir, project string
	files        []string
	// ports maps each published service to its host address.
	ports map[string]string
}

// startCompose starts the project's Compose services under a unique project
// name. It publishes only the given service ports, on ephemeral host ports,
// so runs never collide with each other or with a developer's stack.
func startCompose(t *testing.T, dir string, publish map[string]string) *composeStack {
	t.Helper()
	suffix := make([]byte, 4)
	rand.Read(suffix)
	s := &composeStack{dir: dir, project: "kcsmoke" + hex.EncodeToString(suffix), ports: map[string]string{}}
	for _, name := range []string{"compose.yaml", "compose.override.yaml"} {
		if _, err := os.Stat(filepath.Join(dir, name)); err == nil {
			s.files = append(s.files, name)
		}
	}
	var isolate strings.Builder
	isolate.WriteString("services:\n")
	for service := range strings.FieldsSeq(s.compose(t, "config", "--services")) {
		if port, ok := publish[service]; ok {
			fmt.Fprintf(&isolate, "  %s:\n    ports: !override [\"127.0.0.1::%s\"]\n", service, port)
		} else {
			fmt.Fprintf(&isolate, "  %s:\n    ports: !reset []\n", service)
		}
	}
	override := filepath.Join(t.TempDir(), "isolate.yaml")
	if err := os.WriteFile(override, []byte(isolate.String()), 0600); err != nil {
		t.Fatal(err)
	}
	s.files = append(s.files, override)
	t.Cleanup(func() {
		down := exec.Command("docker", append(s.args(), "down", "-v", "--rmi", "local", "--remove-orphans")...)
		down.Dir = dir
		down.Run()
	})
	s.compose(t, "up", "-d", "--build", "--wait", "--wait-timeout", "900")
	for service, port := range publish {
		s.ports[service] = strings.TrimSpace(s.compose(t, "port", service, port))
	}
	return s
}

func (s *composeStack) args() []string {
	args := []string{"compose", "-p", s.project}
	for _, f := range s.files {
		args = append(args, "-f", f)
	}
	return args
}

func (s *composeStack) compose(t *testing.T, args ...string) string {
	t.Helper()
	return docker(t, s.dir, append(s.args(), args...)...)
}

// docker runs a docker subcommand in dir and returns its standard output.
func docker(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("docker", args...)
	cmd.Dir = dir
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("docker %s: %v\n%s%s", strings.Join(args, " "), err, out, stderr.String())
	}
	return string(out)
}

func get(target string) (string, int) {
	client := http.Client{Timeout: 5 * time.Second}
	res, err := client.Get(target)
	if err != nil {
		return err.Error(), 0
	}
	defer res.Body.Close()
	body, _ := io.ReadAll(res.Body)
	return string(body), res.StatusCode
}

func waitStatus(t *testing.T, target string, want int, timeout time.Duration) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for {
		body, status := get(target)
		if status == want {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("GET %s = %d %s, want %d", target, status, body, want)
		}
		time.Sleep(500 * time.Millisecond)
	}
}

// signIn logs in as the administrator seeded from the project's .env and
// reads the profile with the issued access token.
func signIn(t *testing.T, dir, base string) {
	t.Helper()
	env := map[string]string{}
	for line := range strings.Lines(projectFile(t, dir, ".env")) {
		if key, value, ok := strings.Cut(strings.TrimSpace(line), "="); ok {
			env[key] = value
		}
	}
	credentials, err := json.Marshal(map[string]string{"email": env["SEED_ADMIN_EMAIL"], "password": env["SEED_ADMIN_PASSWORD"]})
	if err != nil {
		t.Fatal(err)
	}
	client := http.Client{Timeout: 10 * time.Second}
	res, err := client.Post(base+"/api/v1/auth/login", "application/json", bytes.NewReader(credentials))
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	var login struct{ AccessToken string }
	if err := json.NewDecoder(res.Body).Decode(&login); err != nil || res.StatusCode != http.StatusOK || login.AccessToken == "" {
		t.Fatalf("login: %d %v", res.StatusCode, err)
	}
	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, base+"/api/v1/auth/me", nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer "+login.AccessToken)
	me, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer me.Body.Close()
	var profile struct{ Email string }
	if err := json.NewDecoder(me.Body).Decode(&profile); err != nil || me.StatusCode != http.StatusOK || profile.Email != env["SEED_ADMIN_EMAIL"] {
		t.Fatalf("profile: %d %+v %v", me.StatusCode, profile, err)
	}
}

// installOutboxHelper copies testdata/outbox.go into the ignored tmp/
// directory of the project, where it may import internal packages, and
// returns its package path.
func installOutboxHelper(t *testing.T, dir string) string {
	t.Helper()
	source, err := os.ReadFile("testdata/outbox.go")
	if err != nil {
		t.Fatal(err)
	}
	dest := filepath.Join(dir, "tmp", "outbox")
	if err := os.MkdirAll(dest, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dest, "main.go"), source, 0644); err != nil {
		t.Fatal(err)
	}
	return "./tmp/outbox"
}

// waitMail waits until Mailpit at base captured a message to recipient.
func waitMail(t *testing.T, base, recipient string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Minute)
	defer cancel()
	for {
		body, status := get(base + "/api/v1/search?query=" + url.QueryEscape("to:"+recipient))
		var found struct {
			MessagesCount int `json:"messages_count"`
		}
		if status == http.StatusOK && json.Unmarshal([]byte(body), &found) == nil && found.MessagesCount > 0 {
			return
		}
		if ctx.Err() != nil {
			t.Fatalf("no mail to %s: %d %s", recipient, status, body)
		}
		time.Sleep(500 * time.Millisecond)
	}
}
