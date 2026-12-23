package config

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"gopkg.in/yaml.v3"

	"github.com/henriquemanduca/mia/internal/domain"
)

const (
	EnvConfig            = "MIA_CONFIG"
	EnvURL               = "MIA_URL"
	EnvToken             = "MIA_TOKEN"
	EnvProject           = "MIA_PROJECT"
	EnvEmail             = "MIA_EMAIL"
	EnvPassword          = "MIA_PASSWORD"
	EnvSuperuserEmail    = "MIA_SUPERUSER_EMAIL"
	EnvSuperuserPassword = "MIA_SUPERUSER_PASSWORD"
)

// Config represents the persisted YAML configuration file (~/.config/mia/config.yaml).
// Passwords are never stored on disk.
type Config struct {
	URL    string `yaml:"url,omitempty"`
	Token  string `yaml:"token,omitempty"`
	Email  string `yaml:"email,omitempty"`
	UserID string `yaml:"user_id,omitempty"`
}

// ResolvedConfig represents effective runtime settings after applying env and flag overrides.
type ResolvedConfig struct {
	ConfigPath  string
	URL         string
	Token       string
	TokenSource string // "env", "config", or "none"
	Email       string
	Password    string // populated only from MIA_PASSWORD
	UserID      string
}

// Store handles loading and atomically persisting mia configuration with injectable OS hooks.
type Store struct {
	LookupEnv   func(string) (string, bool)
	UserHomeDir func() (string, error)
}

// NewStore returns a Store using standard OS environment and home directory lookups.
func NewStore(lookupEnv func(string) (string, bool), userHomeDir func() (string, error)) *Store {
	if lookupEnv == nil {
		lookupEnv = os.LookupEnv
	}
	if userHomeDir == nil {
		userHomeDir = os.UserHomeDir
	}
	return &Store{
		LookupEnv:   lookupEnv,
		UserHomeDir: userHomeDir,
	}
}

// DefaultPath resolves the config file path: MIA_CONFIG > $XDG_CONFIG_HOME/mia/config.yaml > ~/.config/mia/config.yaml.
func (s *Store) DefaultPath() (string, error) {
	if v, ok := s.LookupEnv(EnvConfig); ok && strings.TrimSpace(v) != "" {
		return strings.TrimSpace(v), nil
	}
	if xdg, ok := s.LookupEnv("XDG_CONFIG_HOME"); ok && strings.TrimSpace(xdg) != "" {
		return filepath.Join(strings.TrimSpace(xdg), "mia", "config.yaml"), nil
	}
	home, err := s.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("resolve home directory: %w", err)
	}
	return filepath.Join(home, ".config", "mia", "config.yaml"), nil
}

// Load reads config from explicitPath or DefaultPath(). Missing files return an empty Config without error.
func (s *Store) Load(explicitPath string) (Config, string, error) {
	path := strings.TrimSpace(explicitPath)
	if path == "" {
		var err error
		path, err = s.DefaultPath()
		if err != nil {
			return Config{}, "", err
		}
	}

	data, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return Config{}, path, nil
		}
		return Config{}, path, fmt.Errorf("read config %s: %w", path, err)
	}

	var cfg Config
	if err := yaml.Unmarshal(data, &cfg); err != nil {
		return Config{}, path, domain.NewUsageError(
			fmt.Sprintf("invalid config YAML in %s: %v", path, err),
			"fix or remove the corrupted config file",
		)
	}
	cfg.URL = strings.TrimSpace(cfg.URL)
	cfg.Token = cleanToken(cfg.Token)
	cfg.Email = strings.TrimSpace(cfg.Email)
	cfg.UserID = strings.TrimSpace(cfg.UserID)
	return cfg, path, nil
}

// Save writes cfg atomically with directory mode 0700 and file mode 0600.
func (s *Store) Save(path string, cfg Config) error {
	if strings.TrimSpace(path) == "" {
		var err error
		path, err = s.DefaultPath()
		if err != nil {
			return err
		}
	}

	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("create config directory %s: %w", dir, err)
	}

	clean := Config{
		URL:    strings.TrimSpace(cfg.URL),
		Token:  cleanToken(cfg.Token),
		Email:  strings.TrimSpace(cfg.Email),
		UserID: strings.TrimSpace(cfg.UserID),
	}

	data, err := yaml.Marshal(clean)
	if err != nil {
		return fmt.Errorf("marshal config: %w", err)
	}

	tmp, err := os.CreateTemp(dir, ".config-*.tmp")
	if err != nil {
		return fmt.Errorf("create temp config file: %w", err)
	}
	tmpPath := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpPath)
		}
	}()

	if err := tmp.Chmod(0o600); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("chmod temp config file: %w", err)
	}
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("write temp config file: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("close temp config file: %w", err)
	}
	if err := os.Rename(tmpPath, path); err != nil {
		return fmt.Errorf("replace config file %s: %w", path, err)
	}
	cleanup = false
	return nil
}

// Effective merges config.yaml with environment variables and an optional --url flag.
func (s *Store) Effective(explicitPath, flagURL string) (ResolvedConfig, error) {
	cfg, path, err := s.Load(explicitPath)
	if err != nil {
		return ResolvedConfig{}, err
	}

	res := ResolvedConfig{
		ConfigPath:  path,
		URL:         cfg.URL,
		Token:       cfg.Token,
		TokenSource: "none",
		Email:       cfg.Email,
		UserID:      cfg.UserID,
	}
	if res.Token != "" {
		res.TokenSource = "config"
	}

	if envURL, ok := s.LookupEnv(EnvURL); ok && strings.TrimSpace(envURL) != "" {
		res.URL = strings.TrimSpace(envURL)
	}
	if strings.TrimSpace(flagURL) != "" {
		res.URL = strings.TrimSpace(flagURL)
	}

	if envToken, ok := s.LookupEnv(EnvToken); ok && strings.TrimSpace(envToken) != "" {
		res.Token = cleanToken(envToken)
		res.TokenSource = "env"
	}

	if envEmail, ok := s.LookupEnv(EnvEmail); ok && strings.TrimSpace(envEmail) != "" {
		res.Email = strings.TrimSpace(envEmail)
	}
	if envPass, ok := s.LookupEnv(EnvPassword); ok && envPass != "" {
		res.Password = envPass
	}

	return res, nil
}

func cleanToken(raw string) string {
	t := strings.TrimSpace(raw)
	if len(t) >= 7 && strings.EqualFold(t[:7], "Bearer ") {
		return strings.TrimSpace(t[7:])
	}
	return t
}
