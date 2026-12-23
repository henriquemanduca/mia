package config

import (
	"os"
	"strings"

	"github.com/henriquemanduca/mia/internal/domain"
)

// ResolveProjectSlug resolves the active project slug using precedence:
// --project flag > MIA_PROJECT env > nearest .mia.yaml walking upward from cwd.
// Returns an empty string if no project is configured.
func ResolveProjectSlug(flagProject string, lookupEnv func(string) (string, bool), cwd string) (string, error) {
	if lookupEnv == nil {
		lookupEnv = os.LookupEnv
	}

	if v := strings.TrimSpace(flagProject); v != "" {
		if err := domain.ValidateSlug(v); err != nil {
			return "", err
		}
		return v, nil
	}

	if envProj, ok := lookupEnv(EnvProject); ok && strings.TrimSpace(envProj) != "" {
		v := strings.TrimSpace(envProj)
		if err := domain.ValidateSlug(v); err != nil {
			return "", err
		}
		return v, nil
	}

	if strings.TrimSpace(cwd) == "" {
		return "", nil
	}
	slug, _, found, err := FindProjectFile(cwd)
	if err != nil {
		return "", err
	}
	if !found {
		return "", nil
	}
	return slug, nil
}

// ResolveWriteScope resolves the target scope for mia add.
// Requires either an explicit/resolved project OR --global (mutually exclusive).
func ResolveWriteScope(flagProject string, flagGlobal bool, lookupEnv func(string) (string, bool), cwd string) (domain.Scope, error) {
	if flagGlobal && strings.TrimSpace(flagProject) != "" {
		return domain.Scope{}, domain.NewUsageError(
			"--project and --global cannot be used together",
			"choose either --project <slug> or --global",
		)
	}
	if flagGlobal {
		return domain.Scope{Kind: domain.ScopeGlobal}, nil
	}

	slug, err := ResolveProjectSlug(flagProject, lookupEnv, cwd)
	if err != nil {
		return domain.Scope{}, err
	}
	if slug == "" {
		return domain.Scope{}, domain.NewUsageError(
			"no project scope specified",
			"pass --project <slug>, --global, set MIA_PROJECT, or run 'mia init <slug>' in this directory",
		)
	}
	return domain.Scope{Kind: domain.ScopeProject, ProjectSlug: slug}, nil
}

// ResolveReadScope resolves the target scope for mia list and mia search.
func ResolveReadScope(flagProject string, flagGlobal, flagIncludeGlobal, flagAll bool, lookupEnv func(string) (string, bool), cwd string) (domain.Scope, error) {
	hasFlagProject := strings.TrimSpace(flagProject) != ""

	if flagAll && (hasFlagProject || flagGlobal || flagIncludeGlobal) {
		return domain.Scope{}, domain.NewUsageError(
			"--all cannot be combined with --project, --global, or --include-global",
		)
	}
	if flagGlobal && (hasFlagProject || flagIncludeGlobal) {
		return domain.Scope{}, domain.NewUsageError(
			"--global cannot be combined with --project or --include-global",
		)
	}

	if flagAll {
		return domain.Scope{Kind: domain.ScopeAll}, nil
	}
	if flagGlobal {
		return domain.Scope{Kind: domain.ScopeGlobal}, nil
	}

	slug, err := ResolveProjectSlug(flagProject, lookupEnv, cwd)
	if err != nil {
		return domain.Scope{}, err
	}
	if slug == "" {
		return domain.Scope{}, domain.NewUsageError(
			"no scope specified for query",
			"pass --project <slug>, --global, --all, set MIA_PROJECT, or run 'mia init <slug>' in this directory",
		)
	}
	if flagIncludeGlobal {
		return domain.Scope{Kind: domain.ScopeProjectAndGlobal, ProjectSlug: slug}, nil
	}
	return domain.Scope{Kind: domain.ScopeProject, ProjectSlug: slug}, nil
}
