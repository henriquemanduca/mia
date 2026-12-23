package cli

import (
	"fmt"

	"github.com/spf13/cobra"

	"github.com/henriquemanduca/mia/internal/config"
	"github.com/henriquemanduca/mia/internal/domain"
)

func newInitCmd(app *App, opts *GlobalOptions) *cobra.Command {
	var (
		createProject bool
		name          string
		description   string
		force         bool
		offline       bool
	)

	cmd := &cobra.Command{
		Use:   "init <slug>",
		Short: "Bind the current directory to a project via .mia.yaml",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			slug := args[0]
			if err := domain.ValidateSlug(slug); err != nil {
				return err
			}

			if !offline {
				client, _, err := app.newAuthenticatedClient(cmd.Context(), opts)
				if err != nil {
					return err
				}
				_, err = client.GetProjectBySlug(cmd.Context(), slug)
				if err != nil {
					if domain.ExitCodeOf(err) == domain.ExitNotFound && createProject {
						if _, createErr := client.CreateProject(cmd.Context(), slug, name, description); createErr != nil {
							return createErr
						}
					} else if domain.ExitCodeOf(err) == domain.ExitNotFound {
						return domain.NewNotFoundError(
							fmt.Sprintf("project %q does not exist on server", slug),
							"pass --create to create it or --offline to write .mia.yaml without checking",
						)
					} else {
						return err
					}
				}
			}

			cwd, err := app.Getwd()
			if err != nil {
				return fmt.Errorf("get working directory: %w", err)
			}
			path, err := config.WriteProjectFile(cwd, slug, force)
			if err != nil {
				return err
			}
			return app.formatter(opts).WriteAction("init", "project_file", slug, fmt.Sprintf("bound %s to project %q", path, slug))
		},
	}

	f := cmd.Flags()
	f.BoolVar(&createProject, "create", false, "Create the project on PocketBase if it does not exist")
	f.StringVar(&name, "name", "", "Display name when creating the project")
	f.StringVar(&description, "description", "", "Description when creating the project")
	f.BoolVar(&force, "force", false, "Overwrite an existing .mia.yaml")
	f.BoolVar(&offline, "offline", false, "Write .mia.yaml without verifying the project on PocketBase")
	return cmd
}
