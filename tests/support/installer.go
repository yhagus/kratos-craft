package support

import (
	"os"
	"os/exec"
	"path/filepath"
	"sync"
	"testing"
)

// The installer and the pristine MongoDB migration command have fixed build
// inputs within one test process. Only their executables are shared.
var installer, mongoMigrate binary

type binary struct {
	once   sync.Once
	dir    string
	err    error
	output []byte
}

func (b *binary) build(t testing.TB, dir, name, pkg string) string {
	t.Helper()
	b.once.Do(func() {
		b.dir, b.err = os.MkdirTemp("", "kratos-craft-bin-*")
		if b.err != nil {
			return
		}
		cmd := exec.Command("go", "build", "-o", filepath.Join(b.dir, name), pkg)
		cmd.Dir = dir
		b.output, b.err = cmd.CombinedOutput()
	})
	if b.err != nil {
		t.Fatalf("build %s: %v\n%s", pkg, b.err, b.output)
	}
	return filepath.Join(b.dir, name)
}

func BuildInstaller(t testing.TB) string {
	t.Helper()
	return installer.build(t, "", "kratos-craft.exe", "github.com/yhagus/kratos-craft/cmd/kratos-craft")
}

// BuildMongoMigrate takes an unedited example.org/ledger MongoDB project.
func BuildMongoMigrate(t testing.TB, dir string) string {
	t.Helper()
	return mongoMigrate.build(t, dir, "migrate.exe", "./cmd/migrate")
}

// CleanBinaries runs after the last test, including parallel subtests.
func CleanBinaries() {
	for _, b := range []*binary{&installer, &mongoMigrate} {
		if b.dir != "" {
			if err := os.RemoveAll(b.dir); err != nil {
				panic(err)
			}
		}
	}
}
