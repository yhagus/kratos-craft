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
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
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
		response{"Module path", "\r"}, response{"Create project?", "y"})
	if err != nil || !strings.Contains(out, "db=postgres") || !strings.Contains(out, "git=false") {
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
		response{"Require email verification?", "y"}, response{"Enable CSRF checks?", "n"},
		response{"Install dependencies?", "n"}, response{"Initialize Git?", "n"},
		response{"Create project?", "n"})
	if err == nil || !strings.Contains(out, "Review billing (module example.org/team/service)") || !strings.Contains(out, "email verification=true csrf=false install=false git=false") || !strings.Contains(out, "cancelled") {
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
		response{"Create project?", "y"})
	if err != nil || !strings.Contains(out, "module example.org/team/shop") || !strings.Contains(out, "email verification=false csrf=true") {
		t.Fatalf("shell launch: %v %q", err, out)
	}
	if _, err := os.Stat(filepath.Join(dir, "shop", "go.mod")); err != nil {
		t.Fatal(err)
	}
}
