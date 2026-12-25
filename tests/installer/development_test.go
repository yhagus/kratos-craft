//go:build unix

package installer_test

import (
	"errors"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/yhagus/kratos-craft/tests/support"
)

// longRunning is a stand-in for a development server. It records its call and
// the process IDs of itself and a child, then runs for a few seconds, until
// $RUN/NAME.exit holds its exit status. Like go run, it leaves Ctrl+C to its child, which misses it
// here, and leaves that child behind when it is terminated.
func longRunning(name string) string {
	return fmt.Sprintf(`trap '' INT
sleep 300 &
echo "$$ $!" >"$RUN/%[1]s.pids"
echo "$(pwd -P): %[1]s $*" >"$RUN/%[1]s.call"
while sleep 2; [ ! -s "$RUN/%[1]s.exit" ]; do :; done
exit "$(cat "$RUN/%[1]s.exit")"`, name)
}

// devRun is a make target running in a process group of its own, as in a
// terminal.
type devRun struct {
	cmd    *exec.Cmd
	run    string // $RUN, the directory the stand-ins use
	output string // the file make prints to
}

// startDev runs a make target of the project in dir, with the programs in bin
// ahead of the installed ones.
func startDev(t *testing.T, dir, target, bin string, env ...string) *devRun {
	t.Helper()
	d := &devRun{run: t.TempDir()}
	d.output = filepath.Join(d.run, "output")
	out, err := os.Create(d.output)
	if err != nil {
		t.Fatal(err)
	}
	defer out.Close()
	d.cmd = exec.Command("make", target)
	d.cmd.Dir = dir
	d.cmd.Env = append(os.Environ(), "PATH="+bin+":"+os.Getenv("PATH"), "RUN="+d.run)
	d.cmd.Env = append(d.cmd.Env, env...)
	d.cmd.Stdout, d.cmd.Stderr = out, out
	d.cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	if err := d.cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = syscall.Kill(-d.cmd.Process.Pid, syscall.SIGKILL) }) // gone already when the test passes
	return d
}

// started waits until the stand-in for a program runs, and returns its call
// and process IDs.
func (d *devRun) started(t *testing.T, program string) (call string, pids []int) {
	t.Helper()
	waitFor(t, program+" to start", func() bool {
		_, err := os.Stat(filepath.Join(d.run, program+".call"))
		return err == nil
	})
	for field := range strings.FieldsSeq(projectFile(t, d.run, program+".pids")) {
		pid, err := strconv.Atoi(field)
		if err != nil {
			t.Fatal(err)
		}
		pids = append(pids, pid)
	}
	return strings.TrimSpace(projectFile(t, d.run, program+".call")), pids
}

// wait returns the exit status of make, which must end soon.
func (d *devRun) wait(t *testing.T) int {
	t.Helper()
	done := make(chan error, 1)
	go func() { done <- d.cmd.Wait() }()
	select {
	case err := <-done:
		var exit *exec.ExitError
		if err != nil && !errors.As(err, &exit) {
			t.Fatal(err)
		}
		return d.cmd.ProcessState.ExitCode()
	case <-time.After(30 * time.Second):
		t.Fatalf("make still runs: %s", projectFile(t, d.run, "output"))
		return 0
	}
}

func waitFor(t *testing.T, what string, done func() bool) {
	t.Helper()
	waitWithin(t, 30*time.Second, what, done)
}

func waitWithin(t *testing.T, limit time.Duration, what string, done func() bool) {
	t.Helper()
	for deadline := time.Now().Add(limit); !done(); time.Sleep(50 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("waited %v for %s", limit, what)
		}
	}
}

