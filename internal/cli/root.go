package cli

import (
	"fmt"
	"io"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"

	"github.com/yhagus/kratos-craft/internal/generate"
	"github.com/yhagus/kratos-craft/internal/options"
	"github.com/yhagus/kratos-craft/internal/project"
	"github.com/yhagus/kratos-craft/internal/wizard"
)

func NewCommand() *cobra.Command {
	version := installedVersion()
	var modulePath, config string
	answers := pflag.NewFlagSet("answers", pflag.ContinueOnError)
	var yes, dryRun, force bool
	settings := options.Defaults()
	cmd := &cobra.Command{
		Version:      version,
		Use:          "kratos-craft [directory]",
		Short:        "Create a standalone Kratos service",
		Args:         cobra.MaximumNArgs(1),
		SilenceUsage: true,
		RunE: func(cmd *cobra.Command, args []string) error {
			if cmd.Flags().Changed("config") {
				if err := applyPreset(config, answers); err != nil {
					return err
				}
			}
			interactive := !yes && !dryRun
			// One half of the persistence pairing selects its default
			// counterpart. Validate rejects a half that has none.
			var pairings []options.Choice[options.Pairing]
			switch db, orm := answers.Changed("db"), answers.Changed("orm"); {
			case db && !orm:
				pairings = options.CompatiblePairings(settings.DB, "")
			case orm && !db && interactive:
				// Unattended runs keep the default database instead.
				pairings = options.CompatiblePairings("", settings.ORM)
			}
			if len(pairings) > 0 {
				settings.DB, settings.ORM = pairings[0].Value.DB, pairings[0].Value.ORM
			}
			if answers.Changed("module") && modulePath == "" {
				return fmt.Errorf("--module cannot be empty")
			}
			if err := settings.Validate(); err != nil {
				return err
			}
			var dir string
			if len(args) > 0 {
				dir = args[0]
			}
			var opts options.Project
			var err error
			if interactive {
				opts, err = wizard.Locate(dir, modulePath, answers.Changed)
			} else {
				opts, err = options.NewProject(dir, modulePath)
			}
			if err != nil {
				return err
			}
			if !answers.Changed("ci") {
				// The wizard offers the inferred provider as its default.
				settings.CI = options.CIFromRemote(project.Remote(opts.Directory))
			}
			if interactive {
				if opts, err = wizard.Review(opts, settings, answers.Changed); err != nil {
					return err
				}
			} else {
				opts.Settings = settings
				fmt.Fprintln(cmd.OutOrStdout(), opts.Settings.Summary())
			}
			opts.InstallerVersion = version
			files, err := generate.Render(opts)
			if err != nil {
				return err
			}
			if dryRun {
				fmt.Fprintf(cmd.OutOrStdout(), "Dry run for %s (module %s) in %s\n", opts.Name, opts.Module, opts.Directory)
				generate.Review(cmd.OutOrStdout(), opts, files)
				return nil
			}
			if example, ok := files[".env.example"]; ok {
				files[".env"] = generate.LocalEnvironment(example)
			}
			var confirm func([]string) error
			if interactive {
				confirm = wizard.ConfirmOverwrite
			}
			if err := project.Publish(opts.Directory, files, force, confirm); err != nil {
				return err
			}
			fmt.Fprintf(cmd.OutOrStdout(), "Created %s (module %s) in %s\n", opts.Name, opts.Module, opts.Directory)
			failures := project.Setup(cmd.OutOrStdout(), opts)
			for _, failure := range failures {
				fmt.Fprintln(cmd.ErrOrStderr(), failure)
			}
			printNextSteps(cmd.OutOrStdout(), opts, failures)
			fmt.Fprintln(cmd.OutOrStdout(), "See README.md for setup and health checks.")
			if len(failures) > 0 {
				return fmt.Errorf("setup is incomplete, but the source in %s is complete: recover as described above, without creating it again", opts.Directory)
			}
			return nil
		},
	}
	answers.StringVar(&modulePath, "module", "", "Go module path (defaults to directory name)")
	answers.StringVar(&settings.Type, "type", settings.Type, "Project type: api or fullstack, which adds a web application in web/")
	answers.StringVar(&settings.Transport, "transport", settings.Transport, "Transport")
	answers.StringVar(&settings.DB, "db", settings.DB, "Database")
	answers.StringVar(&settings.ORM, "orm", settings.ORM, "Database access option")
	answers.StringVar(&settings.Pattern, "pattern", settings.Pattern, "Application pattern")
	answers.StringVar(&settings.Layout, "layout", settings.Layout, "Package layout")
	answers.StringVar(&settings.DevEnv, "dev-env", settings.DevEnv, "Development environment")
	answers.StringVar(&settings.CI, "ci", settings.CI, "CI provider: github, gitlab or none (inferred from the target's Git remote)")
	answers.BoolVar(&settings.UnitTests, "unit-tests", settings.UnitTests, "Add unit tests to the feature tests")
	answers.StringVar(&settings.Guide, "guide", settings.Guide, "Project Guide: none or claude-code, which adds AGENTS.md, CLAUDE.md and .claude/")
	answers.BoolVar(&settings.NoCSRF, "no-csrf", false, "Disable CSRF checks by default")
	answers.BoolVar(&settings.NoEmailVerification, "no-email-verification", false, "Disable email verification by default")
	flags := cmd.Flags()
	flags.StringVar(&config, "config", "", "Read project answers from a YAML preset")
	flags.BoolVar(&yes, "yes", false, "Accept defaults for unanswered questions")
	answers.BoolVar(&settings.NoGit, "no-git", false, "Skip Git initialization")
	answers.BoolVar(&settings.NoInstall, "no-install", false, "Skip dependency installation")
	flags.BoolVar(&dryRun, "dry-run", false, "Show the plan without writing")
	flags.BoolVar(&force, "force", false, "Allow a non-empty directory without authorizing overwrites")
	flags.AddFlagSet(answers)
	return cmd
}

