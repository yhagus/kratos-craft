//go:build unix

package installer_test

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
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

func TestWizardAccept(t *testing.T) {
	dir := t.TempDir()
	out, err := dialogue(t, dir, []string{support.BuildInstaller(t), "billing", "--no-git", "--no-install", "--no-csrf=false", "--no-email-verification=false"},
		response{"Module path", "\r"}, response{"Transport", "\r"}, response{"Database", "\r"}, response{"Pattern", "\r"}, response{"Layout", "\r"}, response{"Development environment", "\r"}, response{"CI provider", "\r"}, response{"Create project?", "y"})
	if err != nil || !strings.Contains(out, "transport=both db=postgres") || !strings.Contains(out, "dev-env=local ci=github") || !strings.Contains(out, "git=false") {
		t.Fatalf("review: %v %q", err, out)
	}
	mod, err := os.ReadFile(filepath.Join(dir, "billing", "go.mod"))
	if err != nil || !strings.HasPrefix(string(mod), "module billing\n") {
		t.Fatalf("module: %v %s", err, mod)
	}
}

func TestWizardCorrectModuleAndOptions(t *testing.T) {
	dir := t.TempDir()
	for _, args := range [][]string{{"init", "billing"}, {"-C", "billing", "remote", "add", "origin", "git@gitlab.com:acme/accounts.git"}} {
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("%v %s", err, out)
		}
	}
	out, err := dialogue(t, dir, []string{support.BuildInstaller(t)},
		response{"Project directory", "\x15billing\r"},
		response{"gitlab.com/acme/accounts", "\x15bad+module\r"},
		response{"invalid module path", "\x15example.org/team/service\r"},
		response{"HTTP only", "j\r"},
		response{"MySQL with GORM", "j\r"},
		response{"CQRS command", "j\r"},
		response{"Feature-first", "j\r"},
		response{"Docker Compose", "j\r"},
		response{"CI provider", "\r"},
		response{"Require email verification?", "y"}, response{"Enable CSRF checks?", "n"},
		response{"Install dependencies?", "n"}, response{"Initialize Git?", "n"},
		response{"Create project?", "n"})
	if err == nil || !strings.Contains(out, "Review billing (module example.org/team/service)") || !strings.Contains(out, "transport=http db=mysql orm=gorm") || !strings.Contains(out, "pattern=cqrs layout=feature dev-env=docker ci=gitlab") || !strings.Contains(out, "email verification=true csrf=false install=false git=false") || !strings.Contains(out, "cancelled") {
		t.Fatalf("cancel: %v %q", err, out)
	}
	entries, err := os.ReadDir(filepath.Join(dir, "billing"))
	if err != nil || len(entries) != 1 || entries[0].Name() != ".git" {
		t.Fatalf("changed target: %v %v", entries, err)
	}
}

func TestWizardShellPipe(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "settings.yml"), []byte("module: example.org/team/shop\nno-csrf: false\nno-email-verification: true\n"), 0600); err != nil {
		t.Fatal(err)
	}
	launcher := `printf '%s\n' 'exec "$@"' | sh -s -- "$@"`
	out, err := dialogue(t, dir, []string{"sh", "-c", launcher, "install", support.BuildInstaller(t), "shop", "--config", "settings.yml", "--no-install", "--no-git"},
		response{"Transport", "\r"}, response{"Database", "\r"}, response{"Pattern", "\r"}, response{"Layout", "\r"}, response{"Development environment", "\r"}, response{"CI provider", "\r"}, response{"Create project?", "y"})
	if err != nil || !strings.Contains(out, "module example.org/team/shop") || !strings.Contains(out, "email verification=false csrf=true") {
		t.Fatalf("shell launch: %v %q", err, out)
	}
	if _, err := os.Stat(filepath.Join(dir, "shop", "go.mod")); err != nil {
		t.Fatal(err)
	}
}

func TestWizardOverwrite(t *testing.T) {
	installer := support.BuildInstaller(t)
	for _, answer := range []string{"n", "y"} {
		t.Run(answer, func(t *testing.T) {
			dir := existingProject(t, "notes", ".env")
			path := filepath.Join(dir, "go.mod")
			if err := os.WriteFile(path, []byte("original"), 0600); err != nil {
				t.Fatal(err)
			}
			out, err := dialogue(t, dir, []string{installer, ".", "--module", "shop", "--force", "--no-install", "--no-git", "--no-email-verification=false", "--no-csrf=false", "--transport", "both", "--db", "postgres", "--pattern", "standard", "--layout", "layer", "--dev-env", "local", "--ci", "github"},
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
	if os.Geteuid() == 0 {
		t.Skip("root bypasses directory permissions")
	}
	dir := existingProject(t, "go.mod", "internal/notes")
	blocked := filepath.Join(dir, "internal")
	if err := os.Chmod(blocked, 0555); err != nil {
		t.Fatal(err)
	}
	defer os.Chmod(blocked, 0755)
	out, err := dialogue(t, dir, []string{support.BuildInstaller(t), ".", "--module", "shop", "--force", "--no-install", "--no-git", "--no-email-verification=false", "--no-csrf=false", "--transport", "both", "--db", "postgres", "--pattern", "standard", "--layout", "layer", "--dev-env", "local", "--ci", "github"},
		response{"Create project?", "y"}, response{"Overwrite existing files?", "y"})
	entries, readErr := os.ReadDir(dir)
	if err == nil || !strings.Contains(out, "permission denied") || readErr != nil || len(entries) != 2 {
		t.Fatalf("rollback: %v %v %v %q", entries, readErr, err, out)
	}
}
