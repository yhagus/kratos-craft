package installer_test

import (
	"bufio"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"

	"go.yaml.in/yaml/v3"

	"github.com/yhagus/kratos-craft/tests/support"
)

// The choices the installer offers, the defaults first. They are written out
// here rather than read from the installer, and TestOfferedChoices compares
// the two. Project types, unit tests and guides stay out of the matrix;
// optional_test.go covers representative combinations of them.
var (
	projectTypes = []string{"api", "fullstack"}
	transports   = []string{"both", "http"}
	pairings     = []pairing{
		{"postgres", "gorm"}, {"mysql", "gorm"}, {"postgres", "sqlc"}, {"mysql", "sqlc"}, {"mongodb", "mongo-driver"},
	}
	patterns = []string{"standard", "cqrs"}
	layouts  = []string{"layer", "feature"}
	devEnvs  = []string{"local", "docker"}
	cis      = []string{"github", "gitlab", "none"}
	guides   = []string{"none", "claude-code"}
)

// The baseline that every release verifies in full, written by hand so that a
// lost choice or shard shows: 2 transports, 5 pairings, 2 patterns and 2
// layouts, and those with 2 development modes and 3 pipelines.
const (
	appComboCount = 40
	renderCount   = 240
)

// operationCount is the number of operations each transport serves.
const operationCount = 27

// pairing is a database with the data access option that reaches it.
type pairing struct{ db, orm string }

// matrixEnv selects the application matrix run by TestApplicationMatrix:
// "pairwise" for a smaller local run, "full" for the release gate.
// Unset, the matrix is skipped so the default suite stays fast.
const matrixEnv = "KRATOS_CRAFT_MATRIX"

// matrixShardEnv splits the selected combos into shards as "index/count",
// counted from zero, so CI runs them in parallel jobs.
const matrixShardEnv = "KRATOS_CRAFT_MATRIX_SHARD"

const matrixModule = "example.org/team/matrix/v2"

// appCombo is one selection of the choices that change the application.
// Development mode and pipeline only add tooling files around it.
type appCombo struct {
	transport       string
	pairing         pairing
	pattern, layout string
}

func (c appCombo) String() string {
	return c.transport + "/" + c.pairing.db + "-" + c.pairing.orm + "/" + c.pattern + "/" + c.layout
}

// args returns the installer flags that reproduce the combo.
func (c appCombo) args() []string {
	return []string{"--transport", c.transport, "--db", c.pairing.db, "--orm", c.pairing.orm, "--pattern", c.pattern, "--layout", c.layout}
}

// pairs returns a key for each pair of the combo's choices.
func (c appCombo) pairs() []string {
	choices := []string{"transport=" + c.transport, "pairing=" + c.pairing.db + "-" + c.pairing.orm, "pattern=" + c.pattern, "layout=" + c.layout}
	var pairs []string
	for i := range choices {
		for j := i + 1; j < len(choices); j++ {
			pairs = append(pairs, choices[i]+" "+choices[j])
		}
	}
	return pairs
}

// appCombos lists every application combo the installer offers, the
// defaults first.
func appCombos() []appCombo {
	var combos []appCombo
	for _, transport := range transports {
		for _, persistence := range pairings {
			for _, pattern := range patterns {
				for _, layout := range layouts {
					combos = append(combos, appCombo{transport, persistence, pattern, layout})
				}
			}
		}
	}
	return combos
}

// pairwise picks combos greedily, each covering the most pairs of choices
// not yet covered, until every pair that appears in combos is covered. Ties
// go to the earlier combo, so the defaults come first and the subset is
// stable between runs.
func pairwise(combos []appCombo) []appCombo {
	uncovered := map[string]bool{}
	for _, c := range combos {
		for _, p := range c.pairs() {
			uncovered[p] = true
		}
	}
	var picked []appCombo
	for len(uncovered) > 0 {
		best, bestGain := 0, -1
		for i, c := range combos {
			gain := 0
			for _, p := range c.pairs() {
				if uncovered[p] {
					gain++
				}
			}
			if gain > bestGain {
				best, bestGain = i, gain
			}
		}
		picked = append(picked, combos[best])
		for _, p := range combos[best].pairs() {
			delete(uncovered, p)
		}
	}
	return picked
}