// make dev runs both applications until one of them exits or the developer
// stops it, and leaves no process behind.
func TestDevelopmentTogether(t *testing.T) {
	installer := support.BuildInstaller(t)
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	dir = filepath.Join(dir, "shop")
	create(t, installer, dir, "--type", "fullstack")
	exits := func(program, status string) func(*testing.T, *devRun) {
		return func(t *testing.T, d *devRun) {
			if err := os.WriteFile(filepath.Join(d.run, program+".exit"), []byte(status), 0600); err != nil {
				t.Fatal(err)
			}
		}
	}
	signals := func(signal syscall.Signal, group int) func(*testing.T, *devRun) {
		return func(t *testing.T, d *devRun) {
			if err := syscall.Kill(d.cmd.Process.Pid*group, signal); err != nil {
				t.Fatal(err)
			}
		}
	}
	shells := []string{""}
	if dash, err := exec.LookPath("dash"); err == nil {
		// The sh of Debian and Ubuntu, stricter than the one of macOS.
		shells = append(shells, dash)
	}
	for _, shell := range shells {
		for _, tc := range []struct {
			name    string
			stop    func(*testing.T, *devRun)
			success bool
			report  string
		}{
			{"Ctrl+C", signals(syscall.SIGINT, -1), false, ""},
			{"terminated", signals(syscall.SIGTERM, 1), false, ""},
			{"the API fails", exits("go", "3"), false, "dev-api exited with status 2"},
			{"the web application fails", exits("pnpm", "3"), false, "dev-web exited with status 2"},
			{"the web application ends", exits("pnpm", "0"), true, "dev-web exited with status 0"},
		} {
			t.Run(strings.TrimSpace(tc.name+" "+shell), func(t *testing.T) {
				t.Parallel()
				bin := standIns(t, map[string]string{"go": longRunning("go"), "pnpm": longRunning("pnpm")})
				if shell != "" {
					if err := os.Symlink(shell, filepath.Join(bin, "sh")); err != nil {
						t.Fatal(err)
					}
				}
				d := startDev(t, dir, "dev", bin)
				api, pids := d.started(t, "go")
				web, more := d.started(t, "pnpm")
				if want := dir + ": go run github.com/air-verse/air@"; !strings.HasPrefix(api, want) {
					t.Errorf("the API runs %q, want %q", api, want)
				}
				if want := dir + "/web: pnpm dev"; web != want {
					t.Errorf("the web application runs %q, want %q", web, want)
				}
				tc.stop(t, d)
				if status := d.wait(t); (status == 0) != tc.success {
					t.Errorf("make dev exits with %d, want success %t", status, tc.success)
				}
				for _, pid := range append(pids, more...) {
					if err := syscall.Kill(pid, 0); !errors.Is(err, syscall.ESRCH) {
						t.Errorf("process %d still runs (%v)", pid, err)
						_ = syscall.Kill(pid, syscall.SIGKILL)
					}
				}
				if out := projectFile(t, d.run, "output"); !strings.Contains(out, tc.report) {
					t.Errorf("make dev does not say %q: %s", tc.report, out)
				}
			})
		}
	}
}

// Developing against a real database never changes its schema: every migration
// stays pending until the developer applies it. With the pinned Node.js and
// pnpm installed, the applications also start on their default ports,
// together and one at a time.
func TestLocalDevelopment(t *testing.T) {
	requireDocker(t)
	dir := filepath.Join(t.TempDir(), "smoke")
	create(t, support.BuildInstaller(t), dir, "--type", "fullstack", "--transport", "http")
	stack := startCompose(t, dir, map[string]string{"postgres": "5432", "redis": "6379"})
	env := []string{"GOWORK=off", "DB_ADDR=" + stack.ports["postgres"], "REDIS_ADDR=" + stack.ports["redis"]}
	command := func(name string, args ...string) string {
		t.Helper()
		cmd := exec.Command(name, args...)
		cmd.Dir, cmd.Env = dir, append(os.Environ(), env...)
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("%s %v: %v %s", name, args, err, out)
		}
		return string(out)
	}
	files, err := filepath.Glob(filepath.Join(dir, "migrations", "*.sql"))
	if err != nil || len(files) == 0 {
		t.Fatalf("found no migrations: %v", err)
	}
	pending := func() int { return strings.Count(command("make", "db-status"), "pending 0") }
	stop := func(t *testing.T, d *devRun) {
		t.Helper()
		if err := syscall.Kill(-d.cmd.Process.Pid, syscall.SIGINT); err != nil {
			t.Fatal(err)
		}
		d.wait(t)
	}

	t.Run("schema", func(t *testing.T) {
		addr := freeAddr(t)
		d := startDev(t, dir, "dev", standIns(t, map[string]string{"pnpm": longRunning("pnpm")}), append(env, "HTTP_ADDR="+addr)...)
		d.started(t, "pnpm")
		waitStatus(t, "http://"+addr+"/readyz", http.StatusOK, 3*time.Minute)
		if got := pending(); got != len(files) {
			t.Errorf("%d migrations are pending while make dev runs, want %d", got, len(files))
		}
		stop(t, d)
		if body, status := get("http://" + addr + "/livez"); status != 0 {
			t.Errorf("the API still answers after Ctrl+C: %d %s", status, body)
		}
	})

	t.Run("default ports", func(t *testing.T) {
		node, pnpm := webPins(t)
		for tool, want := range map[string]string{"node": "v" + node, "pnpm": pnpm} {
			out, err := exec.Command(tool, "--version").Output()
			if got := strings.TrimSpace(string(out)); err != nil || got != want {
				t.Skipf("needs %s %s on PATH, found %q (%v)", tool, want, got, err)
			}
		}
		const api, web = "http://localhost:8000/readyz", "http://localhost:3000/"
		for _, target := range []string{api, web} {
			if _, status := get(target); status != 0 {
				t.Skipf("another program answers at %s", target)
			}
		}
		command("pnpm", "--dir", "web", "install", "--frozen-lockfile")
		for _, tc := range []struct {
			target          string
			serves, ignores []string
		}{
			{"dev", []string{api, web}, nil},
			{"dev-api", []string{api}, []string{web}},
			{"dev-web", []string{web}, []string{api}},
		} {
			d := startDev(t, dir, tc.target, t.TempDir(), env...)
			for _, target := range tc.serves {
				waitStatus(t, target, http.StatusOK, 3*time.Minute)
			}
			for _, target := range tc.ignores {
				if _, status := get(target); status != 0 {
					t.Errorf("make %s also serves %s", tc.target, target)
				}
			}
			stop(t, d)
			for _, target := range []string{api, web} {
				if _, status := get(target); status != 0 {
					t.Errorf("%s still answers after stopping make %s", target, tc.target)
				}
			}
		}
	})

	if got := pending(); got != len(files) {
		t.Errorf("%d migrations are pending after development, want %d", got, len(files))
	}
	// The same check sees the migrations once a developer applies them.
	command("make", "db-migrate")
	if got := pending(); got != 0 {
		t.Errorf("%d migrations are pending after make db-migrate", got)
	}
}

