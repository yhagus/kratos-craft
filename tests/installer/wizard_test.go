//go:build unix

package installer_test

import (
	"context"
	"errors"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/creack/pty"
	"github.com/yhagus/kratos-craft/tests/support"
)

type response struct{ prompt, keys string }

func dialogue(t *testing.T, dir string, command []string, steps ...response) (string, error) {
	t.Helper()
	// Generous: CI runs this beside hundreds of parallel renders.
	ctx, cancel := context.WithTimeout(t.Context(), 60*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, command[0], command[1:]...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "TERM=xterm-256color", "NO_COLOR=1")
	tty, err := pty.StartWithSize(cmd, &pty.Winsize{Rows: 30, Cols: 110})
	if err != nil {
		t.Fatal(err)
	}
	defer tty.Close()
	var transcript strings.Builder
	buf := make([]byte, 4096)
	start := 0
	for {
		n, err := tty.Read(buf)
		transcript.Write(buf[:n])
		if len(steps) > 0 && strings.Contains(transcript.String()[start:], steps[0].prompt) {
			start = transcript.Len()
			if _, err := tty.WriteString(steps[0].keys); err != nil {
				t.Fatal(err)
			}
			steps = steps[1:]
		}
		if err != nil {
			break
		}
	}
	err = cmd.Wait()
	if len(steps) > 0 || ctx.Err() != nil {
		t.Fatalf("remaining %q, exit %v\n%q", steps, err, transcript.String())
	}
	return transcript.String(), err
}

// recommended and customize answer the question that picks the wizard path.
var (
	recommended = response{"Recommended settings", "\r"}
	customize   = response{"Customize everything", "j\r"}
)

// apiOnly and fullstack answer the project type question, which starts on
// API only.
var (
	apiOnly   = response{"What would you like to build?", "\r"}
	fullstack = response{"What would you like to build?", "j\r"}
)

// noGuide and claudeCode answer the Project Guide question, which starts on
// None.
var (
	noGuide    = response{"Project Guide", "\r"}
	claudeCode = response{"Project Guide", "j\r"}
)

// customizeQuestions lists the title of every question the longer path asks,
// in order. Add a new question here.
var customizeQuestions = []string{
	"What would you like to build?", "Transport", "Database", "Pattern", "Layout", "Development environment", "CI provider",
	"Add unit tests?", "Project Guide", "Require email verification?", "Enable CSRF checks?", "Install dependencies?", "Initialize Git?",
}

// byFlag stands for the answer to a question that a flag or preset answers,
// so the wizard does not ask it.
var byFlag = response{}

// switchesByFlag holds the answers of a run whose flags or preset settle the
// four questions about what to turn off.
var switchesByFlag = map[string]response{
	"Require email verification?": byFlag, "Enable CSRF checks?": byFlag, "Install dependencies?": byFlag, "Initialize Git?": byFlag,
}

// customized takes the longer path and answers its questions with answers, by
// title, accepting the default of every other one.
func customized(t *testing.T, answers map[string]response) []response {
	t.Helper()
	for title := range answers {
		if !slices.Contains(customizeQuestions, title) {
			t.Fatalf("no question is titled %q", title)
		}
	}
	steps := []response{customize}
	for _, title := range customizeQuestions {
		answer, ok := answers[title]
		if !ok {
			answer = response{title, "\r"}
		}
		if answer != byFlag {
			steps = append(steps, answer)
		}
	}
	return steps
}

