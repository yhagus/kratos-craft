package installer_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/yhagus/kratos-craft/tests/support"
)

// reported matches a finding of make tests-check: file:line:column: message.
var reported = regexp.MustCompile(`(?m)^(\S+(?:_test\.go|\.spec\.ts)):(\d+):\d+: .+$`)

// make tests-check rejects assertions that cannot fail and accepts
// independent expectations, with the same rules in this repository and in a
// generated project. make check runs it in both, whatever the pipeline.
func TestTautologyCheck(t *testing.T) {
	root, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	project := filepath.Join(t.TempDir(), "ledger")
	if out, err := exec.Command(support.BuildInstaller(t), project, "--yes", "--no-git", "--no-install", "--ci", "none").CombinedOutput(); err != nil {
		t.Fatalf("create: %v %s", err, out)
	}
	runMake := func(t *testing.T, dir string, args ...string) (string, error) {
		t.Helper()
		cmd := exec.Command("make", args...)
		cmd.Dir = dir
		out, err := cmd.CombinedOutput()
		return string(out), err
	}

	for name, dir := range map[string]string{"installer": root, "generated project": project} {
		t.Run(name, func(t *testing.T) {
			if out, err := runMake(t, dir, "tests-check"); err != nil {
				t.Fatalf("the shipped tests fail: %v %s", err, out)
			}

			if out, err := runMake(t, dir, "tests-check", "GO_TESTS="+t.TempDir()); err == nil {
				t.Errorf("a directory without tests passes: %s", out)
			}

			independent := t.TempDir()
			copyFixture(t, "independent.go.txt", filepath.Join(independent, "independent_test.go"))
			if out, err := runMake(t, dir, "tests-check", "GO_TESTS="+independent); err != nil {
				t.Errorf("independent expectations rejected: %v %s", err, out)
			}

			tautologies := t.TempDir()
			want := copyFixture(t, "tautologies.go.txt", filepath.Join(tautologies, "tautologies_test.go"))
			out, err := runMake(t, dir, "tests-check", "GO_TESTS="+tautologies)
			if err == nil {
				t.Errorf("tautologies accepted: %s", out)
			}
			if got := reportedLines(t, out); !slices.Equal(got, want) {
				t.Errorf("reported lines %v, want %v: %s", got, want, out)
			}
		})
	}

	// The installer's own check would run this test again, so read its steps.
	if out, err := runMake(t, root, "--dry-run", "check"); err != nil || !strings.Contains(out, "check-tests.go") {
		t.Errorf("the installer's make check skips tests-check: %v %s", err, out)
	}
	copyFixture(t, "tautologies.go.txt", filepath.Join(project, "tests", "mail", "tautologies_test.go"))
	out, err := runMake(t, project, "check")
	if err == nil || !strings.Contains(out, "tests/mail/tautologies_test.go:18:5: ") {
		t.Errorf("the project's make check does not report the tautology: %v %s", err, out)
	}
}

// reportedLines returns the line of every finding in the output of
// make tests-check, in ascending order.
func reportedLines(t *testing.T, out string) []int {
	t.Helper()
	var lines []int
	for _, finding := range reported.FindAllStringSubmatch(out, -1) {
		line, err := strconv.Atoi(finding[2])
		if err != nil {
			t.Fatal(err)
		}
		lines = append(lines, line)
	}
	slices.Sort(lines)
	return lines
}

// copyFixture writes an integrity fixture to path and returns the lines it
// marks as tautologies.
func copyFixture(t *testing.T, name, path string) []int {
	t.Helper()
	body, err := os.ReadFile(filepath.Join("testdata", "integrity", name))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, body, 0o644); err != nil {
		t.Fatal(err)
	}
	var marked []int
	for i, line := range strings.Split(string(body), "\n") {
		if strings.HasSuffix(line, "// tautology") {
			marked = append(marked, i+1)
		}
	}
	return marked
}
