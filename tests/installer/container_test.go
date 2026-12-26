package installer_test

import (
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/yhagus/kratos-craft/tests/support"
)

// Each development mode prints its own quick start. Docker mode adds a
// development stage to each Dockerfile, which no production image contains.
// Where Fullstack repeats a pinned version, it is the one web/ pins.
func TestDevelopmentModes(t *testing.T) {
	installer := support.BuildInstaller(t)
	for _, tc := range []struct {
		mode, projectType string
		steps             []string
	}{
		{"local", "api", []string{"go mod download", "docker compose up -d --wait", "make db-migrate", "make db-seed", "make dev"}},
		{"docker", "api", []string{"docker compose up -d --wait", "docker compose exec app make db-migrate", "docker compose exec app make db-seed", "docker compose logs -f app\n"}},
		{"local", "fullstack", []string{"docker compose up -d --wait", "make db-migrate", "make db-seed", "make dev"}},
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
			checkStages(t, projectFile(t, dir, "Dockerfile"), tc.mode == "docker", "air-verse")
			if tc.projectType == "fullstack" {
				checkStages(t, projectFile(t, dir, "web/Dockerfile"), tc.mode == "docker", "container.sh")
				// The images and the web README repeat versions that web/ pins.
				node, pnpm := webPins(t)
				images := regexp.MustCompile(`(?m)^FROM node:(\S+)`).FindAllStringSubmatch(projectFile(t, dir, "web/Dockerfile"), -1)
				if len(images) != 1 || images[0][1] != node+"-slim" {
					t.Errorf("web/Dockerfile starts from the Node.js images %q, want only version %s of web/.nvmrc", images, node)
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

var (
	stageStart = regexp.MustCompile(`(?m)^FROM (\S+)(?: AS (\S+))?$`)
	stageCopy  = regexp.MustCompile(`(?m)^COPY --from=(\S+)`)
)

// checkStages checks a Dockerfile with several stages. It has one named dev, with
// the text only, exactly when wantDev. A build without a target makes the last
// stage, so neither that one nor a stage it is made from may be dev.
func checkStages(t *testing.T, dockerfile string, wantDev bool, only string) {
	t.Helper()
	starts := stageStart.FindAllStringSubmatchIndex(dockerfile, -1)
	if len(starts) < 2 {
		t.Fatalf("found %d stages in %s", len(starts), dockerfile)
	}
	bodies, parents := map[string]string{}, map[string][]string{}
	const last = "the last stage"
	for i, m := range starts {
		name, end := last, len(dockerfile)
		if i+1 < len(starts) {
			if m[4] < 0 {
				t.Fatalf("an earlier stage has no name: %s", dockerfile)
			}
			name, end = dockerfile[m[4]:m[5]], starts[i+1][0]
		}
		bodies[name] = dockerfile[m[0]:end]
		parents[name] = []string{dockerfile[m[2]:m[3]]}
		for _, from := range stageCopy.FindAllStringSubmatch(bodies[name], -1) {
			parents[name] = append(parents[name], from[1])
		}
	}
	if body, ok := bodies["dev"]; ok != wantDev || ok && !strings.Contains(body, only) {
		t.Errorf("has a stage named dev: %t, want %t with %s:\n%s", ok, wantDev, only, body)
	}
	for used := []string{last}; len(used) > 0; used = used[1:] {
		if used[0] == "dev" || strings.Contains(bodies[used[0]], only) {
			t.Errorf("the production image is made from the development stage: %s", bodies[used[0]])
		}
		used = append(used, parents[used[0]]...)
	}
}