// The shorter path asks for the directory, module, project type, database and
// Project Guide alone, and creates what the same choices given as flags or in
// a preset create.
func TestWizardRecommended(t *testing.T) {
	t.Parallel()
	installer := support.BuildInstaller(t)
	for _, tc := range []struct {
		db, keys, orm string
		build         response
		projectType   string
		assist        response
		guide         string
	}{
		{"postgres", "\r", "gorm", fullstack, "fullstack", claudeCode, "claude-code"},
		{"mysql", "j\r", "gorm", apiOnly, "api", claudeCode, "claude-code"},
		{"mongodb", "jj\r", "mongo-driver", fullstack, "fullstack", noGuide, "none"},
	} {
		t.Run(tc.db, func(t *testing.T) {
			t.Parallel()
			dir := t.TempDir()
			out, err := dialogue(t, dir, []string{installer, "--no-install", "--no-git"},
				response{"Project directory", "\x15shop\r"}, response{"Module path", "\x15example.org/team/shop\r"},
				recommended, tc.build, response{"MongoDB", tc.keys}, tc.assist, response{"Create project?", "y"})
			if err != nil {
				t.Fatalf("wizard: %v %q", err, out)
			}
			for _, unasked := range []string{"Transport", "Pattern", "Layout", "Development environment", "CI provider", "Add unit tests?", "Require email verification?", "Enable CSRF checks?"} {
				if strings.Contains(out, unasked) {
					t.Errorf("Recommended settings asked %q", unasked)
				}
			}
			for _, offered := range []string{"API only", "Fullstack", "None", "Claude Code"} {
				if !strings.Contains(out, offered) {
					t.Errorf("Recommended settings does not offer %q", offered)
				}
			}
			chosen := "type=" + tc.projectType + " transport=both db=" + tc.db + " orm=" + tc.orm + " pattern=standard layout=layer dev-env=local ci=github guide=" + tc.guide
			if !strings.Contains(out, chosen) || !strings.Contains(out, "unit tests=false email verification=true csrf=true install=false git=false") {
				t.Errorf("review lacks %q: %q", chosen, out)
			}
			created := snapshot(t, filepath.Join(dir, "shop"))
			secrets := credentials(t, created[".env"])
			for name, secret := range secrets {
				if strings.Contains(out, secret) {
					t.Errorf("the wizard printed %s", name)
				}
			}
			preset := "module: example.org/team/shop\ntype: " + tc.projectType + "\ntransport: both\ndb: " + tc.db + "\norm: " + tc.orm + "\npattern: standard\nlayout: layer\ndev-env: local\nci: github\nguide: " + tc.guide + "\nno-install: true\nno-git: true\n"
			if err := os.WriteFile(filepath.Join(dir, "team.yaml"), []byte(preset), 0600); err != nil {
				t.Fatal(err)
			}
			for name, args := range map[string][]string{
				"flags":  {"--module", "example.org/team/shop", "--type", tc.projectType, "--db", tc.db, "--guide", tc.guide, "--no-install", "--no-git"},
				"preset": {"--config", filepath.Join(dir, "team.yaml")},
			} {
				target := filepath.Join(dir, name, "shop")
				if out, err := exec.Command(installer, append([]string{target, "--yes"}, args...)...).CombinedOutput(); err != nil {
					t.Fatalf("%s: %v %s", name, err, out)
				}
				unattended := snapshot(t, target)
				for key, secret := range credentials(t, unattended[".env"]) {
					if secret == secrets[key] {
						t.Errorf("%s reuses the wizard's %s", name, key)
					}
				}
				delete(unattended, ".env")
				delete(created, ".env")
				if !maps.Equal(created, unattended) {
					t.Errorf("%s and the wizard create different projects", name)
				}
			}
		})
	}
}

