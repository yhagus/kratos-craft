package schema_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"example.com/starter/internal/conf"
	"example.com/starter/internal/data"
)

const (
	upSQL   = "CREATE TABLE lifecycle_probe (id INTEGER PRIMARY KEY);\n"
	downSQL = "DROP TABLE lifecycle_probe;\n"
	// placeholder is the line a new migration has in both sections.
	placeholder = "SELECT migration_not_implemented();\n"

	replacePlaceholder = "is not implemented: replace its placeholder"
	writeSQL           = "has no SQL: write"
)

// empty lists the ways a section can lack SQL and the placeholder, by what the
// developer did to it.
var empty = map[string]string{
	"emptied":           "",
	"only commented":    "-- CREATE TABLE lifecycle_probe (id INTEGER);\n/* later */\n",
	"only a terminator": ";\n",
	"empty block":       "-- +goose StatementBegin\n-- later\n-- +goose StatementEnd\n",
}

func TestMigrationLifecycle(t *testing.T) {
	startProject(t)

	shipped := status(t)
	run(t, true, "go", "run", "./cmd/migrate", "create", "lifecycle_probe")
	probe := created(t, "lifecycle_probe")
	pending := shipped + "pending " + filepath.Base(probe) + "\n"
	applied := strings.ReplaceAll(pending, "pending ", "applied ")

	// Nothing applies while a migration is unfinished, not even the ones
	// before it.
	refuse(t, "db-migrate", probe, replacePlaceholder, pending)
	if n := strings.Count(contents(t), placeholder); n != 2 {
		t.Errorf("new migration has %d placeholders, want one per section", n)
	}
	write(t, probe, "-- +goose StatementBegin\n"+placeholder+"-- +goose StatementEnd\n", downSQL)
	refuse(t, "db-migrate", probe, replacePlaceholder, pending)
	for name, section := range empty {
		t.Run("up "+name, func(t *testing.T) {
			write(t, probe, section, downSQL)
			refuse(t, "db-migrate", probe, writeSQL, pending)
		})
	}
	t.Run("up missing", func(t *testing.T) {
		overwrite(t, probe, "-- +goose Down\n"+downSQL)
		refuse(t, "db-migrate", probe, writeSQL, pending)
	})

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
	refuse(t, "db-rollback", probe, replacePlaceholder, applied)
	for name, section := range empty {
		t.Run("down "+name, func(t *testing.T) {
			write(t, probe, upSQL, section)
			refuse(t, "db-rollback", probe, writeSQL, applied)
		})
	}
	t.Run("down missing", func(t *testing.T) {
		overwrite(t, probe, "-- +goose Up\n"+upSQL)
		refuse(t, "db-rollback", probe, writeSQL, applied)
	})
	if !probeExists(t) {
		t.Error("a refused rollback dropped the table")
	}

	// A later unfinished migration leaves this one's history alone.
	run(t, true, "make", "db-create", "NAME=lifecycle_probe_next")
	next := created(t, "lifecycle_probe_next")
	refuse(t, "db-migrate", next, replacePlaceholder, applied+"pending "+filepath.Base(next)+"\n")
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

// write gives the migration at path sections with the SQL up and down.
func write(t *testing.T, path, up, down string) {
	t.Helper()
	overwrite(t, path, "-- +goose Up\n"+up+"\n-- +goose Down\n"+down)
}

func overwrite(t *testing.T, path, body string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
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
