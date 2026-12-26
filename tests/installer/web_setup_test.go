package installer_test

import (
	"fmt"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/yhagus/kratos-craft/tests/support"
)

// webPins returns the Node.js and pnpm versions the maintained web package
// requires.
func webPins(t *testing.T) (node, pnpm string) {
	t.Helper()
	match := regexp.MustCompile(`"packageManager": "pnpm@([^"]+)"`).FindStringSubmatch(projectFile(t, webSource, "package.json"))
	if match == nil {
		t.Fatal("web/package.json pins no pnpm")
	}
	return strings.TrimSpace(projectFile(t, webSource, ".nvmrc")), match[1]
}

// standIns creates a directory to use as PATH. It holds the given shell
// scripts, named for the programs they stand in for, and git alone.
func standIns(t *testing.T, scripts map[string]string) string {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("the stand-in programs are shell scripts")
	}
	bin := t.TempDir()
	for name, script := range scripts {
		if err := os.WriteFile(filepath.Join(bin, name), []byte("#!/bin/sh\n"+script+"\n"), 0700); err != nil {
			t.Fatal(err)
		}
	}
	git, err := exec.LookPath("git")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(git, filepath.Join(bin, "git")); err != nil {
		t.Fatal(err)
	}
	return bin
}

// recorded is a stand-in that appends its working directory and arguments to
// $CALLS and then runs script.
func recorded(name, script string) string {
	return fmt.Sprintf("echo \"$(pwd -P): %s $*\" >>\"$CALLS\"\n%s", name, script)
}

// Setup installs both applications from their pinned inputs. When a step
// cannot run, it still runs the others, keeps the complete source and says
// what to install, what to run and where.
func TestFullstackSetup(t *testing.T) {
	node, pnpm := webPins(t)
	major, _, _ := strings.Cut(node, ".")
	reports := func(version string) string { return "echo " + version }
	// pnpm answers --version and, for any other command, runs install.
	manager := func(version, install string) string {
		return recorded("pnpm", `if [ "$1" = --version ]; then echo `+version+`; exit; fi`+"\n"+install)
	}
	// As pnpm 10 does where it cannot start the release a package selects.
	stuck := recorded("pnpm", `if [ -f package.json ]; then echo "ERROR Failed to switch pnpm" >&2; exit 1; fi; echo 10.12.1`)
	download, install := "DIR: go mod download", "DIR/web: pnpm install --frozen-lockfile"
	goVersion := "Go " + regexp.MustCompile(`(?m)^go (.+)$`).FindStringSubmatch(projectFile(t, "../../templates/_base", "go.mod.tmpl"))[1]
	installer := support.BuildInstaller(t)
	const fails = "echo registry.example is unreachable >&2; exit 1"
	recoverWeb := []string{"DIR/web\n", "pnpm install --frozen-lockfile", "Node.js " + node, "pnpm " + pnpm}

	for _, tc := range []struct {
		name     string
		programs map[string]string
		// ran lists the installation commands that must run.
		ran []string
		// report lists what the output must say; empty when setup succeeds.
		report []string
	}{
		{"pinned tools", map[string]string{"go": recorded("go", ""), "node": reports("v" + node), "pnpm": manager(pnpm, "")},
			[]string{download, install}, nil},
		{"another release of the Node.js line", map[string]string{"go": recorded("go", ""), "node": reports("v" + major + ".0.0"), "pnpm": manager(pnpm, "")},
			[]string{download, install}, nil},
		{"no Node.js or pnpm", map[string]string{"go": recorded("go", "")},
			[]string{download}, append(recoverWeb, "npm install --global pnpm@"+pnpm)},
		{"another Node.js line", map[string]string{"go": recorded("go", ""), "node": reports("v18.20.4"), "pnpm": manager(pnpm, "")},
			[]string{download}, append(recoverWeb, "18.20.4")},
		{"pnpm that cannot switch", map[string]string{"go": recorded("go", ""), "node": reports("v" + node), "pnpm": stuck},
			[]string{download}, append(recoverWeb, "10.12.1", "npm install --global pnpm@"+pnpm)},
		{"no Go", map[string]string{"node": reports("v" + node), "pnpm": manager(pnpm, "")},
			[]string{install}, []string{"DIR\n", "go mod download", goVersion}},
		{"failed downloads", map[string]string{"go": recorded("go", fails), "node": reports("v" + node), "pnpm": manager(pnpm, fails)},
			[]string{download, install}, append(recoverWeb, "DIR\n", "go mod download", goVersion, "registry.example is unreachable")},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			root, err := filepath.EvalSymlinks(t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			dir, calls := filepath.Join(root, "shop"), filepath.Join(root, "calls")
			cmd := exec.Command(installer, dir, "--yes", "--type", "fullstack")
			cmd.Env = append(os.Environ(), "PATH="+standIns(t, tc.programs), "CALLS="+calls)
			output, err := cmd.CombinedOutput()
			out := string(output)
			if (err == nil) != (len(tc.report) == 0) {
				t.Errorf("exit: %v\n%s", err, out)
			}
			for _, want := range tc.report {
				if want = strings.ReplaceAll(want, "DIR", dir); !strings.Contains(out, want) {
					t.Errorf("the report lacks %q", want)
				}
			}
			if len(tc.report) > 0 && t.Failed() {
				t.Log(out)
			}

			var ran []string
			for line := range strings.Lines(projectFile(t, root, "calls")) {
				if line = strings.TrimSpace(line); !strings.HasSuffix(line, "--version") {
					ran = append(ran, strings.Replace(line, dir, "DIR", 1))
				}
			}
			if !slices.Equal(ran, tc.ran) {
				t.Errorf("ran %q, want %q", ran, tc.ran)
			}

			// Later steps and the source do not depend on earlier ones.
			for _, name := range []string{"go.mod", "go.sum", "cmd/server/main.go", ".env", ".git/HEAD"} {
				if projectFile(t, dir, name) == "" {
					t.Errorf("empty %s", name)
				}
			}
			if !maps.Equal(webPackage(t, filepath.Join(dir, "web")), webPackage(t, webSource)) {
				t.Error("setup changed the web package or its lockfile")
			}
			for _, step := range []string{"docker compose up -d --wait", "make db-migrate", "make db-seed", "make dev"} {
				if !strings.Contains(out, "\n  "+step+"\n") {
					t.Errorf("next steps lack %q", step)
				}
			}
			// The API runs without the web dependencies meanwhile.
			webMissing := slices.Contains(tc.report, "pnpm install --frozen-lockfile")
			if alone := strings.Contains(out, "Until then, make dev-api"); alone != webMissing {
				t.Errorf("offers the API alone: %t, want %t\n%s", alone, webMissing, out)
			}
		})
	}
}