// The three optional choices reach the same project from the longer path, flags,
// a preset, and flags that override the opposite preset, false included. The
// previews agree as well.
func TestEveryOptionResolvesAlike(t *testing.T) {
	t.Parallel()
	installer := support.BuildInstaller(t)
	root := t.TempDir()
	const backend = "module: example.org/team/shop\ntransport: http\ndb: mysql\norm: sqlc\npattern: cqrs\nlayout: feature\ndev-env: docker\nci: gitlab\nno-install: true\nno-git: true\n"
	for name, body := range map[string]string{
		"same.yaml":     backend + "type: fullstack\nunit-tests: true\nguide: claude-code\nno-csrf: true\nno-email-verification: false\n",
		"opposite.yaml": backend + "type: api\nunit-tests: false\nguide: none\nno-csrf: false\nno-email-verification: true\n",
		"units.yaml":    "unit-tests: true\nno-git: true\nno-install: true\n",
	} {
		if err := os.WriteFile(filepath.Join(root, name), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	options := []string{"--type", "fullstack", "--unit-tests", "--guide", "claude-code", "--no-csrf", "--no-email-verification=false"}
	sources := map[string][]string{
		"flags": slices.Concat([]string{"--module", "example.org/team/shop", "--transport", "http", "--db", "mysql", "--orm", "sqlc", "--pattern", "cqrs",
			"--layout", "feature", "--dev-env", "docker", "--ci", "gitlab", "--no-install", "--no-git"}, options),
		"preset":            {"--config", filepath.Join(root, "same.yaml")},
		"overridden preset": append([]string{"--config", filepath.Join(root, "opposite.yaml")}, options...),
	}

	out, err := dialogue(t, root, []string{installer, "shop", "--module", "example.org/team/shop", "--no-install", "--no-git"},
		append(customized(t, map[string]response{
			"What would you like to build?": fullstack, "Transport": {"HTTP only", "j\r"}, "Database": {"MySQL with sqlc", "jjj\r"},
			"Pattern": {"CQRS command", "j\r"}, "Layout": {"Feature-first", "j\r"}, "Development environment": {"Docker Compose", "j\r"},
			"CI provider": {"GitLab", "j\r"}, "Add unit tests?": {"Add unit tests?", "y"}, "Project Guide": claudeCode,
			"Require email verification?": {"Require email verification?", "y"}, "Enable CSRF checks?": {"Enable CSRF checks?", "n"},
			"Install dependencies?": byFlag, "Initialize Git?": byFlag,
		}), response{"Create project?", "y"})...)
	if err != nil {
		t.Fatalf("wizard: %v %q", err, out)
	}
	want := snapshot(t, filepath.Join(root, "shop"))
	delete(want, ".env") // fresh secrets
	for _, name := range []string{"web/package.json", "internal/role/role_test.go", "CLAUDE.md"} {
		if want[name] == "" {
			t.Errorf("the wizard left out %s", name)
		}
	}
	previews := map[string]string{}
	for name, args := range sources {
		dir := filepath.Join(root, name, "shop")
		preview, err := exec.Command(installer, append([]string{dir, "--dry-run"}, args...)...).CombinedOutput()
		if err != nil {
			t.Fatalf("%s: %v %s", name, err, preview)
		}
		previews[name] = strings.ReplaceAll(string(preview), dir, "DIR")
		if out, err := exec.Command(installer, append([]string{dir, "--yes"}, args...)...).CombinedOutput(); err != nil {
			t.Fatalf("%s: %v %s", name, err, out)
		}
		got := snapshot(t, dir)
		delete(got, ".env")
		if !maps.Equal(got, want) {
			t.Errorf("%s and the wizard create different projects", name)
		}
	}
	for name, preview := range previews {
		if preview != previews["flags"] {
			t.Errorf("%s previews another plan than flags:\n%s\n%s", name, preview, previews["flags"])
		}
	}

	// False on the command line also restores what a preset turns off.
	restored, err := exec.Command(installer, filepath.Join(root, "plain"), "--dry-run", "--config", filepath.Join(root, "units.yaml"),
		"--unit-tests=false", "--no-git=false", "--no-install=false").CombinedOutput()
	if err != nil || !strings.Contains(string(restored), "unit tests=false email verification=true csrf=true install=true git=true") {
		t.Errorf("explicit false over a preset: %v %s", err, restored)
	}
}

// Scripts can rely on the exit code: 0 when the installer did what was asked,
// 1 when it was cancelled, refused or could not finish the setup.
func TestExitCodes(t *testing.T) {
	t.Parallel()
	installer := support.BuildInstaller(t)
	code := func(err error) int {
		if err == nil {
			return 0
		}
		if exit, ok := errors.AsType[*exec.ExitError](err); ok {
			return exit.ExitCode() // -1 after a signal
		}
		t.Fatal(err)
		return -1
	}
	for name, tc := range map[string]struct {
		args []string
		env  string
		want int
	}{
		"help":             {[]string{"--help"}, "", 0},
		"dry run":          {[]string{"shop", "--dry-run", "--type", "fullstack"}, "", 0},
		"created":          {[]string{"shop", "--yes", "--no-install", "--no-git"}, "", 0},
		"unknown flag":     {[]string{"shop", "--frontend"}, "", 1},
		"unknown choice":   {[]string{"shop", "--yes", "--type", "web"}, "", 1},
		"incompatible":     {[]string{"shop", "--yes", "--db", "mongodb", "--orm", "sqlc"}, "", 1},
		"missing preset":   {[]string{"shop", "--yes", "--config", "missing.yaml"}, "", 1},
		"no terminal":      {[]string{"shop"}, "", 1},
		"occupied":         {[]string{".", "--yes", "--no-install", "--no-git"}, "", 1},
		"incomplete setup": {[]string{"shop", "--yes", "--no-git"}, "PATH=", 1},
	} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			if err := os.WriteFile(filepath.Join(dir, "notes"), nil, 0o600); err != nil {
				t.Fatal(err)
			}
			cmd := exec.Command(installer, tc.args...)
			cmd.Dir, cmd.Env = dir, append(os.Environ(), "GOPROXY=off", tc.env)
			cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true} // no controlling terminal
			if out, err := cmd.CombinedOutput(); code(err) != tc.want {
				t.Errorf("exit code %d, want %d: %s", code(err), tc.want, out)
			}
		})
	}
	for name, steps := range map[string][]response{
		"declined":    {recommended, apiOnly, {"MongoDB", "\r"}, noGuide, {"Create project?", "n"}},
		"interrupted": {{"Recommended settings", "\x03"}},
	} {
		t.Run(name, func(t *testing.T) {
			if out, err := dialogue(t, t.TempDir(), []string{installer, "shop", "--module", "shop"}, steps...); code(err) != 1 {
				t.Errorf("exit code %d, want 1: %q", code(err), out)
			}
		})
	}
}

