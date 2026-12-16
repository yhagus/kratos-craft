package installer_test

import (
	"os"
	"os/exec"
	"path/filepath"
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
// and rolled-back transactions through the command handlers.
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
	for _, c := range combos {
		t.Run(c.layout+"/"+c.transport+"/"+c.db+"-"+c.orm, func(t *testing.T) {
			t.Parallel()
			dir := filepath.Join(t.TempDir(), "ledger")
			out, err := exec.Command(installer, dir, "--yes", "--no-git", "--no-install", "--module", "example.org/team/ledger",
				"--pattern", "cqrs", "--layout", c.layout, "--transport", c.transport, "--db", c.db, "--orm", c.orm).CombinedOutput()
			if err != nil {
				t.Fatalf("create: %v\n%s", err, out)
			}
			if !strings.Contains(string(out), "pattern=cqrs") {
				t.Errorf("review lacks pattern=cqrs: %s", out)
			}
			for name, wants := range cqrsFiles[c.layout] {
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

			run := func(name string, args ...string) {
				t.Helper()
				cmd := exec.Command(name, args...)
				cmd.Dir = dir
				cmd.Env = append(os.Environ(), "GOWORK=off")
				if out, err := cmd.CombinedOutput(); err != nil {
					t.Fatalf("%s %v: %v\n%s", name, args, err, out)
				}
			}
			run("go", "vet", "-mod=readonly", "./...")
			if c.db != "postgres" || c.orm != "gorm" || c.transport != "both" {
				return
			}
			requireDocker(t)
			run("go", "test", "-mod=readonly", "-count=1", "./...")
		})
	}
}
