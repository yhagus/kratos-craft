//go:build unix

package installer_test

import (
	"fmt"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"go.yaml.in/yaml/v3"
)

// workflow is the part of a GitHub Actions workflow that decides what runs.
type workflow struct {
	Jobs map[string]workflowJob
}

type workflowJob struct {
	Needs    any
	Uses     string
	If       string
	Outputs  map[string]string
	Strategy struct{ Matrix map[string][]string }
	Steps    []workflowStep
}

type workflowStep struct {
	ID, If, Uses, Run string
}

func readWorkflow(t *testing.T, name string) workflow {
	t.Helper()
	body := projectFile(t, repoRoot(t), filepath.Join(".github/workflows", name))
	if strings.Contains(body, "continue-on-error") {
		t.Errorf("%s lets a failed job or step pass", name)
	}
	var w workflow
	if err := yaml.Unmarshal([]byte(body), &w); err != nil {
		t.Fatalf("%s: %v", name, err)
	}
	return w
}

// commands returns the make commands of the job's steps, once for each value
// of its matrix. Steps for which skip returns true are left out.
func (j workflowJob) commands(skip func(workflowStep) bool) []string {
	var commands []string
	for _, step := range j.Steps {
		if skip(step) || !strings.Contains(step.Run, "make ") {
			continue
		}
		expanded := []string{step.Run}
		for key, values := range j.Strategy.Matrix {
			var next []string
			for _, command := range expanded {
				for _, value := range values {
					next = append(next, strings.ReplaceAll(command, "${{ matrix."+key+" }}", value))
				}
			}
			expanded = next
		}
		commands = append(commands, expanded...)
	}
	return commands
}

// goTestCall is a go test command that a Make target runs.
type goTestCall struct {
	gate, matrix, shard string
	args                []string
}

func (c goTestCall) option(name string) string {
	if i := slices.Index(c.args, name); i >= 0 && i+1 < len(c.args) {
		return c.args[i+1]
	}
	return ""
}

// recordGoTest runs a workflow command from the repository root with a
// stand-in for go, and returns the go test commands that reach it.
func recordGoTest(t *testing.T, command string) []goTestCall {
	t.Helper()
	calls := filepath.Join(t.TempDir(), "calls")
	bin := standIns(t, map[string]string{"go": `[ "$1" = test ] || exit 0
printf '%s\n' "$KRATOS_CRAFT_GATE" "$KRATOS_CRAFT_MATRIX" "$KRATOS_CRAFT_MATRIX_SHARD" "$@" END >>"$CALLS"`})
	cmd := exec.Command("sh", "-c", command)
	cmd.Dir = repoRoot(t)
	cmd.Env = append(os.Environ(), "PATH="+bin+":"+os.Getenv("PATH"), "CALLS="+calls, gateEnv+"=", matrixEnv+"=", matrixShardEnv+"=")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%s: %v %s", command, err, out)
	}
	var recorded []goTestCall
	for call := range strings.SplitSeq(strings.TrimSuffix(projectFile(t, filepath.Dir(calls), "calls"), "END\n"), "END\n") {
		lines := strings.Split(strings.TrimSuffix(call, "\n"), "\n")
		recorded = append(recorded, goTestCall{gate: lines[0], matrix: lines[1], shard: lines[2], args: lines[3:]})
	}
	return recorded
}

// listTests returns the tests of the packages that a pattern matches, and
// keeps them in known.
func listTests(t *testing.T, known map[string][]string, packages string) []string {
	t.Helper()
	if names, ok := known[packages]; ok {
		return names
	}
	cmd := exec.Command("go", "test", "-list", ".", packages)
	cmd.Dir = repoRoot(t)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("list the tests of %s: %v %s", packages, err, out)
	}
	names := regexp.MustCompile(`(?m)^Test\w+$`).FindAllString(string(out), -1)
	if len(names) == 0 {
		t.Fatalf("%s has no tests: %s", packages, out)
	}
	known[packages] = names
	return names
}

// selects reports whether go test runs the top-level test name.
func (c goTestCall) selects(t *testing.T, name string) bool {
	t.Helper()
	matches := func(pattern string) bool {
		return pattern != "" && regexp.MustCompile(pattern).MatchString(name)
	}
	return (c.option("-run") == "" || matches(c.option("-run"))) && !matches(c.option("-skip"))
}

