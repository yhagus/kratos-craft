package installer_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/yhagus/kratos-craft/tests/support"
)

// Each development mode prints its own quick start. Docker mode adds an Air
// container to Compose, while the production image never contains Air.
func TestDevelopmentModes(t *testing.T) {
	installer := support.BuildInstaller(t)
	for _, tc := range []struct {
		mode      string
		steps     []string
		absent    []string
		generated []string
	}{
		{"local", []string{"docker compose up -d --wait", "make db-migrate", "make db-seed", "make dev"}, []string{"compose.override.yaml", "Dockerfile.dev"}, nil},
		{"docker", []string{"docker compose up -d --wait", "docker compose exec app make db-migrate", "docker compose exec app make db-seed", "docker compose logs -f app"}, nil, []string{"compose.override.yaml", "Dockerfile.dev"}},
	} {
		t.Run(tc.mode, func(t *testing.T) {
			dir := filepath.Join(t.TempDir(), "shop")
			out, err := exec.Command(installer, dir, "--yes", "--no-install", "--no-git", "--dev-env", tc.mode).CombinedOutput()
			if err != nil {
				t.Fatalf("create: %v\n%s", err, out)
			}
			if !strings.Contains(string(out), "dev-env="+tc.mode) {
				t.Errorf("summary lacks dev-env=%s: %s", tc.mode, out)
			}
			for _, step := range tc.steps {
				if !strings.Contains(string(out), step) {
					t.Errorf("quick start lacks %q: %s", step, out)
				}
				if !strings.Contains(projectFile(t, dir, "README.md"), step) {
					t.Errorf("README lacks %q", step)
				}
			}
			for _, name := range append([]string{"Dockerfile", ".dockerignore", ".air.toml"}, tc.generated...) {
				if _, err := os.Stat(filepath.Join(dir, name)); err != nil {
					t.Errorf("missing %s: %v", name, err)
				}
			}
			for _, name := range tc.absent {
				if _, err := os.Stat(filepath.Join(dir, name)); !os.IsNotExist(err) {
					t.Errorf("%s generated in %s mode: %v", name, tc.mode, err)
				}
			}
			if strings.Contains(projectFile(t, dir, "Dockerfile"), "air-verse") {
				t.Error("production Dockerfile references Air")
			}
			if !strings.Contains(projectFile(t, dir, "Makefile"), "dev:") {
				t.Error("Makefile lacks a dev target")
			}
		})
	}
}
