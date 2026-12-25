package installer_test

import (
	"fmt"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/yhagus/kratos-craft/internal/options"
	"github.com/yhagus/kratos-craft/tests/support"
)

// relationalPairings lists the pairings that share Goose SQL migrations.
func relationalPairings() []options.Pairing {
	return slices.DeleteFunc(options.Pairings(), func(p options.Pairing) bool { return p.DB == "mongodb" })
}

// createProject renders a project without its .env, so it has no database
// settings and no secrets.
func createProject(t *testing.T, installer string, pairing options.Pairing) string {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "ledger")
	out, err := exec.Command(installer, dir, "--yes", "--no-git", "--no-install", "--module", "example.org/ledger", "--db", pairing.DB, "--orm", pairing.ORM).CombinedOutput()
	if err != nil {
		t.Fatalf("create: %v\n%s", err, out)
	}
	if err := os.Remove(filepath.Join(dir, ".env")); err != nil {
		t.Fatal(err)
	}
	return dir
}

// migrations returns the content of every file in the migrations directory
// of the project in dir, hidden ones included.
func migrations(t *testing.T, dir string) map[string]string {
	t.Helper()
	entries, err := os.ReadDir(filepath.Join(dir, "migrations"))
	if err != nil {
		t.Fatal(err)
	}
	files := map[string]string{}
	for _, entry := range entries {
		body, err := os.ReadFile(filepath.Join(dir, "migrations", entry.Name()))
		if err != nil {
			t.Fatal(err)
		}
		files[entry.Name()] = string(body)
	}
	return files
}

// Creating a migration through Go or Make writes the same numbered Goose
// file and output without configuration or a database, and changes nothing
// else. Only sqlc projects are reminded to regenerate their bindings.
func TestCreateMigration(t *testing.T) {
	installer := support.BuildInstaller(t)
	const file = "00008_add_phone_to_users.sql"
	for _, pairing := range relationalPairings() {
		t.Run(pairing.DB+"-"+pairing.ORM, func(t *testing.T) {
			dir := createProject(t, installer, pairing)
			before := migrations(t, dir)
			created := map[string]string{}
			for _, command := range [][]string{
				{"go", "run", "./cmd/migrate", "create", "add_phone_to_users"},
				{"make", "db-create", "NAME=add_phone_to_users"},
			} {
				cmd := exec.Command(command[0], command[1:]...)
				cmd.Dir = dir
				out, err := cmd.CombinedOutput()
				if err != nil {
					t.Fatalf("%v: %v\n%s", command, err, out)
				}
				if !strings.Contains(string(out), "migrations/"+file) {
					t.Errorf("%v does not name the new file: %s", command, out)
				}
				if reminded := strings.Contains(string(out), "make sqlc"); reminded != (pairing.ORM == "sqlc") {
					t.Errorf("%v: sqlc reminder = %t with %s: %s", command, reminded, pairing.ORM, out)
				}
				after := migrations(t, dir)
				created[command[0]] = after[file]
				delete(after, file)
				if !maps.Equal(after, before) {
					t.Errorf("%v changed other migrations: %v", command, slices.Sorted(maps.Keys(after)))
				}
				if err := os.Remove(filepath.Join(dir, "migrations", file)); err != nil {
					t.Fatal(err)
				}
			}
			if created["go"] != created["make"] {
				t.Errorf("Go and Make differ:\n%s\n%s", created["go"], created["make"])
			}
			up := strings.Index(created["go"], "-- +goose Up\n")
			down := strings.Index(created["go"], "\n-- +goose Down\n")
			if up != 0 || down < up {
				t.Errorf("sections missing or out of order:\n%s", created["go"])
			}
		})
	}
}

