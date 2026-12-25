package installer_test

import (
	"encoding/hex"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"testing"

	"github.com/yhagus/kratos-craft/tests/support"
)

func projectFile(t *testing.T, dir, name string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(dir, name))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// commandsIn returns a function that runs a command in the project in dir,
// with env added to the environment, and returns its output. It ends the test
// unless the command succeeds or fails as wantSuccess says.
func commandsIn(t *testing.T, dir string, env ...string) func(wantSuccess bool, name string, args ...string) string {
	return func(wantSuccess bool, name string, args ...string) string {
		t.Helper()
		cmd := exec.Command(name, args...)
		cmd.Dir, cmd.Env = dir, append(os.Environ(), env...)
		out, err := cmd.CombinedOutput()
		if (err == nil) != wantSuccess {
			t.Fatalf("%s %v: %v %s", name, args, err, out)
		}
		return string(out)
	}
}

// credentials returns the settings of a .env file that must be secret and
// unique to one installation.
func credentials(t *testing.T, env string) map[string]string {
	t.Helper()
	secrets := map[string]string{}
	for line := range strings.SplitSeq(env, "\n") {
		name, value, _ := strings.Cut(line, "=")
		switch name {
		case "JWT_SECRET", "OUTBOX_ENCRYPTION_KEY", "DB_PASSWORD", "SEED_ADMIN_PASSWORD":
			if raw, err := hex.DecodeString(value); err != nil || len(raw) != 32 {
				t.Fatalf("expected a 256-bit credential for %s", name)
			}
			secrets[name] = value
		}
	}
	if len(secrets) != 4 {
		t.Fatalf("found %d credentials, want 4", len(secrets))
	}
	return secrets
}

func TestLocalCredentials(t *testing.T) {
	installer := support.BuildInstaller(t)
	seen := map[string]bool{}
	for range 2 {
		dir := filepath.Join(t.TempDir(), "shop")
		out, err := exec.Command(installer, dir, "--yes", "--no-install", "--no-git", "--no-csrf").CombinedOutput()
		if err != nil {
			t.Fatal(err)
		}
		local := projectFile(t, dir, ".env")
		example := projectFile(t, dir, ".env.example")
		if runtime.GOOS != "windows" {
			info, err := os.Stat(filepath.Join(dir, ".env"))
			if err != nil || info.Mode().Perm() != 0600 {
				t.Fatal("local credentials must be private")
			}
		}
		values := map[string]string{}
		for line := range strings.SplitSeq(local, "\n") {
			key, value, _ := strings.Cut(line, "=")
			values[key] = value
		}
		if values["CSRF_ENABLED"] != "false" || values["EMAIL_VERIFICATION_ENABLED"] != "true" || values["SEED_ADMIN_EMAIL"] != "admin@example.test" {
			t.Error("missing selected defaults")
		}
		for _, key := range []string{"JWT_SECRET", "OUTBOX_ENCRYPTION_KEY", "DB_PASSWORD", "SEED_ADMIN_PASSWORD"} {
			value := values[key]
			raw, err := hex.DecodeString(value)
			if err != nil || len(raw) != 32 || seen[value] {
				t.Fatalf("expected an independent 256-bit credential for %s", key)
			}
			seen[value] = true
			if strings.Contains(string(out)+example, value) || !strings.Contains(example, key+"=replace-") {
				t.Errorf("unsafe output or example for %s", key)
			}
		}
	}
}

func TestGitSetup(t *testing.T) {
	installer := support.BuildInstaller(t)
	dir := filepath.Join(t.TempDir(), "shop")
	if out, err := exec.Command(installer, dir, "--yes", "--no-install").CombinedOutput(); err != nil {
		t.Fatalf("%v %s", err, out)
	}
	if _, err := os.Stat(filepath.Join(dir, ".git", "HEAD")); err != nil {
		t.Fatal(err)
	}
	ignored, err := exec.Command("git", "-C", dir, "check-ignore", ".env", ".env.test", ".env.example").Output()
	if err != nil || string(ignored) != ".env\n.env.test\n" {
		t.Fatalf("wrong ignored files %q %v", ignored, err)
	}
	nested := filepath.Join(dir, "nested")
	if out, err := exec.Command(installer, nested, "--yes", "--no-install").CombinedOutput(); err != nil {
		t.Fatalf("%v %s", err, out)
	}
	if _, err := os.Stat(filepath.Join(nested, ".git")); !os.IsNotExist(err) {
		t.Error("initialized nested repository")
	}
}

func TestDownloadRecovery(t *testing.T) {
	installer := support.BuildInstaller(t)
	dir := filepath.Join(t.TempDir(), "shop")
	cmd := exec.Command(installer, dir, "--yes")
	cmd.Env = append(os.Environ(), "GOPROXY=off", "GOMODCACHE="+t.TempDir())
	out, err := cmd.CombinedOutput()
	if err == nil || !strings.Contains(string(out), "go mod download") || !strings.Contains(string(out), dir) {
		t.Fatalf("expected retry guidance in project directory: %v %s", err, out)
	}
	for _, name := range []string{"go.mod", "go.sum", "cmd/server/main.go", ".env", ".git/HEAD"} {
		if len(projectFile(t, dir, name)) == 0 {
			t.Fatalf("empty %s", name)
		}
	}
	if testing.Short() {
		return
	}
	retry := exec.Command("go", "mod", "download")
	retry.Dir = dir
	if err := retry.Run(); err != nil {
		t.Fatal(err)
	}
}

// Every setting the generated configuration reads is documented in the
// README and, apart from the mode, which only the process environment sets,
// in .env.example.
func TestConfigurationDocumented(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "shop")
	if out, err := exec.Command(support.BuildInstaller(t), dir, "--yes", "--no-install", "--no-git").CombinedOutput(); err != nil {
		t.Fatalf("%v %s", err, out)
	}
	sources, err := filepath.Glob(filepath.Join(dir, "internal", "conf", "*.go"))
	if err != nil {
		t.Fatal(err)
	}
	key := regexp.MustCompile(`"([A-Z][A-Z0-9]*(?:_[A-Z0-9]+)+)"`)
	keys := map[string]bool{}
	for _, source := range sources {
		if strings.HasSuffix(source, ".pb.go") {
			continue
		}
		for _, match := range key.FindAllStringSubmatch(projectFile(t, dir, filepath.Join("internal", "conf", filepath.Base(source))), -1) {
			keys[match[1]] = true
		}
	}
	if len(keys) < 40 {
		t.Fatalf("found only %d settings in internal/conf: %v", len(keys), keys)
	}
	readme, example := projectFile(t, dir, "README.md"), projectFile(t, dir, ".env.example")
	for name := range keys {
		if !strings.Contains(readme, "`"+name+"`") {
			t.Errorf("README.md does not document %s", name)
		}
		if name != "APP_ENV" && !regexp.MustCompile(`(?m)^(# )?`+name+`=`).MatchString(example) {
			t.Errorf(".env.example does not list %s", name)
		}
	}

}
