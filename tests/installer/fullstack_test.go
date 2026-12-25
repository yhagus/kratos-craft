package installer_test

import (
	"encoding/json"
	"io/fs"
	"maps"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"runtime"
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
		for _, step := range []string{"cd web", "pnpm install --frozen-lockfile", "make dev", "make dev-api", "make dev-web"} {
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

// webMention matches the web tooling, paths and commands of a Fullstack project.
var webMention = regexp.MustCompile(`(?i)\b(node\.js|setup-node|node_modules|npm|pnpm|npx|nuxt|vue|vite|tailwind|oxlint|oxfmt|playwright|package\.json|fullstack)\b|\bcd web\b|-web\b|(^|[^\w./-])(\./)?web(/|\b[^\w -])`)

// API only names no web tool, path, command or job in any file, whatever the
// development mode and pipeline, nor in what the installer prints.
func TestAPIOnlyHasNoWeb(t *testing.T) {
	for _, mention := range []string{"cd web", "make dev-web", "path: web/dist", "- pnpm check", `exclude_dir = ["web"]`, "ignore ./web\n"} {
		if !webMention.MatchString(mention) {
			t.Fatalf("the pattern misses %q", mention)
		}
	}
	installer := support.BuildInstaller(t)
	for _, tc := range []struct{ name, devEnv, ci string }{
		{"default", "local", "github"}, {"docker", "docker", "gitlab"}, {"no pipeline", "local", "none"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := filepath.Join(t.TempDir(), "shop")
			files := map[string]string{"installer output": create(t, installer, dir, "--dev-env", tc.devEnv, "--ci", tc.ci)}
			for name, body := range snapshot(t, dir) {
				files[name] = body
				if strings.HasPrefix(name, "web/") {
					t.Errorf("unexpected %s", name)
				}
			}
			for name, body := range files {
				for line := range strings.SplitSeq(body, "\n") {
					// The shared test checker skips installed dependencies.
					if name == "scripts/check-tests.go" && strings.Contains(line, `name == "node_modules"`) {
						continue
					}
					if webMention.MatchString(line) {
						t.Errorf("%s mentions the web application: %s", name, line)
					}
				}
			}
		})
	}
}

// Both project types ship the same backend, so the same HTTP contract, for
// each backend combo. The replacements are every intended difference outside
// web/: they keep the backend's tools out of it, regenerate and check its API
// types with the script Fullstack adds, and document it.
func TestProjectTypesShareTheBackend(t *testing.T) {
	// An edit without API only text adds to the end of the file.
	type edit struct{ api, fullstack string }
	intended := map[string][]edit{
		"go.mod": {{"", "\nignore ./web\n"}},
		"Makefile": {
			{"-o -path ./tmp \\)", "-o -path ./tmp -o -path ./web \\)"},
			{"\n\n# The pipeline runs check", "\n\t@sh scripts/web-types.sh generate\n\n# The pipeline runs check"},
		},
		".github/workflows/ci.yml": {{"      - run: make check\n", `      # The types in web/ are checked with the Node.js and pnpm versions it pins.
      - uses: actions/setup-node@v6
        with:
          node-version-file: web/.nvmrc
      - run: npm install --global "pnpm@$(node -p 'require("./web/package.json").engines.pnpm')"
      - run: pnpm --dir web install --frozen-lockfile
      - run: make check
`}},
		".gitlab-ci.yml": {{"  script:\n    - make check\n", `  before_script:
    # The types in web/ are checked with the Node.js and pnpm versions it pins.
    - node_version=$(cat web/.nvmrc)
    - node_arch=$(dpkg --print-architecture | sed s/amd64/x64/)
    - curl -fsSL "https://nodejs.org/dist/v$node_version/node-v$node_version-linux-$node_arch.tar.gz" | tar -xz -C /usr/local --strip-components=1
    - npm install --global "pnpm@$(node -p 'require("./web/package.json").engines.pnpm')"
    - pnpm --dir web install --frozen-lockfile
  script:
    - make check
`}},
		"buf.yaml":      {{"excludes: [third_party]", "excludes: [third_party, web]"}},
		".air.toml":     {{`"migrations"]`, `"migrations", "web"]`}},
		".dockerignore": {{"coverage.out\n", "coverage.out\nweb/\n"}},
		"README.md": {
			{"\ntype=api ", "\ntype=fullstack "},
			{"Docker is enough to develop;", "Docker is enough to develop the API;"},
			{"with expectations written by hand.\n", "with expectations written by hand.\n\n`make generate` and `make generate-check` also cover the web application's\nAPI types, which takes Node.js and pnpm; see [Web application](#web-application).\n"},
			{"Mailpit containers for the tests.\n", "Mailpit containers for the tests.\nThe browser tests also need the tools that [Browser tests](#browser-tests) lists.\n"},
			{"You need Docker only;", "You need Docker only, except for the web application, which runs on\nthe host;"},
		},
	}
	// Docker development runs the web application on the host. Local
	// development starts it beside the API, which keeps its own command.
	workflow := map[string]map[string][]edit{
		"docker": {"README.md": {
			{"Keep the generated files.\n", "Keep the generated files.\nThe installer does not install the web dependencies; see\n[Web application](#web-application).\n"},
		}},
		"local": {
			"Makefile": {
				{"\n.PHONY: dev\ndev:\n", "\n.PHONY: dev\ndev:\n\tsh scripts/dev.sh\n\n.PHONY: dev-api\ndev-api:\n"},
				{"\n.PHONY: observability\n", "\n.PHONY: dev-web\ndev-web:\n\tcd web && pnpm dev\n\n.PHONY: observability\n"},
			},
			"README.md": {
				{"Keep the generated files.\n", "Keep the generated files.\nIf the web dependencies are missing, install them as\n[Web application](#web-application) describes.\n"},
				{"Compose starts the dependencies only. `make dev` runs", "" +
					"`make dev` starts the API on port 8000 and the web application on port 3000.\n" +
					"Ctrl+C stops both, and when one of them exits the other stops too. Run\n" +
					"`make dev-api` or `make dev-web` to start one alone. None of them changes the\n" +
					"schema: apply new migrations with `make db-migrate`.\n\n" +
					"Compose starts the dependencies only. `make dev-api` runs"},
				{"`go run ./cmd/server`.\n", "`go run ./cmd/server`.\n\n" +
					"To use other ports, set `HTTP_ADDR` for the API and `NUXT_PORT` for the web\n" +
					"application. Point `NUXT_PUBLIC_API_BASE_URL` at the new API address, and\n" +
					"`CORS_ORIGINS` and `WEB_APP_URL` at the new web address.\n"},
			},
		},
	}
	webScripts := []string{"scripts/web-tools.sh", "scripts/web-types.sh"}
	installer := support.BuildInstaller(t)
	for i, c := range pairwise(appCombos()) {
		devEnv, ci := devEnvs[i%len(devEnvs)], cis[i%len(cis)]
		t.Run(c.String()+"/"+devEnv+"/"+ci, func(t *testing.T) {
			t.Parallel()
			render := func(projectType string) map[string]string {
				dir := filepath.Join(t.TempDir(), "ledger")
				create(t, installer, dir, append(c.args(), "--type", projectType, "--dev-env", devEnv, "--ci", ci)...)
				files := snapshot(t, dir)
				delete(files, ".env") // fresh secrets
				return files
			}
			api, full := render("api"), render("fullstack")
			// The types are checked last: only that step needs Node.js.
			lastCheck := "\tsh scripts/check-proto.sh \"$$tmp\"\n"
			if c.pairing.orm == "sqlc" {
				lastCheck = "\t@sh scripts/check-sqlc.sh '$(SQLC)'\n"
			}
			if _, ok := full["scripts/dev.sh"]; ok != (devEnv == "local") {
				t.Errorf("ships scripts/dev.sh: %t", ok)
			}
			delete(full, "scripts/dev.sh")
			for name, body := range full {
				if strings.HasPrefix(name, "web/") || strings.HasPrefix(name, "tests/browser/") || slices.Contains(webScripts, name) {
					continue
				}
				if name == "README.md" {
					body = withoutSection(t, body, "Web application")
				}
				want := api[name]
				edits := slices.Concat(intended[name], workflow[devEnv][name])
				if name == "Makefile" {
					edits = append(edits, edit{lastCheck, lastCheck + "\t@sh scripts/web-types.sh check\n"})
				}
				for _, e := range edits {
					if e.api == "" {
						want += e.fullstack
						continue
					}
					want = strings.Replace(want, e.api, e.fullstack, 1)
				}
				if body != want {
					t.Errorf("Fullstack changes %s beyond the intended differences", name)
				}
				if len(edits) > 0 && body == api[name] {
					t.Errorf("Fullstack leaves %s unaware of web/", name)
				}
				delete(api, name)
			}
			for name := range api {
				t.Errorf("Fullstack lacks %s", name)
			}
		})
	}
}

// backendTools are the programs the API and its Make targets may use. The
// test path holds links to them alone, so any use of Node.js fails.
var backendTools = []string{
	"go", "gofmt", "git", "make", "cc", "gcc", "clang", "ld", "as", "ar", "sh", "find", "xargs", "grep", "sed", "sort", "tail",
	"cat", "cmp", "cp", "dirname", "env", "mkdir", "mktemp", "rm", "uname",
}

// linkTools returns a directory that holds links to backendTools alone.
func linkTools(t *testing.T) string {
	t.Helper()
	bin := t.TempDir()
	for _, tool := range backendTools {
		if program, err := exec.LookPath(tool); err == nil {
			if err := os.Symlink(program, filepath.Join(bin, tool)); err != nil {
				t.Fatal(err)
			}
		}
	}
	return bin
}

// The API is created, checked and built without Node.js for both project
// types, beside installed web dependencies that hold broken Go and Protobuf
// files. Only the check of the web client's types asks for Node.js.
func TestBackendWithoutNode(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the Make targets need a Unix shell")
	}
	env := append(os.Environ(), "PATH="+linkTools(t), "GOWORK=off")
	installer := support.BuildInstaller(t)
	for _, projectType := range projectTypes {
		// One at a time: golangci-lint refuses to run beside itself.
		t.Run(projectType, func(t *testing.T) {
			dir := filepath.Join(t.TempDir(), "ledger")
			run := func(name string, args ...string) {
				t.Helper()
				cmd := exec.Command(name, args...)
				cmd.Dir, cmd.Env = filepath.Dir(dir), env
				if out, err := cmd.CombinedOutput(); err != nil {
					t.Errorf("%s %v: %v %s", filepath.Base(name), args, err, out)
				}
			}
			run(installer, dir, "--yes", "--no-install", "--type", projectType)
			if projectType == "fullstack" {
				for name, body := range map[string]string{
					"broken.go":      "package  broken\nimport \"no.example/such/module\"\n",
					"broken_test.go": "package broken\nfunc init() { undefined() }\n",
					"broken.proto":   "syntax = \"proto9\";\n",
				} {
					path := filepath.Join(dir, "web/node_modules/broken", name)
					if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
						t.Fatal(err)
					}
					if err := os.WriteFile(path, []byte(body), 0644); err != nil {
						t.Fatal(err)
					}
				}
			}
			targets := []string{"fmt-check", "tests-check", "vet"}
			if !testing.Short() {
				// These download pinned tools or compile everything again.
				targets = append(targets, "imports-check", "lint", "proto-lint", "build")
				if projectType == "api" {
					targets = append(targets, "generate-check")
				}
			}
			run("make", append([]string{"-C", dir}, targets...)...)
			if projectType == "fullstack" && !testing.Short() {
				cmd := exec.Command("make", "generate-check")
				cmd.Dir, cmd.Env = dir, env
				out, err := cmd.CombinedOutput()
				if err == nil || !strings.Contains(string(out), "need Node.js") || strings.Contains(string(out), "Out of sync") {
					t.Errorf("generate-check without Node.js: %v %s", err, out)
				}
			}
		})
	}
}

