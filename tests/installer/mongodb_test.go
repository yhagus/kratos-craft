package installer_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/yhagus/kratos-craft/tests/support"
)

// Selecting MongoDB picks its only access option, the official driver. The
// project ships a single-node replica set, Go migrations with history and
// MongoDB settings, compiles with its feature suite from the shared
// checksums, and serves liveness while its database is unreachable.
func TestMongoDBProject(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "ledger")
	out, err := exec.Command(support.BuildInstaller(t), dir, "--yes", "--no-git", "--no-install", "--module", "example.org/ledger", "--db", "mongodb").CombinedOutput()
	if err != nil {
		t.Fatalf("create: %v\n%s", err, out)
	}
	if !strings.Contains(string(out), "db=mongodb orm=mongo-driver") {
		t.Errorf("review lacks db=mongodb orm=mongo-driver: %s", out)
	}
	for name, want := range map[string]string{
		"compose.yaml":                     "--replSet",
		".env.example":                     "DB_ADDR=127.0.0.1:27017",
		"configs/config.yaml":              `DB_ADDR: "127.0.0.1:27017"`,
		"README.md":                        "## MongoDB",
		"go.mod":                           "go.mongodb.org/mongo-driver/v2",
		"migrations/00001_roles.go":        "package migrations",
		"migrations/00007_audit_events.go": "audit_events",
	} {
		data, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil || !strings.Contains(string(data), want) {
			t.Errorf("%s: %v, want %q in\n%s", name, err, want, data)
		}
	}
	for name, unwanted := range map[string]string{"compose.yaml": "postgres", "go.mod": "gorm.io", "README.md": "PostgreSQL"} {
		data, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil || strings.Contains(string(data), unwanted) {
			t.Errorf("%s mentions %s: %v", name, unwanted, err)
		}
	}
	if matches, _ := filepath.Glob(filepath.Join(dir, "migrations", "*.sql")); len(matches) > 0 {
		t.Errorf("SQL migrations shipped: %v", matches)
	}
	checkOffline(t, dir)
}