// printNextSteps prints the commands that take a new project to running
// applications, starting with the dependency steps that were skipped or failed.
func printNextSteps(w io.Writer, p options.Project, failures []*project.Failure) {
	var pending []project.Step
	if p.NoInstall {
		pending = project.Steps(p.Settings)
	}
	for _, failure := range failures {
		if failure.Step != nil {
			pending = append(pending, *failure.Step)
		}
	}
	fmt.Fprintln(w, "From the project directory:")
	for _, step := range quickStart(p.Settings, pending) {
		fmt.Fprintln(w, "  "+step)
	}
	if !p.Fullstack() {
		return
	}
	if p.DevEnv == "docker" {
		// Compose runs the API alone, so the web application runs on the host.
		fmt.Fprintln(w, "From web/, with the Node.js and pnpm versions web/README.md names:")
		for _, step := range []string{"pnpm install --frozen-lockfile", "pnpm dev"} {
			fmt.Fprintln(w, "  "+step)
		}
		return
	}
	for _, step := range pending {
		if step.Dir != "web" {
			continue
		}
		needs := "the versions web/README.md names"
		if tools, err := step.Tools(p.Directory); err == nil {
			needs = fmt.Sprintf("%s and %s", tools[0], tools[1])
		}
		fmt.Fprintf(w, "Install the web dependencies with %s. Until then, make dev-api starts the API alone.\n", needs)
	}
	fmt.Fprintln(w, "make dev starts the API on http://localhost:8000 and the web application on http://localhost:3000.")
	fmt.Fprintln(w, "make dev-api and make dev-web start one of them.")
}

// quickStart lists the commands that take a new project to a running service
// in the selected development environment, after the pending dependency steps.
// Keep it in step with README.md.tmpl.
func quickStart(s options.Settings, pending []project.Step) []string {
	if s.DevEnv == "docker" {
		// Compose builds the application container, which downloads modules.
		return []string{
			"docker compose up -d --wait",
			"docker compose exec app make db-migrate",
			"docker compose exec app make db-seed",
			"docker compose logs -f app",
		}
	}
	var steps []string
	for _, step := range pending {
		steps = append(steps, step.ShellCommand())
	}
	return append(steps, "docker compose up -d --wait", "make db-migrate", "make db-seed", "make dev")
}
