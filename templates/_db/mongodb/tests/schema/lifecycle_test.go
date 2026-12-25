package schema_test

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"go.mongodb.org/mongo-driver/v2/bson"

	"example.com/starter/internal/conf"
	"example.com/starter/internal/data"
)

const (
	// upCode fails when it runs a second time.
	upCode   = `return db.CreateCollection(ctx, "lifecycle_probe")`
	downCode = `return db.Collection("lifecycle_probe").Drop(ctx)`

	upPlaceholder   = "return errUpNotImplemented"
	downPlaceholder = "return errDownNotImplemented"

	replaceUp   = "replace errUpNotImplemented"
	replaceDown = "replace errDownNotImplemented"
)

func TestMigrationLifecycle(t *testing.T) {
	startProject(t)

	shipped := status(t)
	run(t, true, "go", "run", "./cmd/migrate", "create", "lifecycle_probe")
	probe := created(t, "lifecycle_probe")
	pending := shipped + "pending " + migrationName(probe) + "\n"
	applied := strings.ReplaceAll(pending, "pending ", "applied ")

	// Nothing applies while a migration is unfinished, not even the ones
	// before it.
	refuse(t, "db-migrate", probe, replaceUp, pending)
	for name, up := range map[string]string{
		"only commented":         "// " + upCode + "\n\t" + upPlaceholder,
		"implemented in part":    "if err := db.CreateCollection(ctx, \"lifecycle_probe\"); err != nil {\n\t\treturn err\n\t}\n\t" + upPlaceholder,
		"placeholder in a value": "err := errUpNotImplemented\n\treturn err",
	} {
		t.Run("up "+name, func(t *testing.T) {
			write(t, probe, up, downCode)
			refuse(t, "db-migrate", probe, replaceUp, pending)
		})
	}
	registered := read(t, "migrations/registry.go")
	t.Run("up not listed", func(t *testing.T) {
		write(t, probe, upCode, downCode)
		overwrite(t, "migrations/registry.go", strings.Replace(registered, "Up: upLifecycleProbe, ", "", 1))
		refuse(t, "db-migrate", migrationName(probe), "lists no up function", pending)
	})
	overwrite(t, "migrations/registry.go", registered)
	if probeExists(t) {
		t.Error("a refused migration created the collection")
	}

	// With only Up written the migration applies, once, and stays applied. A
	// mention of the placeholder in a comment does not make it unfinished.
	write(t, probe, "// Was: "+upPlaceholder+"\n\t"+upCode, downPlaceholder)
	run(t, true, "make", "db-migrate")
	run(t, true, "make", "db-migrate")
	if got := status(t); got != applied {
		t.Errorf("status after migrating:\n%s\nwant:\n%s", got, applied)
	}
	if !probeExists(t) {
		t.Error("the applied migration created no collection")
	}
	refuse(t, "db-rollback", probe, replaceDown, applied)
	write(t, probe, upCode, "if err := db.Collection(\"lifecycle_probe\").Drop(ctx); err != nil {\n\t\treturn err\n\t}\n\t"+downPlaceholder)
	refuse(t, "db-rollback", probe, replaceDown, applied)
	t.Run("down not listed", func(t *testing.T) {
		write(t, probe, upCode, downCode)
		overwrite(t, "migrations/registry.go", strings.Replace(registered, ", Down: downLifecycleProbe", "", 1))
		refuse(t, "db-rollback", migrationName(probe), "lists no down function", applied)
	})
	overwrite(t, "migrations/registry.go", registered)
	if !probeExists(t) {
		t.Error("a refused rollback dropped the collection")
	}

	// A later unfinished migration leaves this one's history alone.
	run(t, true, "make", "db-create", "NAME=lifecycle_probe_next")
	next := created(t, "lifecycle_probe_next")
	refuse(t, "db-migrate", next, replaceUp, applied+"pending "+migrationName(next)+"\n")
	if err := os.Remove(next); err != nil {
		t.Fatal(err)
	}
	overwrite(t, "migrations/registry.go", registered)

	// A creation that cannot register its migration changes neither the
	// files nor the history.
	overwrite(t, "migrations/registry.go", strings.Replace(registered, "var all = ", "var all = listed\n\nvar listed = ", 1))
	before := contents(t)
	if out := run(t, false, "make", "db-create", "NAME=unregistered"); !strings.Contains(out, "migrations/registry.go") {
		t.Errorf("the failed creation does not name the registry: %s", out)
	}
	if contents(t) != before {
		t.Error("the failed creation changed the migrations directory")
	}
	if got := status(t); got != applied {
		t.Errorf("status after the failed creation:\n%s\nwant:\n%s", got, applied)
	}
	overwrite(t, "migrations/registry.go", registered)

	write(t, probe, upCode, downCode)
	run(t, true, "make", "db-rollback")
	want := strings.ReplaceAll(shipped, "pending ", "applied ") + "pending " + migrationName(probe) + "\n"
	if got := status(t); got != want {
		t.Errorf("status after rolling back:\n%s\nwant:\n%s", got, want)
	}
	if probeExists(t) {
		t.Error("the rollback left the collection")
	}
}

// migrationName returns the name status prints for the migration at path.
func migrationName(path string) string {
	return strings.TrimSuffix(filepath.Base(path), ".go")
}

// write gives the migration at path functions with the bodies up and down.
func write(t *testing.T, path, up, down string) {
	t.Helper()
	overwrite(t, path, fmt.Sprintf(`package migrations

import (
	"context"

	"go.mongodb.org/mongo-driver/v2/mongo"
)

func upLifecycleProbe(ctx context.Context, db *mongo.Database) error {
	%s
}

func downLifecycleProbe(ctx context.Context, db *mongo.Database) error {
	%s
}
`, up, down))
}

func overwrite(t *testing.T, path, body string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

func read(t *testing.T, path string) string {
	t.Helper()
	body, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(body)
}

// probeExists reports whether the test's migration has changed the
// database.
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
	collections, err := db.Mongo().ListCollectionNames(t.Context(), bson.D{})
	if err != nil {
		t.Fatal(err)
	}
	return slices.Contains(collections, "lifecycle_probe")
}
