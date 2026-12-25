//go:build unix

package installer_test

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/yhagus/kratos-craft/tests/support"
)

// go test ./tests/browser runs the web package's Playwright specs against the
// static build and the real API, and leaves no build behind that calls a test
// API. It fails without the web dependencies, on a spec that no group runs,
// when signing out leaves the session open on the server and when the sign-in
// page tells which part was wrong. The unit tests miss both. Killing go test
// leaves none of its programs behind.
func TestBrowserSuite(t *testing.T) {
	if testing.Short() {
		t.Skip("downloads the web dependencies and needs Docker")
	}
	requireWebTools(t)
	dir := filepath.Join(t.TempDir(), "shop")
	create(t, support.BuildInstaller(t), dir, "--type", "fullstack", "--unit-tests")
	run := func(wantSuccess bool, name string, args ...string) string {
		t.Helper()
		cmd := exec.Command(name, args...)
		cmd.Dir, cmd.Env = dir, append(os.Environ(), "GOWORK=off", "NUXT_TELEMETRY_DISABLED=1")
		out, err := cmd.CombinedOutput()
		if (err == nil) != wantSuccess {
			t.Fatalf("%s %v: %v %s", name, args, err, out)
		}
		return string(out)
	}
	suite := func(wantSuccess bool) string {
		t.Helper()
		return run(wantSuccess, "go", "test", "-count=1", "-v", "./tests/browser")
	}

	if out := suite(false); !strings.Contains(out, "cd web && pnpm install --frozen-lockfile") {
		t.Errorf("the suite does not say how to install the web dependencies: %s", out)
	}
	run(true, "pnpm", "--dir", "web", "install", "--frozen-lockfile")
	run(true, "pnpm", "--dir", "web", "exec", "playwright", "install", "--only-shell", "chromium")

	const spec = "ends access in the browser and on the API when signing out"
	if out := suite(true); strings.Count(out, spec) != 2 {
		t.Errorf("want %q once with CSRF protection and once without: %s", spec, out)
	}
	if _, err := os.Stat(filepath.Join(dir, "web/.output")); !os.IsNotExist(err) {
		t.Errorf("the build for the test API is still in web/.output (%v)", err)
	}

	output := filepath.Join(t.TempDir(), "output")
	log, err := os.Create(output)
	if err != nil {
		t.Fatal(err)
	}
	defer log.Close()
	killed := exec.Command("go", "test", "-count=1", "-v", "./tests/browser")
	killed.Dir, killed.Env, killed.Stdout, killed.Stderr = dir, append(os.Environ(), "GOWORK=off"), log, log
	if err := killed.Start(); err != nil {
		t.Fatal(err)
	}
	waitWithin(t, 3*time.Minute, "the specs to run", func() bool { return strings.Contains(projectFile(t, filepath.Dir(output), "output"), "✓") })
	left := below(t, killed.Process.Pid)
	if len(left) < 5 { // the test, the API, pnpm twice and the static server
		t.Fatalf("found only %d processes below go test", len(left))
	}
	t.Cleanup(func() {
		for _, pid := range left { // none when the test passes
			_ = syscall.Kill(pid, syscall.SIGKILL)
		}
	})
	_ = killed.Process.Kill()
	_ = killed.Wait()
	// Without go test, the suite first finishes the remaining groups.
	waitWithin(t, 5*time.Minute, "every program of the killed run to end", func() bool {
		left = slices.DeleteFunc(left, func(pid int) bool { return syscall.Kill(pid, 0) != nil })
		return len(left) == 0
	})

	replaceInProject(t, dir, "internal/service/auth.go",
		"current := Current(ctx)\n\tif err := s.Auth.Revoke(ctx, current.Profile.ID, current.SessionID); err != nil {",
		"if err := ctx.Err(); err != nil {")
	replaceInProject(t, dir, "web/app/pages/login.vue", "The email or password is incorrect.", "The password is incorrect.")
	run(true, "make", "test-unit")
	if out := run(true, "sh", "scripts/test-packages.sh", "feature"); !strings.Contains(out, "/tests/browser") {
		t.Errorf("make test-feature and make cover leave the browser tests out: %s", out)
	}
	stray := filepath.Join(dir, "web/tests/other-settings/stray.spec.ts")
	if err := os.Mkdir(filepath.Dir(stray), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(stray, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	out := suite(false)
	for _, want := range []string{"runs web/tests/other-settings/stray.spec.ts", "Expected: 401", `Expected: "The email or password is incorrect."`, "web/test-results/default/api.log"} {
		if !strings.Contains(out, want) {
			t.Errorf("the failed suite does not report %q: %s", want, out)
		}
	}
	for _, group := range []string{"default", "csrf-off"} {
		traces, err := filepath.Glob(filepath.Join(dir, "web/test-results", group, "*", "trace.zip"))
		if err != nil || len(traces) == 0 {
			t.Errorf("no trace of the failed specs of group %s (%v)", group, err)
		}
	}
}

// below lists the processes that root started, directly or not.
func below(t *testing.T, root int) []int {
	t.Helper()
	out, err := exec.Command("ps", "-A", "-o", "pid=,ppid=").Output()
	if err != nil {
		t.Fatal(err)
	}
	children := map[int][]int{}
	for line := range strings.Lines(string(out)) {
		var pid, parent int
		if _, err := fmt.Sscan(line, &pid, &parent); err != nil {
			t.Fatalf("%v: %s", err, line)
		}
		children[parent] = append(children[parent], pid)
	}
	var found []int
	for next := slices.Clone(children[root]); len(next) > 0; next = next[1:] {
		found = append(found, next[0])
		next = append(next, children[next[0]]...)
	}
	return found
}