// needWebTools are the tests that run the web package with the pinned tools.
var needWebTools = []string{"TestBrowserSuite", "TestGeneratedWebTypes", "TestLocalDevelopment", "TestOptionalProjects", "TestWebPackageBuilds"}

// The jobs of the release gate together run every test of the installer once,
// or every shard of it once: from an empty test cache and in the mode in which
// a missing tool fails. A new test that no job selects fails here. A tagged
// release checks the archives it publishes, a manual gate builds its own.
func TestReleaseGateRunsEveryTest(t *testing.T) {
	gate, release := readWorkflow(t, "release-gate.yml"), readWorkflow(t, "release.yml")
	known := map[string][]string{}
	// The same command reaches the same Make target for both release paths.
	recorded := map[string][]goTestCall{}
	all := listTests(t, known, "./...")
	tagged := maps.Clone(gate.Jobs)
	tagged["publish"] = release.Jobs["publish"]
	for name, jobs := range map[string]struct {
		jobs map[string]workflowJob
		skip func(workflowStep) bool
	}{
		"manual gate":    {gate.Jobs, func(workflowStep) bool { return false }},
		"tagged release": {tagged, func(s workflowStep) bool { return s.If != "" }},
	} {
		t.Run(name, func(t *testing.T) {
			// shards lists the parts of each test that the jobs run.
			shards := map[string][]string{}
			for id, job := range jobs.jobs {
				installsWebTools := slices.ContainsFunc(job.Steps, func(s workflowStep) bool { return s.Uses == "./.github/actions/web-tools" })
				for _, command := range job.commands(jobs.skip) {
					calls, ok := recorded[command]
					if !ok {
						calls = recordGoTest(t, command)
						recorded[command] = calls
					}
					for _, call := range calls {
						if call.gate == "" || !slices.Contains(call.args, "-count=1") {
							t.Errorf("job %s: %q can skip a test or reuse an earlier result: %q", id, command, call.args)
						}
						for _, test := range listTests(t, known, call.args[len(call.args)-1]) {
							if !call.selects(t, test) {
								continue
							}
							shards[test] = append(shards[test], call.shard)
							if test == "TestApplicationMatrix" && call.matrix != "full" {
								t.Errorf("job %s runs the %q application matrix, want full", id, call.matrix)
							}
							if slices.Contains(needWebTools, test) && !installsWebTools {
								t.Errorf("job %s runs %s without the web tools", id, test)
							}
						}
					}
				}
			}
			for _, test := range all {
				got := shards[test]
				slices.Sort(got)
				var want []string
				if len(got) > 0 && got[0] != "" {
					for i := range len(got) {
						want = append(want, fmt.Sprintf("%d/%d", i, len(got)))
					}
					slices.Sort(want)
				} else {
					want = []string{""}
				}
				if !slices.Equal(got, want) {
					t.Errorf("the jobs run %s in the parts %q, want %q", test, got, want)
				}
			}
		})
	}
}

// Publishing waits for the whole gate, unless gate-passed.sh reports that the
// commit passed it before, and nothing turns a failed job into a passed one.
func TestFailedGateBlocksRelease(t *testing.T) {
	gate, release := readWorkflow(t, "release-gate.yml"), readWorkflow(t, "release.yml")
	notes, caller, publish := release.Jobs["notes"], release.Jobs["gate"], release.Jobs["publish"]
	lookup := slices.IndexFunc(notes.Steps, func(s workflowStep) bool { return s.ID == "gate" })
	if lookup < 0 || notes.Steps[lookup].If != "" || !strings.HasPrefix(notes.Steps[lookup].Run, "scripts/gate-passed.sh \"$(git rev-parse HEAD)\" ") {
		t.Errorf("no step of the notes job looks up the gate of the tagged commit: %+v", notes.Steps)
	}
	if got := notes.Outputs["gate-passed"]; got != "${{ steps.gate.outputs.passed }}" {
		t.Errorf("the notes job reports the gate as %q", got)
	}
	if caller.Uses != "./.github/workflows/release-gate.yml" || caller.If != "needs.notes.outputs.gate-passed != 'true'" {
		t.Errorf("the gate job runs %q if %q", caller.Uses, caller.If)
	}
	const passed = "!cancelled() && needs.notes.result == 'success' && (needs.gate.result == 'success' || (needs.gate.result == 'skipped' && needs.notes.outputs.gate-passed == 'true'))"
	if needs, got := fmt.Sprint(publish.Needs), strings.Join(strings.Fields(publish.If), " "); needs != "[notes gate]" || got != passed {
		t.Errorf("publish needs %s if %q, want a gate that passed", needs, got)
	}
	for id, job := range gate.Jobs {
		if job.If != "" {
			t.Errorf("job %s of the gate runs only if %s", id, job.If)
		}
		for _, step := range job.Steps {
			// Tagged releases run this step on the published archives instead.
			if step.If != "" && step.Run != "make test-archives" {
				t.Errorf("job %s of the gate runs %q only if %s", id, step.Run, step.If)
			}
			// A pipe or a second command could hide the exit code of make.
			if step.Run != "" && (!strings.HasPrefix(step.Run, "make ") || strings.ContainsAny(step.Run, "|&;\n")) {
				t.Errorf("job %s of the gate runs %q, want one make command", id, step.Run)
			}
		}
	}
}

