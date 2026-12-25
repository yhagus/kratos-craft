package installer_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/yhagus/kratos-craft/tests/support"
)

func TestUnattendedDefaults(t *testing.T) {
	installer := support.BuildInstaller(t)
	target := filepath.Join(t.TempDir(), "billing")
	cmd := exec.Command(installer, target, "--no-install", "--no-git")
	if out, err := cmd.CombinedOutput(); err == nil || !strings.Contains(string(out), "--yes") {
		t.Fatalf("expected unattended instructions: %v %s", err, out)
	}
	if _, err := os.Stat(target); !os.IsNotExist(err) {
		t.Fatalf("target created: %v", err)
	}
	cmd = exec.Command(installer, target, "--yes", "--no-install", "--no-git")
	cmd.Env = append(os.Environ(), "PATH=", "GOPROXY=off")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("defaults: %v %s", err, out)
	}
	for _, expected := range []string{"billing", "type=api", "both", "postgres", "gorm", "standard", "layer", "local", "github", "guide=none", "unit tests=false", "email verification=true", "csrf=true", "install=false", "git=false"} {
		if !strings.Contains(string(out), expected) {
			t.Errorf("missing %q in %s", expected, out)
		}
	}
	if _, err := os.Stat(filepath.Join(target, ".git")); !os.IsNotExist(err) {
		t.Fatalf("unexpected Git setup: %v", err)
	}
}

func TestPresetWithOverrides(t *testing.T) {
	installer := support.BuildInstaller(t)
	dir := t.TempDir()
	preset := filepath.Join(dir, "team.yaml")
	if err := os.WriteFile(preset, []byte(`module: example.org/preset
type: fullstack
transport: both
db: mysql
orm: gorm
pattern: cqrs
layout: layer
dev-env: local
ci: github
no-install: true
no-git: true
no-csrf: true
no-email-verification: true
unit-tests: true
guide: claude-code
`), 0600); err != nil {
		t.Fatal(err)
	}
	for _, override := range []bool{false, true} {
		target := filepath.Join(t.TempDir(), "app")
		args := []string{target, "--yes", "--config", preset, "--db", "postgres"}
		module := "example.org/preset"
		csrf, units, projectType, guide := "csrf=false", "unit tests=true", "type=fullstack", "guide=claude-code"
		if override {
			args = append(args, "--module", "example.org/override", "--no-csrf=false", "--unit-tests=false", "--type", "api", "--guide", "none")
			module = "example.org/override"
			csrf, units, projectType, guide = "csrf=true", "unit tests=false", "type=api", "guide=none"
		}
		cmd := exec.Command(installer, args...)
		cmd.Env = append(os.Environ(), "PATH=")
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("preset: %v %s", err, out)
		}
		data, err := os.ReadFile(filepath.Join(target, "go.mod"))
		if err != nil || !strings.HasPrefix(string(data), "module "+module+"\n") {
			t.Fatalf("module: %v %s", err, data)
		}
		for _, expected := range []string{"db=postgres", "pattern=cqrs", "email verification=false", csrf, units, projectType, guide, "install=false", "git=false"} {
			if !strings.Contains(string(out), expected) {
				t.Errorf("missing %q in %s", expected, out)
			}
		}
	}
}

func TestDatabaseSelectsDefaultAccessOption(t *testing.T) {
	installer := support.BuildInstaller(t)
	for db, orm := range map[string]string{"postgres": "gorm", "mysql": "gorm", "mongodb": "mongo-driver"} {
		out, err := exec.Command(installer, filepath.Join(t.TempDir(), "app"), "--dry-run", "--db", db).CombinedOutput()
		if err != nil || !strings.Contains(string(out), "db="+db+" orm="+orm+" ") {
			t.Errorf("--db %s: want %s, got %v %s", db, orm, err, out)
		}
	}
}

func TestRejectInvalidPresets(t *testing.T) {
	installer := support.BuildInstaller(t)
	for _, body := range []string{"password: sensitive", "force: true", "yes: true", "db: postgres\ndb: postgres", "no-git: 'false'", "unit-tests: 'true'", "unit-tests: maybe", "type: web", "type: true", "guide: cursor", "guide: true", "module: null", "db: [postgres]", "db: postgres\n---\npassword: sensitive", "db: sqlite"} {
		dir := t.TempDir()
		preset := filepath.Join(dir, "preset.yaml")
		if err := os.WriteFile(preset, []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
		target := filepath.Join(dir, "app")
		out, err := exec.Command(installer, target, "--yes", "--config", preset, "--no-install", "--no-git").CombinedOutput()
		if err == nil || strings.Contains(string(out), "sensitive") {
			t.Errorf("preset %q: %v %s", body, err, out)
		}
		if _, err := os.Stat(target); !os.IsNotExist(err) {
			t.Errorf("target created for %q", body)
		}
	}
}

func TestStandaloneControls(t *testing.T) {
	installer := support.BuildInstaller(t)
	for option, wants := range map[string][]string{"--help": {"--force", "--unit-tests", "--type", "fullstack", "--guide", "claude-code"}, "--version": {"kratos-craft version"}} {
		out, err := exec.Command(installer, option, "--config", "missing.yaml").CombinedOutput()
		if err != nil {
			t.Errorf("%s: %v %s", option, err, out)
		}
		for _, want := range wants {
			if !strings.Contains(string(out), want) {
				t.Errorf("%s lacks %q: %s", option, want, out)
			}
		}
	}
	target := filepath.Join(t.TempDir(), "app")
	out, err := exec.Command(installer, target, "--dry-run", "--force", "--no-install", "--no-git").CombinedOutput()
	if err != nil || !strings.Contains(string(out), "go.mod") {
		t.Errorf("dry run: %v %s", err, out)
	}
	if _, err := os.Stat(target); !os.IsNotExist(err) {
		t.Fatalf("target created: %v", err)
	}
}
