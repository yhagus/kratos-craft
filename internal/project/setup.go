package project

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"

	"github.com/yhagus/kratos-craft/internal/options"
)

func Setup(p options.Project) error {
	var failure error
	if !p.NoInstall {
		cmd := exec.Command("go", "mod", "download")
		cmd.Dir = p.Directory
		cmd.Env = append(os.Environ(), "GOWORK=off")
		if err := cmd.Run(); err != nil {
			failure = fmt.Errorf("dependency download failed. Source is complete. Check Go and network access, then run go mod download in %s", p.Directory)
		}
	}
	if !p.NoGit && !inRepository(p.Directory) {
		if err := exec.Command("git", "-C", p.Directory, "init").Run(); err != nil {
			failure = errors.Join(failure, fmt.Errorf("Git setup failed. Run git init in %s", p.Directory))
		}
	}
	return failure
}

func inRepository(dir string) bool {
	if exec.Command("git", "-C", dir, "rev-parse", "--git-dir").Run() == nil {
		return true
	}
	// A repository may be unreadable or owned by another account.
	for {
		if _, err := os.Lstat(filepath.Join(dir, ".git")); !os.IsNotExist(err) {
			return true
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return false
		}
		dir = parent
	}
}