// webTools returns the Node.js and pnpm versions the web package pins.
func webTools(t *testing.T) (node, pnpm string) {
	t.Helper()
	match := regexp.MustCompile(`"packageManager": "pnpm@([^"]+)"`).FindStringSubmatch(projectFile(t, webSource, "package.json"))
	if match == nil {
		t.Fatal("web/package.json pins no pnpm")
	}
	return strings.TrimSpace(projectFile(t, webSource, ".nvmrc")), match[1]
}

// requireWebTools skips the test unless the pinned Node.js and pnpm are on
// PATH.
func requireWebTools(t *testing.T) {
	t.Helper()
	node, pnpm := webTools(t)
	for tool, want := range map[string]string{"node": "v" + node, "pnpm": pnpm} {
		out, err := exec.Command(tool, "--version").Output()
		if got := strings.TrimSpace(string(out)); err != nil || got != want {
			t.Skipf("needs %s %s on PATH to check the web package, found %q (%v)", tool, want, got, err)
		}
	}
}

// make generate refreshes the OpenAPI document and then the web client's
// types, twice without a change. make generate-check names every type file
// that a developer edited, added, removed or left behind the document, with
// the command that fixes it, and changes nothing itself.
func TestGeneratedWebTypes(t *testing.T) {
	if testing.Short() {
		t.Skip("downloads the web dependencies and runs generation tools")
	}
	requireWebTools(t)
	dir := filepath.Join(t.TempDir(), "shop")
	create(t, support.BuildInstaller(t), dir, "--type", "fullstack")
	run := func(wantSuccess bool, name string, args ...string) string {
		t.Helper()
		cmd := exec.Command(name, args...)
		cmd.Dir = dir
		cmd.Env = append(os.Environ(), "CI=true", "NUXT_TELEMETRY_DISABLED=1")
		out, err := cmd.CombinedOutput()
		if (err == nil) != wantSuccess {
			t.Fatalf("%s %v: %v %s", name, args, err, out)
		}
		return string(out)
	}
	const (
		document = "internal/server/openapi.swagger.json"
		types    = "web/app/generated/api.ts"
		added    = "web/app/generated/obsolete.ts"
		install  = "cd web && pnpm install --frozen-lockfile"
	)
	write := func(name, body string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	remove := func(name string) {
		t.Helper()
		if err := os.Remove(filepath.Join(dir, name)); err != nil {
			t.Fatal(err)
		}
	}

	// pnpm installs missing dependencies before it runs a script by default.
	if out := run(false, "make", "generate-check"); !strings.Contains(out, install) {
		t.Errorf("generate-check does not say how to install the web dependencies: %s", out)
	}
	if _, err := os.Stat(filepath.Join(dir, "web/node_modules")); !os.IsNotExist(err) {
		t.Fatalf("generate-check installed the web dependencies (%v)", err)
	}
	run(true, "pnpm", "--dir", "web", "install", "--frozen-lockfile")

	committed, committedDocument := projectFile(t, dir, types), projectFile(t, dir, document)
	for range 2 {
		run(true, "make", "generate")
		run(true, "make", "generate-check")
		if projectFile(t, dir, types) != committed || projectFile(t, dir, document) != committedDocument {
			t.Fatal("regeneration changed the committed document or types")
		}
	}

	edited := strings.Replace(committed, "email: string", "email: number", 1)
	if edited == committed {
		t.Fatal("no email type to edit")
	}
	for _, drift := range []struct {
		name, file, fix string
		cause, repair   func()
	}{
		{"changed", types, "make generate", func() { write(types, edited) }, func() { run(true, "make", "generate") }},
		{"missing", types, "make generate", func() { remove(types) }, func() { run(true, "make", "generate") }},
		{"added", added, "rm " + added, func() { write(added, "export {};\n") }, func() { remove(added) }},
	} {
		drift.cause()
		before, _ := os.ReadFile(filepath.Join(dir, drift.file))
		out := run(false, "make", "generate-check")
		if !strings.Contains(out, "Out of sync: "+drift.file) || !strings.Contains(out, drift.fix) {
			t.Errorf("%s: generate-check does not name %s and its fix: %s", drift.name, drift.file, out)
		}
		if after, _ := os.ReadFile(filepath.Join(dir, drift.file)); string(after) != string(before) {
			t.Errorf("%s: generate-check touched %s", drift.name, drift.file)
		}
		drift.repair()
		run(true, "make", "generate-check")
	}

	// The contract changes and only the document follows.
	replaceInProject(t, dir, "api/health/v1/health.proto", "string status = 1;", "string status = 1;\n  string region = 20;")
	run(true, "make", "proto")
	if out := run(false, "make", "generate-check"); !strings.Contains(out, "Out of sync: "+types) || strings.Contains(out, "Out of sync: "+document) {
		t.Errorf("generate-check does not report the types alone as stale: %s", out)
	}
	run(true, "make", "generate")
	if !strings.Contains(projectFile(t, dir, types), "region?: string") {
		t.Error("make generate left the new field out of the types")
	}
	// One command also takes a contract change all the way to the types.
	replaceInProject(t, dir, "api/health/v1/health.proto", "string region = 20;", "int32 zone = 20;")
	run(true, "make", "generate")
	if got := projectFile(t, dir, types); !strings.Contains(got, "zone?: number") || strings.Contains(got, "region?: string") {
		t.Error("make generate wrote the types from the previous document")
	}
	run(true, "make", "generate-check")

	// Dependencies that no longer match package.json fail, not update.
	replaceInProject(t, dir, "web/package.json", `"openapi-typescript": "7.13.0"`, `"openapi-typescript": "7.12.0"`)
	if out := run(false, "make", "generate-check"); !strings.Contains(out, install) {
		t.Errorf("generate-check does not say how to update the web dependencies: %s", out)
	}
}

// Without the pinned tools, the web types and the browser tests name the
// missing one and the command that provides it. Nothing is installed on the
// way.
func TestMissingWebToolsAreNamed(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the Make targets need a Unix shell")
	}
	node, pnpm := webTools(t)
	dir := filepath.Join(t.TempDir(), "shop")
	create(t, support.BuildInstaller(t), dir, "--type", "fullstack")
	for _, tc := range []struct{ name, node, pnpm, want string }{
		{"no Node.js", "", pnpm, "nvm install " + node},
		{"old Node.js", "v20.19.0", pnpm, "nvm install " + node},
		{"no pnpm", "v" + node, "", "npm install --global pnpm@" + pnpm},
		{"other pnpm", "v" + node, "10.12.1", "npm install --global pnpm@" + pnpm},
		{"no dependencies", "v" + node, pnpm, "cd web && pnpm install --frozen-lockfile"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			bin := linkTools(t)
			ran := filepath.Join(t.TempDir(), "ran")
			for tool, version := range map[string]string{"node": tc.node, "pnpm": tc.pnpm} {
				if version == "" {
					continue
				}
				script := "#!/bin/sh\nif [ \"$*\" = --version ]; then echo " + version + "; else echo \"$0 $*\" >>'" + ran + "'; fi\n"
				if err := os.WriteFile(filepath.Join(bin, tool), []byte(script), 0o755); err != nil {
					t.Fatal(err)
				}
			}
			for _, args := range [][]string{
				{"scripts/web-types.sh", "generate"}, {"scripts/web-types.sh", "check"},
				{"scripts/web-tools.sh", "The browser tests", "chromium"},
			} {
				cmd := exec.Command("sh", args...)
				cmd.Dir, cmd.Env = dir, append(os.Environ(), "PATH="+bin)
				out, err := cmd.CombinedOutput()
				if err == nil || !strings.Contains(string(out), tc.want) {
					t.Errorf("%v: want a failure naming %q: %v %s", args, tc.want, err, out)
				}
			}
			if calls, err := os.ReadFile(ran); err == nil {
				t.Errorf("ran more than version checks: %s", calls)
			}
		})
	}
}

