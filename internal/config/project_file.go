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

// ProjectFileName is the local repository binding file name.
const ProjectFileName = ".mia.yaml"

// ProjectFile represents the YAML schema of .mia.yaml.
type ProjectFile struct {
	Project string `yaml:"project"`
}

// FindProjectFile walks upward from startDir looking for .mia.yaml.
// It validates the project slug when a file is found.
func FindProjectFile(startDir string) (slug string, foundPath string, found bool, err error) {
	dir, err := filepath.Abs(startDir)
	if err != nil {
		return "", "", false, fmt.Errorf("resolve directory %s: %w", startDir, err)
	}

	for {
		candidate := filepath.Join(dir, ProjectFileName)
		info, statErr := os.Stat(candidate)
		if statErr == nil && !info.IsDir() {
			data, readErr := os.ReadFile(candidate)
			if readErr != nil {
				return "", candidate, true, fmt.Errorf("read %s: %w", candidate, readErr)
			}
			var pf ProjectFile
			if unmarshalErr := yaml.Unmarshal(data, &pf); unmarshalErr != nil {
				return "", candidate, true, domain.NewUsageError(
					fmt.Sprintf("invalid YAML in %s: %v", candidate, unmarshalErr),
					"expected format: project: my-slug",
				)
			}
			pf.Project = strings.TrimSpace(pf.Project)
			if err := domain.ValidateSlug(pf.Project); err != nil {
				return "", candidate, true, domain.NewUsageError(
					fmt.Sprintf("invalid project slug in %s: %s", candidate, err.Error()),
					"update .mia.yaml with a valid lowercase slug",
				)
			}
			return pf.Project, candidate, true, nil
		}
		if statErr != nil && !errors.Is(statErr, os.ErrNotExist) {
			return "", candidate, false, fmt.Errorf("stat %s: %w", candidate, statErr)
		}

		parent := filepath.Dir(dir)
		if parent == dir {
			return "", "", false, nil
		}
		dir = parent
	}
}

// WriteProjectFile writes .mia.yaml inside dir bound to slug.
// Fails with ExitConflict if the file already exists and force is false.
func WriteProjectFile(dir, slug string, force bool) (string, error) {
	slug = strings.TrimSpace(slug)
	if err := domain.ValidateSlug(slug); err != nil {
		return "", err
	}

	absDir, err := filepath.Abs(dir)
	if err != nil {
		return "", fmt.Errorf("resolve directory %s: %w", dir, err)
	}
	target := filepath.Join(absDir, ProjectFileName)

	if !force {
		if _, statErr := os.Stat(target); statErr == nil {
			return "", domain.NewConflictError(
				fmt.Sprintf("%s already exists at %s", ProjectFileName, target),
				"pass --force to overwrite it",
			)
		}
	}

	content := fmt.Sprintf("project: %s\n", slug)
	if err := os.WriteFile(target, []byte(content), 0o644); err != nil {
		return "", fmt.Errorf("write %s: %w", target, err)
	}
	return target, nil
}
