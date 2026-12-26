package installer_test

import (
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"go.yaml.in/yaml/v3"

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
// Git remote, then GitHub Actions.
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
			if !strings.Contains(string(out), "ci="+tc.want+" ") {
				t.Errorf("summary lacks ci=%s: %s", tc.want, out)
			}
			for ci, file := range pipelines {
				_, err := os.Stat(filepath.Join(dir, file))
				if (ci == tc.want && err != nil) || (ci != tc.want && !os.IsNotExist(err)) {
					t.Errorf("%s for ci=%s: %v", file, tc.want, err)
				}
			}
		})
	}
}

// Every project gets the same verification: the jobs of either pipeline run
// the parts of make ci, which a project without a pipeline runs whole.
func TestPipelinesRunMakeCI(t *testing.T) {
	installer := support.BuildInstaller(t)
	for projectType, want := range map[string][]string{
		"api":       {"build", "check", "cover", "image"},
		"fullstack": {"build", "check", "cover", "image", "web-build", "web-image"},
	} {
		for _, ci := range []string{"github", "gitlab", "none"} {
			t.Run(projectType+"/"+ci, func(t *testing.T) {
				dir := filepath.Join(t.TempDir(), "ledger")
				create(t, installer, dir, "--type", projectType, "--ci", ci)
				_, parts, found := strings.Cut(projectFile(t, dir, "Makefile"), "\nci: ")
				if !found {
					t.Fatal("the Makefile has no ci target")
				}
				parts, _, _ = strings.Cut(parts, "\n")
				if got := slices.Sorted(slices.Values(strings.Fields(parts))); !slices.Equal(got, want) {
					t.Errorf("make ci runs %q, want %q", got, want)
				}
				if ci == "none" {
					return
				}
				if got := slices.Sorted(maps.Keys(pipelineTargets(t, projectFile(t, dir, pipelines[ci])))); !slices.Equal(got, want) {
					t.Errorf("%s runs %q, want %q", pipelines[ci], got, want)
				}
			})
		}
	}
}

// gitLabKeywords are the top-level keys that GitLab reserves. It rejects the
// whole file when a job uses one as its name.
var gitLabKeywords = []string{
	"after_script", "before_script", "cache", "default", "image", "include",
	"services", "spec", "stages", "types", "variables", "workflow",
}

// GitLab reads every other top-level key as a job, so no job may be named
// like a keyword.
func TestGitLabJobNames(t *testing.T) {
	installer := support.BuildInstaller(t)
	for _, projectType := range []string{"api", "fullstack"} {
		t.Run(projectType, func(t *testing.T) {
			dir := filepath.Join(t.TempDir(), "ledger")
			create(t, installer, dir, "--type", projectType, "--ci", "gitlab")
			var entries map[string]any
			if err := yaml.Unmarshal([]byte(projectFile(t, dir, pipelines["gitlab"])), &entries); err != nil {
				t.Fatal(err)
			}
			jobs := 0
			for name, entry := range entries {
				job, _ := entry.(map[string]any)
				if job["script"] == nil {
					continue
				}
				jobs++
				if slices.Contains(gitLabKeywords, name) {
					t.Errorf("job %q has the name of a GitLab keyword", name)
				}
			}
			if jobs != 4 {
				t.Errorf("the pipeline has %d jobs, want 4", jobs)
			}
		})
	}
}

// pipelineTargets parses a pipeline and returns the Make targets that its
// jobs run.
func pipelineTargets(t *testing.T, pipeline string) map[string]bool {
	t.Helper()
	var document any
	if err := yaml.Unmarshal([]byte(pipeline), &document); err != nil {
		t.Fatal(err)
	}
	targets := map[string]bool{}
	var visit func(node any)
	visit = func(node any) {
		switch node := node.(type) {
		case map[string]any:
			for _, value := range node {
				visit(value)
			}
		case []any:
			for _, value := range node {
				visit(value)
			}
		case string:
			if command := strings.Fields(node); len(command) > 1 && command[0] == "make" {
				targets[command[1]] = true
			}
		}
	}
	visit(document)
	return targets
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
// persistence, layout and unit tests, whose suites run with one command.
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
	cmd := exec.Command("make", "playground", "PLAYGROUND="+playground, "NAME=shop", "DB=mysql", "ORM=sqlc", "LAYOUT=feature", "CI=gitlab", "UNIT_TESTS=true", "GUIDE=claude-code")
	cmd.Dir = root
	cmd.Env = append(os.Environ(), "TRANSPORT=grpc") // only command-line answers apply
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("make playground: %v %s", err, out)
	}
	for _, want := range []string{"transport=both db=mysql orm=sqlc", "layout=feature", "ci=gitlab", "unit tests=true", "guide=claude-code"} {
		if !strings.Contains(string(out), want) {
			t.Errorf("summary lacks %q: %s", want, out)
		}
	}
	dir := filepath.Join(playground, "shop")
	if _, err := os.Stat(filepath.Join(dir, "internal/platform/data/sqlcdb")); err != nil {
		t.Fatalf("layout override: %v", err)
	}
	for _, target := range []string{"cover"} {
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
