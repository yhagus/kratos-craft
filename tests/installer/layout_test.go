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
//
// The suite runs only after the parallel renders finish: its concurrency
// tests time requests, and sharing the runner with the renders starves them.
func TestPackageLayouts(t *testing.T) {
	installer := support.BuildInstaller(t)
	root := t.TempDir()
	suite := ""
	t.Run("render", func(t *testing.T) {
		for _, layout := range layouts {
			for _, p := range persistence {
				dir := filepath.Join(root, layout.name+"-"+p.db+"-"+p.orm, "ledger")
				if layout.name == "feature" && p == persistence[0] {
					suite = dir
				}
				t.Run(layout.name+"/"+p.db+"-"+p.orm, func(t *testing.T) {
					t.Parallel()
					renderLayout(t, installer, dir, layout.name, layout.files, layout.absent, p.db, p.orm)
				})
			}
		}
	})
	if testing.Short() || t.Failed() {
		return
	}
	t.Run("feature/"+persistence[0].db+"-"+persistence[0].orm+"/suite", func(t *testing.T) {
		requireDocker(t)
		runIn(t, suite, "go", "test", "-mod=readonly", "-count=1", "./...")
	})
}

// renderLayout creates a project in dir with the layout and the db and orm
// pairing, checks the files that tell layouts apart, vets it and, outside
// short mode, regenerates its bindings unchanged.
func renderLayout(t *testing.T, installer, dir, layout string, files map[string][]string, absent []string, db, orm string) {
	t.Helper()
	out, err := exec.Command(installer, dir, "--yes", "--no-git", "--no-install", "--module", "example.org/team/ledger/v2",
		"--layout", layout, "--db", db, "--orm", orm).CombinedOutput()
	if err != nil {
		t.Fatalf("create: %v\n%s", err, out)
	}
	if !strings.Contains(string(out), "layout="+layout) {
		t.Errorf("review lacks layout=%s: %s", layout, out)
	}
	for name, wants := range files {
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
	for _, name := range absent {
		if _, err := os.Stat(filepath.Join(dir, name)); err == nil {
			t.Errorf("%s exists in the %s layout", name, layout)
		}
	}
	// vet loads every package and test, so it also rejects import cycles.
	runIn(t, dir, "go", "vet", "-mod=readonly", "./...")
	if !testing.Short() {
		runIn(t, dir, "make", "generate-check")
	}
}

// runIn runs name with args in dir outside any Go workspace and fails t
// with the output when it fails.
func runIn(t *testing.T, dir, name string, args ...string) {
	t.Helper()
	cmd := exec.Command(name, args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GOWORK=off")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%s %v: %v\n%s", name, args, err, out)
	}
}
