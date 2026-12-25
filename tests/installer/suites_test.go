package installer_test

import (
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/yhagus/kratos-craft/tests/support"
)

// strayTests lists the Go test files of the project in dir that sit outside
// tests/, where the feature suites live.
func strayTests(t *testing.T, dir string) []string {
	t.Helper()
	var stray []string
	err := fs.WalkDir(os.DirFS(dir), ".", func(name string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() && strings.HasSuffix(name, "_test.go") && !strings.HasPrefix(name, "tests/") {
			stray = append(stray, name)
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return stray
}

// Every project gets the feature suite. --unit-tests adds examples beside
// the code they exercise, in either layout, and the command that runs them.
func TestUnitTestsOption(t *testing.T) {
	installer := support.BuildInstaller(t)
	for _, tc := range []struct {
		name string
		args []string
		unit []string
	}{
		{"off by default", nil, nil},
		{"layer-first", []string{"--unit-tests"},
			[]string{"internal/biz/auth_test.go", "internal/biz/delivery_test.go", "internal/biz/role_test.go"}},
		{"feature-first", []string{"--unit-tests", "--layout", "feature", "--pattern", "cqrs"},
			[]string{"internal/auth/auth_test.go", "internal/platform/delivery_test.go", "internal/role/role_test.go"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := filepath.Join(t.TempDir(), "ledger")
			args := append([]string{dir, "--no-install", "--no-git"}, tc.args...)
			plan, err := exec.Command(installer, append(args, "--dry-run")...).CombinedOutput()
			if err != nil {
				t.Fatalf("plan: %v %s", err, plan)
			}
			if out, err := exec.Command(installer, append(args, "--yes")...).CombinedOutput(); err != nil {
				t.Fatalf("create: %v %s", err, out)
			}
			if got := strayTests(t, dir); !slices.Equal(got, tc.unit) {
				t.Errorf("tests outside tests/ = %q, want %q", got, tc.unit)
			}
			for _, name := range append([]string{"tests/migration/auth_test.go"}, tc.unit...) {
				if !strings.Contains(string(plan), "  file "+name+"\n") {
					t.Errorf("the plan lacks %s", name)
				}
			}
			targets := makeTargets(t, dir)
			enabled := len(tc.unit) > 0
			for target, want := range map[string]bool{"test": true, "test-feature": true, "test-unit": enabled} {
				if targets[target] != want {
					t.Errorf("make %s exists=%t, want %t", target, targets[target], want)
				}
			}
			readme := projectFile(t, dir, "README.md")
			if documented := strings.Contains(readme, "make test-unit"); documented != enabled {
				t.Errorf("README documents make test-unit=%t, want %t", documented, enabled)
			}
			if enabled && !strings.Contains(readme, tc.unit[1]) {
				t.Errorf("README does not point to %s", tc.unit[1])
			}
		})
	}
}

// Each test command runs the suites it names: a failing feature scenario
// stops every command but test-unit, a failing unit test every command but
// test-feature, and a command whose suite is gone fails instead of passing.
// A stand-in replaces the feature suites, which need Docker.
func TestSuiteCommands(t *testing.T) {
	installer := support.BuildInstaller(t)
	for _, tc := range []struct {
		name, unitDir string
		args          []string
	}{
		{"layer-first", "internal/biz", nil},
		{"feature-first", "internal/role", []string{"--layout", "feature", "--pattern", "cqrs", "--db", "mongodb"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := filepath.Join(t.TempDir(), "ledger")
			args := append([]string{dir, "--unit-tests", "--yes", "--no-install", "--no-git"}, tc.args...)
			if out, err := exec.Command(installer, args...).CombinedOutput(); err != nil {
				t.Fatalf("create: %v %s", err, out)
			}
			// The commands every pipeline and make ci test with.
			commands := []string{"test", "test-feature", "test-unit"}
			if !testing.Short() {
				commands = append(commands, "cover", "test-race")
			}
			expect := func(state, wantOutput string, passing ...string) {
				t.Helper()
				for _, target := range commands {
					cmd := exec.Command("make", target)
					cmd.Dir = dir
					cmd.Env = append(os.Environ(), "GOWORK=off")
					out, err := cmd.CombinedOutput()
					if want := slices.Contains(passing, target); (err == nil) != want {
						t.Errorf("%s: make %s passed=%t, want %t\n%s", state, target, err == nil, want, out)
					} else if !want && !strings.Contains(string(out), wantOutput) {
						t.Errorf("%s: make %s does not report %q:\n%s", state, target, wantOutput, out)
					}
				}
			}
			write := func(name, body string) {
				t.Helper()
				file := filepath.Join(dir, name)
				if err := os.MkdirAll(filepath.Dir(file), 0755); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(file, []byte(body), 0600); err != nil {
					t.Fatal(err)
				}
			}
			if err := os.RemoveAll(filepath.Join(dir, "tests")); err != nil {
				t.Fatal(err)
			}
			const scenario = "tests/signin/signin_test.go"
			write(scenario, "package signin_test\n\nimport \"testing\"\n\nfunc TestSignIn(t *testing.T) { t.Error(\"regression\") }\n")
			expect("broken feature", "--- FAIL: TestSignIn", "test-unit")

			write(scenario, "package signin_test\n\nimport \"testing\"\n\nfunc TestSignIn(t *testing.T) {}\n")
			broken := tc.unitDir + "/broken_test.go"
			write(broken, "package "+filepath.Base(tc.unitDir)+"\n\nimport \"testing\"\n\nfunc TestBrokenRule(t *testing.T) { t.Error(\"regression\") }\n")
			expect("broken unit", "--- FAIL: TestBrokenRule", "test-feature")

			for _, name := range strayTests(t, dir) {
				if err := os.Remove(filepath.Join(dir, name)); err != nil {
					t.Fatal(err)
				}
			}
			expect("no unit tests", "No unit tests found", "test-feature")
		})
	}
}

// The feature suite is mandatory: without it no pipeline command passes,
// whichever provider the project uses.
func TestPipelinesRequireFeatureSuite(t *testing.T) {
	installer := support.BuildInstaller(t)
	for _, ci := range []string{"github", "gitlab", "none"} {
		t.Run(ci, func(t *testing.T) {
			dir := filepath.Join(t.TempDir(), "ledger")
			if out, err := exec.Command(installer, dir, "--ci", ci, "--unit-tests", "--yes", "--no-install", "--no-git").CombinedOutput(); err != nil {
				t.Fatalf("create: %v %s", err, out)
			}
			// make ci is the local-only check; the pipelines call its parts.
			target := "ci"
			if ci != "none" {
				target = "cover"
				if !strings.Contains(projectFile(t, dir, pipelines[ci]), "make cover\n") {
					t.Fatalf("%s does not run the tests", pipelines[ci])
				}
			}
			if err := os.RemoveAll(filepath.Join(dir, "tests")); err != nil {
				t.Fatal(err)
			}
			args := []string{target}
			if target == "ci" {
				args = append(args, "--assume-old=check")
			}
			cmd := exec.Command("make", args...)
			cmd.Dir = dir
			out, err := cmd.CombinedOutput()
			if err == nil || !strings.Contains(string(out), "No feature tests found") {
				t.Errorf("make %s without feature tests: %v\n%s", target, err, out)
			}
		})
	}
}
