package installer_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/yhagus/kratos-craft/tests/support"
)

// layouts lists each package layout with files that only it ships and the
// directories it leaves out.
var layouts = []struct {
	name   string
	files  map[string][]string
	absent []string
}{
	{
		name: "layer",
		files: map[string][]string{
			"internal/biz/user.go":         {"package biz\n", "type UserRepo interface"},
			"internal/biz/user_usecase.go": {"type UserUsecase struct"},
			"internal/data/store.go":       {"package data\n"},
			"internal/service/user.go":     {"package service\n", "biz.UserUsecase"},
			"cmd/server/services.go":       {"biz.UserUsecase{Repo: store,", "biz.RoleUsecase{Repo: store,"},
		},
		absent: []string{"internal/user"},
	},
	{
		name: "feature",
		files: map[string][]string{
			"internal/user/user.go":               {"package user\n", "type Repository interface", "type Profile struct", "Roles       []role.Role"},
			"internal/user/user_usecase.go":       {"type Usecase struct"},
			"internal/role/role.go":               {"package role\n", "type Repository interface", "func Permissions() []string"},
			"internal/auth/auth.go":               {"package auth\n", "type Usecase struct", "Profile   userbiz.Profile", `userbiz "example.org/team/ledger/v2/internal/user"`},
			"internal/auth/token.go":              {"package auth\n", "platform.MailVerifyEmail"},
			"internal/platform/outbox.go":         {"package platform\n"},
			"internal/platform/data/store.go":     {"package data\n"},
			"internal/user/service/user.go":       {"package service\n", "user.Usecase", `"example.org/team/ledger/v2/internal/user"`},
			"internal/auth/service/auth.go":       {"package service\n", "Users         *userservice.UserService"},
			"internal/role/service/permission.go": {"package service\n", "role.Permissions()"},
			"cmd/server/services.go":              {"user.Usecase{Repo: store,", "role.Usecase{Repo: store,"},
			"README.md":                           {"## Layout", "`internal/role`", "`internal/platform`"},
		},
		absent: []string{"internal/biz", "internal/data", "internal/service", "internal/user/data"},
	},
}

// Each layout builds without import cycles under a custom module path for
// every persistence pairing and regenerates its committed bindings
// unchanged. The feature layout also passes the shared feature suite with
// the default pairing; the suite starts database containers per package,
// so running it for every combination belongs to the release matrix.
func TestPackageLayouts(t *testing.T) {
	installer := support.BuildInstaller(t)
	for _, layout := range layouts {
		for _, p := range persistence {
			t.Run(layout.name+"/"+p.db+"-"+p.orm, func(t *testing.T) {
				t.Parallel()
				dir := filepath.Join(t.TempDir(), "ledger")
				out, err := exec.Command(installer, dir, "--yes", "--no-git", "--no-install", "--module", "example.org/team/ledger/v2",
					"--layout", layout.name, "--db", p.db, "--orm", p.orm).CombinedOutput()
				if err != nil {
					t.Fatalf("create: %v\n%s", err, out)
				}
				if !strings.Contains(string(out), "layout="+layout.name) {
					t.Errorf("review lacks layout=%s: %s", layout.name, out)
				}
				for name, wants := range layout.files {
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
				for _, name := range layout.absent {
					if _, err := os.Stat(filepath.Join(dir, name)); err == nil {
						t.Errorf("%s exists in the %s layout", name, layout.name)
					}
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
				// vet loads every package and test, so it also rejects import cycles.
				run("go", "vet", "-mod=readonly", "./...")
				if testing.Short() {
					return
				}
				run("make", "generate-check")
				if layout.name != "feature" || p != persistence[0] {
					return
				}
				requireDocker(t)
				run("go", "test", "-mod=readonly", "-count=1", "./...")
			})
		}
	}
}