// A refused creation explains itself and leaves the migrations as they were,
// and no name reaches the shell as code.
func TestRejectMigration(t *testing.T) {
	dir := createProject(t, support.BuildInstaller(t), options.Pairing{DB: "postgres", ORM: "gorm"})
	run := func(env []string, name string, args ...string) (string, error) {
		cmd := exec.Command(name, args...)
		cmd.Dir = dir
		cmd.Env = append(os.Environ(), env...)
		out, err := cmd.CombinedOutput()
		return string(out), err
	}
	binary := filepath.Join(t.TempDir(), "migrate.exe")
	if out, err := run(nil, "go", "build", "-o", binary, "./cmd/migrate"); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	reject := func(t *testing.T, want string, env []string, name string, args ...string) {
		t.Helper()
		before := migrations(t, dir)
		out, err := run(env, name, args...)
		if err == nil {
			t.Errorf("%s %q succeeded: %s", name, args, out)
		}
		if !strings.Contains(out, want) {
			t.Errorf("%s %q: missing %q in %s", name, args, want, out)
		}
		if after := migrations(t, dir); !maps.Equal(after, before) {
			t.Errorf("%s %q changed migrations: %v", name, args, slices.Sorted(maps.Keys(after)))
		}
	}

	t.Run("name", func(t *testing.T) {
		for _, name := range []string{
			"", "AddPhone", "add-phone", "add phone", "2fa", "_add", "add_", "add__phone", "../add", "add.sql", "-h", "añadir", strings.Repeat("a", 300),
		} {
			reject(t, "add_phone_to_users", nil, binary, "create", name)
		}
		for _, name := range []string{"", "add phone", `x"; touch pwned; "`, "`touch pwned`", "'; touch pwned; '", "x; touch pwned"} {
			reject(t, "add_phone_to_users", nil, "make", "db-create", "NAME="+name)
		}
		if _, err := os.Stat(filepath.Join(dir, "pwned")); !os.IsNotExist(err) {
			t.Errorf("a name ran as a shell command: %v", err)
		}
	})
	t.Run("missing name", func(t *testing.T) {
		reject(t, "migrate create NAME", nil, binary, "create")
		reject(t, "make db-create NAME=", nil, "make", "db-create")
		// Some shells export NAME, such as WSL with the host name.
		reject(t, "make db-create NAME=", []string{"NAME=laptop"}, "make", "db-create")
	})
	t.Run("used name", func(t *testing.T) {
		reject(t, "00007_audit_events.sql", nil, binary, "create", "audit_events")
		reject(t, "00007_audit_events.sql", nil, "make", "db-create", "NAME=audit_events")
	})
	t.Run("duplicate number", func(t *testing.T) {
		duplicate := filepath.Join(dir, "migrations/7_other.sql")
		if err := os.WriteFile(duplicate, []byte("-- +goose Up\nSELECT 1;\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		defer os.Remove(duplicate)
		for _, want := range []string{"00007_audit_events.sql", "7_other.sql"} {
			reject(t, want, nil, binary, "create", "add_phone")
			reject(t, want, nil, "make", "db-create", "NAME=add_phone")
		}
	})
	t.Run("concurrent", func(t *testing.T) {
		before := migrations(t, dir)
		const attempts = 16
		var succeeded [attempts]bool
		var wg sync.WaitGroup
		for i := range attempts {
			wg.Go(func() {
				out, err := run(nil, binary, "create", fmt.Sprintf("change_%c", 'a'+i))
				succeeded[i] = err == nil
				if err != nil && !strings.Contains(out, "another") {
					t.Errorf("create: %v %s", err, out)
				}
			})
		}
		wg.Wait()
		after := migrations(t, dir)
		numbers := map[string]string{}
		for name := range after {
			number, _, _ := strings.Cut(name, "_")
			if other, ok := numbers[number]; ok {
				t.Errorf("%s and %s share a number", other, name)
			}
			numbers[number] = name
		}
		for i, ok := range succeeded {
			pattern := regexp.MustCompile(fmt.Sprintf(`^\d{5}_change_%c\.sql$`, 'a'+i))
			written := slices.ContainsFunc(slices.Collect(maps.Keys(after)), pattern.MatchString)
			if written != ok {
				t.Errorf("create %c: succeeded = %t, file written = %t", 'a'+i, ok, written)
			}
		}
		if !slices.Contains(succeeded[:], true) {
			t.Error("no concurrent creation succeeded")
		}
		for name := range before {
			delete(after, name)
		}
		if want := countTrue(succeeded[:]); len(after) != want {
			t.Errorf("%d new files for %d successes: %v", len(after), want, slices.Sorted(maps.Keys(after)))
		}
	})
}

func countTrue(values []bool) int {
	n := 0
	for _, v := range values {
		if v {
			n++
		}
	}
	return n
}
