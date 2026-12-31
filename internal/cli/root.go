package cli

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/spf13/cobra"

	"github.com/henriquemanduca/mia/internal/domain"
	"github.com/henriquemanduca/mia/internal/output"
	"github.com/henriquemanduca/mia/internal/pocketbase"
)

// NewRootCmd constructs the root mia Cobra command tree with all subcommands wired via app.
func NewRootCmd(app *App) (*cobra.Command, *GlobalOptions) {
	opts := &GlobalOptions{
		Timeout: pocketbase.DefaultTimeout,
	}

	root := &cobra.Command{
		Use:           "mia",
		Short:         "PocketBase-backed plain-text memory CLI for AI agents and automations",
		SilenceUsage:  true,
		SilenceErrors: true,
		Long:          "mia stores and retrieves plain-text memories (documentation, decisions, findings) organized by project and globally, backed by PocketBase v0.23+.",
	}
	root.SetIn(app.In)
	root.SetOut(app.Out)
	root.SetErr(app.ErrOut)

	pf := root.PersistentFlags()
	pf.BoolVar(&opts.JSON, "json", false, "Emit structured JSON on stdout (and structured JSON errors on stderr)")
	pf.StringVar(&opts.URL, "url", "", "Override PocketBase server URL (precedence over MIA_URL and config.yaml)")
	pf.StringVar(&opts.ConfigPath, "config", "", "Override config file path (precedence over MIA_CONFIG)")
	pf.DurationVar(&opts.Timeout, "timeout", pocketbase.DefaultTimeout, "HTTP request timeout")

	root.AddCommand(
		newAddCmd(app, opts),
		newGetCmd(app, opts),
		newListCmd(app, opts),
		newSearchCmd(app, opts),
		newUpdateCmd(app, opts),
		newDeleteCmd(app, opts),
		newAttachmentCmd(app, opts),
		newProjectCmd(app, opts),
		newInitCmd(app, opts),
		newConfigCmd(app, opts),
		newAuthCmd(app, opts),
		newSetupCmd(app, opts),
		newVersionCmd(app, opts),
	)

	return root, opts
}

func newVersionCmd(app *App, opts *GlobalOptions) *cobra.Command {
	return &cobra.Command{
		Use:   "version",
		Short: "Print mia version information",
		Args:  cobra.NoArgs,
		RunE: func(_ *cobra.Command, _ []string) error {
			if opts.JSON {
				enc := json.NewEncoder(app.Out)
				enc.SetIndent("", "  ")
				return enc.Encode(app.Version)
			}
			_, err := fmt.Fprintf(app.Out, "mia %s (commit: %s, date: %s)\n", app.Version.Version, app.Version.Commit, app.Version.Date)
			return err
		},
	}
}

// Execute runs the CLI with args and returns a deterministic process exit code.
func Execute(ctx context.Context, app *App, args []string) int {
	root, opts := NewRootCmd(app)
	root.SetArgs(args)

	if err := root.ExecuteContext(ctx); err != nil {
		jsonMode := opts.JSON || hasJSONFlag(args)
		if _, isApp := domain.AsAppError(err); !isApp && isCobraUsageError(err) {
			err = domain.NewUsageError(err.Error())
		}
		output.NewFormatter(app.Out, app.ErrOut, jsonMode).WriteError(err)
		return domain.ExitCodeOf(err)
	}
	return domain.ExitOK
}

func isCobraUsageError(err error) bool {
	msg := err.Error()
	return strings.HasPrefix(msg, "unknown flag:") ||
		strings.HasPrefix(msg, "unknown shorthand flag:") ||
		strings.HasPrefix(msg, "unknown command ") ||
		strings.HasPrefix(msg, "invalid argument ") ||
		strings.HasPrefix(msg, "flag needs an argument:") ||
		strings.Contains(msg, "arg(s)") ||
		strings.Contains(msg, "required flag(s)")
}

func hasJSONFlag(args []string) bool {
	for _, a := range args {
		if a == "--" {
			return false
		}
		if a == "--json" || a == "--json=true" {
			return true
		}
	}
	return false
}
