package installer_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/yhagus/kratos-craft/tests/support"
)

// A sqlc project on each database ships committed bindings that build
// without sqlc, and generate-check reports every binding that drifts from
// its queries.
func TestSQLCBindings(t *testing.T) {
	if testing.Short() {
		t.Skip("runs generation tools")
	}
	for _, db := range []string{"postgres", "mysql"} {
		t.Run(db, func(t *testing.T) { checkSQLCBindings(t, db) })
	}
}

func checkSQLCBindings(t *testing.T, db string) {
	dir := filepath.Join(t.TempDir(), "ledger")
	if out, err := exec.Command(support.BuildInstaller(t), dir, "--module", "example.org/team/ledger", "--db", db, "--orm", "sqlc", "--yes", "--no-install", "--no-git").CombinedOutput(); err != nil {
		t.Fatalf("create: %v %s", err, out)
	} else if !strings.Contains(string(out), "db="+db+" orm=sqlc") {
		t.Errorf("review lacks db=%s orm=sqlc: %s", db, out)
	}
	run := func(wantSuccess bool, name string, args ...string) string {
		t.Helper()
		cmd := exec.Command(name, args...)
		cmd.Dir = dir
		out, err := cmd.CombinedOutput()
		if (err == nil) != wantSuccess {
			t.Fatalf("%s %v: %v %s", name, args, err, out)
		}
		return string(out)
	}
	if mod := run(true, "go", "list", "-m", "all"); strings.Contains(mod, "gorm.io/gorm") {
		t.Errorf("sqlc project requires GORM:\n%s", mod)
	}

	const bindings = "internal/data/sqlcdb/"
	const stale = bindings + "user.sql.go"
	const missing = bindings + "role.sql.go"
	const extra = bindings + "obsolete.sql.go"
	if err := os.Remove(filepath.Join(dir, missing)); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{stale, extra} {
		if err := os.WriteFile(filepath.Join(dir, path), []byte("package sqlcdb\n"), 0644); err != nil {
			t.Fatal(err)
		}
	}
	out := run(false, "make", "generate-check")
	for _, path := range []string{stale, missing, extra} {
		if !strings.Contains(out, path) {
			t.Errorf("missing diagnostic for %s: %s", path, out)
		}
	}
	if err := os.Remove(filepath.Join(dir, extra)); err != nil {
		t.Fatal(err)
	}
	run(true, "make", "generate")
	run(true, "make", "generate-check")

	// A new migration without its SQL changes no binding.
	run(true, "make", "db-create", "NAME=add_phone_to_users")
	run(true, "make", "generate-check")

	// A query edited without regenerating is drift too.
	query := filepath.Join(dir, "internal/data/queries/token.sql")
	source, err := os.ReadFile(query)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(query, append(source, "\n-- name: CountTokens :one\nSELECT count(*) FROM verification_tokens;\n"...), 0644); err != nil {
		t.Fatal(err)
	}
	if out := run(false, "make", "generate-check"); !strings.Contains(out, bindings+"token.sql.go") {
		t.Errorf("missing diagnostic for the edited query: %s", out)
	}
}