// The installer offers exactly the choices the matrix covers: rejecting an
// unknown value names the available ones, and it accepts only the listed
// persistence pairings.
func TestOfferedChoices(t *testing.T) {
	installer := support.BuildInstaller(t)
	dir := filepath.Join(t.TempDir(), "ledger")
	plan := func(args ...string) (string, error) {
		out, err := exec.Command(installer, append([]string{dir, "--dry-run", "--yes", "--no-git", "--no-install"}, args...)...).CombinedOutput()
		return string(out), err
	}
	var dbs, orms []string
	for _, p := range pairings {
		if !slices.Contains(dbs, p.db) {
			dbs = append(dbs, p.db)
		}
		if !slices.Contains(orms, p.orm) {
			orms = append(orms, p.orm)
		}
	}
	for flag, want := range map[string][]string{
		"--type": projectTypes, "--transport": transports, "--db": dbs, "--orm": orms, "--pattern": patterns,
		"--layout": layouts, "--dev-env": devEnvs, "--ci": cis, "--guide": guides,
	} {
		out, err := plan(flag, "unknown")
		if err == nil || !strings.Contains(out, "(available: "+strings.Join(want, ", ")+")") {
			t.Errorf("%s unknown: %v, want a rejection offering %v:\n%s", flag, err, want, out)
		}
	}
	for _, db := range dbs {
		for _, orm := range orms {
			out, err := plan("--db", db, "--orm", orm)
			if accepted, want := err == nil, slices.Contains(pairings, pairing{db, orm}); accepted != want {
				t.Errorf("--db %s --orm %s accepted = %t, want %t:\n%s", db, orm, accepted, want, out)
			}
		}
	}
}

// The pairwise subset, which make check renders and vets on pull requests, is
// made of offered combos and covers every pair of application choices that
// some offered combo covers.
func TestPairwiseSubset(t *testing.T) {
	all := appCombos()
	if len(all) != appComboCount {
		t.Errorf("the matrix has %d application combos, want %d", len(all), appComboCount)
	}
	subset := pairwise(all)
	covered := map[string]bool{}
	for _, c := range subset {
		if !slices.Contains(all, c) {
			t.Errorf("subset combo %v is not offered", c)
		}
		for _, p := range c.pairs() {
			covered[p] = true
		}
	}
	for _, c := range all {
		for _, p := range c.pairs() {
			if !covered[p] {
				t.Errorf("subset misses the pair %s", p)
				covered[p] = true
			}
		}
	}
	if len(subset) >= len(all) {
		t.Errorf("subset has %d combos, no smaller than the full matrix", len(subset))
	}
	t.Logf("pairwise subset, %d of %d combos: %v", len(subset), len(all), subset)
}

// rendering is an application combo with the choices around it.
type rendering struct {
	appCombo
	devEnv, ci  string
	projectType string
	unitTests   bool
	guide       string
}

func (r rendering) String() string {
	return strings.Join([]string{r.appCombo.String(), r.devEnv, r.ci, r.projectType, "unit-tests=" + strconv.FormatBool(r.unitTests), r.guide}, "/")
}

// args returns the installer flags that reproduce the render.
func (r rendering) args() []string {
	return append(r.appCombo.args(), "--dev-env", r.devEnv, "--ci", r.ci,
		"--type", r.projectType, "--unit-tests="+strconv.FormatBool(r.unitTests), "--guide", r.guide)
}

