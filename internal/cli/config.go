package cli

import "github.com/spf13/cobra"

func newConfigCmd(app *App, opts *GlobalOptions) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "config",
		Short: "Inspect mia configuration",
	}
	cmd.AddCommand(newConfigGetCmd(app, opts))
	return cmd
}

func newConfigGetCmd(app *App, opts *GlobalOptions) *cobra.Command {
	return &cobra.Command{
		Use:   "get",
		Short: "Print the active config.yaml file path",
		Args:  cobra.NoArgs,
		RunE: func(_ *cobra.Command, _ []string) error {
			path, err := app.configStore().ResolvePath(opts.ConfigPath)
			if err != nil {
				return err
			}
			return app.formatter(opts).WriteConfigPath(path)
		},
	}
}
