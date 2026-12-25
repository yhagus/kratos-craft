package installer_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/yhagus/kratos-craft/tests/support"
)

func TestCreateCurrentDirectory(t *testing.T) {
	installer := support.BuildInstaller(t)
	dir := filepath.Join(t.TempDir(), "billing-api")
	if err := os.Mkdir(dir, 0755); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(installer, "--yes", "--no-install", "--no-git")
	cmd.Dir = dir
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("create project: %v\n%s", err, out)
	}
	contents, err := os.ReadFile(filepath.Join(dir, "go.mod"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(string(contents), "module billing-api\n") {
		t.Fatalf("unexpected module: %s", contents)
	}
}

func TestRejectInvalidInputsBeforeCreatingDirectory(t *testing.T) {
	installer := support.BuildInstaller(t)
	for _, args := range [][]string{{"--db", "sqlite"}, {"--module="}, {"--transport", "grpc"}, {"--db", "mongodb", "--orm", "sqlc"}, {"--db", "mongodb", "--orm", "gorm"}, {"--orm", "ent"}, {"--pattern", "ddd"}, {"--layout", "domain"}, {"--dev-env", "podman"}, {"--ci", "jenkins"}, {"--type", "web"}, {"--type="}, {"--guide", "cursor"}, {"--guide="}, {"--module", "../not-a-module"}, {"--module", "example.org/team/v1"}, {"--module", "invalid/path+name"}} {
		target := filepath.Join(t.TempDir(), "app")
		cmd := exec.Command(installer, append([]string{target, "--yes", "--no-install", "--no-git"}, args...)...)
		if out, err := cmd.CombinedOutput(); err == nil {
			t.Errorf("accepted %v: %s", args, out)
		}
		if _, err := os.Stat(target); !os.IsNotExist(err) {
			t.Errorf("expected no directory for %v, stat: %v", args, err)
		}
	}
}