// The browser tests need the Chromium build that the installed Playwright
// release pins, completely downloaded. A stand-in for pnpm answers where
// Playwright keeps it.
func TestMissingChromiumIsNamed(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the Make targets need a Unix shell")
	}
	node, pnpm := webTools(t)
	dir := filepath.Join(t.TempDir(), "shop")
	create(t, support.BuildInstaller(t), dir, "--type", "fullstack")
	if err := os.Mkdir(filepath.Join(dir, "web/node_modules"), 0o755); err != nil {
		t.Fatal(err)
	}
	bin, browsers := linkTools(t), filepath.Join(t.TempDir(), "browser cache")
	for tool, script := range map[string]string{
		"node": "echo v" + node,
		"pnpm": `case "$*" in
--version) echo ` + pnpm + ` ;;
*" playwright install --dry-run "*)
    [ -z "$OUTDATED" ] || exit 1
    printf 'Chrome Headless Shell\n  Install location:    %s\n  Download url:        https://x.example\n\nFFmpeg\n  Install location:    %s\n' \
        "$BROWSERS/shell-2" "$BROWSERS/ffmpeg-1" ;;
*) echo "unexpected: pnpm $*" >&2; exit 1 ;;
esac`,
	} {
		if err := os.WriteFile(filepath.Join(bin, tool), []byte("#!/bin/sh\n"+script+"\n"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	check := func(want string, env ...string) {
		t.Helper()
		cmd := exec.Command("sh", "scripts/web-tools.sh", "The browser tests", "chromium")
		cmd.Dir, cmd.Env = dir, append(append(os.Environ(), "PATH="+bin, "BROWSERS="+browsers), env...)
		out, err := cmd.CombinedOutput()
		if want == "" && err != nil || want != "" && (err == nil || !strings.Contains(string(out), want)) {
			t.Errorf("want failure %q: %v %s", want, err, out)
		}
	}
	downloaded := func(name string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Join(browsers, name), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(browsers, name, "INSTALLATION_COMPLETE"), nil, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	const install = "cd web && pnpm exec playwright install --only-shell chromium"
	check(install)
	downloaded("shell-1") // the build of an earlier release
	downloaded("ffmpeg-1")
	check(install)
	if err := os.Mkdir(filepath.Join(browsers, "shell-2"), 0o755); err != nil { // an interrupted download
		t.Fatal(err)
	}
	check(install)
	downloaded("shell-2")
	check("")
	check("cd web && pnpm install --frozen-lockfile", "OUTDATED=1")
}

// go test ./tests/browser runs the web package's Playwright specs against the
// static build and the real API, and leaves no build behind that calls a test
// API. It fails without the web dependencies, on a spec that no group runs,
// and when signing out leaves the session open on the server.
func TestBrowserSuite(t *testing.T) {
	if testing.Short() {
		t.Skip("downloads the web dependencies and needs Docker")
	}
	requireWebTools(t)
	dir := filepath.Join(t.TempDir(), "shop")
	create(t, support.BuildInstaller(t), dir, "--type", "fullstack")
	run := func(wantSuccess bool, name string, args ...string) string {
		t.Helper()
		cmd := exec.Command(name, args...)
		cmd.Dir, cmd.Env = dir, append(os.Environ(), "GOWORK=off", "NUXT_TELEMETRY_DISABLED=1")
		out, err := cmd.CombinedOutput()
		if (err == nil) != wantSuccess {
			t.Fatalf("%s %v: %v %s", name, args, err, out)
		}
		return string(out)
	}
	suite := func(wantSuccess bool) string {
		t.Helper()
		return run(wantSuccess, "go", "test", "-count=1", "-v", "./tests/browser")
	}

	if out := suite(false); !strings.Contains(out, "cd web && pnpm install --frozen-lockfile") {
		t.Errorf("the suite does not say how to install the web dependencies: %s", out)
	}
	run(true, "pnpm", "--dir", "web", "install", "--frozen-lockfile")
	run(true, "pnpm", "--dir", "web", "exec", "playwright", "install", "--only-shell", "chromium")

	const spec = "ends access in the browser and on the API when signing out"
	if out := suite(true); strings.Count(out, spec) != 2 {
		t.Errorf("want %q once with CSRF protection and once without: %s", spec, out)
	}
	if _, err := os.Stat(filepath.Join(dir, "web/.output")); !os.IsNotExist(err) {
		t.Errorf("the build for the test API is still in web/.output (%v)", err)
	}

	replaceInProject(t, dir, "internal/service/auth.go",
		"current := Current(ctx)\n\tif err := s.Auth.Revoke(ctx, current.Profile.ID, current.SessionID); err != nil {",
		"if err := ctx.Err(); err != nil {")
	stray := filepath.Join(dir, "web/tests/other-settings/stray.spec.ts")
	if err := os.Mkdir(filepath.Dir(stray), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(stray, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	out := suite(false)
	for _, want := range []string{"runs web/tests/other-settings/stray.spec.ts", "Expected: 401", "web/test-results/default/api.log"} {
		if !strings.Contains(out, want) {
			t.Errorf("the failed suite does not report %q: %s", want, out)
		}
	}
	for _, group := range []string{"default", "csrf-off"} {
		traces, err := filepath.Glob(filepath.Join(dir, "web/test-results", group, "*", "trace.zip"))
		if err != nil || len(traces) == 0 {
			t.Errorf("no trace of the failed specs of group %s (%v)", group, err)
		}
	}
}

// The generated web package installs from its lockfile, passes its checks and
// builds to static files, with the Node.js and pnpm versions it pins.
func TestWebPackageBuilds(t *testing.T) {
	if testing.Short() {
		t.Skip("downloads the web dependencies")
	}
	requireWebTools(t)
	pins := snapshot(t, webSource)
	dir := filepath.Join(t.TempDir(), "shop")
	create(t, support.BuildInstaller(t), dir, "--type", "fullstack")
	web := filepath.Join(dir, "web")
	for _, args := range [][]string{{"install", "--frozen-lockfile"}, {"check"}, {"build"}} {
		cmd := exec.Command("pnpm", args...)
		cmd.Dir = web
		cmd.Env = append(os.Environ(), "CI=true", "NUXT_TELEMETRY_DISABLED=1")
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("pnpm %v: %v %s", args, err, out)
		}
	}
	// Static hosts answer deep links with this page.
	if page := projectFile(t, web, ".output/public/200.html"); !strings.Contains(page, "/_nuxt/") {
		t.Errorf("200.html loads no application: %s", page)
	}
	for name, want := range pins {
		if projectFile(t, web, name) != want {
			t.Errorf("installing, checking and building changed web/%s", name)
		}
	}
}

// Fullstack joins an existing directory without touching its web settings,
// and refuses to replace a web package that is already there.
func TestFullstackKeepsExistingWeb(t *testing.T) {
	installer := support.BuildInstaller(t)
	dir := committedProject(t, ".env", "web/.env", "web/.env.local", "web/notes")
	create(t, installer, dir, "--force", "--type", "fullstack")
	if !strings.Contains(projectFile(t, dir, "web/package.json"), `"nuxt"`) {
		t.Error("the web package is missing")
	}

	dir = committedProject(t, ".env", "web/package.json", "web/pnpm-lock.yaml")
	before := snapshot(t, dir)
	out, err := exec.Command(installer, dir, "--yes", "--force", "--type", "fullstack", "--no-install", "--no-git").CombinedOutput()
	if err == nil || !strings.Contains(string(out), "web/package.json, web/pnpm-lock.yaml") {
		t.Errorf("expected a refusal naming both files: %v %s", err, out)
	}
	if !maps.Equal(before, snapshot(t, dir)) {
		t.Error("the refused run changed the project")
	}
}

// withoutSection removes the second-level section titled title from a
// Markdown document.
func withoutSection(t *testing.T, doc, title string) string {
	t.Helper()
	before, rest, found := strings.Cut(doc, "\n## "+title+"\n")
	if !found {
		t.Fatalf("README.md lacks the section %q", title)
	}
	_, after, _ := strings.Cut(rest, "\n## ")
	return before + "\n## " + after
}

// Text in an isolated directory can look like a template or like Go code of the
// API, yet it reaches the project as written.
func TestIsolatedDirectoryIsCopied(t *testing.T) {
	const page = "<p>{{ data.User }}</p> from internal/data and example.com/starter\n"
	installer := fixtureInstaller(t, map[string]string{
		"_layout/feature/manifest.yaml": "relocate:\n  internal/data: {dir: internal/platform/data}",
		"_base/notes.md.tmpl":           "{{.Name}} keeps data.User in internal/data\n",
		"_type/fullstack/manifest.yaml": "isolated: [client]",
		"_type/fullstack/client/a.vue":  page,
		"_type/fullstack/client/b.tmpl": page,
	})
	dir := filepath.Join(t.TempDir(), "shop")
	create(t, installer, dir, "--type", "fullstack", "--layout", "feature")
	for name, want := range map[string]string{
		"client/a.vue": page, "client/b.tmpl": page,
		"notes.md": "shop keeps data.User in internal/platform/data\n",
	} {
		if got := projectFile(t, dir, name); got != want {
			t.Errorf("%s = %q, want %q", name, got, want)
		}
	}
	if mod := projectFile(t, dir, "go.mod"); !strings.Contains(mod, "\nignore ./client\n") {
		t.Errorf("Go commands still look for packages in client: %s", mod)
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
