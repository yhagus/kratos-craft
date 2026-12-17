package installer_test

import (
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/yhagus/kratos-craft/tests/support"
)

// cqrsFiles lists, per layout, files with what only the CQRS pattern ships
// in them: command and query handlers in the business package, a service
// that dispatches to them, and wiring that builds both.
var cqrsFiles = map[string]map[string][]string{
	"layer": {
		"internal/biz/user_command.go": {"package biz\n", "type CreateUserHandler struct", "type UserCommands struct"},
		"internal/biz/user_query.go":   {"type GetUserHandler struct", "type UserReader interface"},
		"internal/biz/role_command.go": {"type CreateRoleHandler struct"},
		"internal/biz/role_query.go":   {"type ListRolesHandler struct"},
		"internal/service/user.go":     {"Commands biz.UserCommands", "Queries  biz.UserQueries"},
		"cmd/server/services.go":       {"biz.NewUserCommands(store, auth, audit)", "biz.NewUserQueries(store)"},
		"README.md":                    {"## Pattern", "`biz.CreateUserHandler`"},
	},
	"feature": {
		"internal/user/user_command.go": {"package user\n", "type CreateUserHandler struct", "type Commands struct"},
		"internal/user/user_query.go":   {"type Reader interface"},
		"internal/role/role_command.go": {"package role\n", "type CreateRoleHandler struct", "type Commands struct"},
		"internal/role/role_query.go":   {"type Reader interface"},
		"internal/user/service/user.go": {"Commands user.Commands"},
		"cmd/server/services.go":        {"user.NewCommands(store, auth, audit)", "user.NewQueries(store)"},
		"README.md":                     {"## Pattern", "`user.Commands`"},
	},
}

// The CQRS pattern combines with every layout, transport and persistence
// pairing: each combination builds without import cycles and drops the
// Standard use cases. With the default pairing the shared feature suite
// passes in both layouts, covering reads after writes, permission checks
// and rolled-back transactions through the command handlers. The suites run
// one at a time after the parallel renders, which would otherwise starve
// their timed requests.
func TestCQRSPattern(t *testing.T) {
	installer := support.BuildInstaller(t)
	type combo struct{ layout, transport, db, orm string }
	var combos []combo
	for layout := range cqrsFiles {
		for _, p := range persistence {
			combos = append(combos, combo{layout, "both", p.db, p.orm})
		}
	}
	combos = append(combos, combo{"layer", "http", "postgres", "gorm"})
	root := t.TempDir()
	suites := map[string]string{}
	t.Run("render", func(t *testing.T) {
		for _, c := range combos {
			name := c.layout + "/" + c.transport + "/" + c.db + "-" + c.orm
			dir := filepath.Join(root, strings.ReplaceAll(name, "/", "-"), "ledger")
			if c.db == "postgres" && c.orm == "gorm" && c.transport == "both" {
				suites[name] = dir
			}
			t.Run(name, func(t *testing.T) {
				t.Parallel()
				renderCQRS(t, installer, dir, c.layout, c.transport, c.db, c.orm)
			})
		}
	})
	if testing.Short() || t.Failed() {
		return
	}
	for _, name := range slices.Sorted(maps.Keys(suites)) {
		t.Run(name+"/suite", func(t *testing.T) {
			requireDocker(t)
			runIn(t, suites[name], "go", "test", "-mod=readonly", "-count=1", "./...")
		})
	}
}

// renderCQRS creates a CQRS project in dir, checks its handlers replace the
// Standard use cases, and vets it.
func renderCQRS(t *testing.T, installer, dir, layout, transport, db, orm string) {
	t.Helper()
	out, err := exec.Command(installer, dir, "--yes", "--no-git", "--no-install", "--module", "example.org/team/ledger",
		"--pattern", "cqrs", "--layout", layout, "--transport", transport, "--db", db, "--orm", orm).CombinedOutput()
	if err != nil {
		t.Fatalf("create: %v\n%s", err, out)
	}
	if !strings.Contains(string(out), "pattern=cqrs") {
		t.Errorf("review lacks pattern=cqrs: %s", out)
	}
	for name, wants := range cqrsFiles[layout] {
		data, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			t.Errorf("%s: %v", name, err)
			continue
		}
		for _, want := range wants {
			if !strings.Contains(string(data), want) {
				t.Errorf("%s lacks %q:\n%s", name, want, data)
			}
		}
	}
	// The feature-first auth package keeps its own auth.Usecase.
	out, err = exec.Command("grep", "-rlE", "--exclude-dir=auth", "UserUsecase|RoleUsecase|type Usecase struct", dir).CombinedOutput()
	if err == nil {
		t.Errorf("Standard use cases in a CQRS project:\n%s", out)
	}
	runIn(t, dir, "go", "vet", "-mod=readonly", "./...")
}
