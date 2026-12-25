package installer_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/yhagus/kratos-craft/tests/support"
)

// Without network access or any program on PATH, the preview lists exactly the
// files a run writes, and two runs write the same files apart from secrets.
func TestOfflineGenerationPlan(t *testing.T) {
	installer := support.BuildInstaller(t)
	for name, choices := range map[string][]string{
		"API only":                 {"--type", "api"},
		"Fullstack":                {"--type", "fullstack"},
		"Project Guide":            {"--guide", "claude-code"},
		"every optional selection": {"--type", "fullstack", "--unit-tests", "--guide", "claude-code"},
	} {
		t.Run(name, func(t *testing.T) { checkOfflinePlan(t, installer, choices) })
	}
}

func checkOfflinePlan(t *testing.T, installer string, choices []string) {
	root := t.TempDir()
	target := filepath.Join(root, "store")
	run := func(dir string, args ...string) string {
		t.Helper()
		cmd := exec.Command(installer, slices.Concat([]string{dir, "--module", "example.org/store/v2"}, choices, args)...)
		cmd.Env = append(os.Environ(), "PATH=", "GOPROXY=off")
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("%v: %s", err, out)
		}
		return string(out)
	}
	defaults := run(target, "--dry-run")
	preview := run(target, "--dry-run", "--no-install", "--no-git")
	for _, action := range []string{"go mod download", "git init"} {
		if !strings.Contains(defaults, action) || strings.Contains(preview, action) {
			t.Errorf("incorrect actions for %s: %s / %s", action, defaults, preview)
		}
	}
	if entries, err := os.ReadDir(root); err != nil || len(entries) != 0 {
		t.Fatalf("dry run changed directory: %v %v", entries, err)
	}
	render := func(dir string) map[string]string {
		run(dir, "--yes", "--no-install", "--no-git")
		return snapshot(t, dir)
	}
	files := render(target)
	planned := map[string]bool{}
	for line := range strings.SplitSeq(preview, "\n") {
		if name, ok := strings.CutPrefix(line, "  file "); ok {
			planned[name] = true
		}
	}
	for name := range files {
		if !planned[name] {
			t.Errorf("missing %q in %s", name, preview)
		}
		delete(planned, name)
	}
	if len(planned) > 0 {
		t.Errorf("unpublished files: %v", planned)
	}
	second := render(filepath.Join(t.TempDir(), "store"))
	delete(files, ".env")
	delete(second, ".env")
	if !reflect.DeepEqual(files, second) {
		t.Error("non-secret files vary across identical selections")
	}
}

// A dry run neither prints a credential nor runs Go, which would download.
// The same installer run for real does both, so the checks can detect either.
func TestDryRunRevealsNothing(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the stand-in go command is a shell script")
	}
	installer := support.BuildInstaller(t)
	bin := t.TempDir()
	calls := filepath.Join(bin, "calls")
	script := "#!/bin/sh\necho \"go $*\" >>'" + calls + "'\n"
	if err := os.WriteFile(filepath.Join(bin, "go"), []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	run := func(dir, mode string) string {
		t.Helper()
		cmd := exec.Command(installer, dir, mode, "--force", "--no-git")
		cmd.Env = append(os.Environ(), "PATH="+bin)
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("%s: %v %s", mode, err, out)
		}
		return string(out)
	}
	// Generated credentials are 64 hexadecimal digits.
	credential := regexp.MustCompile(`[0-9a-fA-F]{32,}`)

	existing := existingProject(t, ".env", "notes")
	for _, dir := range []string{existing, filepath.Join(t.TempDir(), "shop")} {
		out := run(dir, "--dry-run")
		if credential.MatchString(out) || strings.Contains(out, "keep .env") {
			t.Errorf("dry run printed a secret: %s", out)
		}
		if ran, err := os.ReadFile(calls); !os.IsNotExist(err) {
			t.Fatalf("dry run ran %q (%v)", ran, err)
		}
	}
	if entries, err := os.ReadDir(existing); err != nil || len(entries) != 2 {
		t.Errorf("dry run changed the directory: %v %v", entries, err)
	}

	created := filepath.Join(t.TempDir(), "shop")
	run(created, "--yes")
	if ran, err := os.ReadFile(calls); err != nil || string(ran) != "go mod download\n" {
		t.Errorf("stand-in go recorded %q (%v)", ran, err)
	}
	if !credential.MatchString(projectFile(t, created, ".env")) {
		t.Error("the credential pattern misses generated credentials")
	}
}

