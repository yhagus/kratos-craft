package installer_test

import (
	"encoding/json"
	"go/ast"
	"go/parser"
	"go/token"
	"maps"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"go.yaml.in/yaml/v3"

	"github.com/yhagus/kratos-craft/tests/support"
)

// guideFiles lists what the Claude Code guide adds, with the length each file
// must stay below.
var guideFiles = map[string]int{
	"AGENTS.md":                                  100,
	"CLAUDE.md":                                  2,
	".claude/agents/go-implementer.md":           150,
	".claude/skills/add-feature/SKILL.md":        60,
	".claude/skills/database-migration/SKILL.md": 60,
	".claude/skills/feature-testing/SKILL.md":    60,
	".claude/skills/regenerate-code/SKILL.md":    60,
}

// guideCombos are contrasting projects. Each guide must name wants and match
// no other choice's vocabulary.
var guideCombos = []struct {
	name  string
	args  []string
	wants map[string][]string
	other string
}{
	{"defaults", nil,
		map[string][]string{
			"AGENTS.md":                                  {"PostgreSQL through GORM", "HTTP and gRPC", "`biz.RoleUsecase`", "`internal/service`", "`make dev`", "`.github/workflows/ci.yml`"},
			".claude/skills/add-feature/SKILL.md":        {"`internal/biz/role_usecase.go`", "`internal/server/grpc.go`"},
			".claude/skills/database-migration/SKILL.md": {"-- +goose Up", "SELECT 1;", "\nmake db-migrate\n", "`make db-seed`"},
			".claude/skills/feature-testing/SKILL.md":    {"rpcEnabled", "\nmake test-feature\n"},
		},
		`sqlc|MySQL|MongoDB|registry\.go|CQRS|[Hh]andler in|internal/platform|test-unit|compose exec|gitlab|pnpm|Nuxt|\bweb/`},
	{"MongoDB, CQRS, feature-first, HTTP only, Docker, unit tests, Fullstack",
		[]string{"--db", "mongodb", "--pattern", "cqrs", "--layout", "feature", "--transport", "http", "--dev-env", "docker", "--ci", "none", "--unit-tests", "--type", "fullstack"},
		map[string][]string{
			"AGENTS.md": {"MongoDB", "CQRS", "`role.CreateRoleHandler`", "`role.Reader`", "`make test-unit`", "`docker compose exec app make db-migrate`",
				"`make dev-api`", "`make dev-web`", "`docker compose exec web sh scripts/container.sh`", "`pnpm check`", "`$api`", "`web/app/composables/useProfile.ts`", "Run `make ci` before pushing"},
			".claude/agents/go-implementer.md":           {"`web/` is out of bounds"},
			".claude/skills/add-feature/SKILL.md":        {"`internal/role/role_command.go`", "`internal/<name>`", "web client's types"},
			".claude/skills/database-migration/SKILL.md": {"`migrations/registry.go`", "`errUpNotImplemented`", "`return nil`", "\ndocker compose exec app make db-rollback\n", "`docker compose exec app make db-seed`"},
			".claude/skills/feature-testing/SKILL.md":    {"`internal/role/role_test.go`", "`web/tests`"},
			".claude/skills/regenerate-code/SKILL.md":    {"`web/app/generated/api.ts`", "`pnpm check`", "`docker compose exec web sh scripts/container.sh pnpm generate:api`"},
		},
		`\bSQL\b|Goose|goose|GORM|sqlc|MySQL|PostgreSQL|gRPC|rpcEnabled|internal/biz|Usecase\b.*owns|\.github|gitlab`},
	{"MySQL with sqlc, feature-first, GitLab, unit tests",
		[]string{"--db", "mysql", "--orm", "sqlc", "--layout", "feature", "--ci", "gitlab", "--unit-tests"},
		map[string][]string{
			"AGENTS.md":                                  {"MySQL through sqlc", "`role.Usecase`", "`internal/platform/data/sqlcdb`", "`.gitlab-ci.yml`"},
			".claude/skills/add-feature/SKILL.md":        {"`internal/platform/data/queries`", "`internal/role/role_usecase.go`"},
			".claude/skills/database-migration/SKILL.md": {"`make sqlc`", "MySQL commits"},
			".claude/skills/regenerate-code/SKILL.md":    {"`make sqlc`", "C compiler"},
		},
		`GORM|PostgreSQL|MongoDB|registry\.go|CQRS|internal/biz|compose exec|\.github|pnpm|Nuxt|\bweb/`},
	{"PostgreSQL with sqlc, CQRS, HTTP only, Fullstack",
		[]string{"--orm", "sqlc", "--pattern", "cqrs", "--transport", "http", "--type", "fullstack"},
		map[string][]string{
			"AGENTS.md":                           {"PostgreSQL through sqlc", "`biz.CreateRoleHandler`", "`make dev-api`", "`make dev-web`"},
			".claude/skills/add-feature/SKILL.md": {"`internal/biz/role_query.go`", "`internal/data/queries`"},
		},
		`GORM|MySQL|MongoDB|registry\.go|gRPC|rpcEnabled|internal/platform|test-unit|compose exec|gitlab`},
}

