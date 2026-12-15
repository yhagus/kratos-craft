package cli

import (
	"fmt"

	"github.com/spf13/cobra"

	"github.com/yhagus/kratos-craft/internal/generate"
	"github.com/yhagus/kratos-craft/internal/options"
	"github.com/yhagus/kratos-craft/internal/project"
)

func NewCommand() *cobra.Command {
	var modulePath string
	cmd := &cobra.Command{
		Use:          "kratos-craft [directory]",
		Short:        "Create a standalone Kratos service",
		Args:         cobra.MaximumNArgs(1),
		SilenceUsage: true,
		RunE: func(cmd *cobra.Command, args []string) error {
			dir := "."
			if len(args) > 0 {
				dir = args[0]
			}
			opts, err := options.NewProject(dir, modulePath)
			if err != nil {
				return err
			}
			files, err := generate.Render(opts)
			if err != nil {
				return err
			}
			if err := project.Publish(opts.Directory, files); err != nil {
				return err
			}
			fmt.Fprintf(cmd.OutOrStdout(), "Created %s (module %s) in %s\n", opts.Name, opts.Module, opts.Directory)
			return nil
		},
	}
	cmd.Flags().StringVar(&modulePath, "module", "", "Go module path (defaults to directory name)")
	return cmd
}