// Build the real installer against a small alternate embedded layer set.
func fixtureInstaller(t *testing.T, extra map[string]string) string {
	t.Helper()
	root := t.TempDir()
	for _, tree := range []string{"cmd", "internal"} {
		if err := os.CopyFS(filepath.Join(root, tree), os.DirFS(filepath.Join("../..", tree))); err != nil {
			t.Fatal(err)
		}
	}
	for _, file := range []string{"go.mod", "go.sum"} {
		data, err := os.ReadFile(filepath.Join("../..", file))
		if err != nil {
			t.Fatal(err)
		}
		if err = os.WriteFile(filepath.Join(root, file), data, 0600); err != nil {
			t.Fatal(err)
		}
	}
	embed, err := os.ReadFile("../../templates/embed.go")
	if err != nil {
		t.Fatal(err)
	}
	extra["embed.go"] = string(embed)
	extra["_base/LICENSE"] = "fixture"
	extra["_base/go.mod.tmpl"] = "module example.com/starter\n\ngo 1.26.1\n"
	for name, body := range extra {
		dest := filepath.Join(root, "templates", name)
		if err := os.MkdirAll(filepath.Dir(dest), 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(dest, []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
	}
	exe := filepath.Join(root, "installer.exe")
	build := exec.Command("go", "build", "-o", exe, "./cmd/kratos-craft")
	build.Dir = root
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("fixture installer: %v %s", err, out)
	}
	return exe
}

func TestConflictingLayerDestinations(t *testing.T) {
	installer := fixtureInstaller(t, map[string]string{"_transport/both/LICENSE": "replacement"})
	target := filepath.Join(t.TempDir(), "app")
	out, err := exec.Command(installer, target, "--yes", "--no-install", "--no-git").CombinedOutput()
	if err == nil || !strings.Contains(string(out), "LICENSE") {
		t.Fatalf("expected ownership error: %v %s", err, out)
	}
	if _, err := os.Stat(target); !os.IsNotExist(err) {
		t.Fatalf("project published: %v", err)
	}
}

func TestSelectedLayersComposeOneProject(t *testing.T) {
	installer := fixtureInstaller(t, map[string]string{
		"_base/manifest.yaml":        "environment: {PORT: '8080'}\nsections: {start: Run}\ntargets: {run: go run ./cmd/server}\nservices: {mail: {image: mailpit}}",
		"_db/postgres/manifest.yaml": "environment: {DB: postgres}\nsections: {db: Migrate}\ntargets: {db: ./migrate}\nservices: {db: {image: postgres}}\nrequire: {example.org/driver: v1.0.1}",
		"_db/mysql/manifest.yaml":    "environment: {DB: mysql}",
		"_base/.env.example.tmpl":    "{{range $k,$v:=.Environment}}{{$k}}={{$v}}\n{{end}}",
		"_base/Makefile.tmpl":        "{{range $k,$v:=.Targets}}{{$k}}:\n\t{{$v}}\n{{end}}",
		"_base/compose.yaml.tmpl":    "services:\n{{range $k,$v:=.Services}}  {{$k}}:\n    image: {{$v.image}}\n{{end}}",
		"_base/README.md.tmpl":       "# {{.Name}}\n{{range .Sections}}{{.}}\n{{end}}",
	})
	target := filepath.Join(t.TempDir(), "store")
	if out, err := exec.Command(installer, target, "--yes", "--no-install", "--no-git").CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	for name, want := range map[string]string{
		".env.example": "DB=postgres\nPORT=8080\n", "README.md": "# store\nMigrate\nRun\n",
		"Makefile":     "db:\n\t./migrate\nrun:\n\tgo run ./cmd/server\n",
		"compose.yaml": "services:\n  db:\n    image: postgres\n  mail:\n    image: mailpit\n",
		"go.mod":       "example.org/driver v1.0.1",
	} {
		data, err := os.ReadFile(filepath.Join(target, name))
		if err != nil || !strings.Contains(string(data), want) {
			t.Errorf("%s: %v, expected %q in %s", name, err, want, data)
		}
	}
}

func TestRelocatedGoPackages(t *testing.T) {
	installer := fixtureInstaller(t, map[string]string{
		"_layout/layer/manifest.yaml":  "relocate:\n  internal/biz: {dir: internal/user, package: user}",
		"_base/internal/biz/domain.go": "package biz\nconst Marker = \"example.com/starter/internal/biz\"",
		"_base/main.go": `package main
 import "example.com/starter/internal/biz"
 func main(){println(biz.Marker)}`,
	})
	target := filepath.Join(t.TempDir(), "store")
	if out, err := exec.Command(installer, target, "--yes", "--no-install", "--no-git").CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	data, err := os.ReadFile(filepath.Join(target, "internal/user/domain.go"))
	if err != nil || !strings.HasPrefix(string(data), "package user\n") {
		t.Fatalf("relocated domain: %v %s", err, data)
	}
	cmd := exec.Command("go", "run", ".")
	cmd.Dir = target
	if out, err := cmd.CombinedOutput(); err != nil || strings.TrimSpace(string(out)) != "example.com/starter/internal/biz" {
		t.Fatalf("relocated program: %v %s", err, out)
	}
}

// A layout rule can split one package by file name: each part becomes its
// own package, references across parts are qualified and imported, and
// importers of the original package import every part they use.
func TestSplitGoPackages(t *testing.T) {
	installer := fixtureInstaller(t, map[string]string{
		"_layout/layer/manifest.yaml": `relocate:
  internal/biz:
    dir: internal/shared
    split:
      - {files: [user.go, user_*.go], dir: internal/user, rename: {UserRepo: Repository}}`,
		"_base/internal/biz/kind.go": "package biz\n\ntype Kind string\n\nconst Admin Kind = \"admin\"\n",
		"_base/internal/biz/user.go": `package biz

// UserRepo names users, as biz.Kind labels them.
type UserRepo interface{ Name() string }

var labels = map[Kind]string{Admin: "user:"}

func Describe(r UserRepo) string { return labels[Admin] + r.Name() }
`,
		"_base/main.go": `package main

import "example.com/starter/internal/biz"

type admin struct{}

func (admin) Name() string { return string(biz.Admin) }

func main() {
	var r biz.UserRepo = admin{}
	println(biz.Describe(r))
}
`,
	})
	target := filepath.Join(t.TempDir(), "store")
	if out, err := exec.Command(installer, target, "--yes", "--no-install", "--no-git").CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	for name, wants := range map[string][]string{
		"internal/shared/kind.go": {"package shared\n"},
		"internal/user/user.go": {
			"package user\n", `"store/internal/shared"`, "type Repository interface",
			"// Repository names users, as shared.Kind labels them.", "map[shared.Kind]string{shared.Admin:",
		},
		"main.go": {`"store/internal/shared"`, `"store/internal/user"`, "user.Repository", "shared.Admin"},
	} {
		data, err := os.ReadFile(filepath.Join(target, name))
		if err != nil {
			t.Errorf("%s: %v", name, err)
			continue
		}
		for _, want := range wants {
			if !strings.Contains(string(data), want) {
				t.Errorf("%s lacks %q:\n%s", name, want, data)
			}
		}
	}
	cmd := exec.Command("go", "run", ".")
	cmd.Dir = target
	if out, err := cmd.CombinedOutput(); err != nil || strings.TrimSpace(string(out)) != "user:admin" {
		t.Fatalf("split program: %v %s", err, out)
	}
}
