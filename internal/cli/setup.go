package cli

import (
	"strings"

	"github.com/spf13/cobra"

	"github.com/henriquemanduca/mia/internal/config"
	"github.com/henriquemanduca/mia/internal/domain"
	"github.com/henriquemanduca/mia/internal/pocketbase"
)

func newSetupCmd(app *App, opts *GlobalOptions) *cobra.Command {
	var (
		email         string
		password      string
		passwordStdin bool
		createUser    bool
		userEmail     string
		userPassword  string
		userName      string
		saveURL       bool
	)

	cmd := &cobra.Command{
		Use:   "setup",
		Short: "Bootstrap or migrate PocketBase v0.23+ collections (projects, memories, attachments) using superuser credentials",
		Long:  "Authenticates ephemerally against _superusers (never saved to disk), verifies users, creates or idempotently migrates projects, memories, and attachments collections (preserving existing fields, IDs, and indexes), and optionally creates a regular user account.",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			store := app.configStore()
			resolved, err := store.Effective(opts.ConfigPath, opts.URL)
			if err != nil {
				return err
			}

			suEmail := strings.TrimSpace(email)
			if suEmail == "" {
				if envVal, ok := app.LookupEnv(config.EnvSuperuserEmail); ok {
					suEmail = strings.TrimSpace(envVal)
				}
			}
			if suEmail == "" {
				return domain.NewUsageError("superuser email is required", "pass --email <email> or set MIA_SUPERUSER_EMAIL")
			}

			suPass, err := ReadPassword(password, passwordStdin, config.EnvSuperuserPassword, app.LookupEnv, app.In)
			if err != nil {
				return err
			}
			if suPass == "" {
				return domain.NewUsageError("superuser password is required", "pass --password <pw>, --password-stdin, or set MIA_SUPERUSER_PASSWORD")
			}

			client, err := app.newClient(resolved, opts)
			if err != nil {
				return err
			}

			report, err := client.Setup(cmd.Context(), pocketbase.SetupOptions{
				SuperuserEmail:    suEmail,
				SuperuserPassword: suPass,
				CreateUser:        createUser,
				UserEmail:         userEmail,
				UserPassword:      userPassword,
				UserName:          userName,
			})
			if err != nil {
				return err
			}

			if saveURL {
				existing, cfgPath, err := store.Load(opts.ConfigPath)
				if err != nil {
					return err
				}
				existing.URL = client.BaseURL()
				if err := store.Save(cfgPath, existing); err != nil {
					return err
				}
				report.URLSaved = true
				report.ConfigPath = cfgPath
			}

			return app.formatter(opts).WriteSetupReport(report)
		},
	}

	f := cmd.Flags()
	f.StringVar(&email, "email", "", "Superuser email (fallback: MIA_SUPERUSER_EMAIL)")
	f.StringVar(&password, "password", "", "Superuser password (fallback: MIA_SUPERUSER_PASSWORD)")
	f.BoolVar(&passwordStdin, "password-stdin", false, "Read superuser password from stdin")
	f.BoolVar(&createUser, "create-user", false, "Create a regular user in the users collection")
	f.StringVar(&userEmail, "user-email", "", "Email for the new regular user (with --create-user)")
	f.StringVar(&userPassword, "user-password", "", "Password for the new regular user (with --create-user)")
	f.StringVar(&userName, "user-name", "", "Optional display name for the new regular user")
	f.BoolVar(&saveURL, "save-url", false, "Save the server URL into config.yaml")
	return cmd
}