// The guide adds its files and a README section, and nothing else, to any
// project. It describes that project alone: its own choices, and paths,
// commands and names that exist in it.
func TestProjectGuide(t *testing.T) {
	installer := support.BuildInstaller(t)
	for _, tc := range guideCombos {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			root := t.TempDir()
			dir, plainDir := filepath.Join(root, "guided", "ledger"), filepath.Join(root, "plain", "ledger")
			create(t, installer, dir, append([]string{"--guide", "claude-code"}, tc.args...)...)
			create(t, installer, plainDir, tc.args...)
			guided, plain := snapshot(t, dir), snapshot(t, plainDir)

			var guide strings.Builder
			for name, limit := range guideFiles {
				body, ok := guided[name]
				if !ok {
					t.Errorf("missing %s", name)
					continue
				}
				guide.WriteString(body)
				if lines := strings.Count(body, "\n"); lines >= limit {
					t.Errorf("%s has %d lines, want fewer than %d", name, lines, limit)
				}
				for _, want := range tc.wants[name] {
					if !strings.Contains(body, want) {
						t.Errorf("%s lacks %q", name, want)
					}
				}
				for line := range strings.SplitSeq(body, "\n") {
					if regexp.MustCompile(tc.other).MatchString(line) {
						t.Errorf("%s describes another choice: %s", name, line)
					}
				}
				if name != "AGENTS.md" && name != "CLAUDE.md" {
					checkFrontmatter(t, name, body)
				}
				delete(guided, name)
			}
			if got := projectFile(t, dir, "CLAUDE.md"); got != "@AGENTS.md\n" {
				t.Errorf("CLAUDE.md = %q, want only the import of AGENTS.md", got)
			}
			readme := withoutSection(t, guided["README.md"], "Project Guide")
			_, section, _ := strings.Cut(guided["README.md"], "\n## Project Guide\n")
			section, _, _ = strings.Cut(section, "\n## ")
			checkReferences(t, dir, plain, guide.String()+section)

			guided["README.md"] = strings.Replace(readme, " guide=claude-code\n", " guide=none\n", 1)
			delete(guided, ".env") // fresh secrets
			delete(plain, ".env")
			for name, body := range guided {
				if plain[name] != body {
					t.Errorf("the guide changes %s", name)
				}
				delete(plain, name)
			}
			for name := range plain {
				t.Errorf("the guide removes %s", name)
			}
		})
	}
}

// checkFrontmatter reports metadata Claude Code could not load the agent or
// skill with, or that would tie it to one developer's setup.
func checkFrontmatter(t *testing.T, name, body string) {
	t.Helper()
	header, _, closed := strings.Cut(strings.TrimPrefix(body, "---\n"), "\n---\n")
	if !strings.HasPrefix(body, "---\n") || !closed {
		t.Errorf("%s does not start with frontmatter", name)
		return
	}
	var meta map[string]string
	if err := yaml.Unmarshal([]byte(header), &meta); err != nil {
		t.Errorf("%s frontmatter: %v", name, err)
		return
	}
	want, fields := strings.TrimSuffix(path.Base(name), ".md"), []string{"description", "name", "tools"}
	if path.Base(name) == "SKILL.md" {
		want, fields = path.Base(path.Dir(name)), []string{"description", "name"}
	}
	if got := slices.Sorted(maps.Keys(meta)); !slices.Equal(got, fields) {
		t.Errorf("%s sets %q, want %q", name, got, fields)
	}
	if meta["name"] != want {
		t.Errorf("%s is named %q, want %q", name, meta["name"], want)
	}
	// Claude Code cuts longer descriptions off.
	if d := meta["description"]; !strings.Contains(d, "Use ") || len(d) > 1024 {
		t.Errorf("%s does not say when to use it: %q", name, d)
	}
	builtin := []string{"Read", "Grep", "Glob", "Edit", "Write", "Bash", "Skill"}
	for tool := range strings.SplitSeq(meta["tools"], ", ") {
		if tool != "" && !slices.Contains(builtin, tool) {
			t.Errorf("%s needs the tool %q, which a fresh installation may lack", name, tool)
		}
	}
}

