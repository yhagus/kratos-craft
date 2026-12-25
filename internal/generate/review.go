package generate

import (
	"fmt"
	"io"
	"maps"
	"slices"

	"github.com/yhagus/kratos-craft/internal/options"
	"github.com/yhagus/kratos-craft/internal/project"
)

// Review prints what creating p does: the files it writes and the commands it
// runs afterwards.
func Review(w io.Writer, p options.Project, files map[string][]byte) {
	for _, name := range slices.Sorted(maps.Keys(files)) {
		fmt.Fprintln(w, "  file", name)
	}
	if !p.NoInstall {
		for _, step := range project.Steps(p.Settings) {
			fmt.Fprintln(w, "  run", step)
		}
	}
	if project.SetsUpContainers(p.Settings) {
		fmt.Fprintln(w, " ", project.ContainerSetup)
	}
	if !p.NoGit {
		fmt.Fprintln(w, "  run git init if outside a repository")
	}
}
