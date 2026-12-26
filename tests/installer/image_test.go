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
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/yhagus/kratos-craft/tests/support"
)

// persistence lists the database and access pairings whose images are
// smoke-tested. Add a row as each pairing becomes selectable.
var persistence = []struct {
	db, orm string
	// container is the database address inside the Compose network.
	container string
	// sslmode is the strongest DB_SSLMODE the Compose database serves:
	// production refuses disable, and the local PostgreSQL has no TLS.
	sslmode string
}{
	{db: "postgres", orm: "gorm", container: "postgres:5432", sslmode: "prefer"},
	{db: "mysql", orm: "gorm", container: "mysql:3306", sslmode: "require"},
	{db: "postgres", orm: "sqlc", container: "postgres:5432", sslmode: "prefer"},
	{db: "mysql", orm: "sqlc", container: "mysql:3306", sslmode: "require"},
	{db: "mongodb", orm: "mongo-driver", container: "mongodb:27017", sslmode: "require"},
}

// Dependencies inside the Compose network, shared by every pairing.
var containerAddresses = []string{"REDIS_ADDR=redis:6379", "SMTP_ADDR=mailpit:1025"}

// deployment replaces the development defaults that production refuses.
var deployment = []string{"WEB_APP_URL=https://app.acme.internal", "CORS_ORIGINS=https://app.acme.internal", "MAIL_FROM=Accounts <no-reply@acme.internal>"}

// deploymentAdmin replaces the example seed address that production refuses.
const deploymentAdmin = "admin@acme.internal"

const smokeModule = "example.org/smoke"

