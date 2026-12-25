package wizard

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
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

// path is a way through the wizard. A question lists the paths that ask it.
type path int

const (
	recommended path = 1 << iota
	customize
)

// question asks for one setting on the given paths.
type question struct {
	paths path
	// ask is nil when a flag or preset leaves nothing to choose.
	ask func() error
}

// asker builds the questions that answered leaves open and asks them with run.
type asker struct {
	run      func(huh.Field) error
	answered func(string) bool
}

// questions lists what the wizard can ask about s, in order.
func (a asker) questions(s *options.Settings) []question {
	var db, orm string
	pairingTitle := "Database"
	if a.answered("orm") {
		orm = s.ORM
	}
	if a.answered("db") {
		db, pairingTitle = s.DB, "Database access option"
	}
	return []question{
		{recommended | customize, a.selection("type", "What would you like to build?", options.TypeChoices(), &s.Type)},
		{customize, a.selection("transport", "Transport", options.TransportChoices(), &s.Transport)},
		{recommended, a.pairing("Database", options.DatabaseChoices(db, orm), s)},
		{customize, a.pairing(pairingTitle, options.CompatiblePairings(db, orm), s)},
		{customize, a.selection("pattern", "Pattern", options.PatternChoices(), &s.Pattern)},
		{customize, a.selection("layout", "Layout", options.LayoutChoices(), &s.Layout)},
		{customize, a.selection("dev-env", "Development environment", options.DevEnvChoices(), &s.DevEnv)},
		{customize, a.selection("ci", "CI provider", options.CIChoices(), &s.CI)},
		{customize, a.optIn("unit-tests", "Add unit tests?", &s.UnitTests)},
		{recommended | customize, a.selection("guide", "Project Guide", options.GuideChoices(), &s.Guide)},
		{customize, a.optOut("no-email-verification", "Require email verification?", &s.NoEmailVerification)},
		{customize, a.optOut("no-csrf", "Enable CSRF checks?", &s.NoCSRF)},
		{customize, a.optOut("no-install", "Install dependencies?", &s.NoInstall)},
		{customize, a.optOut("no-git", "Initialize Git?", &s.NoGit)},
	}
}

// selection asks for one of choices, or is nil when flag is answered.
func (a asker) selection(flag, title string, choices []options.Choice[string], value *string) func() error {
	if a.answered(flag) {
		return nil
	}
	return func() error { return choose(a.run, title, choices, value) }
}

// pairing asks for the database and access option of s, or is nil when the
// answers leave a single choice, which s already holds.
func (a asker) pairing(title string, choices []options.Choice[options.Pairing], s *options.Settings) func() error {
	if len(choices) < 2 {
		return nil
	}
	return func() error {
		pairing := options.Pairing{DB: s.DB, ORM: s.ORM}
		if err := choose(a.run, title, choices, &pairing); err != nil {
			return err
		}
		s.DB, s.ORM = pairing.DB, pairing.ORM
		return nil
	}
}

// optIn asks whether to add what flag turns on, or is nil when flag is
// answered.
func (a asker) optIn(flag, title string, add *bool) func() error {
	if a.answered(flag) {
		return nil
	}
	return func() error { return a.run(huh.NewConfirm().Title(title).Value(add)) }
}

// optOut asks whether to keep what a --no-* flag turns off, or is nil when
// flag is answered.
func (a asker) optOut(flag, title string, skip *bool) func() error {
	if a.answered(flag) {
		return nil
	}
	return func() error {
		enabled := !*skip
		if err := a.run(huh.NewConfirm().Title(title).Value(&enabled)); err != nil {
			return err
		}
		*skip = !enabled
		return nil
	}
}

// settings asks which path to take, unless only one has anything to ask, and
// then the open questions on it, starting from s.
func (a asker) settings(s options.Settings) (options.Settings, error) {
	questions := a.questions(&s)
	chosen := recommended
	if slices.ContainsFunc(questions, func(q question) bool { return q.ask != nil && q.paths&recommended == 0 }) {
		if err := choose(a.run, "How do you want to set up the project?", []options.Choice[path]{
			{Value: recommended, Label: "Recommended settings"},
			{Value: customize, Label: "Customize everything"},
		}, &chosen); err != nil {
			return options.Settings{}, err
		}
	}
	for _, q := range questions {
		if q.ask == nil || q.paths&chosen == 0 {
			continue
		}
		if err := q.ask(); err != nil {
			return options.Settings{}, err
		}
	}
	return s, nil
}

// Review asks for the settings that the flags left open, starting from s,
// shows the files p would get, and returns p with its settings once the user
// confirms creation. s must hold a supported pairing for any answered
// database or access option.
func Review(p options.Project, s options.Settings, answered func(string) bool) (options.Project, error) {
	run, closeTTY, err := prompter()
	if err != nil {
		return options.Project{}, err
	}
	defer closeTTY()
	if p.Settings, err = (asker{run, answered}).settings(s); err != nil {
		return options.Project{}, err
	}
	fmt.Printf("Review %s (module %s) in %s\n%s\n", p.Name, p.Module, p.Directory, p.Summary())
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
