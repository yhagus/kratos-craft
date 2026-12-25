package project

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"golang.org/x/mod/modfile"

	"github.com/yhagus/kratos-craft/internal/options"
)

// Step is one command that installs dependencies of a published project from
// its pinned inputs.
type Step struct {
	Command []string
	// Dir is the working directory below the project, or empty for its root.
	Dir string
	// env adds to the environment of Command.
	env []string
	// tools returns the programs the project in dir needs for the step.
	tools func(dir string) ([]Tool, error)
	// reminder, if any, formats what the project lacks until the step has run,
	// given the tools it needs, or none when the project does not say.
	reminder func(needs []Tool) string
}

// Tool is a program a Step needs, in the version the project requires.
type Tool struct {
	Name, Version string
	// Note says which other versions work, if any do.
	Note string
	// install tells how to get the tool.
	install string
	// check returns why the tool on PATH does not work in dir, or nil.
	check func(dir string) error
}

func (t Tool) String() string {
	if t.Note == "" {
		return t.Name + " " + t.Version
	}
	return t.Name + " " + t.Version + " (" + t.Note + ")"
}

// ShellCommand returns the command to run from the project directory.
func (s Step) ShellCommand() string {
	command := strings.Join(s.Command, " ")
	if s.Dir == "" {
		return command
	}
	return "(cd " + s.Dir + " && " + command + ")"
}

// String describes the step in a plan.
func (s Step) String() string {
	command := strings.Join(s.Command, " ")
	if s.Dir == "" {
		return command
	}
	return command + " in " + s.Dir + "/"
}

// Tools returns the programs the step needs in the project at dir, in the
// versions that project pins.
func (s Step) Tools(dir string) ([]Tool, error) {
	return s.tools(filepath.Join(dir, s.Dir))
}

// Reminder says what the project at dir lacks until the step has run and which
// tools that takes. It is empty when nothing works without the step, so its
// command says enough.
func (s Step) Reminder(dir string) string {
	if s.reminder == nil {
		return ""
	}
	needs, err := s.Tools(dir)
	if err != nil {
		needs = nil
	}
	return s.reminder(needs)
}

// SetsUpContainers reports whether containers install all dependencies, so
// that the host needs Docker only: Fullstack with Docker development.
func SetsUpContainers(s options.Settings) bool {
	return s.Fullstack() && s.DevEnv == "docker"
}

// ContainerSetup says what replaces the Steps when SetsUpContainers.
const ContainerSetup = "The containers install the dependencies on their first start. Nothing is installed on this machine."

// Steps lists the dependency setup of a project in order, whether or not
// NoInstall skips it. There are none when containers install everything: a tool
// missing on the host must not fail that setup.
func Steps(s options.Settings) []Step {
	if SetsUpContainers(s) {
		return nil
	}
	steps := []Step{{Command: []string{"go", "mod", "download"}, env: []string{"GOWORK=off"}, tools: goTools}}
	if s.Fullstack() {
		steps = append(steps, Step{Command: []string{"pnpm", "install", "--frozen-lockfile"}, Dir: "web", tools: webTools, reminder: webReminder})
	}
	return steps
}

// Failure is a part of the setup that did not finish, with its recovery.
type Failure struct {
	// Command is the command to run in Dir once its cause is fixed.
	Command, Dir string
	// Step is the dependency step that failed, or nil for Git.
	Step *Step

	cause  error
	needs  []Tool
	advice []string
}

// Error reports the failed command, why it failed and how to recover, over
// several lines.
func (f *Failure) Error() string {
	var b strings.Builder
	fmt.Fprintf(&b, "%s failed: %v\n", f.Command, f.cause)
	if len(f.needs) > 0 {
		names := make([]string, len(f.needs))
		for i, tool := range f.needs {
			names[i] = tool.String()
		}
		fmt.Fprintf(&b, "  Requires: %s\n", strings.Join(names, ", "))
	}
	fmt.Fprintf(&b, "  Directory: %s\n  To recover:\n", f.Dir)
	for _, line := range append(f.advice, f.Command) {
		fmt.Fprintf(&b, "    %s\n", line)
	}
	return b.String()
}

// Setup installs the dependencies of a published project and initializes Git,
// as its settings ask, and announces each command on w. A failed step changes
// no source and does not stop the later ones. Setup returns every failure.
func Setup(w io.Writer, p options.Project) []*Failure {
	var failures []*Failure
	if !p.NoInstall {
		for _, step := range Steps(p.Settings) {
			fmt.Fprintln(w, "Running", step)
			if failure := step.run(p.Directory); failure != nil {
				failures = append(failures, failure)
			}
		}
	}
	if !p.NoGit && !inRepository(p.Directory) {
		if _, err := output(p.Directory, nil, "git", "init"); err != nil {
			failures = append(failures, &Failure{Command: "git init", Dir: p.Directory, cause: err})
		}
	}
	return failures
}

func (s Step) run(project string) *Failure {
	dir := filepath.Join(project, s.Dir)
	failure := &Failure{Command: strings.Join(s.Command, " "), Dir: dir, Step: &s}
	if failure.needs, failure.cause = s.Tools(project); failure.cause != nil {
		return failure
	}
	var problems []error
	for _, tool := range failure.needs {
		if err := tool.check(dir); err != nil {
			problems = append(problems, err)
			failure.advice = append(failure.advice, tool.install)
		}
	}
	if len(problems) > 0 {
		failure.cause = errors.Join(problems...)
		return failure
	}
	if _, err := output(dir, s.env, s.Command[0], s.Command[1:]...); err != nil {
		failure.cause = err
		failure.advice = []string{"Check the message above and your network access, then run:"}
		return failure
	}
	return nil
}

