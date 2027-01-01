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

// make test, and the commands pipelines test with, run every Go test of the
// project wherever it is, while test-feature and test-unit select theirs by
// location. A command whose suite is gone fails instead of passing. A stand-in
// replaces the feature suites, which need Docker.
func TestSuiteCommands(t *testing.T) {
	installer := support.BuildInstaller(t)
	for _, tc := range []struct {
		name, codeDir string
		unitTests     bool
		args          []string
	}{
		{"layer-first", "internal/biz", true, nil},
		{"feature-first", "internal/role", true, []string{"--layout", "feature", "--pattern", "cqrs", "--db", "mongodb"}},
		{"feature tests alone", "internal/biz", false, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			dir := filepath.Join(t.TempDir(), "ledger")
			args := append([]string{dir, "--yes", "--no-install", "--no-git"}, tc.args...)
			commands, unitRuns := []string{"test", "test-feature"}, 0
			if tc.unitTests {
				unitRuns = 1
				args = append(args, "--unit-tests")
				commands = append(commands, "test-unit")
			}
			if out, err := exec.Command(installer, args...).CombinedOutput(); err != nil {
				t.Fatalf("create: %v %s", err, out)
			}
			// The commands every pipeline and make ci test with.
			if !testing.Short() {
				commands = append(commands, "cover", "test-race")
			}
			// expect runs every command and returns their output. Those in passing
			// succeed, and the others fail and print wantOutput.
			expect := func(state, wantOutput string, passing ...string) map[string]string {
				t.Helper()
				output := map[string]string{}
				for _, target := range commands {
					cmd := exec.Command("make", target)
					cmd.Dir = dir
					cmd.Env = append(os.Environ(), "GOWORK=off")
					out, err := cmd.CombinedOutput()
					output[target] = string(out)
					if want := slices.Contains(passing, target); (err == nil) != want {
						t.Errorf("%s: make %s passed=%t, want %t\n%s", state, target, err == nil, want, out)
					} else if !want && !strings.Contains(output[target], wantOutput) {
						t.Errorf("%s: make %s does not report %q:\n%s", state, target, wantOutput, out)
					}
				}
				return output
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
			expect("no feature tests", "No feature tests found", "test-unit")

			// A remaining helper package and an excluded test file must not
			// stand in for a runnable suite.
			const helper = "tests/helpers/helper_test.go"
			write(helper, `package helpers_test
import "testing"
func Testhelper() {}
func TestMain(m *testing.M) { m.Run() }
`)
			write("tests/helpers/ignored_test.go", "//go:build ignore\n\npackage helpers_test\nimport \"testing\"\nfunc TestIgnored(t *testing.T) {}\n")
			expect("feature helpers only", "No feature tests found", "test-unit")

			if !tc.unitTests {
				// With *testing.T the same name is a test, except in builds
				// where the file is excluded.
				write(helper, `//go:build !race

package helpers_test
import "testing"
func TestMain(t *testing.T) {}
`)
				expect("ordinary TestMain", "No feature tests found", "test", "test-feature")
				write(helper, "package helpers_test\n\nfunc helper() {}\n")
			}

			const scenario = "tests/signin/signin_test.go"
			write(scenario, "package signin_test\n\nimport \"testing\"\n\nfunc TestSignIn(t *testing.T) { t.Error(\"regression\") }\n")
			expect("broken feature", "--- FAIL: TestSignIn", "test-unit")

			write(scenario, "package signin_test\n\nimport \"testing\"\n\nfunc TestSignIn(t *testing.T) {}\n")
			ran := expect("intact", "", commands...)["test"]
			for pkg, want := range map[string]int{"tests/signin": 1, tc.codeDir: unitRuns} {
				if got := strings.Count(ran, "ok  \tledger/"+pkg+"\t"); got != want {
					t.Errorf("make test tested %s %d times, want %d:\n%s", pkg, got, want, ran)
				}
			}

			broken := tc.codeDir + "/broken_test.go"
			write(broken, "package "+filepath.Base(tc.codeDir)+"\n\nimport \"testing\"\n\nfunc TestBrokenRule(t *testing.T) { t.Error(\"regression\") }\n")
			expect("broken test beside the code", "--- FAIL: TestBrokenRule", "test-feature")

			if !tc.unitTests {
				return
			}
			for _, name := range strayTests(t, dir) {
				if err := os.Remove(filepath.Join(dir, name)); err != nil {
					t.Fatal(err)
				}
			}
			expect("no unit tests", "No unit tests found", "test-feature")
			write(tc.codeDir+"/helper_test.go", "package "+filepath.Base(tc.codeDir)+"\n\nfunc helper() {}\n")
			expect("unit helpers only", "No unit tests found", "test-feature")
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
