package installer_test

import (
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
		mode  string
		steps []string
	}{
		{"local", []string{"go mod download", "docker compose up -d --wait", "make db-migrate", "make db-seed", "make dev"}},
		{"docker", []string{"docker compose up -d --wait", "docker compose exec app make db-migrate", "docker compose exec app make db-seed", "docker compose logs -f app"}},
	} {
		t.Run(tc.mode, func(t *testing.T) {
			dir := filepath.Join(t.TempDir(), "shop")
			out, err := exec.Command(installer, dir, "--yes", "--no-install", "--no-git", "--module", "example.org/shop", "--dev-env", tc.mode).CombinedOutput()
			if err != nil {
				t.Fatalf("create: %v\n%s", err, out)
			}
			readme := projectFile(t, dir, "README.md")
			if !strings.Contains(readme, "example.org/shop") {
				t.Error("README lacks selected module")
			}
			for _, step := range tc.steps {
				if !strings.Contains(string(out), step) {
					t.Errorf("quick start lacks %q: %s", step, out)
				}
				if !strings.Contains(readme, step) {
					t.Errorf("README lacks %q", step)
				}
			}
			if strings.Contains(projectFile(t, dir, "Dockerfile"), "air-verse") {
				t.Error("production Dockerfile references Air")
			}
			if !makeTargets(t, dir)["dev"] {
				t.Error("Makefile lacks a dev target")
			}
		})
	}
}