// output runs a command in dir and returns its standard output. The error of
// a failed command ends with the last lines it printed.
func output(dir string, env []string, name string, args ...string) (string, error) {
	cmd := exec.Command(name, args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), env...)
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	err := cmd.Run()
	if err == nil {
		return stdout.String(), nil
	}
	const shown = 10
	// pnpm reports errors on standard output, Go and Git on standard error.
	lines := strings.Split(strings.TrimSpace(stdout.String()+stderr.String()), "\n")
	for _, line := range lines[max(0, len(lines)-shown):] {
		if line = strings.TrimSpace(line); line != "" {
			err = fmt.Errorf("%w\n  %s", err, line)
		}
	}
	return "", err
}

// installed reports whether PATH holds the program, as the reason to install
// name otherwise.
func installed(program, name string) error {
	if _, err := exec.LookPath(program); err != nil {
		return fmt.Errorf("%s is not installed (no %s on PATH)", name, program)
	}
	return nil
}

// goTools requires the Go release of go.mod. The go command itself checks it,
// and an older one downloads that release.
func goTools(dir string) ([]Tool, error) {
	body, err := os.ReadFile(filepath.Join(dir, "go.mod"))
	if err != nil {
		return nil, err
	}
	mod, err := modfile.ParseLax("go.mod", body, nil)
	if err != nil {
		return nil, err
	}
	if mod.Go == nil {
		return nil, errors.New("go.mod names no Go version")
	}
	return []Tool{{
		Name: "Go", Version: mod.Go.Version, Note: "or later",
		install: "Install Go " + mod.Go.Version + " or later from https://go.dev/dl/",
		check:   func(string) error { return installed("go", "Go") },
	}}, nil
}

// webTools requires the tools the web package pins in its engines.
func webTools(dir string) ([]Tool, error) {
	body, err := os.ReadFile(filepath.Join(dir, "package.json"))
	if err != nil {
		return nil, err
	}
	var manifest struct {
		Engines struct{ Node, PNPM string }
	}
	if err := json.Unmarshal(body, &manifest); err != nil {
		return nil, fmt.Errorf("package.json: %w", err)
	}
	node, pnpm := manifest.Engines.Node, manifest.Engines.PNPM
	if node == "" || pnpm == "" {
		return nil, errors.New("package.json pins no node or pnpm under engines")
	}
	major, _, _ := strings.Cut(node, ".")
	return []Tool{{
		Name: "Node.js", Version: node, Note: "any " + major + ".x works",
		install: "Install Node.js " + node + " from https://nodejs.org, or run nvm install here",
		check:   func(dir string) error { return checkNode(dir, major) },
	}, {
		Name: "pnpm", Version: pnpm,
		install: "npm install --global pnpm@" + pnpm,
		check:   func(dir string) error { return checkPNPM(dir, pnpm) },
	}}, nil
}

// webReminder tells how to work before the web dependencies are installed.
func webReminder(needs []Tool) string {
	names := make([]string, len(needs))
	for i, tool := range needs {
		names[i] = tool.String()
	}
	versions := strings.Join(names, " and ")
	if versions == "" {
		versions = "the versions web/README.md names"
	}
	return "Install the web dependencies with " + versions + ". Until then, make dev-api starts the API alone."
}

// checkNode accepts every release of the pinned major version. Node.js keeps
// compatibility within one, the lockfile fixes the dependencies whatever the
// patch, and pnpm only warns about it. Other major versions are untested and
// may lack prebuilt binaries.
func checkNode(dir, major string) error {
	if err := installed("node", "Node.js"); err != nil {
		return err
	}
	out, err := output(dir, nil, "node", "--version")
	if err != nil {
		return fmt.Errorf("node --version: %w", err)
	}
	found := strings.TrimPrefix(strings.TrimSpace(out), "v")
	if got, _, _ := strings.Cut(found, "."); got != major {
		return fmt.Errorf("Node.js %s is installed, not %s.x", found, major)
	}
	return nil
}

// checkPNPM accepts the pinned version alone, as pnpm itself does. It asks in
// dir, where pnpm switches to the version the package selects when it can.
// Some releases fail to and refuse every command there, so the version to
// report comes from outside the package.
func checkPNPM(dir, version string) error {
	if err := installed("pnpm", "pnpm"); err != nil {
		return err
	}
	out, err := output(dir, nil, "pnpm", "--version")
	if err == nil && strings.TrimSpace(out) == version {
		return nil
	}
	root := filepath.VolumeName(dir) + string(filepath.Separator)
	if out, err = output(root, nil, "pnpm", "--version"); err != nil {
		return fmt.Errorf("pnpm --version: %w", err)
	}
	return fmt.Errorf("pnpm %s is installed and cannot switch to %s", strings.TrimSpace(out), version)
}

func inRepository(dir string) bool {
	if exec.Command("git", "-C", dir, "rev-parse", "--git-dir").Run() == nil {
		return true
	}
	// A repository may be unreadable or owned by another account.
	for {
		if _, err := os.Lstat(filepath.Join(dir, ".git")); !os.IsNotExist(err) {
			return true
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return false
		}
		dir = parent
	}
}
