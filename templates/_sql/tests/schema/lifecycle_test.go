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

	"example.com/starter/internal/conf"
	"example.com/starter/internal/data"
	"example.com/starter/tests/support"
)

const (
	upSQL   = "CREATE TABLE lifecycle_probe (id INTEGER PRIMARY KEY);\n"
	downSQL = "DROP TABLE lifecycle_probe;\n"
	// placeholder is the line a new migration has in both sections.
	placeholder = "SELECT migration_not_implemented();\n"
)

// unfinished lists the ways a section can lack SQL, by what the developer
// did to it.
var unfinished = map[string]string{
	"emptied":           "",
	"only commented":    "-- CREATE TABLE lifecycle_probe (id INTEGER);\n/* later */\n",
	"only a terminator": ";\n",
	"empty block":       "-- +goose StatementBegin\n-- later\n-- +goose StatementEnd\n",
}

func TestMigrationLifecycle(t *testing.T) {
	db := support.StartDatabase(t)
	for key, value := range db.Env {
		t.Setenv(key, value)
	}
	t.Setenv("APP_ENV", "test")
	t.Setenv("JWT_SECRET", "test-only-generated-project-migration-suite")
	t.Setenv("OUTBOX_ENCRYPTION_KEY", "fff80767a763047985c08028be3f4c7a488a049aee555e67d098934c15933163")
	t.Chdir(copyProject(t, "../.."))

	shipped := status(t)
	run(t, true, "go", "run", "./cmd/migrate", "create", "lifecycle_probe")
	probe := newest(t, "lifecycle_probe")
	pending := shipped + "pending " + filepath.Base(probe) + "\n"
	applied := strings.ReplaceAll(pending, "pending ", "applied ")

	// Nothing applies while a migration is unfinished, not even the ones
	// before it.
	refuse(t, "db-migrate", probe, pending)
	if n := strings.Count(contents(t), placeholder); n != 2 {
		t.Errorf("new migration has %d placeholders, want one per section", n)
	}
	write(t, probe, "-- +goose StatementBegin\n"+placeholder+"-- +goose StatementEnd\n", downSQL)
	refuse(t, "db-migrate", probe, pending)
	for name, section := range unfinished {
		t.Run("up "+name, func(t *testing.T) {
			write(t, probe, section, downSQL)
			refuse(t, "db-migrate", probe, pending)
		})
	}

	// With only Up written the migration applies, once, and stays applied.
	write(t, probe, upSQL, placeholder)
	run(t, true, "make", "db-migrate")
	run(t, true, "make", "db-migrate")
	if got := status(t); got != applied {
		t.Errorf("status after migrating:\n%s\nwant:\n%s", got, applied)
	}
	if !probeExists(t) {
		t.Error("the applied migration created no table")
	}
	refuse(t, "db-rollback", probe, applied)
	for name, section := range unfinished {
		t.Run("down "+name, func(t *testing.T) {
			write(t, probe, upSQL, section)
			refuse(t, "db-rollback", probe, applied)
		})
	}
	if !probeExists(t) {
		t.Error("a refused rollback dropped the table")
	}

	// A later unfinished migration leaves this one's history alone.
	run(t, true, "make", "db-create", "NAME=lifecycle_probe_next")
	next := newest(t, "lifecycle_probe_next")
	refuse(t, "db-migrate", next, applied+"pending "+filepath.Base(next)+"\n")
	if err := os.Remove(next); err != nil {
		t.Fatal(err)
	}

	write(t, probe, upSQL, downSQL)
	run(t, true, "make", "db-rollback")
	want := strings.ReplaceAll(shipped, "pending ", "applied ") + "pending " + filepath.Base(probe) + "\n"
	if got := status(t); got != want {
		t.Errorf("status after rolling back:\n%s\nwant:\n%s", got, want)
	}
	if probeExists(t) {
		t.Error("the rollback left the table")
	}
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

// refuse checks that target fails naming file and leaves the history as
// want and the migrations on disk as they were.
func refuse(t *testing.T, target, file, want string) {
	t.Helper()
	before := contents(t)
	if out := run(t, false, "make", target); !strings.Contains(out, file) || !strings.Contains(out, "not implemented") {
		t.Errorf("%s does not explain that %s is unfinished: %s", target, file, out)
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

// newest returns the path of the newest migration, which must be called
// name.
func newest(t *testing.T, name string) string {
	t.Helper()
	latest := support.LatestMigration(t)
	if !strings.HasSuffix(latest, "_"+name+".sql") {
		t.Fatalf("newest migration is %s, want %s", latest, name)
	}
	return filepath.Join("migrations", latest)
}

func write(t *testing.T, path, up, down string) {
	t.Helper()
	if err := os.WriteFile(path, []byte("-- +goose Up\n"+up+"\n-- +goose Down\n"+down), 0o644); err != nil {
		t.Fatal(err)
	}
}

// probeExists reports whether the test's migration has changed the schema.
func probeExists(t *testing.T) bool {
	t.Helper()
	cfg, err := conf.Load()
	if err != nil {
		t.Fatal(err)
	}
	db, err := data.Open(cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var tables int
	if err := db.QueryRowContext(t.Context(), "SELECT count(*) FROM information_schema.tables WHERE table_name = 'lifecycle_probe'").Scan(&tables); err != nil {
		t.Fatal(err)
	}
	return tables == 1
}
