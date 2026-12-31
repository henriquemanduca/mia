package cli

import (
	"fmt"

	"github.com/spf13/cobra"

	"github.com/henriquemanduca/mia/internal/domain"
	"github.com/henriquemanduca/mia/internal/pocketbase"
)

func newProjectCmd(app *App, opts *GlobalOptions) *cobra.Command {
	cmd := &cobra.Command{
		Use:     "project",
		Aliases: []string{"proj"},
		Short:   "Manage projects",
	}
	cmd.AddCommand(
		newProjectCreateCmd(app, opts),
		newProjectListCmd(app, opts),
		newProjectGetCmd(app, opts),
		newProjectUpdateCmd(app, opts),
		newProjectDeleteCmd(app, opts),
	)
	return cmd
}

func newProjectCreateCmd(app *App, opts *GlobalOptions) *cobra.Command {
	var (
		name        string
		description string
		full        bool
	)
	cmd := &cobra.Command{
		Use:   "create <slug>",
		Short: "Create a new project",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			client, resolved, err := app.newAuthenticatedClient(cmd.Context(), opts)
			if err != nil {
				return err
			}
			proj, err := client.CreateProject(cmd.Context(), args[0], name, description)
			if err != nil {
				return err
			}
			fullOutput := resolveWriteFull(cmd, full, resolved)
			return app.formatter(opts).WriteProjectSaved(proj, "create", fullOutput)
		},
	}
	cmd.Flags().StringVar(&name, "name", "", "Human-readable project name")
	cmd.Flags().StringVar(&description, "description", "", "Project description")
	cmd.Flags().BoolVar(&full, "full", false, "Print full project metadata after creating (overrides write_output config)")
	return cmd
}

func newProjectListCmd(app *App, opts *GlobalOptions) *cobra.Command {
	var (
		page     int
		perPage  int
		sortExpr string
	)
	cmd := &cobra.Command{
		Use:   "list",
		Short: "List projects",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			client, _, err := app.newAuthenticatedClient(cmd.Context(), opts)
			if err != nil {
				return err
			}
			res, err := client.ListProjects(cmd.Context(), page, perPage, sortExpr)
			if err != nil {
				return err
			}
			return app.formatter(opts).WriteProjectList(res)
		},
	}
	cmd.Flags().IntVar(&page, "page", 1, "Page number")
	cmd.Flags().IntVar(&perPage, "per-page", 50, "Items per page")
	cmd.Flags().StringVar(&sortExpr, "sort", "slug", "PocketBase sort expression")
	return cmd
}

func newProjectGetCmd(app *App, opts *GlobalOptions) *cobra.Command {
	return &cobra.Command{
		Use:   "get <slug>",
		Short: "Get project details and memory count",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			client, _, err := app.newAuthenticatedClient(cmd.Context(), opts)
			if err != nil {
				return err
			}
			proj, err := client.GetProjectBySlug(cmd.Context(), args[0])
			if err != nil {
				return err
			}
			count, err := client.CountProjectMemories(cmd.Context(), proj.ID)
			if err != nil {
				return err
			}
			proj.MemoryCount = &count
			return app.formatter(opts).WriteProject(proj)
		},
	}
}

func newProjectUpdateCmd(app *App, opts *GlobalOptions) *cobra.Command {
	var (
		name        string
		description string
		full        bool
	)
	cmd := &cobra.Command{
		Use:   "update <slug>",
		Short: "Update a project's name or description",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			var patch pocketbase.ProjectPatch
			if cmd.Flags().Changed("name") {
				patch.Name = &name
			}
			if cmd.Flags().Changed("description") {
				patch.Description = &description
			}
			if patch.Name == nil && patch.Description == nil {
				return domain.NewUsageError("no fields specified to update", "pass --name and/or --description")
			}

			client, resolved, err := app.newAuthenticatedClient(cmd.Context(), opts)
			if err != nil {
				return err
			}
			proj, err := client.GetProjectBySlug(cmd.Context(), args[0])
			if err != nil {
				return err
			}
			updated, err := client.UpdateProject(cmd.Context(), proj.ID, patch)
			if err != nil {
				return err
			}
			fullOutput := resolveWriteFull(cmd, full, resolved)
			return app.formatter(opts).WriteProjectSaved(updated, "update", fullOutput)
		},
	}
	cmd.Flags().StringVar(&name, "name", "", "Updated project name")
	cmd.Flags().StringVar(&description, "description", "", "Updated project description")
	cmd.Flags().BoolVar(&full, "full", false, "Print full project metadata after updating (overrides write_output config)")
	return cmd
}

func newProjectDeleteCmd(app *App, opts *GlobalOptions) *cobra.Command {
	var (
		force  bool
		orphan bool
	)
	cmd := &cobra.Command{
		Use:   "delete <slug>",
		Short: "Delete a project (blocked if memories are linked unless --force or --orphan)",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if force && orphan {
				return domain.NewUsageError("--force and --orphan cannot be used together")
			}
			client, _, err := app.newAuthenticatedClient(cmd.Context(), opts)
			if err != nil {
				return err
			}
			proj, err := client.GetProjectBySlug(cmd.Context(), args[0])
			if err != nil {
				return err
			}
			count, err := client.CountProjectMemories(cmd.Context(), proj.ID)
			if err != nil {
				return err
			}

			extra := ""
			if count > 0 {
				switch {
				case force:
					deleted, err := client.DeleteProjectMemories(cmd.Context(), proj.ID)
					if err != nil {
						return err
					}
					extra = fmt.Sprintf(" (deleted %d linked memories)", deleted)
				case orphan:
					orphaned, err := client.OrphanProjectMemories(cmd.Context(), proj.ID)
					if err != nil {
						return err
					}
					extra = fmt.Sprintf(" (orphaned %d memories to global)", orphaned)
				default:
					return domain.NewConflictError(
						fmt.Sprintf("project %q has %d linked memor(ies)", proj.Slug, count),
						"pass --force to delete the project and its memories, or --orphan to convert them to global memories",
					)
				}
			}

			if err := client.DeleteProject(cmd.Context(), proj.ID); err != nil {
				return err
			}
			return app.formatter(opts).WriteAction("delete", "project", proj.ID, fmt.Sprintf("deleted project %q%s", proj.Slug, extra))
		},
	}
	cmd.Flags().BoolVar(&force, "force", false, "Delete the project and all linked memories")
	cmd.Flags().BoolVar(&orphan, "orphan", false, "Detach linked memories to global before deleting the project")
	return cmd
}
