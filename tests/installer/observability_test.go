package installer_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"go.yaml.in/yaml/v3"

	"github.com/yhagus/kratos-craft/tests/support"
)

// The observability stack is an opt-in Compose profile whose configuration
// files ship with the project, and Prometheus scrapes the server wherever the
// development mode runs it.
func TestObservabilityProfile(t *testing.T) {
	installer := support.BuildInstaller(t)
	for mode, target := range map[string]string{"local": "host.docker.internal:8000", "docker": "app:8000"} {
		t.Run(mode, func(t *testing.T) {
			dir := filepath.Join(t.TempDir(), "shop")
			if out, err := exec.Command(installer, dir, "--yes", "--no-install", "--no-git", "--dev-env", mode).CombinedOutput(); err != nil {
				t.Fatalf("create: %v\n%s", err, out)
			}
			var compose struct {
				Services map[string]struct {
					Profiles []string
					Volumes  []string
				}
			}
			if err := yaml.Unmarshal([]byte(projectFile(t, dir, "compose.yaml")), &compose); err != nil {
				t.Fatal(err)
			}
			for _, name := range []string{"otel-collector", "jaeger", "prometheus", "grafana"} {
				service, ok := compose.Services[name]
				if !ok || !slices.Equal(service.Profiles, []string{"observability"}) {
					t.Errorf("service %s = %+v, want it in the observability profile only", name, service)
				}
				for _, volume := range service.Volumes {
					source, _, _ := strings.Cut(volume, ":")
					if _, err := os.Stat(filepath.Join(dir, source)); err != nil {
						t.Errorf("%s mounts missing %s: %v", name, source, err)
					}
				}
			}
			for _, name := range []string{"postgres", "redis", "mailpit"} {
				if profiles := compose.Services[name].Profiles; len(profiles) != 0 {
					t.Errorf("default service %s has profiles %v", name, profiles)
				}
			}
			if scrape := projectFile(t, dir, "deploy/observability/prometheus.yml"); !strings.Contains(scrape, `"`+target+`"`) {
				t.Errorf("prometheus.yml does not scrape %s:\n%s", target, scrape)
			}
			if !strings.Contains(projectFile(t, dir, ".env"), "METRICS_ENABLED=true") {
				t.Error("development .env does not enable metrics for the profile")
			}
			if !strings.Contains(projectFile(t, dir, "README.md"), "make observability") {
				t.Error("README does not explain the observability profile")
			}
		})
	}
}