// Every combination of application and tooling choices renders offline:
// the review names every choice, the README names only Go types that exist, the development mode and pipeline files
// match the selection, Go sources are gofmt-clean, YAML files parse and the
// pipeline runs only Make targets the project defines.
func TestRenderMatrix(t *testing.T) {
	installer := support.BuildInstaller(t)
	combos := appCombos()
	plain := func(c appCombo, devEnv, ci string) rendering { return rendering{c, devEnv, ci, "api", false, "none"} }
	if testing.Short() {
		for i, c := range pairwise(combos) {
			mode, provider := devEnvs[i%len(devEnvs)], cis[i%len(cis)]
			t.Run(c.String()+"/"+mode+"/"+provider, func(t *testing.T) {
				// Full runs vet each generated application in TestApplicationMatrix.
				vetProject(t, checkRender(t, installer, plain(c, mode, provider)))
			})
		}
		return
	}
	renders := 0
	for _, c := range combos {
		for _, devEnv := range devEnvs {
			for _, ci := range cis {
				renders++
				t.Run(c.String()+"/"+devEnv+"/"+ci, func(t *testing.T) {
					t.Parallel()
					checkRender(t, installer, plain(c, devEnv, ci))
				})
			}
		}
	}
	if renders != renderCount {
		t.Errorf("rendered %d projects, want %d", renders, renderCount)
	}
}

// checkRender creates the project offline, checks its files against the
// choices and returns its directory.
func checkRender(t *testing.T, installer string, r rendering) string {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "ledger")
	args := append([]string{dir, "--yes", "--no-git", "--no-install", "--module", matrixModule}, r.args()...)
	out, err := exec.Command(installer, args...).CombinedOutput()
	if err != nil {
		t.Fatalf("kratos-craft %s: %v\n%s", strings.Join(args[1:], " "), err, out)
	}
	review := fmt.Sprintf("type=%s transport=%s db=%s orm=%s pattern=%s layout=%s dev-env=%s ci=%s guide=%s\nunit tests=%t ",
		r.projectType, r.transport, r.pairing.db, r.pairing.orm, r.pattern, r.layout, r.devEnv, r.ci, r.guide, r.unitTests)
	if !strings.Contains(string(out), review) {
		t.Errorf("review lacks %q:\n%s", review, out)
	}

	for name, want := range map[string]bool{
		"web/pnpm-lock.yaml": r.projectType == "fullstack", "CLAUDE.md": r.guide == "claude-code",
		"web/scripts/container.sh": r.projectType == "fullstack" && r.devEnv == "docker",
	} {
		_, err := os.Stat(filepath.Join(dir, name))
		if exists := err == nil; exists != want {
			t.Errorf("%s exists=%t, want %t", name, exists, want)
		}
	}
	for provider, file := range pipelines {
		body, err := os.ReadFile(filepath.Join(dir, file))
		if provider != r.ci {
			if err == nil {
				t.Errorf("%s shipped with ci=%s", file, r.ci)
			}
			continue
		}
		if err != nil {
			t.Fatal(err)
		}
		defined := makeTargets(t, dir)
		commands := makeCommand.FindAllStringSubmatch(string(body), -1)
		if len(commands) == 0 {
			t.Errorf("%s runs no make targets", file)
		}
		for _, m := range commands {
			if !defined[m[1]] {
				t.Errorf("%s runs undefined target %s", file, m[1])
			}
		}
	}

	checkStructure(t, dir, r.appCombo)
	// The README names the types of the selected pattern and layout.
	files := snapshot(t, dir)
	checkContainers(t, files, r)
	if checkGoNames(t, files, files["README.md"]) == 0 {
		t.Error("README.md names no Go types: the pattern misses them")
	}
	if stray := strayTests(t, dir); (len(stray) > 0) != r.unitTests {
		t.Errorf("tests outside tests/ with --unit-tests=%t: %q", r.unitTests, stray)
	}
	gofmt := exec.Command("gofmt", "-l", ".")
	gofmt.Dir = dir
	if out, err := gofmt.CombinedOutput(); err != nil || len(out) > 0 {
		t.Errorf("gofmt -l: %v\n%s", err, out)
	}
	checkYAML(t, dir)
	return dir
}

