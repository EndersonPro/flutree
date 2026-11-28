package config

import (
	"github.com/EndersonPro/flutree/internal/domain"
)

// ProjectLoader reads the per-project sections of the user's local flutree
// config. Nothing is ever read from the repository itself: a .flutree.yaml in
// a repo is ignored.
type ProjectLoader struct {
	Repo *Repository
}

// NewProjectLoader reads project sections from repo.
func NewProjectLoader(repo *Repository) ProjectLoader {
	return ProjectLoader{Repo: repo}
}

// LoadProjectConfig returns the section of the local config stored for
// repoRoot, or (nil, nil) when the root has none. A value that was edited by
// hand into something invalid is an input error naming the project and the key.
func (l ProjectLoader) LoadProjectConfig(repoRoot string) (*domain.ProjectConfig, error) {
	if l.Repo == nil {
		return nil, nil
	}
	root := domain.CanonicalProjectRoot(repoRoot)
	doc, err := l.Repo.Load()
	if err != nil {
		return nil, err
	}
	section, ok := doc.Projects[root]
	if !ok || section.IsEmpty() {
		return nil, nil
	}
	if err := section.Validate(root); err != nil {
		return nil, err
	}
	return &domain.ProjectConfig{Path: l.Repo.Path, UserProjectConfig: section}, nil
}