var (
	codeSpan    = regexp.MustCompile("(?s)```sh\n(.*?)```|`([^`\n]+)`")
	pnpmScript  = regexp.MustCompile(`\bpnpm ([a-z][a-z:-]*)`)
	makeTarget  = regexp.MustCompile(`\bmake ([a-z][a-z-]*)`)
	testName    = regexp.MustCompile(`\bTest[A-Z]\w*`)
	placeholder = regexp.MustCompile(`<[a-z]+>`)
	pathToken   = regexp.MustCompile(`^\.?[\w*-][\w.*-]*(/[\w.*-]+)*/?$`)
	fileName    = regexp.MustCompile(`\.(go|md|mod|proto|sql|yaml|yq|json)$|^\.env`)
	goSymbol    = regexp.MustCompile(`^([a-z]+)\.([A-Z]\w*)$`)
	mixedCase   = regexp.MustCompile(`^[a-z]+[A-Z]\w*$`)
	readmeTitle = regexp.MustCompile("`README\\.md`,\\s+\"([^\"]+)\"")
)

// checkReferences reports every Make target, pnpm script, path, Go name, test
// and README section that text mentions as code and the project in dir lacks.
// files holds the project without its guide.
func checkReferences(t *testing.T, dir string, files map[string]string, text string) {
	t.Helper()
	targets, scripts := makeTargets(t, dir), webScripts(t, files)
	var source strings.Builder
	for name, body := range files {
		if ext := path.Ext(name); ext == ".go" || ext == ".ts" {
			source.WriteString(body)
		}
	}
	checked := checkGoNames(t, files, text)
	for _, m := range codeSpan.FindAllStringSubmatch(text, -1) {
		code := m[1] + m[2]
		for _, command := range makeTarget.FindAllStringSubmatch(code, -1) {
			checked++
			if !targets[command[1]] {
				t.Errorf("no make target %s", command[1])
			}
		}
		for _, script := range pnpmScript.FindAllStringSubmatch(code, -1) {
			checked++
			if !scripts[script[1]] {
				t.Errorf("no pnpm script %s", script[1])
			}
		}
		for _, name := range testName.FindAllString(code, -1) {
			checked++
			if !strings.Contains(source.String(), "func "+name+"(") {
				t.Errorf("no test %s", name)
			}
		}
		if goSymbol.MatchString(code) {
			continue
		}
		if mixedCase.MatchString(code) {
			checked++
			if !strings.Contains(source.String(), code) {
				t.Errorf("no Go or TypeScript name %s", code)
			}
			continue
		}
		root := dir
		if strings.HasPrefix(code, "docker compose exec web ") {
			root = filepath.Join(dir, "web") // where that container runs commands
		}
		for _, field := range strings.Fields(code) {
			name := placeholder.ReplaceAllString(strings.TrimPrefix(field, "./"), "*")
			if !pathToken.MatchString(name) || !strings.Contains(name, "/") && !fileName.MatchString(name) {
				continue
			}
			checked++
			pattern := filepath.Join(root, filepath.FromSlash(name))
			if strings.HasPrefix(name, "*.") {
				pattern = filepath.Join(dir, "api", "*", "*", name)
			}
			if found, err := filepath.Glob(pattern); err != nil || len(found) == 0 {
				t.Errorf("no file %s (%v)", field, err)
			}
		}
	}
	for _, m := range readmeTitle.FindAllStringSubmatch(text, -1) {
		checked++
		if !strings.Contains(files["README.md"], "\n## "+strings.Join(strings.Fields(m[1]), " ")+"\n") {
			t.Errorf("README.md has no section %q", m[1])
		}
	}
	if checked < 100 {
		t.Errorf("found only %d references: the patterns miss the guide's", checked)
	}
}

// checkGoNames reports every qualified Go name, such as role.Repository, that
// text mentions as code and files lack. It returns how many it checked.
func checkGoNames(t *testing.T, files map[string]string, text string) int {
	t.Helper()
	symbols, library, checked := exportedNames(t, files), []string{"errors", "t"}, 0
	for _, m := range codeSpan.FindAllStringSubmatch(text, -1) {
		name := goSymbol.FindStringSubmatch(m[2])
		if name == nil || slices.Contains(library, name[1]) {
			continue
		}
		checked++
		if !symbols[name[0]] {
			t.Errorf("no Go name %s", name[0])
		}
	}
	return checked
}

// webScripts lists the scripts of the web package in files, if there is one.
func webScripts(t *testing.T, files map[string]string) map[string]bool {
	t.Helper()
	manifest, ok := files["web/package.json"]
	if !ok {
		return nil
	}
	var pkg struct{ Scripts map[string]string }
	if err := json.Unmarshal([]byte(manifest), &pkg); err != nil {
		t.Fatal(err)
	}
	names := map[string]bool{}
	for name := range pkg.Scripts {
		names[name] = true
	}
	return names
}

