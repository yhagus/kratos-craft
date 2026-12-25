//go:build unix

package installer_test

import (
	"maps"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/yhagus/kratos-craft/tests/support"
)

// dockerOnly returns a directory to use as PATH. It has the programs a
// developer needs for Docker development, so neither Go nor Node.js.
func dockerOnly(t *testing.T) string {
	t.Helper()
	bin := t.TempDir()
	programs := []string{"docker", "make", "sh"}
	helpers, err := filepath.Glob(filepath.Join(os.Getenv("HOME"), ".docker", "config.json"))
	if err == nil && len(helpers) > 0 {
		// The Docker client reads registry credentials through these.
		programs = append(programs, "docker-credential-osxkeychain", "docker-credential-desktop", "docker-credential-secretservice", "docker-credential-pass")
	}
	for _, name := range programs {
		if program, err := exec.LookPath(name); err == nil {
			if err := os.Symlink(program, filepath.Join(bin, name)); err != nil {
				t.Fatal(err)
			}
		}
	}
	return bin
}

// Fullstack development in Docker needs neither Go nor Node.js on the host.
// Both applications start from the pinned inputs, reload edited sources, run
// independently of each other and leave the schema and the checkout alone.
func TestContainerFullstack(t *testing.T) {
	requireDocker(t)
	installer := support.BuildInstaller(t)
	t.Setenv("PATH", dockerOnly(t))
	for _, tool := range []string{"go", "node", "npm", "pnpm", "npx"} {
		if path, err := exec.LookPath(tool); err == nil {
			t.Fatalf("%s is still on PATH", path)
		}
	}
	dir := filepath.Join(t.TempDir(), "smoke")
	if out, err := exec.Command(installer, dir, "--yes", "--no-git", "--type", "fullstack", "--dev-env", "docker", "--transport", "http").CombinedOutput(); err != nil {
		t.Fatalf("setup needs more than Docker: %v\n%s", err, out)
	}
	write := func(name, body string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	// The host has dependencies of its own that cannot run in the container.
	const foreign = `{"name": "nuxt", "version": "0.0.0", "os": ["darwin"]}`
	if err := os.MkdirAll(filepath.Join(dir, "web/node_modules/nuxt"), 0o755); err != nil {
		t.Fatal(err)
	}
	write("web/node_modules/nuxt/package.json", foreign)
	sources := snapshot(t, filepath.Join(dir, "web"))

	s := newCompose(t, dir)
	s.publish(t, map[string]string{"app": "8000", "web": "3000"})
	s.compose(t, "up", "-d", "--build", "--wait", "--wait-timeout", "900")
	api := func() string { return "http://" + s.address(t, "app", "8000") + "/readyz" }
	web := func() string { return "http://" + s.address(t, "web", "3000") }
	waitStatus(t, api(), http.StatusOK, time.Minute)
	if page, status := get(web()); status != http.StatusOK || !strings.Contains(page, `apiBaseUrl:"http://localhost:8000"`) {
		t.Errorf("the browser does not get the API address on the host: %d %s", status, page)
	}

	files, err := filepath.Glob(filepath.Join(dir, "migrations", "*.sql"))
	if err != nil || len(files) == 0 {
		t.Fatalf("found no migrations: %v", err)
	}
	expectPending := func(when string, want int) {
		t.Helper()
		if got := strings.Count(s.compose(t, "exec", "-T", "app", "make", "db-status"), "pending 0"); got != want {
			t.Errorf("%d migrations are pending %s, want %d", got, when, want)
		}
	}
	expectPending("after the first start", len(files))

	// An edit on the host reaches the running application.
	const page, title = "web/app/pages/index.vue", "Your web application is running"
	module := web() + "/_nuxt/pages/index.vue"
	if body, status := get(module); status != http.StatusOK || !strings.Contains(body, title) {
		t.Errorf("GET %s: %d %s", module, status, body)
	}
	replaceInProject(t, dir, page, title, "Edited on the host")
	waitFor(t, "the edited page", func() bool {
		body, _ := get(module)
		return strings.Contains(body, "Edited on the host")
	})
	replaceInProject(t, dir, page, "Edited on the host", title)

	// A command in the container writes the checkout, here the API types.
	const types = "web/app/generated/api.ts"
	committed := projectFile(t, dir, types)
	write(types, "export {};\n")
	s.compose(t, "exec", "-T", "web", "sh", "/app/scripts/web-container.sh", "pnpm", "generate:api")
	if projectFile(t, dir, types) != committed {
		t.Error("the container generates other API types than the committed ones")
	}

	// Neither application needs the other.
	s.compose(t, "stop", "app")
	if _, status := get(web()); status != http.StatusOK {
		t.Errorf("the web application answers %d without the API", status)
	}
	s.compose(t, "up", "-d", "--wait", "app")
	fails := func(want string) {
		t.Helper()
		s.compose(t, "restart", "web")
		waitFor(t, "the web container to fail", func() bool {
			return strings.TrimSpace(s.compose(t, "ps", "-a", "--format", "{{.State}} {{.ExitCode}}", "web")) == "exited 1"
		})
		if logs := s.compose(t, "logs", "--no-log-prefix", "--tail", "20", "web"); !strings.Contains(logs, want) {
			t.Errorf("the web container does not say %q: %s", want, logs)
		}
		if body, status := get(api()); status != http.StatusOK {
			t.Errorf("the API answers %d %s without the web application", status, body)
		}
	}
	installed := func(dependency string) bool {
		return exec.Command("docker", append(s.args(), "exec", "-T", "web", "test", "-e", "node_modules/"+dependency)...).Run() == nil
	}
	manifest, lockfile := projectFile(t, dir, "web/package.json"), projectFile(t, dir, "web/pnpm-lock.yaml")
	const dependency = "swagger2openapi"
	// package.json alone changed: the lockfile stays as it is.
	replaceInProject(t, dir, "web/package.json", "    \"swagger2openapi\": \"7.0.8\",\n", "")
	fails("frozen-lockfile")
	if projectFile(t, dir, "web/pnpm-lock.yaml") != lockfile {
		t.Error("starting changed the lockfile")
	}
	// Both changed: the next start installs what the lockfile says.
	replaceInProject(t, dir, "web/pnpm-lock.yaml", "      swagger2openapi:\n        specifier: 7.0.8\n        version: 7.0.8\n", "")
	s.compose(t, "up", "-d", "--wait", "web")
	if installed(dependency) {
		t.Errorf("%s is still installed after it left the lockfile", dependency)
	}
	write("web/package.json", manifest)
	write("web/pnpm-lock.yaml", lockfile)
	s.compose(t, "restart", "web")
	s.compose(t, "up", "-d", "--wait", "web")
	if !installed(dependency) {
		t.Errorf("%s is missing after it returned to the lockfile", dependency)
	}
	// The image has another Node.js version than web/ pins.
	node := projectFile(t, dir, "web/.nvmrc")
	write("web/.nvmrc", "99.0.0\n")
	fails("Dockerfile.web.dev")
	write("web/.nvmrc", node)

	after := snapshot(t, filepath.Join(dir, "web"))
	maps.DeleteFunc(after, func(name, _ string) bool { return strings.HasPrefix(name, ".nuxt/") })
	if !maps.Equal(after, sources) {
		for name, body := range after {
			if before, ok := sources[name]; !ok || body != before {
				t.Errorf("development changed web/%s", name)
			}
		}
	}

	t.Run("default ports", func(t *testing.T) {
		const api, web = "http://localhost:8000/readyz", "http://localhost:3000/"
		for _, target := range []string{api, web} {
			if _, status := get(target); status != 0 {
				t.Skipf("another program answers at %s", target)
			}
		}
		s.publish(t, map[string]string{"app": "127.0.0.1:8000:8000", "web": "127.0.0.1:3000:3000"})
		env := []string{"COMPOSE_PROJECT_NAME=" + s.project, "COMPOSE_FILE=" + strings.Join(s.files, ":")}
		start := func(target string) *devRun { return startDev(t, dir, target, t.TempDir(), env...) }
		stop := func(d *devRun) {
			t.Helper()
			if err := syscall.Kill(-d.cmd.Process.Pid, syscall.SIGINT); err != nil {
				t.Fatal(err)
			}
			d.wait(t)
		}
		silent := func(when string, targets ...string) {
			t.Helper()
			for _, target := range targets {
				if _, status := get(target); status != 0 {
					t.Errorf("%s answers %s", target, when)
				}
			}
		}
		for _, tc := range []struct {
			target         string
			serves, silent []string
		}{
			{"dev", []string{api, web}, nil},
			{"dev-api", []string{api}, []string{web}},
			{"dev-web", []string{web}, []string{api}},
		} {
			// Nothing runs beforehand, so each target brings what it needs.
			s.compose(t, "down")
			d := start(tc.target)
			for _, target := range tc.serves {
				waitStatus(t, target, http.StatusOK, 3*time.Minute)
			}
			silent("during make "+tc.target, tc.silent...)
			stop(d)
			silent("after make "+tc.target, api, web)
		}
		// In two terminals, stopping one leaves the other alone.
		backend, frontend := start("dev-api"), start("dev-web")
		waitStatus(t, api, http.StatusOK, 3*time.Minute)
		waitStatus(t, web, http.StatusOK, 3*time.Minute)
		stop(backend)
		silent("after make dev-api", api)
		if _, status := get(web); status != http.StatusOK {
			t.Errorf("stopping make dev-api leaves the web application answering %d", status)
		}
		stop(frontend)
	})

	s.compose(t, "up", "-d", "--wait")
	expectPending("after development", len(files))
	// The same check sees the migrations once a developer applies them.
	s.compose(t, "exec", "-T", "app", "make", "db-migrate")
	expectPending("after make db-migrate", 0)
}

// Whatever the web container writes to a checkout belongs to the owner of that
// checkout. A named volume stands in for it: as on Linux, the files belong to
// a developer, and Docker creates the directory below the volume as root.
func TestContainerFileOwnership(t *testing.T) {
	requireDocker(t)
	dir := filepath.Join(t.TempDir(), "smoke")
	create(t, support.BuildInstaller(t), dir, "--type", "fullstack", "--dev-env", "docker")
	s := newCompose(t, dir)
	s.publish(t, nil)
	s.compose(t, "build", "web")
	image, checkout, modules := s.project+"-web", s.project+"-checkout", s.project+"-modules"
	t.Cleanup(func() { exec.Command("docker", "volume", "rm", "-f", checkout, modules).Run() })
	docker(t, dir, "run", "--rm", "-v", checkout+":/checkout", "-v", filepath.Join(dir, "web")+":/web:ro", image,
		"sh", "-c", "cp /web/.nvmrc /web/package.json /checkout && chown -R 1234:4321 /checkout")
	// The second run finds the volume and the directory of the first one.
	for range 2 {
		docker(t, dir, "run", "--rm", "-v", checkout+":/app/web", "-v", modules+":/app/web/node_modules", "-v", checkout+":/mnt/web",
			"-v", filepath.Join(dir, "scripts")+":/app/scripts:ro", image,
			"sh", "/app/scripts/web-container.sh", "sh", "-c", `touch file node_modules/file "$HOME/file"`)
	}
	owners := docker(t, dir, "run", "--rm", "-v", checkout+":/checkout", "-v", modules+":/modules", image,
		"find", "/checkout", "/modules", "-printf", "%p %U:%G\n")
	for _, name := range []string{"/checkout/file", "/checkout/node_modules", "/modules", "/modules/file"} {
		if !strings.Contains(owners, name+" 1234:4321\n") {
			t.Errorf("the owner of the checkout does not own %s:\n%s", name, owners)
		}
	}
}
