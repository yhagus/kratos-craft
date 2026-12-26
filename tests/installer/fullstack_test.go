package installer_test

import (
	"encoding/json"
	"io/fs"
	"maps"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"reflect"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"testing"

	"go.yaml.in/yaml/v3"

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

// webPackage returns the files of the web package in dir, a project's or the
// maintained one. Its Dockerfile depends on the development environment, so the
// two differ there, and checkStages covers it.
func webPackage(t *testing.T, dir string) map[string]string {
	t.Helper()
	files := snapshot(t, dir)
	delete(files, "Dockerfile")
	delete(files, "Dockerfile.tmpl")
	return files
}

// Fullstack adds the maintained web package unchanged in every layout, even
// without installing dependencies, and its dependencies are pinned.
func TestFullstackWebPackage(t *testing.T) {
	installer := support.BuildInstaller(t)
	want := webPackage(t, webSource)
	for _, layout := range []string{"layer", "feature"} {
		dir := filepath.Join(t.TempDir(), "shop")
		out := create(t, installer, dir, "--type", "fullstack", "--layout", layout, "--module", "example.org/team/shop")
		got := webPackage(t, filepath.Join(dir, "web"))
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
// web/: they keep the backend's tools out of it, regenerate its API types, check
// and build it with the scripts Fullstack adds, and document it.
func TestProjectTypesShareTheBackend(t *testing.T) {
	const githubWebTools = `      # The Node.js and pnpm versions that web/ pins, and its locked dependencies.
      - uses: actions/setup-node@v6
        with:
          node-version-file: web/.nvmrc
      - run: npm install --global "pnpm@$(node -p 'require("./web/package.json").engines.pnpm')"
      - uses: actions/cache@v5
        with:
          path: ~/.local/share/pnpm/store
          key: pnpm-${{ runner.os }}-${{ hashFiles('web/pnpm-lock.yaml') }}
      - run: pnpm --dir web install --frozen-lockfile
`
	// An edit without API only text adds to the end of the file.
	type edit struct{ api, fullstack string }
	intended := map[string][]edit{
		"go.mod": {{"", "\nignore ./web\n"}},
		"Makefile": {
			{"-o -path ./tmp \\)", "-o -path ./tmp -o -path ./web \\)"},
			{"IMAGE ?= ledger:latest\n", "IMAGE ?= ledger:latest\nWEB_IMAGE ?= ledger-web:latest\n"},
			{"\n\n# The pipeline runs check, cover, build and image;", "\n\t@sh scripts/web-types.sh generate\n\n# The pipeline runs check, cover, build, web-build, image and web-image;"},
			{"\nci: check cover build image\n", "\nci: check cover build web-build image web-image\n"},
			{"\tdocker build -t \"$(IMAGE)\" .\n", `	docker build -t "$(IMAGE)" .

# Build the production image of the web application: nginx with the static
# files. They keep the address of the API that NUXT_PUBLIC_API_BASE_URL gives,
# or without one the default in web/Dockerfile.
.PHONY: web-image
web-image:
	docker build -t "$(WEB_IMAGE)" --build-arg NUXT_PUBLIC_API_BASE_URL web
`},
			{" vuln generate-check\n", " vuln generate-check web-check\n"},
			{"GO_TESTS := .\n", "GO_TESTS := .\nWEB_TESTS := web/tests\n"},
			{"\tgo run scripts/check-tests.go $(GO_TESTS)\n", `	go run scripts/check-tests.go $(GO_TESTS)
	@sh scripts/web-tools.sh "Checks of the browser tests"
	web/node_modules/.bin/oxlint --config scripts/web-tests.oxlintrc.json --no-ignore=vcs --format unix $(WEB_TESTS)

# By default pnpm installs outdated dependencies before it runs a script. This
# makes it fail instead, so a check tests what the lockfile pins.
WEB := pnpm_config_verify_deps_before_run=error pnpm --dir web

.PHONY: web-check web-build
# Checks the format, lint rules and types of the web application.
web-check:
	@sh scripts/web-tools.sh "Checks of web/"
	$(WEB) check

# Writes the static files of the web application to web/.output/public.
# NUXT_PUBLIC_API_BASE_URL sets the address of the API they call.
web-build:
	@sh scripts/web-tools.sh "Builds of web/"
	$(WEB) build
`},
		},
		".github/workflows/ci.yml": {
			{"vulnerabilities and generated files\n", "vulnerabilities, generated files and web application\n"},
			{"      - run: make check\n", githubWebTools + "      - run: make check\n      - run: make web-build\n"},
			{"      # Testcontainers uses", githubWebTools + `      # The feature suite runs the browser tests in the Chromium that Playwright pins.
      - run: pnpm --dir web exec playwright install --with-deps --only-shell chromium
      # Testcontainers uses`},
			{"          path: coverage.out\n", `          path: coverage.out
      # Playwright's traces and the log of the API, one directory per group of specs.
      - if: failure()
        uses: actions/upload-artifact@v6
        with:
          name: browser-tests
          path: web/test-results
          if-no-files-found: ignore
`},
			{"name: Binaries and production image\n", "name: Binaries and production images\n"},
			{"      - run: make image\n", "      - run: make image\n      - run: make web-image\n"},
		},
		".gitlab-ci.yml": {
			{"files: [go.sum]", "files: [go.sum, web/pnpm-lock.yaml]"},
			{"\n\ncheck:\n  stage: check\n  extends: .go-cache\n", `

# The Node.js and pnpm versions that web/ pins, and its locked dependencies.
.web:
  variables:
    pnpm_config_store_dir: $CI_PROJECT_DIR/.cache/pnpm
  before_script:
    - node_version=$(cat web/.nvmrc)
    - node_arch=$(dpkg --print-architecture | sed s/amd64/x64/)
    - curl -fsSL "https://nodejs.org/dist/v$node_version/node-v$node_version-linux-$node_arch.tar.gz" | tar -xz -C /usr/local --strip-components=1
    - npm install --global "pnpm@$(node -p 'require("./web/package.json").engines.pnpm')"
    - pnpm --dir web install --frozen-lockfile

check:
  stage: check
  extends: [.go-cache, .web]
`},
			{"    - make check\n", "    - make check\n    - make web-build\n"},
			{"extends: [.go-cache, .docker]", "extends: [.go-cache, .docker, .web]"},
			{"    - make cover\n", `    # The feature suite runs the browser tests in the Chromium that Playwright pins.
    - pnpm --dir web exec playwright install --with-deps --only-shell chromium
    - make cover
`},
			{"    paths: [coverage.out]\n", `    # A failed run keeps Playwright's traces and the log of the API, one
    # directory per group of specs.
    when: always
    paths: [coverage.out, web/test-results/]
`},
			{"\n    - make image IMAGE=\"$CI_PROJECT_NAME:$CI_COMMIT_SHORT_SHA\"\n",
				"\n    - make image IMAGE=\"$CI_PROJECT_NAME:$CI_COMMIT_SHORT_SHA\"\n    - make web-image WEB_IMAGE=\"$CI_PROJECT_NAME-web:$CI_COMMIT_SHORT_SHA\"\n"},
		},
		"buf.yaml":      {{"excludes: [third_party]", "excludes: [third_party, web]"}},
		".air.toml":     {{`"migrations"]`, `"migrations", "web"]`}},
		".dockerignore": {{"coverage.out\n", "coverage.out\nweb/\n"}},
		"README.md": {
			{"\ntype=api ", "\ntype=fullstack "},
			{"with expectations written by hand.\n", "with expectations written by hand.\n\n`make generate` and `make generate-check` also cover the web application's\nAPI types, which takes Node.js and pnpm; see [Web application](#web-application).\n"},
			{"| `make build` | Build every command into `bin/` |\n", "| `make build` | Build every command into `bin/` |\n" +
				"| `make web-check` | Check the format, lint rules and types of the web application |\n" +
				"| `make web-build` | Build the web application into `web/.output/public` |\n"},
			{"| `make image` | Build the production image |\n", "| `make image` | Build the production image of the API |\n" +
				"| `make web-image` | Build the production image of the web application |\n"},
			{"vulnerability and generation checks", "vulnerability, generation and web checks"},
			{"Mailpit containers for the tests.\n", "Mailpit containers for the tests.\nThe browser tests also need the tools that [Browser tests](#browser-tests) lists.\n"},
		},
	}
	// Both environments start the web application beside the API, which keeps
	// its own command.
	workflow := map[string]map[string][]edit{
		"docker": {
			"Makefile": {
				{"\n.PHONY: observability\n", "\n.PHONY: dev-api\ndev-api:\n\tdocker compose up --build app\n" +
					"\n.PHONY: dev-web\ndev-web:\n\tdocker compose up --build web\n\n.PHONY: observability\n"},
			},
			"README.md": {
				{"Docker is enough to develop;", "Docker is enough to develop\nboth applications;"},
				{"If you skipped dependency setup or the download failed, restore network\naccess and run `go mod download` here. Keep the generated files.\n",
					"The installer sets up nothing on this machine: each container installs the\ndependencies of its application when it first starts.\n"},
				{"API types, which takes Node.js and pnpm; see [Web application](#web-application).\n",
					"API types, which takes Node.js and pnpm; see [Web application](#web-application).\n" +
						"Without them on the host, refresh the specification and then the types in\nthe containers:\n\n```sh\n" +
						"docker compose exec app make proto\ndocker compose exec web sh scripts/container.sh pnpm generate:api\n```\n"},
			},
		},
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
	webScripts := []string{"scripts/web-tests-plugin.mjs", "scripts/web-tests.oxlintrc.json", "scripts/web-tools.sh", "scripts/web-types.sh"}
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
			// generate-check looks at the types last: only that step needs Node.js.
			lastCheck := "\tsh scripts/check-proto.sh \"$$tmp\"\n"
			if c.pairing.orm == "sqlc" {
				lastCheck = "\t@sh scripts/check-sqlc.sh '$(SQLC)'\n"
			}
			if _, ok := full["scripts/dev.sh"]; ok != (devEnv == "local") {
				t.Errorf("ships scripts/dev.sh: %t", ok)
			}
			delete(full, "scripts/dev.sh")
			if devEnv == "docker" {
				// These sections describe one application or both.
				full["README.md"] = withoutSection(t, full["README.md"], "Development in Docker")
				api["README.md"] = withoutSection(t, api["README.md"], "Development in Docker")
				const compose = "compose.yaml"
				if got, want := withoutWebService(t, full[compose], c.pairing.db), composeFile(t, api[compose]); !reflect.DeepEqual(got, want) {
					t.Errorf("Fullstack changes the API container or its dependencies: %v, want %v", got, want)
				}
				delete(full, compose)
				delete(api, compose)
			}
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
// files. Only the checks that also cover the web application ask for Node.js.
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
			targets := []string{"fmt-check", "vet"}
			if projectType == "api" {
				targets = append(targets, "tests-check")
			}
			if !testing.Short() {
				// These download pinned tools or compile everything again.
				targets = append(targets, "imports-check", "lint", "proto-lint", "build")
				if projectType == "api" {
					targets = append(targets, "generate-check")
				}
			}
			run("make", append([]string{"-C", dir}, targets...)...)
			if projectType == "api" {
				return
			}
			// These cover the Go code first and then ask for Node.js.
			checks := []string{"tests-check"}
			if !testing.Short() {
				checks = append(checks, "generate-check")
			}
			for _, check := range checks {
				cmd := exec.Command("make", check)
				cmd.Dir, cmd.Env = dir, env
				out, err := cmd.CombinedOutput()
				if err == nil || !strings.Contains(string(out), "need Node.js") || strings.Contains(string(out), "Out of sync") {
					t.Errorf("%s without Node.js: %v %s", check, err, out)
				}
			}
		})
	}
}

// gateEnv is set by the Make targets of the release gate. It turns a missing
// tool or a taken port from a reason to skip a test into a failure.
const gateEnv = "KRATOS_CRAFT_GATE"

// unavailable ends a test that this machine cannot run. It skips the test,
// but fails it in the release gate, where a skipped test would approve a
// release that nobody tested.
func unavailable(t *testing.T, format string, args ...any) {
	t.Helper()
	if os.Getenv(gateEnv) != "" {
		t.Fatalf(format, args...)
	}
	t.Skipf(format, args...)
}

// requireWebTools ends the test as unavailable unless the pinned Node.js and
// pnpm are on PATH.
func requireWebTools(t *testing.T) {
	t.Helper()
	node, pnpm := webPins(t)
	for _, tool := range []struct{ name, version string }{{"node", "v" + node}, {"pnpm", pnpm}} {
		out, err := exec.Command(tool.name, "--version").Output()
		if got := strings.TrimSpace(string(out)); err != nil || got != tool.version {
			unavailable(t, "needs %s %s on PATH to check the web package, found %q (%v)", tool.name, tool.version, got, err)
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
	create(t, support.BuildInstaller(t), dir, "--type", "fullstack", "--unit-tests")
	run := commandsIn(t, dir, "CI=true", "NUXT_TELEMETRY_DISABLED=1")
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
	run(true, "make", "test-unit") // unit tests cannot stand in for the check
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

// Without the pinned tools, everything that needs them names the missing one
// and the command that provides it. Nothing is installed on the way.
func TestMissingWebToolsAreNamed(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the Make targets need a Unix shell")
	}
	node, pnpm := webPins(t)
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
				{"sh", "scripts/web-types.sh", "generate"}, {"sh", "scripts/web-types.sh", "check"},
				{"sh", "scripts/web-tools.sh", "The browser tests", "chromium"},
				{"make", "tests-check"}, {"make", "web-check"}, {"make", "web-build"},
			} {
				cmd := exec.Command(args[0], args[1:]...)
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
	node, pnpm := webPins(t)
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

// The generated web package installs from its lockfile, passes its checks and
// builds to static files, with the Node.js and pnpm versions it pins. The root
// commands that verify it reject formatting, lint and type errors, and browser
// tests that cannot fail.
func TestWebPackageBuilds(t *testing.T) {
	if testing.Short() {
		t.Skip("downloads the web dependencies")
	}
	requireWebTools(t)
	dir := filepath.Join(t.TempDir(), "shop")
	create(t, support.BuildInstaller(t), dir, "--type", "fullstack")
	web := filepath.Join(dir, "web")
	created := snapshot(t, web)
	run := commandsIn(t, dir, "CI=true", "NUXT_TELEMETRY_DISABLED=1")
	run(true, "pnpm", "--dir", "web", "install", "--frozen-lockfile")
	run(true, "make", "tests-check", "web-check", "web-build")
	// Static hosts answer deep links with this page.
	if page := projectFile(t, web, ".output/public/200.html"); !strings.Contains(page, "/_nuxt/") {
		t.Errorf("200.html loads no application: %s", page)
	}
	for name, want := range created {
		if projectFile(t, web, name) != want {
			t.Errorf("installing, checking and building changed web/%s", name)
		}
	}
	// make check would also run the Go tools, so read its steps. make runs
	// those of generate-check even then, because they call make.
	if out := run(true, "make", "--dry-run", "--assume-old=generate-check", "check"); !strings.Contains(out, "pnpm --dir web check\n") {
		t.Errorf("make check skips the web checks: %s", out)
	}

	for _, broken := range []struct{ name, source, reported string }{
		{"format", "export const answer   = 42;\n", "utils/broken.ts"},
		{"lint", "export const answer: any = JSON.parse(\"42\");\n", "no-explicit-any"},
		{"types", "export const answer: number = \"42\";\n", "TS2322"},
	} {
		file := filepath.Join(web, "app/utils/broken.ts")
		if err := os.WriteFile(file, []byte(broken.source), 0o644); err != nil {
			t.Fatal(err)
		}
		if out := run(false, "make", "web-check"); !strings.Contains(out, broken.reported) {
			t.Errorf("%s: make web-check does not report %q: %s", broken.name, broken.reported, out)
		}
		if err := os.Remove(file); err != nil {
			t.Fatal(err)
		}
	}

	independent := t.TempDir()
	copyFixture(t, "independent.ts.txt", filepath.Join(independent, "independent.spec.ts"))
	run(true, "make", "tests-check", "WEB_TESTS="+independent)
	run(false, "make", "tests-check", "WEB_TESTS="+t.TempDir())
	want := copyFixture(t, "tautologies.ts.txt", filepath.Join(web, "tests/tautologies.spec.ts"))
	out := run(false, "make", "tests-check")
	if got := reportedLines(t, out); !slices.Equal(got, want) || !strings.Contains(out, "web/tests/tautologies.spec.ts:5:") {
		t.Errorf("reported lines %v of web/tests/tautologies.spec.ts, want %v: %s", got, want, out)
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

func composeFile(t *testing.T, body string) map[string]map[string]any {
	t.Helper()
	var file map[string]map[string]any
	if err := yaml.Unmarshal([]byte(body), &file); err != nil {
		t.Fatal(err)
	}
	return file
}

// withoutWebService parses a Compose file and removes what Fullstack adds to
// it: the web service with its volume, and the services that the API, started
// alone, needs.
func withoutWebService(t *testing.T, body, db string) map[string]map[string]any {
	t.Helper()
	file := composeFile(t, body)
	web, _ := file["services"]["web"].(map[string]any)
	if web == nil || web["depends_on"] != nil {
		t.Errorf("the web service is missing or waits for another one: %v", web)
	}
	app, _ := file["services"]["app"].(map[string]any)
	if needs := []any{db, "redis", "mailpit"}; !reflect.DeepEqual(app["depends_on"], needs) {
		t.Errorf("the API starts %v first, want %v", app["depends_on"], needs)
	}
	delete(app, "depends_on")
	delete(file["services"], "web")
	delete(file["volumes"], "web-modules")
	return file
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
// API, yet it reaches the project as written. Only a file named as a template is
// rendered, and the layout of the API changes nothing in it either.
func TestIsolatedDirectoryIsCopied(t *testing.T) {
	const page = "<p>{{ data.User }}</p> from internal/data and example.com/starter\n"
	installer := fixtureInstaller(t, map[string]string{
		"_layout/feature/manifest.yaml": "relocate:\n  internal/data: {dir: internal/platform/data}",
		"_base/notes.md.tmpl":           "{{.Name}} keeps data.User in internal/data\n",
		"_type/fullstack/manifest.yaml": "isolated: [client]",
		"_type/fullstack/client/a.vue":  page,
		"_type/fullstack/client/b.tmpl": "{{.Name}} reads data.User from internal/data and example.com/starter\n",
	})
	dir := filepath.Join(t.TempDir(), "shop")
	create(t, installer, dir, "--type", "fullstack", "--layout", "feature")
	for name, want := range map[string]string{
		"client/a.vue": page, "client/b": "shop reads data.User from internal/data and example.com/starter\n",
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
