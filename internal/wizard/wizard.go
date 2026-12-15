package wizard

import (
	"fmt"
	"net/url"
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

func Review(dir, module string, s options.Settings, answered func(string) bool) (options.Project, error) {
	input, closeTTY := terminal()
	defer closeTTY()
	if !term.IsTerminal(int(input.Fd())) {
		return options.Project{}, fmt.Errorf("use --yes to accept defaults without a terminal")
	}
	run := func(field huh.Field) error {
		return huh.NewForm(huh.NewGroup(field)).WithInput(input).WithOutput(os.Stdout).Run()
	}
	if dir == "" {
		dir = "."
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
	p, err := options.NewProject(dir, module)
	if err != nil {
		return options.Project{}, err
	}
	if !answered("transport") {
		var choices []huh.Option[string]
		for _, value := range options.Transports() {
			choices = append(choices, huh.NewOption(transportLabels[value], value))
		}
		if err := run(huh.NewSelect[string]().Title("Transport").Options(choices...).Value(&s.Transport)); err != nil {
			return options.Project{}, err
		}
	}
	if !answered("db") && !answered("orm") {
		var choices []huh.Option[options.Pairing]
		for _, value := range options.Pairings() {
			choices = append(choices, huh.NewOption(pairingLabels[value], value))
		}
		pairing := options.Pairing{DB: s.DB, ORM: s.ORM}
		if err := run(huh.NewSelect[options.Pairing]().Title("Database").Options(choices...).Value(&pairing)); err != nil {
			return options.Project{}, err
		}
		s.DB, s.ORM = pairing.DB, pairing.ORM
	}
	if !answered("pattern") {
		var choices []huh.Option[string]
		for _, value := range options.Patterns() {
			choices = append(choices, huh.NewOption(patternLabels[value], value))
		}
		if err := run(huh.NewSelect[string]().Title("Pattern").Options(choices...).Value(&s.Pattern)); err != nil {
			return options.Project{}, err
		}
	}
	if !answered("layout") {
		var choices []huh.Option[string]
		for _, value := range options.Layouts() {
			choices = append(choices, huh.NewOption(layoutLabels[value], value))
		}
		if err := run(huh.NewSelect[string]().Title("Layout").Options(choices...).Value(&s.Layout)); err != nil {
			return options.Project{}, err
		}
	}
	if !answered("dev-env") {
		var choices []huh.Option[string]
		for _, value := range options.DevEnvs() {
			choices = append(choices, huh.NewOption(devEnvLabels[value], value))
		}
		if err := run(huh.NewSelect[string]().Title("Development environment").Options(choices...).Value(&s.DevEnv)); err != nil {
			return options.Project{}, err
		}
	}
	if !answered("ci") {
		s.CI = options.CIFromRemote(project.Remote(p.Directory))
		var choices []huh.Option[string]
		for _, value := range options.CIs() {
			choices = append(choices, huh.NewOption(ciLabels[value], value))
		}
		if err := run(huh.NewSelect[string]().Title("CI provider").Options(choices...).Value(&s.CI)); err != nil {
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

// transportLabels describes each value of options.Transports.
var transportLabels = map[string]string{"both": "HTTP and gRPC", "http": "HTTP only"}

// pairingLabels describes each value of options.Pairings.
var pairingLabels = map[options.Pairing]string{
	{DB: "postgres", ORM: "gorm"}:        "PostgreSQL with GORM",
	{DB: "mysql", ORM: "gorm"}:           "MySQL with GORM",
	{DB: "postgres", ORM: "sqlc"}:        "PostgreSQL with sqlc",
	{DB: "mysql", ORM: "sqlc"}:           "MySQL with sqlc",
	{DB: "mongodb", ORM: "mongo-driver"}: "MongoDB with the official driver",
}

// patternLabels describes each value of options.Patterns.
var patternLabels = map[string]string{"standard": "Standard use cases", "cqrs": "CQRS command and query handlers"}

// layoutLabels describes each value of options.Layouts.
var layoutLabels = map[string]string{"layer": "Layer-first (biz, data, service)", "feature": "Feature-first (internal/user)"}

// devEnvLabels describes each value of options.DevEnvs.
var devEnvLabels = map[string]string{"local": "Local Go with Air", "docker": "Docker Compose with Air"}

// ciLabels describes each value of options.CIs.
var ciLabels = map[string]string{"github": "GitHub Actions", "gitlab": "GitLab CI/CD", "none": "No pipeline"}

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
	remote := project.Remote(dir)
	if remote == "" {
		return local
	}
	var path string
	if u, err := url.Parse(remote); err == nil && u.Hostname() != "" {
		path = u.Hostname() + u.Path
	} else if _, hostPath, ok := strings.Cut(remote, "@"); ok {
		path = strings.Replace(hostPath, ":", "/", 1)
	}
	path = strings.TrimSuffix(strings.TrimSuffix(path, "/"), ".git")
	if _, err := options.NewProject(dir, path); path != "" && err == nil {
		return path
	}
	return local
}