// Only a local Fullstack setup uses Node.js and pnpm. Skipping installation or
// choosing Docker for Fullstack runs nothing, and a dry run only lists the
// steps. API only downloads its modules in either development mode.
func TestWebSetupIsSelected(t *testing.T) {
	installer := support.BuildInstaller(t)
	const modules, packages = "run go mod download\n", "run pnpm install --frozen-lockfile in web/\n"
	for _, tc := range []struct {
		name string
		args []string
		// planned lists the setup steps of the dry run, and ran the programs
		// a real run starts.
		planned, ran []string
	}{
		{"local", nil, []string{modules, packages}, []string{"go", "node", "pnpm"}},
		{"docker", []string{"--dev-env", "docker"}, nil, nil},
		{"API only in Docker", []string{"--type", "api", "--dev-env", "docker"}, []string{modules}, []string{"go"}},
		{"API only", []string{"--type", "api"}, []string{modules}, []string{"go"}},
		{"no install", []string{"--no-install"}, nil, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			root := t.TempDir()
			dir, calls := filepath.Join(root, "shop"), filepath.Join(root, "calls")
			node, pnpm := webPins(t)
			bin := standIns(t, map[string]string{
				"go": `echo go >>"$CALLS"`, "node": `echo node >>"$CALLS"; echo v` + node, "pnpm": `echo pnpm >>"$CALLS"; echo ` + pnpm,
			})
			run := func(mode string) string {
				t.Helper()
				cmd := exec.Command(installer, append([]string{dir, mode, "--no-git", "--type", "fullstack"}, tc.args...)...)
				cmd.Env = append(os.Environ(), "PATH="+bin, "CALLS="+calls)
				out, err := cmd.CombinedOutput()
				if err != nil {
					t.Fatalf("%s: %v %s", mode, err, out)
				}
				return string(out)
			}

			plan := run("--dry-run")
			for _, step := range []string{modules, packages} {
				if got, want := strings.Contains(plan, step), slices.Contains(tc.planned, step); got != want {
					t.Errorf("dry run lists %q: %t, want %t", step, got, want)
				}
			}
			if entries, err := os.ReadDir(root); err != nil || len(entries) != 0 {
				t.Errorf("the dry run wrote files or ran a program: %v %v", entries, err)
			}

			out := run("--yes")
			var ran []string
			if body, err := os.ReadFile(calls); err == nil {
				ran = strings.Fields(string(body))
				slices.Sort(ran)
				ran = slices.Compact(ran)
			}
			if !slices.Equal(ran, tc.ran) {
				t.Errorf("ran %q, want %q", ran, tc.ran)
			}
			for _, text := range []string{plan, out} {
				if got, want := strings.Contains(text, "Nothing is installed on this machine."), tc.name == "docker"; got != want {
					t.Errorf("says that containers install the dependencies: %t, want %t\n%s", got, want, text)
				}
			}
			if tc.name != "no install" {
				return
			}
			// The skipped steps come first, with the tools they need.
			next := "\n  go mod download\n  (cd web && pnpm install --frozen-lockfile)\n  docker compose up -d --wait\n  make db-migrate\n  make db-seed\n  make dev\n"
			for _, want := range []string{next, "Node.js " + node, "pnpm " + pnpm} {
				if !strings.Contains(out, want) {
					t.Errorf("next steps lack %q: %s", want, out)
				}
			}
			if !maps.Equal(webPackage(t, filepath.Join(dir, "web")), webPackage(t, webSource)) {
				t.Error("the web package or its lockfile is incomplete")
			}
		})
	}
}