func TestWizardAccept(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	out, err := dialogue(t, dir, []string{support.BuildInstaller(t), "billing", "--no-git", "--no-install", "--no-csrf=false", "--no-email-verification=false"},
		slices.Concat([]response{{"Module path", "\r"}}, customized(t, switchesByFlag), []response{{"Create project?", "y"}})...)
	if err != nil || !strings.Contains(out, "type=api transport=both db=postgres") || !strings.Contains(out, "dev-env=local ci=github") || !strings.Contains(out, "unit tests=false") || !strings.Contains(out, "git=false") {
		t.Fatalf("review: %v %q", err, out)
	}
	mod, err := os.ReadFile(filepath.Join(dir, "billing", "go.mod"))
	if err != nil || !strings.HasPrefix(string(mod), "module billing\n") {
		t.Fatalf("module: %v %s", err, mod)
	}
}

// A database or access option given alone narrows what the wizard offers to
// compatible choices, and answers the question when one remains.
func TestWizardCompletesPairing(t *testing.T) {
	t.Parallel()
	installer := support.BuildInstaller(t)
	for name, tc := range map[string]struct {
		args            []string
		steps           []response
		chosen, unasked string
	}{
		"recommended access option":     {[]string{"--orm", "sqlc"}, []response{recommended, apiOnly, {"MySQL", "j\r"}, noGuide}, "db=mysql orm=sqlc", "MongoDB"},
		"recommended sole database":     {[]string{"--orm", "mongo-driver"}, []response{recommended, apiOnly, noGuide}, "db=mongodb orm=mongo-driver", "PostgreSQL"},
		"recommended database":          {[]string{"--db", "mysql"}, []response{recommended, apiOnly, noGuide}, "db=mysql orm=gorm", "PostgreSQL"},
		"recommended unit tests":        {[]string{"--unit-tests"}, []response{recommended, apiOnly, {"MongoDB", "\r"}, noGuide}, "unit tests=true", "Add unit tests?"},
		"recommended API only":          {[]string{"--type", "api"}, []response{recommended, {"MongoDB", "\r"}, noGuide}, "type=api transport=both", "What would you like to build?"},
		"recommended Fullstack":         {[]string{"--type", "fullstack"}, []response{recommended, {"MongoDB", "\r"}, noGuide}, "type=fullstack transport=both", "What would you like to build?"},
		"recommended Project Guide":     {[]string{"--guide", "claude-code"}, []response{recommended, apiOnly, {"MongoDB", "\r"}}, "ci=github guide=claude-code", "Project Guide"},
		"customized access option":      {[]string{"--db", "mysql", "--transport", "http"}, customized(t, map[string]response{"What would you like to build?": fullstack, "Transport": byFlag, "Database": {"MySQL with sqlc", "j\r"}}), "type=fullstack transport=http db=mysql orm=sqlc", "PostgreSQL"},
		"customized sole access option": {[]string{"--db", "mongodb", "--transport", "http"}, customized(t, map[string]response{"What would you like to build?": fullstack, "Transport": byFlag, "Database": byFlag}), "type=fullstack transport=http db=mongodb orm=mongo-driver", "official driver"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			out, err := dialogue(t, t.TempDir(), append([]string{installer, "shop", "--module", "shop"}, tc.args...),
				append(tc.steps, response{"Create project?", "n"})...)
			if err == nil || !strings.Contains(out, tc.chosen) {
				t.Errorf("review lacks %q: %v %q", tc.chosen, err, out)
			}
			if strings.Contains(out, tc.unasked) {
				t.Errorf("offered %q", tc.unasked)
			}
		})
	}
}