// A release skips the gate only when the latest one for its exact commit
// passed. Any other answer, or none, makes the release run the gate.
func TestGatePassedForCommit(t *testing.T) {
	const commit, other = "64d66b473809e31d4c5e029f5f32e6188ac09bd1", "48f9aac000000000000000000000000000000000"
	for name, tc := range map[string]struct {
		// gh answers the lookup with the commit and result of the latest gate.
		gh   string
		want string
	}{
		"passed":                    {"echo " + commit + " success", "passed=true\n"},
		"failed":                    {"echo " + commit + " failure", "passed=false\n"},
		"cancelled":                 {"echo " + commit + " cancelled", "passed=false\n"},
		"still running":             {"echo " + commit + " null", "passed=false\n"},
		"never started":             {"echo null null", "passed=false\n"},
		"passed for another commit": {"echo " + other + " success", "passed=false\n"},
		"no answer":                 {":", "passed=false\n"},
		"lookup failed":             {"echo " + commit + " success; exit 1", "passed=false\n"},
	} {
		t.Run(name, func(t *testing.T) {
			bin := standIns(t, map[string]string{"gh": `case "$*" in *"head_sha=` + commit + `"*) ;; *) exit 1 ;; esac
` + tc.gh})
			cmd := exec.Command("sh", filepath.Join(repoRoot(t), "scripts", "gate-passed.sh"), commit)
			cmd.Env = append(os.Environ(), "PATH="+bin+":"+os.Getenv("PATH"))
			if out, err := cmd.Output(); err != nil || string(out) != tc.want {
				t.Errorf("gate-passed.sh = %q, %v, want %q", out, err, tc.want)
			}
		})
	}
	if out, err := exec.Command("sh", filepath.Join(repoRoot(t), "scripts", "gate-passed.sh"), "").Output(); err == nil {
		t.Errorf("gate-passed.sh without a commit = %q, want an error", out)
	}
}

// Without the pinned Node.js, the targets of the gate that cover the web
// application fail and name it, although the same tests skip elsewhere.
func TestReleaseGateNeedsWebTools(t *testing.T) {
	node, _ := webPins(t)
	env := append(os.Environ(), "PATH="+linkTools(t))
	for target, test := range map[string]string{"test-web": "TestWebPackageBuilds", "test-browser": "TestBrowserSuite", "test-options": "TestOptionalProjects"} {
		cmd := exec.Command("make", target)
		cmd.Dir, cmd.Env = repoRoot(t), env
		out, err := cmd.CombinedOutput()
		if err == nil || !strings.Contains(string(out), "--- FAIL: "+test) || !strings.Contains(string(out), "node v"+node) {
			t.Errorf("make %s without Node.js: %v %s", target, err, out)
		}
	}
	cmd := exec.Command("go", "test", "-count=1", "-v", "-run", "^TestBrowserSuite$", "./tests/installer")
	cmd.Dir, cmd.Env = repoRoot(t), append(env, gateEnv+"=")
	if out, err := cmd.CombinedOutput(); err != nil || !strings.Contains(string(out), "--- SKIP: TestBrowserSuite") {
		t.Errorf("go test without Node.js: %v %s", err, out)
	}
}