// checkContainers checks that each application has one Dockerfile, in its own
// directory, and that the project has one Compose file. That file runs the
// applications only in Docker development, from their development stages.
func checkContainers(t *testing.T, files map[string]string, r rendering) {
	t.Helper()
	want, built := []string{"Dockerfile", "compose.yaml"}, map[string]any{}
	if r.projectType == "fullstack" {
		want = append(want, "web/Dockerfile")
	}
	if r.devEnv == "docker" {
		built["app"] = map[string]any{"context": ".", "target": "dev"}
		if r.projectType == "fullstack" {
			built["web"] = map[string]any{"context": "./web", "target": "dev"}
		}
	}
	var got []string
	for name := range files {
		if base := path.Base(name); strings.Contains(base, "Dockerfile") || strings.Contains(base, "compose") {
			got = append(got, name)
		}
	}
	if slices.Sort(got); !slices.Equal(got, want) {
		t.Errorf("the project has the container files %q, want %q", got, want)
	}
	builds := map[string]any{}
	for name, service := range composeFile(t, files["compose.yaml"])["services"] {
		if build, ok := service.(map[string]any)["build"]; ok {
			builds[name] = build
		}
	}
	if !reflect.DeepEqual(builds, built) {
		t.Errorf("compose.yaml builds %v, want %v", builds, built)
	}
}

func vetProject(t *testing.T, dir string) {
	t.Helper()
	vet := exec.Command("go", "vet", "-mod=readonly", "./...")
	vet.Dir = dir
	vet.Env = append(os.Environ(), "GOWORK=off")
	if out, err := vet.CombinedOutput(); err != nil {
		t.Fatalf("vet: %v\n%s", err, out)
	}
}

func checkStructure(t *testing.T, dir string, c appCombo) {
	t.Helper()
	for _, entity := range []string{"user", "role"} {
		base := "internal/biz"
		if c.layout == "feature" {
			base = "internal/" + entity
		}
		for _, suffix := range []string{"usecase", "command", "query"} {
			path := filepath.Join(dir, base, entity+"_"+suffix+".go")
			_, err := os.Stat(path)
			want := (suffix == "usecase") == (c.pattern == "standard")
			if (want && err != nil) || (!want && !os.IsNotExist(err)) {
				t.Errorf("%s expected=%t, stat: %v", path, want, err)
			}
		}
	}
	absent := []string{"internal/user", "internal/role"}
	if c.layout == "feature" {
		absent = []string{"internal/biz", "internal/data", "internal/service", "internal/user/data"}
	}
	for _, name := range absent {
		if _, err := os.Stat(filepath.Join(dir, name)); !os.IsNotExist(err) {
			t.Errorf("unexpected %s in %s layout", name, c.layout)
		}
	}
}

