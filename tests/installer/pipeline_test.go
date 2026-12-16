package installer_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/yhagus/kratos-craft/tests/support"
)

// pipelines maps each CI choice to the pipeline file it ships.
var pipelines = map[string]string{
	"github": ".github/workflows/ci.yml",
	"gitlab": ".gitlab-ci.yml",
}

var targetName = regexp.MustCompile(`^[a-z][a-z-]*$`)

// makeCommand matches a pipeline step or script line that runs make.
var makeCommand = regexp.MustCompile(`(?m)^\s*-\s+(?:run:\s+)?make ([a-z][a-z-]*)`)

// The pipeline provider comes from --ci, then a preset, then the target's
// Git remote, then GitHub Actions. Each pipeline runs Make targets the
// project defines.
func TestPipelineSelection(t *testing.T) {
	installer := support.BuildInstaller(t)
	for _, tc := range []struct {
		name, remote, preset string
		args                 []string
		want                 string
	}{
		{name: "no remote", want: "github"},
		{name: "GitHub remote", remote: "https://github.com/acme/ledger.git", want: "github"},
		{name: "GitLab remote", remote: "git@gitlab.com:acme/ledger.git", want: "gitlab"},
		{name: "self-managed GitLab", remote: "https://gitlab.acme.dev/team/ledger.git", want: "gitlab"},
		{name: "flag over remote", remote: "git@gitlab.com:acme/ledger.git", args: []string{"--ci", "github"}, want: "github"},
		{name: "preset over remote", remote: "git@gitlab.com:acme/ledger.git", preset: "ci: none\n", want: "none"},
		{name: "no pipeline", args: []string{"--ci", "none"}, want: "none"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := filepath.Join(t.TempDir(), "ledger")
			if tc.remote != "" {
				for _, args := range [][]string{{"init", dir}, {"-C", dir, "remote", "add", "origin", tc.remote}} {
					if out, err := exec.Command("git", args...).CombinedOutput(); err != nil {
						t.Fatalf("git %v: %v %s", args, err, out)
					}
				}
			}
			args := append([]string{dir, "--module", "example.org/acme/ledger", "--yes", "--force", "--no-install", "--no-git"}, tc.args...)
			if tc.preset != "" {
				preset := filepath.Join(t.TempDir(), "preset.yaml")
				if err := os.WriteFile(preset, []byte(tc.preset), 0600); err != nil {
					t.Fatal(err)
				}
				args = append(args, "--config", preset)
			}
			out, err := exec.Command(installer, args...).CombinedOutput()
			if err != nil {
				t.Fatalf("create: %v %s", err, out)
			}
			if !strings.Contains(string(out), "ci="+tc.want+"\n") {
				t.Errorf("summary lacks ci=%s: %s", tc.want, out)
			}
			for ci, file := range pipelines {
				body, err := os.ReadFile(filepath.Join(dir, file))
				if ci != tc.want {
					if !os.IsNotExist(err) {
						t.Errorf("%s shipped for ci=%s", file, tc.want)
					}
					continue
				}
				if err != nil {
					t.Fatal(err)
				}
				defined := makeTargets(t, dir)
				var runs int
				for _, m := range makeCommand.FindAllStringSubmatch(string(body), -1) {
					runs++
					if !defined[m[1]] {
						t.Errorf("%s runs undefined target %s", file, m[1])
					}
				}
				if runs == 0 {
					t.Errorf("%s runs no make targets", file)
				}
			}
			readme, err := os.ReadFile(filepath.Join(dir, "README.md"))
			if err != nil || !strings.Contains(string(readme), "## Continuous integration") || !strings.Contains(string(readme), "make ci") {
				t.Errorf("README lacks pipeline instructions: %v", err)
			}
		})
	}
}

