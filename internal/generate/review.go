package generate

import (
	"fmt"
	"io"
	"maps"
	"slices"

	"github.com/yhagus/kratos-craft/internal/options"
)

func Review(w io.Writer, p options.Project, files map[string][]byte) {
	for _, name := range slices.Sorted(maps.Keys(files)) {
		fmt.Fprintln(w, "  file", name)
	}
	if !p.NoInstall {
		fmt.Fprintln(w, "  run go mod download")
	}
	if !p.NoGit {
		fmt.Fprintln(w, "  run git init if outside a repository")
	}
}
