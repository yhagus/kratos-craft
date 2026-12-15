package support

import (
	"os/exec"
	"path/filepath"
	"testing"
)

func BuildInstaller(t testing.TB) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "kratos-craft.exe")
	cmd := exec.Command("go", "build", "-o", path, "github.com/yhagus/kratos-craft/cmd/kratos-craft")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("build installer: %v\n%s", err, out)
	}
	return path
}
