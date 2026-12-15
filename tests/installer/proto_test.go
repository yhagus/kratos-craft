package installer_test

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/yhagus/kratos-craft/tests/support"
)

func TestGeneratedBindings(t *testing.T) {
	if testing.Short() {
		t.Skip("runs generation tools")
	}
	dir := filepath.Join(t.TempDir(), "accounts")
	if out, err := exec.Command(support.BuildInstaller(t), dir, "--module", "example.org/team/accounts/v2", "--yes", "--no-install", "--no-git").CombinedOutput(); err != nil {
		t.Fatalf("create: %v %s", err, out)
	}
	makeProject := func(wantSuccess bool, args ...string) string {
		t.Helper()
		cmd := exec.Command("make", args...)
		cmd.Dir = dir
		out, err := cmd.CombinedOutput()
		if (err == nil) != wantSuccess {
			t.Fatalf("make %v: %v %s", args, err, out)
		}
		return string(out)
	}
	spec, err := os.ReadFile(filepath.Join(dir, "internal/server/openapi.swagger.json"))
	if err != nil {
		t.Fatal(err)
	}
	var doc struct {
		Info struct{ Title, Version string }
	}
	if err := json.Unmarshal(spec, &doc); err != nil || doc.Info.Title != "Service API" || doc.Info.Version != "v1" {
		t.Fatalf("unexpected API documentation metadata: %+v (%v)", doc.Info, err)
	}
	makeProject(true, "proto-lint", "generate-check")
	baseline := filepath.Join(t.TempDir(), "baseline")
	if err := os.CopyFS(baseline, os.DirFS(dir)); err != nil {
		t.Fatal(err)
	}
	makeProject(true, "proto-breaking", "AGAINST="+baseline)
	definition := filepath.Join(dir, "api/health/v1/health.proto")
	source, err := os.ReadFile(definition)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(definition, []byte(strings.Replace(string(source), "string status", "bool status", 1)), 0644); err != nil {
		t.Fatal(err)
	}
	makeProject(false, "proto-breaking", "AGAINST="+baseline)
	if err := os.WriteFile(definition, source, 0644); err != nil {
		t.Fatal(err)
	}
	const missing = "api/health/v1/health_grpc.pb.go"
	const stale = "internal/server/openapi.swagger.json"
	const extra = "api/health/v1/obsolete.pb.go"
	if err := os.Remove(filepath.Join(dir, missing)); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{stale, extra} {
		if err := os.WriteFile(filepath.Join(dir, path), []byte("changed"), 0644); err != nil {
			t.Fatal(err)
		}
	}
	out := makeProject(false, "generate-check")
	for _, path := range []string{missing, stale, extra} {
		if !strings.Contains(out, path) {
			t.Errorf("missing diagnostic for %s: %s", path, out)
		}
	}
	if data, err := os.ReadFile(filepath.Join(dir, stale)); err != nil || string(data) != "changed" {
		t.Fatal("generate-check overwrote local changes")
	}
	if err := os.Remove(filepath.Join(dir, extra)); err != nil {
		t.Fatal(err)
	}
	makeProject(true, "generate")
	makeProject(true, "generate-check")
}

func TestTransportContract(t *testing.T) {
	if testing.Short() {
		t.Skip("generates contract fixture")
	}
	dir := filepath.Join(t.TempDir(), "contract")
	if out, err := exec.Command(support.BuildInstaller(t), dir, "--yes", "--no-install", "--no-git", "--module", "example.com/contract").CombinedOutput(); err != nil {
		t.Fatalf("create: %v %s", err, out)
	}
	if err := os.CopyFS(dir, os.DirFS("testdata/contract")); err != nil {
		t.Fatal(err)
	}
	for _, cmd := range []*exec.Cmd{exec.Command("make", "generate"), exec.Command("go", "test", "-mod=readonly", "-count=1", ".")} {
		cmd.Dir = dir
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("%v: %v %s", cmd, err, out)
		}
	}
}
