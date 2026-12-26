package installer_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/yhagus/kratos-craft/tests/support"
)

// optionalRenders combine the optional choices with contrasting backends:
// every persistence pairing, both values of every other choice, and each
// option with and without the others. They stay a short list, because
// crossing the options with the matrix would render 1,920 projects.
var optionalRenders = []rendering{
	{appCombo{"both", pairing{"postgres", "gorm"}, "standard", "layer"}, "local", "github", "fullstack", true, "claude-code"},
	{appCombo{"both", pairing{"mysql", "sqlc"}, "standard", "layer"}, "local", "gitlab", "fullstack", true, "claude-code"},
	{appCombo{"http", pairing{"mongodb", "mongo-driver"}, "cqrs", "feature"}, "docker", "none", "fullstack", true, "claude-code"},
	{appCombo{"http", pairing{"postgres", "sqlc"}, "cqrs", "layer"}, "docker", "github", "fullstack", true, "none"},
	{appCombo{"both", pairing{"mysql", "gorm"}, "standard", "feature"}, "local", "none", "fullstack", false, "claude-code"},
	{appCombo{"both", pairing{"mongodb", "mongo-driver"}, "standard", "layer"}, "docker", "gitlab", "api", true, "claude-code"},
}

// optionalProjects are the renders that TestOptionalProjects also runs: every
// option on a relational backend with a pipeline, and on a document backend
// without one.
var optionalProjects = []rendering{optionalRenders[1], optionalRenders[2]}

// Projects that combine the optional choices pass the checks of the matrix.
func TestOptionalRenders(t *testing.T) {
	installer := support.BuildInstaller(t)
	for _, r := range optionalRenders {
		t.Run(r.String(), func(t *testing.T) {
			t.Parallel()
			vetProject(t, checkRender(t, installer, r))
		})
	}
}

// A project with every option passes its own verification from a fresh
// checkout, with the commands of its pipeline or, without one, make ci. That
// covers formatting, lint, vulnerabilities, regeneration, the web checks and
// build, both kinds of tests, the browser journeys and the images. It leaves
// nothing in the checkout that Git does not ignore.
func TestOptionalProjects(t *testing.T) {
	if testing.Short() {
		t.Skip("downloads the web dependencies and needs Docker")
	}
	requireWebTools(t)
	requireDocker(t)
	installer := support.BuildInstaller(t)
	// One at a time: each suite starts its own containers, and CI runs shards
	// in parallel jobs.
	for _, r := range shard(t, optionalProjects) {
		t.Run(r.String(), func(t *testing.T) {
			dir := filepath.Join(t.TempDir(), "ledger")
			run := func(name string, args ...string) string {
				t.Helper()
				cmd := exec.Command(name, args...)
				cmd.Dir, cmd.Env = dir, append(os.Environ(), "GOWORK=off", "NUXT_TELEMETRY_DISABLED=1")
				out, err := cmd.CombinedOutput()
				if err != nil {
					t.Fatalf("%s %s in a project from kratos-craft %s: %v\n%s", name, strings.Join(args, " "), strings.Join(r.args(), " "), err, failureExcerpt(out))
				}
				return string(out)
			}
			create(t, installer, dir, append(r.args(), "--module", matrixModule)...)
			run("git", "init", "--quiet")
			run("git", "add", "--all")
			run("pnpm", "--dir", "web", "install", "--frozen-lockfile")
			run("pnpm", "--dir", "web", "exec", "playwright", "install", "--only-shell", "chromium")

			image := "kratos-craft-options:" + strings.ToLower(filepath.Base(filepath.Dir(dir))) + "-" + r.pairing.db
			webImage := image + "-web"
			t.Cleanup(func() { exec.Command("docker", "rmi", "-f", image, webImage).Run() })
			targets := []string{"ci"}
			if r.ci != "none" {
				// The jobs of a pipeline do not depend on each other.
				targets = []string{"check", "web-build", "cover", "build", "image", "web-image"}
				if got := pipelineTargets(t, projectFile(t, dir, pipelines[r.ci])); len(got) != len(targets) || slices.ContainsFunc(targets, func(target string) bool { return !got[target] }) {
					t.Errorf("%s runs %v, want %q", pipelines[r.ci], got, targets)
				}
			}
			var output strings.Builder
			for _, target := range targets {
				output.WriteString(run("make", target, "IMAGE="+image, "WEB_IMAGE="+webImage))
			}
			units := "internal/biz"
			if r.layout == "feature" {
				units = "internal/role"
			}
			for _, suite := range []string{"tests/browser", "tests/migration", units} {
				if !strings.Contains(output.String(), "ok  \t"+matrixModule+"/"+suite+"\t") {
					t.Errorf("no passed tests in %s:\n%s", suite, failureExcerpt([]byte(output.String())))
				}
			}
			run("docker", "image", "inspect", image, webImage)
			if changed := run("git", "diff", "--stat") + run("git", "ls-files", "--others", "--exclude-standard"); changed != "" {
				t.Errorf("verification changed the checkout:\n%s", changed)
			}
		})
	}
}