// Incompatible answers end the wizard before its first question.
func TestWizardRejectsInvalidInputs(t *testing.T) {
	t.Parallel()
	installer := support.BuildInstaller(t)
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "team.yaml"), []byte("orm: sqlc\n"), 0600); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{{"--orm", "ent"}, {"--db", "sqlite"}, {"--db", "postgres", "--orm", "mongo-driver"}, {"--db", "mongodb", "--config", "team.yaml"}, {"--ci", "jenkins"}, {"--type", "web"}, {"--guide", "cursor"}} {
		out, err := dialogue(t, dir, append([]string{installer, "shop"}, args...))
		if err == nil || !strings.Contains(out, "unsupported --") || strings.Contains(out, "Module path") {
			t.Errorf("%v: %v %q", args, err, out)
		}
	}
	if entries, err := os.ReadDir(dir); err != nil || len(entries) != 1 {
		t.Errorf("rejected input wrote files: %v %v", entries, err)
	}
}

// Declining the plan or interrupting a question leaves the directory's
// environment, unrelated files and Git history as they were.
func TestWizardCancelPreservesProject(t *testing.T) {
	t.Parallel()
	installer := support.BuildInstaller(t)
	for name, steps := range map[string][]response{
		"decline":   {recommended, fullstack, {"MongoDB", "\r"}, claudeCode, {"Create project?", "n"}},
		"interrupt": {recommended, {"What would you like to build?", "\x03"}},
	} {
		t.Run(name, func(t *testing.T) {
			dir := committedProject(t, ".env", "notes", "go.mod", "AGENTS.md", ".claude/settings.json")
			before := snapshot(t, dir)
			out, err := dialogue(t, dir, []string{installer, ".", "--module", "shop", "--force"}, steps...)
			if err == nil {
				t.Errorf("cancelling succeeded: %q", out)
			}
			if !maps.Equal(before, snapshot(t, dir)) {
				t.Error("cancelling changed the project")
			}
		})
	}
}

func TestWizardCorrectModuleAndOptions(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	for _, args := range [][]string{{"init", "billing"}, {"-C", "billing", "remote", "add", "origin", "git@gitlab.com:acme/accounts.git"}} {
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("%v %s", err, out)
		}
	}
	out, err := dialogue(t, dir, []string{support.BuildInstaller(t)},
		slices.Concat([]response{
			{"Project directory", "\x15billing\r"},
			{"gitlab.com/acme/accounts", "\x15bad+module\r"},
			{"invalid module path", "\x15example.org/team/service\r"},
		}, customized(t, map[string]response{
			"What would you like to build?": fullstack, "Transport": {"HTTP only", "j\r"}, "Database": {"MySQL with GORM", "j\r"},
			"Pattern": {"CQRS command", "j\r"}, "Layout": {"Feature-first", "j\r"}, "Development environment": {"Docker Compose", "j\r"},
			"Add unit tests?": {"Add unit tests?", "y"}, "Project Guide": claudeCode,
			"Require email verification?": {"Require email verification?", "y"}, "Enable CSRF checks?": {"Enable CSRF checks?", "n"},
			"Install dependencies?": {"Install dependencies?", "n"}, "Initialize Git?": {"Initialize Git?", "n"},
		}), []response{{"Create project?", "n"}})...)
	if err == nil || !strings.Contains(out, "Review billing (module example.org/team/service)") || !strings.Contains(out, "type=fullstack transport=http db=mysql orm=gorm") || !strings.Contains(out, "pattern=cqrs layout=feature dev-env=docker ci=gitlab guide=claude-code") || !strings.Contains(out, "unit tests=true email verification=true csrf=false install=false git=false") || !strings.Contains(out, "cancelled") {
		t.Fatalf("cancel: %v %q", err, out)
	}
	entries, err := os.ReadDir(filepath.Join(dir, "billing"))
	if err != nil || len(entries) != 1 || entries[0].Name() != ".git" {
		t.Fatalf("changed target: %v %v", entries, err)
	}
}

