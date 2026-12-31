package cli

import (
	"context"
	"io"
	"net/http"
	"os"
	"time"

	"github.com/spf13/cobra"

	"github.com/henriquemanduca/mia/internal/config"
	"github.com/henriquemanduca/mia/internal/domain"
	"github.com/henriquemanduca/mia/internal/output"
	"github.com/henriquemanduca/mia/internal/pocketbase"
)

// VersionInfo holds build-time version metadata injected from cmd/mia/main.go.
type VersionInfo struct {
	Version string `json:"version"`
	Commit  string `json:"commit"`
	Date    string `json:"date"`
}

// GlobalOptions holds persistent root CLI flags.
type GlobalOptions struct {
	JSON       bool
	URL        string
	ConfigPath string
	Timeout    time.Duration
}

// App bundles injectable dependencies for all CLI commands (no global mutable state).
type App struct {
	In          io.Reader
	Out         io.Writer
	ErrOut      io.Writer
	IsStdinTTY  func() bool
	Getwd       func() (string, error)
	LookupEnv   func(string) (string, bool)
	UserHomeDir func() (string, error)
	HTTPClient  *http.Client
	Now         func() time.Time
	Version     VersionInfo
}

// AppOption configures an App instance.
type AppOption func(*App)

// WithIO overrides stdin, stdout, and stderr streams.
func WithIO(in io.Reader, out, errOut io.Writer) AppOption {
	return func(a *App) {
		if in != nil {
			a.In = in
		}
		if out != nil {
			a.Out = out
		}
		if errOut != nil {
			a.ErrOut = errOut
		}
	}
}

// WithIsStdinTTY overrides TTY detection on stdin.
func WithIsStdinTTY(fn func() bool) AppOption {
	return func(a *App) {
		if fn != nil {
			a.IsStdinTTY = fn
		}
	}
}

// WithGetwd overrides working directory lookup.
func WithGetwd(fn func() (string, error)) AppOption {
	return func(a *App) {
		if fn != nil {
			a.Getwd = fn
		}
	}
}

// WithEnv overrides environment variable lookup.
func WithEnv(fn func(string) (string, bool)) AppOption {
	return func(a *App) {
		if fn != nil {
			a.LookupEnv = fn
		}
	}
}

// WithHomeDir overrides user home directory lookup.
func WithHomeDir(fn func() (string, error)) AppOption {
	return func(a *App) {
		if fn != nil {
			a.UserHomeDir = fn
		}
	}
}

// WithHTTPClient overrides the HTTP client used by PocketBase calls.
func WithHTTPClient(hc *http.Client) AppOption {
	return func(a *App) {
		a.HTTPClient = hc
	}
}

// WithClock overrides the current time function.
func WithClock(fn func() time.Time) AppOption {
	return func(a *App) {
		if fn != nil {
			a.Now = fn
		}
	}
}

// WithVersion sets build version metadata.
func WithVersion(v VersionInfo) AppOption {
	return func(a *App) {
		a.Version = v
	}
}

// NewApp constructs an App with sensible OS defaults.
func NewApp(opts ...AppOption) *App {
	a := &App{
		In:          os.Stdin,
		Out:         os.Stdout,
		ErrOut:      os.Stderr,
		IsStdinTTY:  defaultIsStdinTTY,
		Getwd:       os.Getwd,
		LookupEnv:   os.LookupEnv,
		UserHomeDir: os.UserHomeDir,
		Now:         time.Now,
		Version: VersionInfo{
			Version: "dev",
			Commit:  "none",
			Date:    "unknown",
		},
	}
	for _, opt := range opts {
		if opt != nil {
			opt(a)
		}
	}
	return a
}

func defaultIsStdinTTY() bool {
	fi, err := os.Stdin.Stat()
	if err != nil {
		return false
	}
	return (fi.Mode() & os.ModeCharDevice) != 0
}

func (a *App) configStore() *config.Store {
	return config.NewStore(a.LookupEnv, a.UserHomeDir)
}

func (a *App) formatter(opts *GlobalOptions) *output.Formatter {
	return output.NewFormatter(a.Out, a.ErrOut, opts.JSON)
}

func resolveWriteFull(cmd *cobra.Command, fullFlag bool, resolved config.ResolvedConfig) bool {
	if cmd.Flags().Changed("full") {
		return fullFlag
	}
	return resolved.WriteOutput == config.WriteOutputFull
}

func (a *App) newClient(resolved config.ResolvedConfig, opts *GlobalOptions) (*pocketbase.Client, error) {
	store := a.configStore()
	pbOpts := []pocketbase.Option{
		pocketbase.WithToken(resolved.Token, resolved.TokenSource),
		pocketbase.WithEnvCredentials(resolved.Email, resolved.Password),
		pocketbase.WithClock(a.Now),
		pocketbase.WithTokenUpdater(func(session domain.AuthSession) error {
			existing, _, err := store.Load(resolved.ConfigPath)
			if err != nil {
				return err
			}
			if existing.URL == "" {
				existing.URL = resolved.URL
			}
			existing.Token = session.Token
			if session.Email != "" {
				existing.Email = session.Email
			}
			if session.UserID != "" {
				existing.UserID = session.UserID
			}
			return store.Save(resolved.ConfigPath, existing)
		}),
	}
	if opts.Timeout > 0 {
		pbOpts = append(pbOpts, pocketbase.WithTimeout(opts.Timeout))
	}
	if a.HTTPClient != nil {
		pbOpts = append(pbOpts, pocketbase.WithHTTPClient(a.HTTPClient))
	}
	return pocketbase.NewClient(resolved.URL, pbOpts...)
}

func (a *App) newAuthenticatedClient(ctx context.Context, opts *GlobalOptions) (*pocketbase.Client, config.ResolvedConfig, error) {
	store := a.configStore()
	resolved, err := store.Effective(opts.ConfigPath, opts.URL)
	if err != nil {
		return nil, config.ResolvedConfig{}, err
	}
	client, err := a.newClient(resolved, opts)
	if err != nil {
		return nil, resolved, err
	}
	if err := client.EnsureAuth(ctx); err != nil {
		return nil, resolved, err
	}
	return client, resolved, nil
}
