package cli

import (
	"fmt"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/henriquemanduca/mia/internal/config"
	"github.com/henriquemanduca/mia/internal/domain"
	"github.com/henriquemanduca/mia/internal/output"
	"github.com/henriquemanduca/mia/internal/pocketbase"
)

func newAuthCmd(app *App, opts *GlobalOptions) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "auth",
		Short: "Manage PocketBase authentication session",
	}
	cmd.AddCommand(
		newAuthLoginCmd(app, opts),
		newAuthRefreshCmd(app, opts),
		newAuthStatusCmd(app, opts),
		newAuthLogoutCmd(app, opts),
	)
	return cmd
}

func newAuthLoginCmd(app *App, opts *GlobalOptions) *cobra.Command {
	var (
		email         string
		password      string
		passwordStdin bool
	)

	cmd := &cobra.Command{
		Use:   "login",
		Short: "Authenticate with PocketBase users collection and save JWT to config.yaml",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			store := app.configStore()
			resolved, err := store.Effective(opts.ConfigPath, opts.URL)
			if err != nil {
				return err
			}

			loginEmail := strings.TrimSpace(email)
			if loginEmail == "" {
				loginEmail = resolved.Email
			}
			if loginEmail == "" {
				return domain.NewUsageError("email is required", "pass --email <email> or set MIA_EMAIL")
			}

			loginPassword, err := ReadPassword(password, passwordStdin, config.EnvPassword, app.LookupEnv, app.In)
			if err != nil {
				return err
			}
			if loginPassword == "" {
				return domain.NewUsageError("password is required", "pass --password <pw>, --password-stdin, or set MIA_PASSWORD")
			}

			client, err := app.newClient(resolved, opts)
			if err != nil {
				return err
			}
			session, err := client.AuthWithPassword(cmd.Context(), "users", loginEmail, loginPassword)
			if err != nil {
				return err
			}

			// Never persist passwords to disk; preserve existing non-auth settings (e.g., write_output).
			existing, _, err := store.Load(resolved.ConfigPath)
			if err != nil {
				return err
			}
			existing.URL = client.BaseURL()
			existing.Token = session.Token
			existing.Email = session.Email
			existing.UserID = session.UserID
			if err := store.Save(resolved.ConfigPath, existing); err != nil {
				return err
			}

			msg := fmt.Sprintf("logged in as %s (user_id: %s)", session.Email, session.UserID)
			if !session.ExpiresAt.IsZero() {
				msg = fmt.Sprintf("%s; expires %s", msg, session.ExpiresAt.Format(time.RFC3339))
			}
			return app.formatter(opts).WriteAction("login", "auth", session.UserID, msg)
		},
	}

	cmd.Flags().StringVar(&email, "email", "", "PocketBase user email (fallback: MIA_EMAIL or config email)")
	cmd.Flags().StringVar(&password, "password", "", "PocketBase user password (fallback: MIA_PASSWORD)")
	cmd.Flags().BoolVar(&passwordStdin, "password-stdin", false, "Read password from stdin")
	return cmd
}

func newAuthRefreshCmd(app *App, opts *GlobalOptions) *cobra.Command {
	return &cobra.Command{
		Use:   "refresh",
		Short: "Refresh the current PocketBase JWT token",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			store := app.configStore()
			resolved, err := store.Effective(opts.ConfigPath, opts.URL)
			if err != nil {
				return err
			}
			client, err := app.newClient(resolved, opts)
			if err != nil {
				return err
			}
			session, err := client.AuthRefresh(cmd.Context())
			if err != nil {
				return err
			}

			if resolved.TokenSource != "env" {
				existing, _, err := store.Load(resolved.ConfigPath)
				if err != nil {
					return err
				}
				if existing.URL == "" {
					existing.URL = client.BaseURL()
				}
				existing.Token = session.Token
				if session.Email != "" {
					existing.Email = session.Email
				}
				if session.UserID != "" {
					existing.UserID = session.UserID
				}
				if err := store.Save(resolved.ConfigPath, existing); err != nil {
					return err
				}
			}

			msg := "token refreshed"
			if !session.ExpiresAt.IsZero() {
				msg = fmt.Sprintf("token refreshed; expires %s", session.ExpiresAt.Format(time.RFC3339))
			}
			if resolved.TokenSource == "env" {
				msg += " (MIA_TOKEN active; config.yaml not modified)"
			}
			return app.formatter(opts).WriteAction("refresh", "auth", session.UserID, msg)
		},
	}
}

func newAuthStatusCmd(app *App, opts *GlobalOptions) *cobra.Command {
	return &cobra.Command{
		Use:   "status",
		Short: "Show current authentication configuration and token expiry (never prints token)",
		Args:  cobra.NoArgs,
		RunE: func(_ *cobra.Command, _ []string) error {
			store := app.configStore()
			resolved, err := store.Effective(opts.ConfigPath, opts.URL)
			if err != nil {
				return err
			}

			view := output.AuthStatusView{
				Authenticated: resolved.Token != "",
				URL:           resolved.URL,
				ConfigPath:    resolved.ConfigPath,
				TokenSource:   resolved.TokenSource,
				Email:         resolved.Email,
				UserID:        resolved.UserID,
			}
			if resolved.Token != "" {
				if exp, ok := pocketbase.ParseJWTExpiry(resolved.Token); ok {
					view.ExpiresAt = exp.Format(time.RFC3339)
					view.Expired = !exp.After(app.Now())
				}
			}
			return app.formatter(opts).WriteAuthStatus(view)
		},
	}
}

func newAuthLogoutCmd(app *App, opts *GlobalOptions) *cobra.Command {
	return &cobra.Command{
		Use:   "logout",
		Short: "Remove saved JWT token from config.yaml (preserves server URL)",
		Args:  cobra.NoArgs,
		RunE: func(_ *cobra.Command, _ []string) error {
			store := app.configStore()
			existing, path, err := store.Load(opts.ConfigPath)
			if err != nil {
				return err
			}
			existing.Token = ""
			existing.UserID = ""
			if err := store.Save(path, existing); err != nil {
				return err
			}
			return app.formatter(opts).WriteAction("logout", "auth", "", fmt.Sprintf("cleared saved token from %s", path))
		},
	}
}
