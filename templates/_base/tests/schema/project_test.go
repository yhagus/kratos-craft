// Package schema_test follows a new migration from its creation to its
// rollback through the project's Go and Make commands.
package schema_test

import (
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"example.com/starter/tests/support"
)

// startProject moves the test into a copy of the project, configured for an
// empty database.
func startProject(t *testing.T) {
	t.Helper()
	db := support.StartDatabase(t)
	for key, value := range db.Env {
		t.Setenv(key, value)
	}
	t.Setenv("APP_ENV", "test")
	t.Setenv("JWT_SECRET", "test-only-generated-project-migration-suite")
	t.Setenv("OUTBOX_ENCRYPTION_KEY", "fff80767a763047985c08028be3f4c7a488a049aee555e67d098934c15933163")
	t.Chdir(copyProject(t, "../.."))
}

// copyProject copies what the migration commands need from root, so the
// test never writes to the project's own migrations.
func copyProject(t *testing.T, root string) string {
	t.Helper()
	dir := t.TempDir()
	for _, name := range []string{"go.mod", "go.sum", "Makefile", "sqlc.yaml", "api", "cmd", "configs", "internal", "migrations"} {
		source := filepath.Join(root, name)
		info, err := os.Stat(source)
		if os.IsNotExist(err) && name == "sqlc.yaml" {
			continue
		}
		if err != nil {
			t.Fatal(err)
		}
		if info.IsDir() {
			err = os.CopyFS(filepath.Join(dir, name), os.DirFS(source))
		} else {
			var body []byte
			if body, err = os.ReadFile(source); err == nil {
				err = os.WriteFile(filepath.Join(dir, name), body, 0o644)
			}
		}
		if err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

// run executes a project command, whose success must match want, and
// returns its output.
func run(t *testing.T, want bool, name string, args ...string) string {
	t.Helper()
	out, err := exec.CommandContext(t.Context(), name, args...).CombinedOutput()
	if (err == nil) != want {
		t.Fatalf("%s %v: %v\n%s", name, args, err, out)
	}
	return string(out)
}

// status returns the state and file of every migration, in order.
func status(t *testing.T) string {
	t.Helper()
	var lines strings.Builder
	for line := range strings.Lines(run(t, true, "make", "db-status")) {
		if strings.HasPrefix(line, "pending ") || strings.HasPrefix(line, "applied ") {
			lines.WriteString(line)
		}
	}
	return lines.String()
}

// refuse checks that target fails naming file and advice, what the developer
// has to do, and leaves the history as want and the migrations on disk as
// they were.
func refuse(t *testing.T, target, file, advice, want string) {
	t.Helper()
	before := contents(t)
	if out := run(t, false, "make", target); !strings.Contains(out, file) || !strings.Contains(out, advice) {
		t.Errorf("%s does not say %q about %s: %s", target, advice, file, out)
	}
	if got := status(t); got != want {
		t.Errorf("status after the refused %s:\n%s\nwant:\n%s", target, got, want)
	}
	if contents(t) != before {
		t.Errorf("the refused %s changed the migrations directory", target)
	}
}

// contents returns the names and bodies of the files in migrations.
func contents(t *testing.T) string {
	t.Helper()
	var all strings.Builder
	err := fs.WalkDir(os.DirFS("migrations"), ".", func(name string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return err
		}
		body, err := os.ReadFile(filepath.Join("migrations", name))
		all.WriteString(name + "\n" + string(body))
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return all.String()
}

// created returns the path of the migration called name.
func created(t *testing.T, name string) string {
	t.Helper()
	matches, err := filepath.Glob("migrations/[0-9]*_" + name + ".*")
	if err != nil || len(matches) != 1 {
		t.Fatalf("migrations called %s: %v, want one: %v", name, matches, err)
	}
	return matches[0]
}