func TestWizardShellPipe(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "settings.yml"), []byte("module: example.org/team/shop\nno-csrf: false\nno-email-verification: true\n"), 0600); err != nil {
		t.Fatal(err)
	}
	launcher := `printf '%s\n' 'exec "$@"' | sh -s -- "$@"`
	out, err := dialogue(t, dir, []string{"sh", "-c", launcher, "install", support.BuildInstaller(t), "shop", "--config", "settings.yml", "--no-install", "--no-git"},
		append(customized(t, switchesByFlag), response{"Create project?", "y"})...)
	if err != nil || !strings.Contains(out, "module example.org/team/shop") || !strings.Contains(out, "email verification=false csrf=true") {
		t.Fatalf("shell launch: %v %q", err, out)
	}
	if _, err := os.Stat(filepath.Join(dir, "shop", "go.mod")); err != nil {
		t.Fatal(err)
	}
}

func TestWizardOverwrite(t *testing.T) {
	t.Parallel()
	installer := support.BuildInstaller(t)
	for _, answer := range []string{"n", "y"} {
		t.Run(answer, func(t *testing.T) {
			dir := existingProject(t, "notes", ".env")
			path := filepath.Join(dir, "go.mod")
			if err := os.WriteFile(path, []byte("original"), 0600); err != nil {
				t.Fatal(err)
			}
			out, err := dialogue(t, dir, []string{installer, ".", "--module", "shop", "--force", "--no-install", "--no-git", "--no-email-verification=false", "--no-csrf=false", "--transport", "both", "--db", "postgres", "--orm", "gorm", "--pattern", "standard", "--layout", "layer", "--dev-env", "local", "--ci", "github", "--unit-tests=false", "--type", "api", "--guide", "none"},
				response{"Create project?", "y"}, response{"Overwrite existing files?", answer})
			body, readErr := os.ReadFile(path)
			if readErr != nil || !strings.Contains(out, "go.mod") {
				t.Fatalf("review: %v %q", readErr, out)
			}
			if answer == "n" {
				entries, _ := os.ReadDir(dir)
				if err == nil || len(entries) != 3 || string(body) != "original" {
					t.Fatalf("cancelled merge: %v %v %s", err, entries, body)
				}
			} else if err != nil || !strings.HasPrefix(string(body), "module shop\n") {
				t.Fatalf("merge: %v %s", err, out)
			}
		})
	}
}

func TestFailedMergeRollsBack(t *testing.T) {
	t.Parallel()
	if os.Geteuid() == 0 {
		t.Skip("root bypasses directory permissions")
	}
	dir := committedProject(t, ".env", "go.mod", "internal/notes", "AGENTS.md", "CLAUDE.md", ".claude/agents/go-implementer.md", ".claude/settings.json")
	before := snapshot(t, dir)
	blocked := filepath.Join(dir, "internal")
	if err := os.Chmod(blocked, 0555); err != nil {
		t.Fatal(err)
	}
	defer os.Chmod(blocked, 0755)
	out, err := dialogue(t, dir, []string{support.BuildInstaller(t), ".", "--module", "shop", "--force", "--no-install", "--no-git", "--no-email-verification=false", "--no-csrf=false", "--transport", "both", "--db", "postgres", "--orm", "gorm", "--pattern", "standard", "--layout", "layer", "--dev-env", "local", "--ci", "github", "--unit-tests=false", "--type", "api", "--guide", "claude-code"},
		response{"Create project?", "y"}, response{"Overwrite existing files?", "y"})
	if err == nil || !strings.Contains(out, "permission denied") {
		t.Fatalf("expected a failed merge: %v %q", err, out)
	}
	if !maps.Equal(before, snapshot(t, dir)) {
		t.Error("the failed merge changed the project")
	}
}
