package installer_test

import (
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/yhagus/kratos-craft/tests/support"
)

// Each development mode prints its own quick start. Docker mode adds an Air
// container to Compose, while the production image never contains Air. Where
// Fullstack repeats a pinned version, it is the one web/ pins.
func TestDevelopmentModes(t *testing.T) {
	installer := support.BuildInstaller(t)
	for _, tc := range []struct {
		mode, projectType string
		steps             []string
	}{
		{"local", "api", []string{"go mod download", "docker compose up -d --wait", "make db-migrate", "make db-seed", "make dev"}},
		{"docker", "api", []string{"docker compose up -d --wait", "docker compose exec app make db-migrate", "docker compose exec app make db-seed", "docker compose logs -f app\n"}},
		{"docker", "fullstack", []string{"docker compose up -d --wait", "docker compose exec app make db-migrate", "docker compose exec app make db-seed", "docker compose logs -f app web\n",
			"make dev", "make dev-api", "make dev-web", "http://localhost:8000", "http://localhost:3000"}},
	} {
		t.Run(tc.mode+" "+tc.projectType, func(t *testing.T) {
			dir := filepath.Join(t.TempDir(), "shop")
			out, err := exec.Command(installer, dir, "--yes", "--no-install", "--no-git", "--module", "example.org/shop", "--dev-env", tc.mode, "--type", tc.projectType).CombinedOutput()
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
			if tc.projectType == "fullstack" {
				// The image and the web README repeat versions that web/ pins.
				node, pnpm := webPins(t)
				if !strings.Contains(projectFile(t, dir, "Dockerfile.web.dev"), "\nFROM node:"+node+"-slim\n") {
					t.Errorf("Dockerfile.web.dev does not use Node.js %s of web/.nvmrc", node)
				}
				named := regexp.MustCompile(`pnpm[ @](\d+\.\d+\.\d+)`).FindAllStringSubmatch(projectFile(t, dir, "web/README.md"), -1)
				if len(named) == 0 {
					t.Error("web/README.md does not say which pnpm to install")
				}
				for _, version := range named {
					if version[1] != pnpm {
						t.Errorf("web/README.md names %s, but web/package.json pins pnpm %s", version[0], pnpm)
					}
				}
			}
			if !makeTargets(t, dir)["dev"] {
				t.Error("Makefile lacks a dev target")
			}
		})
	}
}