// exportedNames lists the package-level names of files as other packages
// write them, such as role.Usecase.
func exportedNames(t *testing.T, files map[string]string) map[string]bool {
	t.Helper()
	names := map[string]bool{}
	for name, body := range files {
		if !strings.HasPrefix(name, "internal/") || !strings.HasSuffix(name, ".go") {
			continue
		}
		file, err := parser.ParseFile(token.NewFileSet(), name, body, parser.SkipObjectResolution)
		if err != nil {
			t.Fatal(err)
		}
		for _, decl := range file.Decls {
			switch d := decl.(type) {
			case *ast.FuncDecl:
				if d.Recv == nil {
					names[file.Name.Name+"."+d.Name.Name] = true
				}
			case *ast.GenDecl:
				for _, spec := range d.Specs {
					if s, ok := spec.(*ast.TypeSpec); ok {
						names[file.Name.Name+"."+s.Name.Name] = true
					}
				}
			}
		}
	}
	return names
}

// The guide comes from the installer alone. A developer's own Claude Code
// configuration changes nothing, and the guide depends on none of it.
func TestProjectGuideIsPortable(t *testing.T) {
	const decoy = "decoy-6f1d personal instruction"
	installer := support.BuildInstaller(t)
	personal := t.TempDir()
	for _, name := range []string{
		"CLAUDE.md", "AGENTS.md", "settings.json", "agents/go-implementer.md", "skills/add-feature/SKILL.md",
		"skills/feature-testing/SKILL.md", "hooks/check.sh", "rules/go.md",
	} {
		file := filepath.Join(personal, ".claude", name)
		if err := os.MkdirAll(filepath.Dir(file), 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(file, []byte(decoy), 0600); err != nil {
			t.Fatal(err)
		}
	}
	render := func(home string) map[string]string {
		dir := filepath.Join(t.TempDir(), "ledger")
		cmd := exec.Command(installer, dir, "--guide", "claude-code", "--type", "fullstack", "--yes", "--no-install", "--no-git")
		cmd.Env = append(os.Environ(), "HOME="+home, "USERPROFILE="+home, "XDG_CONFIG_HOME="+filepath.Join(home, ".config"),
			"CLAUDE_CONFIG_DIR="+filepath.Join(home, ".claude"), "PATH=", "GOPROXY=off")
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("create: %v %s", err, out)
		}
		files := snapshot(t, dir)
		delete(files, ".env") // fresh secrets
		return files
	}
	clean, configured := render(t.TempDir()), render(personal)
	if !maps.Equal(clean, configured) {
		t.Error("the project depends on the home directory")
	}
	foreign := regexp.MustCompile(`(?i)~/|/users/|/home/|\bmcp\b|\bhooks?\b|\bglobal\b|\bplugins?\b|kratos-craft|example\.com/starter|\{\{|` + decoy)
	for name := range guideFiles {
		if clean[name] == "" {
			t.Errorf("missing %s", name)
		}
		for line := range strings.SplitSeq(clean[name], "\n") {
			if foreign.MatchString(line) {
				t.Errorf("%s reaches outside the project: %s", name, line)
			}
		}
	}
}

// Without the guide a project keeps the instructions it has and gains none.
// With it, existing instructions are replaced only after confirmation.
func TestExistingInstructions(t *testing.T) {
	installer := support.BuildInstaller(t)
	existing := []string{"AGENTS.md", "CLAUDE.md", ".claude/agents/go-implementer.md", ".claude/settings.json"}
	for _, args := range [][]string{nil, {"--guide", "none"}} {
		dir := existingProject(t, existing...)
		out := create(t, installer, dir, append(args, "--force")...)
		if !strings.Contains(out, "guide=none") {
			t.Errorf("%v: the summary lacks guide=none: %s", args, out)
		}
		var kept []string
		for name := range snapshot(t, dir) {
			if strings.HasPrefix(name, ".claude/") || path.Base(name) == "AGENTS.md" || path.Base(name) == "CLAUDE.md" {
				kept = append(kept, name)
			}
		}
		slices.Sort(kept)
		if want := slices.Sorted(slices.Values(existing)); !slices.Equal(kept, want) {
			t.Errorf("%v: instructions = %q, want %q", args, kept, want)
		}
		if strings.Contains(projectFile(t, dir, "README.md"), "Project Guide") {
			t.Errorf("%v: README.md describes a guide", args)
		}
	}

	dir := committedProject(t, existing...)
	before := snapshot(t, dir)
	out, err := exec.Command(installer, dir, "--guide", "claude-code", "--yes", "--force", "--no-install", "--no-git").CombinedOutput()
	if err == nil || !strings.Contains(string(out), ".claude/agents/go-implementer.md, AGENTS.md, CLAUDE.md") {
		t.Errorf("expected a refusal naming the three files: %v %s", err, out)
	}
	if !maps.Equal(before, snapshot(t, dir)) {
		t.Error("the refused run changed the project")
	}
}
