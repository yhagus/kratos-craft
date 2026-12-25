package installer_test

import (
	"encoding/json"
	"io/fs"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/yhagus/kratos-craft/templates"
	"github.com/yhagus/kratos-craft/tests/support"
)

// webSource is the web package as this repository keeps it.
const webSource = "../../templates/_type/fullstack/web"

// create runs the installer unattended, without dependencies or Git, and
// returns its output.
func create(t *testing.T, installer, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command(installer, append([]string{dir, "--yes", "--no-install", "--no-git"}, args...)...)
	cmd.Env = append(os.Environ(), "PATH=", "GOPROXY=off")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("create %v: %v %s", args, err, out)
	}
	return string(out)
}

// Fullstack adds the maintained web package unchanged in every layout, even
// without installing dependencies, and its dependencies are pinned.
func TestFullstackWebPackage(t *testing.T) {
	installer := support.BuildInstaller(t)
	want := snapshot(t, webSource)
	for _, layout := range []string{"layer", "feature"} {
		dir := filepath.Join(t.TempDir(), "shop")
		out := create(t, installer, dir, "--type", "fullstack", "--layout", layout, "--module", "example.org/team/shop")
		got := snapshot(t, filepath.Join(dir, "web"))
		for name := range want {
			if got[name] != want[name] {
				t.Errorf("%s layout: web/%s differs from the maintained package", layout, name)
			}
		}
		for name := range got {
			if _, ok := want[name]; !ok {
				t.Errorf("%s layout: unexpected web/%s", layout, name)
			}
		}
		for _, step := range []string{"web/", "pnpm install --frozen-lockfile", "pnpm dev", "web/README.md"} {
			if !strings.Contains(out, step) {
				t.Errorf("next steps lack %q: %s", step, out)
			}
		}

		var manifest struct {
			Dependencies, DevDependencies, Engines map[string]string
			PackageManager                         string
		}
		if err := json.Unmarshal([]byte(got["package.json"]), &manifest); err != nil {
			t.Fatal(err)
		}
		exact := regexp.MustCompile(`^\d+\.\d+\.\d+$`)
		for _, group := range []map[string]string{manifest.Dependencies, manifest.DevDependencies, manifest.Engines} {
			if len(group) == 0 {
				t.Error("web/package.json lacks dependencies or required tools")
			}
			for name, version := range group {
				if !exact.MatchString(version) {
					t.Errorf("web/package.json does not pin %s: %q", name, version)
				}
			}
		}
		if node := strings.TrimSpace(got[".nvmrc"]); node != manifest.Engines["node"] {
			t.Errorf(".nvmrc selects Node.js %q, package.json requires %q", node, manifest.Engines["node"])
		}
		if manifest.PackageManager != "pnpm@"+manifest.Engines["pnpm"] {
			t.Errorf("package.json selects %q and requires pnpm %q", manifest.PackageManager, manifest.Engines["pnpm"])
		}
		if !strings.Contains(got["pnpm-lock.yaml"], "lockfileVersion:") {
			t.Error("web/pnpm-lock.yaml is not a lockfile")
		}
	}
}

// Working in the web package leaves installed dependencies, build output and
// local settings beside its sources. Embedded, they would reach every project.
func TestEmbeddedFilesAreSources(t *testing.T) {
	generated := []string{"node_modules", ".pnpm-store", ".nuxt", ".output", ".data", "dist", ".env"}
	files := 0
	err := fs.WalkDir(templates.Files, ".", func(name string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		files++
		if slices.Contains(generated, path.Base(name)) {
			t.Errorf("templates/%s is embedded in the installer: remove it", name)
			if entry.IsDir() {
				return fs.SkipDir
			}
		}
		return nil
	})
	if err != nil || files < 100 {
		t.Fatalf("walked %d embedded files: %v", files, err)
	}
}
