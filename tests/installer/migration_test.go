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
func createProject(t *testing.T, installer string, pairing options.Pairing, flags ...string) string {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "ledger")
	args := append([]string{dir, "--yes", "--no-git", "--no-install", "--module", "example.org/ledger", "--db", pairing.DB, "--orm", pairing.ORM}, flags...)
	out, err := exec.Command(installer, args...).CombinedOutput()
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
	installer := support.BuildInstaller(t)
	t.Run("sql", func(t *testing.T) {
		testRejectMigration(t, createProject(t, installer, options.Pairing{DB: "postgres", ORM: "gorm"}), ".sql", "-- +goose Up\nSELECT 1;\n")
	})
	t.Run("go", func(t *testing.T) {
		testRejectMigration(t, createProject(t, installer, options.Pairing{DB: "mongodb", ORM: "mongo-driver"}), ".go", "package migrations\n")
	})
}

// testRejectMigration covers the project in dir, whose migrations are files
// with extension ext, of which body is a valid one.
func testRejectMigration(t *testing.T, dir, ext, body string) {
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
		reject(t, "00007_audit_events"+ext, nil, binary, "create", "audit_events")
		reject(t, "00007_audit_events"+ext, nil, "make", "db-create", "NAME=audit_events")
	})
	t.Run("duplicate number", func(t *testing.T) {
		duplicate := filepath.Join(dir, "migrations/7_other"+ext)
		if err := os.WriteFile(duplicate, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
		defer os.Remove(duplicate)
		for _, want := range []string{"00007_audit_events" + ext, "7_other" + ext} {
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
		registry := after["registry.go"]
		delete(after, "registry.go")
		for name := range after {
			number, _, _ := strings.Cut(name, "_")
			if other, ok := numbers[number]; ok {
				t.Errorf("%s and %s share a number", other, name)
			}
			numbers[number] = name
		}
		for i, ok := range succeeded {
			pattern := regexp.MustCompile(fmt.Sprintf(`^\d{5}_change_%c%s$`, 'a'+i, regexp.QuoteMeta(ext)))
			written := slices.ContainsFunc(slices.Collect(maps.Keys(after)), pattern.MatchString)
			if written != ok {
				t.Errorf("create %c: succeeded = %t, file written = %t", 'a'+i, ok, written)
			}
			if registered := strings.Contains(registry, fmt.Sprintf("_change_%c\"", 'a'+i)); ext == ".go" && registered != ok {
				t.Errorf("create %c: succeeded = %t, registered = %t", 'a'+i, ok, registered)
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

// lastEntry registers the newest migration a MongoDB project ships with.
const lastEntry = "\t{Name: \"00007_audit_events\", Up: upAuditEvents, Down: drop(\"audit_events\")},\n"

// Creating a MongoDB migration writes its Go functions and registers them
// after the existing ones, without configuration or a database, in a
// project that still compiles and passes its format check.
func TestCreateMongoDBMigration(t *testing.T) {
	installer := support.BuildInstaller(t)
	for _, layout := range []string{"layer", "feature"} {
		t.Run(layout, func(t *testing.T) {
			dir := createProject(t, installer, options.Pairing{DB: "mongodb", ORM: "mongo-driver"}, "--layout", layout)
			run := func(name string, args ...string) string {
				t.Helper()
				cmd := exec.Command(name, args...)
				cmd.Dir = dir
				out, err := cmd.CombinedOutput()
				if err != nil {
					t.Fatalf("%s %v: %v\n%s", name, args, err, out)
				}
				return string(out)
			}
			want := migrations(t, dir)
			if out := run("go", "run", "./cmd/migrate", "create", "add_phone_to_users"); !strings.Contains(out, "migrations/00008_add_phone_to_users.go") {
				t.Errorf("creation does not name the new file: %s", out)
			}
			if out := run("make", "db-create", "NAME=index_2fa"); !strings.Contains(out, "migrations/00009_index_2fa.go") {
				t.Errorf("creation does not name the new file: %s", out)
			}
			want["registry.go"] = strings.Replace(want["registry.go"], lastEntry, lastEntry+
				"\t{Name: \"00008_add_phone_to_users\", Up: upAddPhoneToUsers, Down: downAddPhoneToUsers},\n"+
				"\t{Name: \"00009_index_2fa\", Up: upIndex2fa, Down: downIndex2fa},\n", 1)

			got := migrations(t, dir)
			for file, functions := range map[string][]string{
				"00008_add_phone_to_users.go": {"upAddPhoneToUsers", "downAddPhoneToUsers"},
				"00009_index_2fa.go":          {"upIndex2fa", "downIndex2fa"},
			} {
				for _, function := range functions {
					if !strings.Contains(got[file], "func "+function+"(ctx context.Context, db *mongo.Database) error {") {
						t.Errorf("%s lacks %s:\n%s", file, function, got[file])
					}
				}
				delete(got, file)
			}
			if !maps.Equal(got, want) {
				t.Errorf("unexpected change to %v, registry:\n%s", slices.Sorted(maps.Keys(got)), got["registry.go"])
			}
			run("make", "fmt-check")
			run("go", "vet", "-mod=readonly", "./...")
		})
	}
}

// Registering a migration keeps what the developer did to the registry.
func TestRegisterInEditedRegistry(t *testing.T) {
	project := newMongoDBProject(t)
	for name, test := range map[string]struct{ before, after string }{
		"comments": {
			"package migrations\n\n// Ours.\nvar all = []Migration{\n\t// First.\n\t{Name: \"00001_roles\", Up: upRoles, Down: drop(\"roles\")}, // keep\n\n\t// Add below.\n}\n\n// tail\nvar other = 1\n",
			"package migrations\n\n// Ours.\nvar all = []Migration{\n\t// First.\n\t{Name: \"00001_roles\", Up: upRoles, Down: drop(\"roles\")}, // keep\n\n\t// Add below.\n\t{Name: \"00008_add_phone\", Up: upAddPhone, Down: downAddPhone},\n}\n\n// tail\nvar other = 1\n",
		},
		"one line": {
			"package migrations\n\nvar all = []Migration{{Name: \"00001_roles\", Up: upRoles, Down: drop(\"roles\")} /* , */}\n",
			"package migrations\n\nvar all = []Migration{{Name: \"00001_roles\", Up: upRoles, Down: drop(\"roles\")}, /* , */\n\t{Name: \"00008_add_phone\", Up: upAddPhone, Down: downAddPhone},\n}\n",
		},
		"several lines per entry": {
			"package migrations\n\nvar all = []Migration{\n\t{\n\t\tName: \"00001_roles\",\n\t\tUp:   upRoles,\n\t\tDown: drop(\"roles\"),\n\t},\n}\n",
			"package migrations\n\nvar all = []Migration{\n\t{\n\t\tName: \"00001_roles\",\n\t\tUp:   upRoles,\n\t\tDown: drop(\"roles\"),\n\t},\n\t{Name: \"00008_add_phone\", Up: upAddPhone, Down: downAddPhone},\n}\n",
		},
		"empty": {
			"package migrations\n\nvar all = []Migration{}\n",
			"package migrations\n\nvar all = []Migration{\n\t{Name: \"00008_add_phone\", Up: upAddPhone, Down: downAddPhone},\n}\n",
		},
	} {
		t.Run(name, func(t *testing.T) {
			project.setRegistry(t, test.before)
			if out, err := project.create("add_phone"); err != nil {
				t.Fatalf("create: %v\n%s", err, out)
			}
			if got := migrations(t, project.dir)["registry.go"]; got != test.after {
				t.Errorf("registry:\n%s\nwant:\n%s", got, test.after)
			}
			if err := os.Remove(filepath.Join(project.dir, "migrations/00008_add_phone.go")); err != nil {
				t.Fatal(err)
			}
		})
	}
}

// A MongoDB migration that cannot be registered, or that Go would ignore or
// fail to compile, is not created: the migrations and the registry stay as
// they were.
func TestRejectMongoDBMigration(t *testing.T) {
	project := newMongoDBProject(t)
	shipped := migrations(t, project.dir)["registry.go"]
	reject := func(t *testing.T, name, want string) {
		t.Helper()
		before := migrations(t, project.dir)
		out, err := project.create(name)
		if err == nil {
			t.Errorf("creating %q succeeded: %s", name, out)
		}
		if !strings.Contains(out, want) {
			t.Errorf("creating %q: missing %q in %s", name, want, out)
		}
		if after := migrations(t, project.dir); !maps.Equal(after, before) {
			t.Errorf("creating %q changed migrations: %v", name, slices.Sorted(maps.Keys(after)))
		}
	}

	for name, registry := range map[string]string{
		"does not parse":     strings.Replace(shipped, "[]Migration{", "[]Migration{{", 1),
		"has no list":        "package migrations\n\nvar all []Migration\n",
		"builds the list":    "package migrations\n\nvar all = append([]Migration{}, more...)\n",
		"names by variable":  "package migrations\n\nvar all = []Migration{{Name: roles, Up: upRoles, Down: drop(\"roles\")}}\n",
		"registers a newer":  strings.Replace(shipped, lastEntry, lastEntry+"\t{Name: \"00008_gone\", Up: upRoles, Down: drop(\"gone\")},\n", 1),
		"lists unnumbered":   strings.Replace(shipped, "00007_audit_events", "audit_events", 1),
		"lists out of order": strings.Replace(shipped, "00001_roles", "00004_roles", 1),
	} {
		t.Run("registry "+name, func(t *testing.T) {
			project.setRegistry(t, registry)
			reject(t, "add_phone", "migrations/registry.go")
		})
	}
	t.Run("registry missing", func(t *testing.T) {
		if err := os.Remove(project.registry()); err != nil {
			t.Fatal(err)
		}
		reject(t, "add_phone", "migrations/registry.go")
	})
	project.setRegistry(t, shipped)
	t.Run("registry read-only", func(t *testing.T) {
		if os.Geteuid() == 0 {
			t.Skip("root can write to read-only files")
		}
		if err := os.Chmod(project.registry(), 0o444); err != nil {
			t.Fatal(err)
		}
		defer os.Chmod(project.registry(), 0o644)
		reject(t, "add_phone", "migrations/registry.go")
	})
	t.Run("ignored file name", func(t *testing.T) {
		for _, name := range []string{"add_test", "linux", "add_windows", "add_arm64", "add_linux_amd64", "test"} {
			reject(t, name, "Go ignores")
		}
	})
	t.Run("declared function", func(t *testing.T) {
		helper := filepath.Join(project.dir, "migrations/helpers.go")
		if err := os.WriteFile(helper, []byte("package migrations\n\nvar upAddPhone, downAddEmail = 1, 2\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		defer os.Remove(helper)
		reject(t, "add_phone", "upAddPhone")
		reject(t, "add_email", "downAddEmail")
	})
}

// mongoDBProject is a project with its migrate command built, so the
// command runs whatever state the project's sources are in.
type mongoDBProject struct{ dir, binary string }

func newMongoDBProject(t *testing.T) mongoDBProject {
	t.Helper()
	p := mongoDBProject{
		dir:    createProject(t, support.BuildInstaller(t), options.Pairing{DB: "mongodb", ORM: "mongo-driver"}),
		binary: filepath.Join(t.TempDir(), "migrate.exe"),
	}
	build := exec.Command("go", "build", "-o", p.binary, "./cmd/migrate")
	build.Dir = p.dir
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build: %v\n%s", err, out)
	}
	return p
}

func (p mongoDBProject) registry() string {
	return filepath.Join(p.dir, "migrations/registry.go")
}

func (p mongoDBProject) setRegistry(t *testing.T, body string) {
	t.Helper()
	if err := os.WriteFile(p.registry(), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

func (p mongoDBProject) create(name string) (string, error) {
	cmd := exec.Command(p.binary, "create", name)
	cmd.Dir = p.dir
	out, err := cmd.CombinedOutput()
	return string(out), err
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