// The production image starts the API and the worker as separate containers
// against Compose dependencies, runs explicit migrations and seeding, serves
// a sign-in, delivers mail to Mailpit, stops cleanly on SIGTERM and refuses
// insecure settings.
func TestProductionImage(t *testing.T) {
	requireDocker(t)
	installer := support.BuildInstaller(t)
	for i, p := range persistence {
		// The Dockerfile of Docker development has a development stage too.
		devEnv := devEnvs[i%len(devEnvs)]
		t.Run(p.db+"-"+p.orm+"/"+devEnv, func(t *testing.T) {
			t.Parallel()
			dir := generateSmokeProject(t, installer, devEnv, p.db, p.orm)
			setProjectEnv(t, dir, "SEED_ADMIN_EMAIL", deploymentAdmin)
			// Only the dependencies: the image takes the place of the application.
			s := startCompose(t, dir, map[string]string{"mailpit": "8025"}, p.db, "redis", "mailpit")
			image := "kratos-craft-smoke:" + s.project
			docker(t, dir, "build", "-q", "-t", image, ".")
			t.Cleanup(func() { exec.Command("docker", "rmi", "-f", image).Run() })

			missing, err := exec.Command("docker", "run", "--rm", image).CombinedOutput()
			if err == nil || !strings.Contains(string(missing), "JWT_SECRET") {
				t.Fatalf("started without secrets: %v %s", err, missing)
			}
			env := []string{"--network", s.project + "_default", "--env-file", filepath.Join(dir, ".env"), "-e", "DB_ADDR=" + p.container, "-e", "DB_SSLMODE=" + p.sslmode}
			for _, value := range slices.Concat(containerAddresses, deployment) {
				env = append(env, "-e", value)
			}
			insecure, err := exec.Command("docker", append(append([]string{"run", "--rm"}, env...), "-e", "DB_SSLMODE=disable", image)...).CombinedOutput()
			if err == nil || !strings.Contains(string(insecure), "DB_SSLMODE") {
				t.Fatalf("accepted a plaintext database connection: %v %s", err, insecure)
			}
			insecure, err = exec.Command("docker", append(append([]string{"run", "--rm"}, env...), "-e", "JWT_SECRET=replace-me-with-a-real-secret-value", image)...).CombinedOutput()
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

			admin := projectEnv(t, dir)["SEED_ADMIN_EMAIL"]
			forgotPassword(t, base, admin)
			waitMail(t, "http://"+s.ports["mailpit"], admin)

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
	// files are the Compose files: the project's own, then the one of publish.
	files []string
	// ports maps each published service to its host address.
	ports map[string]string
}

// startCompose starts the given Compose services of the project, or all of them,
// under a unique project name. It publishes only the given service ports, on
// ephemeral host ports, so runs never collide with each other or with a
// developer's stack.
func startCompose(t *testing.T, dir string, publish map[string]string, services ...string) *composeStack {
	t.Helper()
	s := newCompose(t, dir)
	s.publish(t, publish)
	s.compose(t, append([]string{"up", "-d", "--build", "--wait", "--wait-timeout", "900"}, services...)...)
	for service, port := range publish {
		s.ports[service] = s.address(t, service, port)
	}
	return s
}

// newCompose names an isolated Compose project for dir and removes its
// containers, volumes and images when the test ends. Call publish before
// starting it.
func newCompose(t *testing.T, dir string) *composeStack {
	t.Helper()
	suffix := make([]byte, 4)
	rand.Read(suffix)
	s := &composeStack{
		dir: dir, project: "kcsmoke" + hex.EncodeToString(suffix), ports: map[string]string{},
		files: []string{"compose.yaml", filepath.Join(t.TempDir(), "isolate.yaml")},
	}
	t.Cleanup(func() {
		down := exec.Command("docker", append(s.args(), "down", "-v", "--rmi", "local", "--remove-orphans")...)
		down.Dir = dir
		down.Run()
		// Compose keeps an image that the project names itself.
		exec.Command("docker", "rmi", "-f", s.webImage()).Run()
	})
	return s
}

// publish makes the services started from now on publish the given ports
// alone: a container port, on an ephemeral host port, or a whole mapping.
func (s *composeStack) publish(t *testing.T, ports map[string]string) {
	t.Helper()
	project := &composeStack{dir: s.dir, project: s.project, files: s.files[:len(s.files)-1]}
	var isolate strings.Builder
	isolate.WriteString("services:\n")
	for service := range strings.FieldsSeq(project.compose(t, "config", "--services")) {
		port, ok := ports[service]
		if !ok {
			fmt.Fprintf(&isolate, "  %s:\n    ports: !reset []\n", service)
			continue
		}
		if !strings.Contains(port, ":") {
			port = "127.0.0.1::" + port
		}
		fmt.Fprintf(&isolate, "  %s:\n    ports: !override [%q]\n", service, port)
	}
	if err := os.WriteFile(s.files[len(s.files)-1], []byte(isolate.String()), 0600); err != nil {
		t.Fatal(err)
	}
}

// webImage is the development image of the web application.
func (s *composeStack) webImage() string { return s.project + "-web:dev" }

// address returns the host address that reaches port of a running service.
func (s *composeStack) address(t *testing.T, service, port string) string {
	t.Helper()
	return strings.TrimSpace(s.compose(t, "port", service, port))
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

// setProjectEnv replaces the value of key in the project's .env.
func setProjectEnv(t *testing.T, dir, key, value string) {
	t.Helper()
	path := filepath.Join(dir, ".env")
	var out strings.Builder
	found := false
	for line := range strings.Lines(projectFile(t, dir, ".env")) {
		if strings.HasPrefix(line, key+"=") {
			line, found = key+"="+value+"\n", true
		}
		out.WriteString(line)
	}
	if !found {
		t.Fatalf("%s lacks %s", path, key)
	}
	if err := os.WriteFile(path, []byte(out.String()), 0600); err != nil {
		t.Fatal(err)
	}
}

// projectEnv returns the variables in the project's .env.
func projectEnv(t *testing.T, dir string) map[string]string {
	t.Helper()
	env := map[string]string{}
	for line := range strings.Lines(projectFile(t, dir, ".env")) {
		if key, value, ok := strings.Cut(strings.TrimSpace(line), "="); ok {
			env[key] = value
		}
	}
	return env
}

// forgotPassword asks the API at base to mail a password reset link to email.
func forgotPassword(t *testing.T, base, email string) {
	t.Helper()
	body, err := json.Marshal(map[string]string{"email": email})
	if err != nil {
		t.Fatal(err)
	}
	client := http.Client{Timeout: 10 * time.Second}
	res, err := client.Post(base+"/api/v1/auth/password/forgot", "application/json", bytes.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != http.StatusAccepted {
		t.Fatalf("forgot password: %d", res.StatusCode)
	}
}

// login signs in as the administrator seeded from the project's .env and
// returns the issued access token.
func login(t *testing.T, dir, base string) string {
	t.Helper()
	env := projectEnv(t, dir)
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
	return login.AccessToken
}

// signIn logs in as the seeded administrator and reads the profile with the
// issued access token.
func signIn(t *testing.T, dir, base string) {
	t.Helper()
	token := login(t, dir, base)
	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, base+"/api/v1/auth/me", nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer "+token)
	client := http.Client{Timeout: 10 * time.Second}
	me, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer me.Body.Close()
	var profile struct{ Email string }
	if err := json.NewDecoder(me.Body).Decode(&profile); err != nil || me.StatusCode != http.StatusOK || profile.Email != projectEnv(t, dir)["SEED_ADMIN_EMAIL"] {
		t.Fatalf("profile: %d %+v %v", me.StatusCode, profile, err)
	}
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
