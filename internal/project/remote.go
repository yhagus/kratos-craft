package project

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// Remote returns the URL of the origin remote of the Git repository rooted
// at dir, or "" when dir is not such a repository or has no origin.
// Repositories that merely contain dir are ignored.
func Remote(dir string) string {
	abs, err := filepath.Abs(dir)
	if err != nil {
		return ""
	}
	if _, err := os.Stat(filepath.Join(abs, ".git")); err != nil {
		return ""
	}
	out, err := exec.Command("git", "-C", abs, "config", "--local", "--get", "remote.origin.url").Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}