func checkYAML(t *testing.T, dir string) {
	err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || (filepath.Ext(path) != ".yml" && filepath.Ext(path) != ".yaml") {
			return err
		}
		body, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		var doc any
		if err := yaml.Unmarshal(body, &doc); err != nil {
			t.Errorf("%s: %v", path, err)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

// The application matrix generates each selected combo, builds it, checks
// its committed bindings regenerate unchanged, and runs its feature suites,
// which start the server against real databases, Redis and Mailpit,
// migrate, seed and toggle email verification and CSRF at runtime. The
// suites must reach every one of the 27 operations over HTTP, and over gRPC
// when selected.
// Select it with KRATOS_CRAFT_MATRIX=pairwise or full.
func TestApplicationMatrix(t *testing.T) {
	mode := os.Getenv(matrixEnv)
	var combos []appCombo
	switch mode {
	case "":
		t.Skipf("set %s=pairwise or %s=full to run the application matrix", matrixEnv, matrixEnv)
	case "pairwise":
		combos = pairwise(appCombos())
	case "full":
		combos = appCombos()
	default:
		t.Fatalf("%s=%q, want pairwise or full", matrixEnv, mode)
	}
	combos = shard(t, combos)
	requireDocker(t)
	installer := support.BuildInstaller(t)
	// Combos run one at a time: each suite already starts containers per
	// package, and CI runs shards in parallel jobs.
	for _, c := range combos {
		t.Run(c.String(), func(t *testing.T) {
			checkApplication(t, installer, c)
		})
	}
}

// shard keeps the projects of the shard named by KRATOS_CRAFT_MATRIX_SHARD.
func shard[T any](t *testing.T, projects []T) []T {
	t.Helper()
	spec := os.Getenv(matrixShardEnv)
	if spec == "" {
		return projects
	}
	i, n, ok := strings.Cut(spec, "/")
	index, err1 := strconv.Atoi(i)
	count, err2 := strconv.Atoi(n)
	if !ok || err1 != nil || err2 != nil || count < 1 || index < 0 || index >= count {
		t.Fatalf("%s=%q, want index/count such as 0/4", matrixShardEnv, spec)
	}
	var kept []T
	for k, p := range projects {
		if k%count == index {
			kept = append(kept, p)
		}
	}
	return kept
}

func checkApplication(t *testing.T, installer string, c appCombo) {
	reproduce := "kratos-craft app --module " + matrixModule + " " + strings.Join(c.args(), " ")
	dir := filepath.Join(t.TempDir(), "ledger")
	if out, err := exec.Command(installer, append([]string{dir, "--yes", "--no-git", "--no-install", "--module", matrixModule}, c.args()...)...).CombinedOutput(); err != nil {
		t.Fatalf("%s: %v\n%s", reproduce, err, out)
	}
	run := func(env []string, name string, args ...string) {
		t.Helper()
		cmd := exec.Command(name, args...)
		cmd.Dir = dir
		cmd.Env = append(append(os.Environ(), "GOWORK=off"), env...)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("%s %s failed in a project from %s: %v\n%s", name, strings.Join(args, " "), reproduce, err, failureExcerpt(out))
		}
	}

	// The committed bindings alone are enough to build, before anything
	// regenerates them.
	run(nil, "go", "build", "-mod=readonly", "./...")
	run(nil, "go", "vet", "-mod=readonly", "./...")
	run(nil, "make", "generate-check")

	// Servers the suites start build with GOFLAGS, so they are instrumented
	// too, and write their counters to GOCOVERDIR when they stop. A binary
	// writes counters only when its main package is instrumented as well.
	// go test points GOCOVERDIR at a directory of its own and discards what
	// subprocesses write there, so -exec points it at ours.
	coverDir := t.TempDir()
	testProfile := filepath.Join(coverDir, "tests.out")
	binaryCounters := filepath.Join(coverDir, "binaries")
	if err := os.Mkdir(binaryCounters, 0o755); err != nil {
		t.Fatal(err)
	}
	goflags := strings.TrimSpace(os.Getenv("GOFLAGS") + " -cover -coverpkg=" + matrixModule + "/api/...," + matrixModule + "/cmd/...")
	run([]string{"GOFLAGS=" + goflags}, "go", "test", "-mod=readonly", "-count=1", "-timeout", "30m",
		"-exec", "env GOCOVERDIR="+binaryCounters, "-coverprofile", testProfile, "./...")

	profiles := []string{testProfile}
	if entries, _ := os.ReadDir(binaryCounters); len(entries) > 0 {
		binaryProfile := filepath.Join(coverDir, "binaries.out")
		run(nil, "go", "tool", "covdata", "textfmt", "-i", binaryCounters, "-o", binaryProfile)
		profiles = append(profiles, binaryProfile)
	}
	covered := readProfiles(t, profiles...)
	transports := []string{"HTTP"}
	if c.transport == "both" {
		transports = append(transports, "gRPC")
	}
	for _, transport := range transports {
		ops := operations(t, dir, transport)
		if len(ops) != operationCount {
			t.Errorf("%s exposes %d operations, want %d", transport, len(ops), operationCount)
		}
		for _, op := range ops {
			if !covered.reached(op.file, op.calls) {
				t.Errorf("feature suites never reach %s over %s in a project from %s", op.name, transport, reproduce)
			}
		}
	}
}

// failureExcerpt keeps the failing test lines and the end of out, so a
// failed suite reports why without its whole log.
func failureExcerpt(out []byte) string {
	const tail = 120
	lines := strings.Split(strings.TrimRight(string(out), "\n"), "\n")
	var failures []string
	for _, line := range lines {
		if strings.Contains(line, "--- FAIL") || strings.HasPrefix(line, "FAIL") || strings.HasPrefix(line, "panic:") {
			failures = append(failures, line)
		}
	}
	if len(lines) > tail {
		lines = append([]string{"..."}, lines[len(lines)-tail:]...)
	}
	return strings.Join(append(failures, lines...), "\n")
}

// operation is one RPC as a transport serves it: the generated handler's
// calls into the service, which run only when a request reaches it.
type operation struct {
	name string
	// file is the handler's source file as coverage profiles name it.
	file  string
	calls []token.Position
}

var (
	httpHandler = regexp.MustCompile(`^_(\w+Service)_(\w+?)\d+_HTTP_Handler$`)
	grpcHandler = regexp.MustCompile(`^_(\w+Service)_(\w+)_Handler$`)
)

// operations lists the operations the project's generated bindings serve
// over transport, leaving out the health probes.
func operations(t *testing.T, dir, transport string) []operation {
	t.Helper()
	suffix, handler := "_http.pb.go", httpHandler
	if transport == "gRPC" {
		suffix, handler = "_grpc.pb.go", grpcHandler
	}
	seen := map[string]bool{}
	var ops []operation
	err := filepath.WalkDir(filepath.Join(dir, "api"), func(path string, d fs.DirEntry, err error) error {
		if err != nil || !strings.HasSuffix(path, suffix) {
			return err
		}
		fset := token.NewFileSet()
		file, err := parser.ParseFile(fset, path, nil, 0)
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(dir, path)
		if err != nil {
			return err
		}
		for _, decl := range file.Decls {
			fn, ok := decl.(*ast.FuncDecl)
			if !ok || fn.Recv != nil {
				continue
			}
			m := handler.FindStringSubmatch(fn.Name.Name)
			if m == nil || strings.HasSuffix(fn.Name.Name, "_HTTP_Handler") != (transport == "HTTP") || m[1] == "HealthService" {
				continue
			}
			op := operation{name: m[1] + "." + m[2], file: matrixModule + "/" + filepath.ToSlash(rel)}
			ast.Inspect(fn.Body, func(n ast.Node) bool {
				if call, ok := n.(*ast.CallExpr); ok {
					if sel, ok := call.Fun.(*ast.SelectorExpr); ok && sel.Sel.Name == m[2] {
						op.calls = append(op.calls, fset.Position(call.Pos()))
					}
				}
				return true
			})
			if len(op.calls) == 0 {
				return fmt.Errorf("%s: %s never calls the service", path, fn.Name.Name)
			}
			if !seen[op.name] {
				seen[op.name] = true
				ops = append(ops, op)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return ops
}

// coverage holds the executed blocks of coverage profiles by file.
type coverage map[string][]coverBlock

type coverBlock struct{ startLine, startCol, endLine, endCol int }

func (b coverBlock) contains(p token.Position) bool {
	after := p.Line > b.startLine || (p.Line == b.startLine && p.Column >= b.startCol)
	before := p.Line < b.endLine || (p.Line == b.endLine && p.Column <= b.endCol)
	return after && before
}

// reached reports whether an executed block holds any of the calls.
func (c coverage) reached(file string, calls []token.Position) bool {
	for _, b := range c[file] {
		for _, call := range calls {
			if b.contains(call) {
				return true
			}
		}
	}
	return false
}

// coverLine matches a profile line: file:start.col,end.col statements count.
var coverLine = regexp.MustCompile(`^(.+):(\d+)\.(\d+),(\d+)\.(\d+) \d+ (\d+)$`)

func readProfiles(t *testing.T, paths ...string) coverage {
	t.Helper()
	c := coverage{}
	for _, path := range paths {
		f, err := os.Open(path)
		if err != nil {
			t.Fatal(err)
		}
		scanner := bufio.NewScanner(f)
		for scanner.Scan() {
			m := coverLine.FindStringSubmatch(scanner.Text())
			if m == nil || m[6] == "0" {
				continue
			}
			var n [4]int
			for i := range n {
				n[i], _ = strconv.Atoi(m[i+2])
			}
			c[m[1]] = append(c[m[1]], coverBlock{n[0], n[1], n[2], n[3]})
		}
		err = scanner.Err()
		f.Close()
		if err != nil {
			t.Fatalf("read %s: %v", path, err)
		}
	}
	return c
}
