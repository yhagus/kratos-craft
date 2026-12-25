package installer_test

import (
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/yhagus/kratos-craft/tests/support"
)

func existingProject(t *testing.T, names ...string) string {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "shop")
	for _, name := range names {
		path := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte("keep "+name), 0600); err != nil {
			t.Fatal(err)
		}
	}
	t.Cleanup(func() {
		entries, err := os.ReadDir(filepath.Dir(dir))
		if err != nil || len(entries) != 1 || entries[0].Name() != "shop" {
			t.Errorf("unexpected siblings %v %v", entries, err)
		}
		for _, name := range names {
			body, err := os.ReadFile(filepath.Join(dir, name))
			if err != nil || string(body) != "keep "+name {
				t.Errorf("lost %s: %v %s", name, err, body)
			}
		}
	})
	return dir
}

// committedProject is an existingProject whose files are in Git history.
func committedProject(t *testing.T, names ...string) string {
	t.Helper()
	dir := existingProject(t, names...)
	for _, args := range [][]string{{"init"}, {"add", "--all"}, {"-c", "user.name=dev", "-c", "user.email=dev@example.test", "commit", "-m", "start"}} {
		if out, err := exec.Command("git", append([]string{"-C", dir}, args...)...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v %s", args, err, out)
		}
	}
	return dir
}

// snapshot reads every file below dir, keyed by its slash-separated path.
func snapshot(t *testing.T, dir string) map[string]string {
	t.Helper()
	files := map[string]string{}
	root := os.DirFS(dir)
	err := fs.WalkDir(root, ".", func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		data, err := fs.ReadFile(root, path)
		files[path] = string(data)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return files
}

func TestForceCurrentDirectory(t *testing.T) {
	installer := support.BuildInstaller(t)
	dir := existingProject(t, ".git/HEAD", ".env", ".env.local", "notes")
	cmd := exec.Command(installer, "--yes", "--no-install", "--no-git")
	cmd.Dir = dir
	if out, err := cmd.CombinedOutput(); err == nil || !strings.Contains(string(out), "--force") {
		t.Fatalf("expected --force guidance: %v %s", err, out)
	}
	cmd = exec.Command(installer, ".", "--yes", "--no-install", "--no-git", "--force")
	cmd.Dir = dir
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("merge: %v %s", err, out)
	}
	if _, err := os.Stat(filepath.Join(dir, "go.mod")); err != nil {
		t.Fatal(err)
	}
}

func TestForcePreflight(t *testing.T) {
	installer := support.BuildInstaller(t)
	for _, kind := range []string{"collision", "linked directory", "linked file", "linked target"} {
		t.Run(kind, func(t *testing.T) {
			dir := existingProject(t, "notes")
			path := filepath.Join(dir, "go.mod")
			outside := t.TempDir()
			switch kind {
			case "collision":
				if err := os.WriteFile(path, []byte("original"), 0600); err != nil {
					t.Fatal(err)
				}
			default:
				switch kind {
				case "linked directory":
					path = filepath.Join(dir, "internal")
				case "linked target":
					path = filepath.Join(outside, "target")
					outside, dir = dir, path
				}
				if err := os.Symlink(outside, path); err != nil {
					t.Skip(err)
				}
			}
			cmd := exec.Command(installer, dir, "--yes", "--no-install", "--no-git", "--force")
			if out, err := cmd.CombinedOutput(); err == nil || !strings.Contains(string(out), filepath.Base(path)) {
				t.Fatalf("expected refusal naming %s: %v %s", path, err, out)
			}
			for _, location := range []string{dir, outside} {
				if entries, err := os.ReadDir(location); err != nil || len(entries) > 2 {
					t.Fatalf("unexpected files: %v %v", entries, err)
				}
			}
			if kind == "collision" {
				if body, err := os.ReadFile(path); err != nil || string(body) != "original" {
					t.Fatalf("changed original: %s %v", body, err)
				}
			}
		})
	}
}

func TestRejectInvalidStagedProject(t *testing.T) {
	installer := fixtureInstaller(t, map[string]string{"_base/main.go": "package main\nfunc main(){}", "_base/conflict.go": "package other\n"})
	parent := t.TempDir()
	out, err := exec.Command(installer, filepath.Join(parent, "shop"), "--yes", "--no-install", "--no-git").CombinedOutput()
	if err == nil || !strings.Contains(string(out), "package") {
		t.Errorf("expected package error: %v %s", err, out)
	}
	if entries, err := os.ReadDir(parent); err != nil || len(entries) > 0 {
		t.Fatalf("published or left staged files: %v %v", entries, err)
	}
}