// Each application also runs alone, on the host or in Docker. API only projects
// have the one dev target they had before.
func TestDevelopmentApart(t *testing.T) {
	installer := support.BuildInstaller(t)
	for _, tc := range []struct {
		name string
		args []string
		// targets maps each development target to the one command it runs, with
		// the pattern syntax of path.Match.
		targets map[string]string
	}{
		{"fullstack", []string{"--type", "fullstack"}, map[string]string{"dev-api": "go run github.com/air-verse/air@*", "dev-web": "pnpm dev"}},
		{"API only", nil, map[string]string{"dev": "go run github.com/air-verse/air@*"}},
		{"API only in Docker", []string{"--dev-env", "docker"}, map[string]string{"dev": "docker compose up --build"}},
		{"fullstack in Docker", []string{"--type", "fullstack", "--dev-env", "docker"}, map[string]string{
			"dev": "docker compose up --build", "dev-api": "docker compose up --build app", "dev-web": "docker compose up --build web",
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := filepath.Join(t.TempDir(), "shop")
			create(t, installer, dir, tc.args...)
			var defined []string
			for target := range makeTargets(t, dir) {
				if strings.HasPrefix(target, "dev-") {
					defined = append(defined, target)
				}
			}
			if separate := len(defined) > 0; separate != (tc.targets["dev-api"] != "") {
				t.Errorf("separate targets: %v", defined)
			}
			for target, want := range tc.targets {
				program, _, _ := strings.Cut(want, " ")
				d := startDev(t, dir, target, standIns(t, map[string]string{"go": longRunning("go"), "pnpm": longRunning("pnpm"), "docker": longRunning("docker")}))
				call, _ := d.started(t, program)
				_, command, _ := strings.Cut(call, ": ")
				if ok, err := path.Match(want, command); err != nil || !ok {
					t.Errorf("make %s runs %q, want %q (%v)", target, command, want, err)
				}
				if err := syscall.Kill(-d.cmd.Process.Pid, syscall.SIGTERM); err != nil {
					t.Fatal(err)
				}
				d.wait(t)
				calls, err := filepath.Glob(filepath.Join(d.run, "*.call"))
				if err != nil || !slices.Equal(calls, []string{filepath.Join(d.run, program+".call")}) {
					t.Errorf("make %s started %v (%v), want %s alone", target, calls, err, program)
				}
			}
		})
	}
}