// The developer commands pass on a fresh project, and the format and import
// checks fail on hand-written files until make fmt and make imports fix
// them. The module path has no dot, which goimports would otherwise group
// with the standard library.
func TestDeveloperCommands(t *testing.T) {
	if testing.Short() {
		t.Skip("downloads and runs pinned tools")
	}
	dir := filepath.Join(t.TempDir(), "ledger")
	if out, err := exec.Command(support.BuildInstaller(t), dir, "--yes", "--no-git").CombinedOutput(); err != nil {
		t.Fatalf("create: %v %s", err, out)
	}
	makeProject := func(wantSuccess bool, args ...string) string {
		t.Helper()
		cmd := exec.Command("make", args...)
		cmd.Dir = dir
		out, err := cmd.CombinedOutput()
		if (err == nil) != wantSuccess {
			t.Fatalf("make %v: %v %s", args, err, out)
		}
		return string(out)
	}
	makeProject(true, "fmt-check", "imports-check", "vet", "lint", "build")
	for _, command := range []string{"server", "migrate", "seed"} {
		if _, err := os.Stat(filepath.Join(dir, "bin", command)); err != nil {
			t.Errorf("make build: %v", err)
		}
	}

	const file = "internal/biz/clock.go"
	unformatted := "package biz\n\nimport (\n\t\"ledger/internal/conf\"\n\t\"github.com/go-kratos/kratos/v3/middleware\"\n)\n\nvar  _ = conf.Config{}\nvar _ middleware.Handler\n"
	if err := os.WriteFile(filepath.Join(dir, file), []byte(unformatted), 0644); err != nil {
		t.Fatal(err)
	}
	for _, check := range []struct{ fail, fix string }{{"fmt-check", "fmt"}, {"imports-check", "imports"}} {
		if out := makeProject(false, check.fail); !strings.Contains(out, file) || !strings.Contains(out, "make "+check.fix) {
			t.Errorf("make %s does not name %s and its fix: %s", check.fail, file, out)
		}
		makeProject(true, check.fix)
		makeProject(true, check.fail)
	}
	makeProject(true, "build")
}

// make playground renders a Git-ignored project with the selected
// persistence and layout, whose generated files are current and whose
// feature suite runs with one command.
func TestPlayground(t *testing.T) {
	if testing.Short() {
		t.Skip("runs the generated feature suite")
	}
	root, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	ignored := exec.Command("git", "check-ignore", "-q", ".playground/app")
	ignored.Dir = root
	if err := ignored.Run(); err != nil {
		t.Errorf(".playground is not ignored: %v", err)
	}
	playground := t.TempDir()
	cmd := exec.Command("make", "playground", "PLAYGROUND="+playground, "NAME=shop", "DB=mysql", "ORM=sqlc", "LAYOUT=feature", "CI=gitlab")
	cmd.Dir = root
	cmd.Env = append(os.Environ(), "TRANSPORT=grpc") // only command-line answers apply
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("make playground: %v %s", err, out)
	}
	for _, want := range []string{"transport=both db=mysql orm=sqlc", "layout=feature", "ci=gitlab"} {
		if !strings.Contains(string(out), want) {
			t.Errorf("summary lacks %q: %s", want, out)
		}
	}
	dir := filepath.Join(playground, "shop")
	if _, err := os.Stat(filepath.Join(dir, "internal/platform/data/sqlcdb")); err != nil {
		t.Fatalf("layout override: %v", err)
	}
	for _, target := range []string{"generate-check", "cover"} {
		cmd := exec.Command("make", target)
		cmd.Dir = dir
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("make %s: %v %s", target, err, out)
		}
	}
	if _, err := os.Stat(filepath.Join(dir, "coverage.out")); err != nil {
		t.Errorf("make cover: %v", err)
	}
}

// makeTargets lists the targets the Makefile in dir defines, read from
// make's database without running any recipe.
func makeTargets(t *testing.T, dir string) map[string]bool {
	t.Helper()
	cmd := exec.Command("make", "-pRrq", "-f", "Makefile", "kratos-craft-probe")
	cmd.Dir = dir
	// -q exits non-zero for the unknown goal after printing the database.
	out, _ := cmd.Output()
	targets := map[string]bool{}
	for _, line := range strings.Split(string(out), "\n") {
		if name, _, ok := strings.Cut(line, ":"); ok && targetName.MatchString(name) && !strings.HasPrefix(line[len(name):], ":=") {
			targets[name] = true
		}
	}
	if len(targets) == 0 {
		t.Fatalf("no targets in %s/Makefile", dir)
	}
	return targets
}
