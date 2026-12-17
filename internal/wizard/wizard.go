package wizard

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"charm.land/huh/v2"
	"golang.org/x/term"

	"github.com/yhagus/kratos-craft/internal/generate"
	"github.com/yhagus/kratos-craft/internal/options"
	"github.com/yhagus/kratos-craft/internal/project"
)

func terminal() (*os.File, func()) {
	input := os.Stdin
	if !term.IsTerminal(int(input.Fd())) && term.IsTerminal(int(os.Stdout.Fd())) {
		// A piped shell installer leaves the script on stdin.
		if tty, err := os.OpenFile("/dev/tty", os.O_RDWR, 0); err == nil {
			return tty, func() { tty.Close() }
		}
	}
	return input, func() {}
}

func ConfirmOverwrite(names []string) error {
	input, closeTTY := terminal()
	defer closeTTY()
	fmt.Println("Existing files:", strings.Join(names, ", "))
	var overwrite bool
	field := huh.NewConfirm().Title("Overwrite existing files?").Value(&overwrite)
	if err := huh.NewForm(huh.NewGroup(field)).WithInput(input).WithOutput(os.Stdout).Run(); err != nil {
		return err
	}
	if !overwrite {
		return fmt.Errorf("overwrite cancelled")
	}
	return nil
}

// prompter opens the terminal for a run of questions and returns a function
// that asks one, and the cleanup the caller owes. It fails without a terminal.
func prompter() (run func(huh.Field) error, closeTTY func(), err error) {
	input, closeTTY := terminal()
	if !term.IsTerminal(int(input.Fd())) {
		closeTTY()
		return nil, nil, fmt.Errorf("use --yes to accept defaults without a terminal")
	}
	run = func(field huh.Field) error {
		return huh.NewForm(huh.NewGroup(field)).WithInput(input).WithOutput(os.Stdout).Run()
	}
	return run, closeTTY, nil
}

// Locate asks for the project directory and module path that the flags left
// open, and returns the project they name, without settings.
func Locate(dir, module string, answered func(string) bool) (options.Project, error) {
	run, closeTTY, err := prompter()
	if err != nil {
		return options.Project{}, err
	}
	defer closeTTY()
	if dir == "" {
		dir = "kratos-api"
		if err := run(huh.NewInput().Title("Project directory").Value(&dir).Validate(required)); err != nil {
			return options.Project{}, err
		}
	}
	if !answered("module") {
		module = suggestModule(dir)
		if err := run(huh.NewInput().Title("Module path").Value(&module).Validate(func(value string) error {
			if err := required(value); err != nil {
				return err
			}
			_, err := options.NewProject(dir, value)
			return err
		})); err != nil {
			return options.Project{}, err
		}
	}
	return options.NewProject(dir, module)
}

// Review asks for the settings that the flags left open, starting from s,
// shows the files p would get, and returns p with its settings once the user
// confirms creation.
func Review(p options.Project, s options.Settings, answered func(string) bool) (options.Project, error) {
	run, closeTTY, err := prompter()
	if err != nil {
		return options.Project{}, err
	}
	defer closeTTY()
	if !answered("transport") {
		if err := choose(run, "Transport", options.TransportChoices(), &s.Transport); err != nil {
			return options.Project{}, err
		}
	}
	if !answered("db") && !answered("orm") {
		pairing := options.Pairing{DB: s.DB, ORM: s.ORM}
		if err := choose(run, "Database", options.PairingChoices(), &pairing); err != nil {
			return options.Project{}, err
		}
		s.DB, s.ORM = pairing.DB, pairing.ORM
	}
	if !answered("pattern") {
		if err := choose(run, "Pattern", options.PatternChoices(), &s.Pattern); err != nil {
			return options.Project{}, err
		}
	}
	if !answered("layout") {
		if err := choose(run, "Layout", options.LayoutChoices(), &s.Layout); err != nil {
			return options.Project{}, err
		}
	}
	if !answered("dev-env") {
		if err := choose(run, "Development environment", options.DevEnvChoices(), &s.DevEnv); err != nil {
			return options.Project{}, err
		}
	}
	if !answered("ci") {
		if err := choose(run, "CI provider", options.CIChoices(), &s.CI); err != nil {
			return options.Project{}, err
		}
	}
	for _, q := range []struct {
		flag, title string
		skip        *bool
	}{
		{"no-email-verification", "Require email verification?", &s.NoEmailVerification},
		{"no-csrf", "Enable CSRF checks?", &s.NoCSRF},
		{"no-install", "Install dependencies?", &s.NoInstall},
		{"no-git", "Initialize Git?", &s.NoGit},
	} {
		if answered(q.flag) {
			continue
		}
		enabled := !*q.skip
		if err := run(huh.NewConfirm().Title(q.title).Value(&enabled)); err != nil {
			return options.Project{}, err
		}
		*q.skip = !enabled
	}
	p.Settings = s
	fmt.Printf("Review %s (module %s) in %s\n%s\n", p.Name, p.Module, p.Directory, s.Summary())
	files, err := generate.Render(p)
	if err != nil {
		return options.Project{}, err
	}
	generate.Review(os.Stdout, p, files)
	var create bool
	if err := run(huh.NewConfirm().Title("Create project?").Value(&create)); err != nil {
		return options.Project{}, err
	}
	if !create {
		return options.Project{}, fmt.Errorf("creation cancelled")
	}
	return p, nil
}

// choose asks for one of choices under title, starting from *value.
func choose[T comparable](run func(huh.Field) error, title string, choices []options.Choice[T], value *T) error {
	opts := make([]huh.Option[T], len(choices))
	for i, c := range choices {
		opts[i] = huh.NewOption(c.Label, c.Value)
	}
	return run(huh.NewSelect[T]().Title(title).Options(opts...).Value(value))
}

func required(value string) error {
	if strings.TrimSpace(value) == "" {
		return fmt.Errorf("a value is required")
	}
	return nil
}

func suggestModule(dir string) string {
	local := filepath.Base(dir)
	if abs, err := filepath.Abs(dir); err == nil {
		local = filepath.Base(abs)
	}
	path := options.ModuleFromRemote(project.Remote(dir))
	if _, err := options.NewProject(dir, path); path != "" && err == nil {
		return path
	}
	return local
}
