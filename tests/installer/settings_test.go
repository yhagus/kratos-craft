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
	for _, expected := range []string{"billing", "both", "postgres", "gorm", "standard", "layer", "local", "github", "email verification=true", "csrf=true", "install=false", "git=false"} {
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
`), 0600); err != nil {
		t.Fatal(err)
	}
	for _, override := range []bool{false, true} {
		target := filepath.Join(t.TempDir(), "app")
		args := []string{target, "--yes", "--config", preset, "--db", "postgres"}
		module := "example.org/preset"
		csrf := "csrf=false"
		if override {
			args = append(args, "--module", "example.org/override", "--no-csrf=false")
			module = "example.org/override"
			csrf = "csrf=true"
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
		for _, expected := range []string{"db=postgres", "pattern=cqrs", "email verification=false", csrf, "install=false", "git=false"} {
			if !strings.Contains(string(out), expected) {
				t.Errorf("missing %q in %s", expected, out)
			}
		}
	}
}

func TestRejectUnsupportedAnswers(t *testing.T) {
	installer := support.BuildInstaller(t)
	for _, args := range [][]string{{"--module="}, {"--transport", "grpc"}, {"--db", "mongodb", "--orm", "sqlc"}, {"--db", "mongodb", "--orm", "gorm"}, {"--orm", "ent"}, {"--pattern", "ddd"}, {"--layout", "domain"}, {"--dev-env", "podman"}, {"--ci", "jenkins"}} {
		target := filepath.Join(t.TempDir(), "app")
		cmd := exec.Command(installer, append([]string{target, "--yes", "--no-install", "--no-git"}, args...)...)
		if out, err := cmd.CombinedOutput(); err == nil {
			t.Errorf("accepted %v: %s", args, out)
		}
		if _, err := os.Stat(target); !os.IsNotExist(err) {
			t.Errorf("target created for %v", args)
		}
	}
}

func TestRejectInvalidPresets(t *testing.T) {
	installer := support.BuildInstaller(t)
	for _, body := range []string{"password: sensitive", "force: true", "yes: true", "db: postgres\ndb: postgres", "no-git: 'false'", "module: null", "db: [postgres]", "db: postgres\n---\npassword: sensitive", "db: sqlite"} {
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
	for option, want := range map[string]string{"--help": "--force", "--version": "kratos-craft version"} {
		out, err := exec.Command(installer, option, "--config", "missing.yaml").CombinedOutput()
		if err != nil || !strings.Contains(string(out), want) {
			t.Errorf("%s: %v %s", option, err, out)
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
