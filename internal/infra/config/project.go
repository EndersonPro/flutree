package config

import (
	"github.com/EndersonPro/flutree/internal/domain"
)

// ProfileMatcher finds the team profile that applies to a root repository
// ((nil, nil) when none does).
type ProfileMatcher interface {
	MatchProfile(repoRoot string) (*domain.AppliedProfile, error)
}

// ProjectLoader reads the per-project sections and the matching team profile
// of the user's local flutree config. Nothing is ever read from the repository
// itself: a .flutree.yaml (or a profile file) in a repo is ignored.
type ProjectLoader struct {
	Repo     *Repository
	Profiles ProfileMatcher
}

// NewProjectLoader reads project sections from repo.
func NewProjectLoader(repo *Repository) ProjectLoader {
	return ProjectLoader{Repo: repo}
}

// WithProfiles makes the loader also attach the team profile that matches the
// root repository (the profile ranks below the user's own project section).
func (l ProjectLoader) WithProfiles(matcher ProfileMatcher) ProjectLoader {
	l.Profiles = matcher
	return l
}

// LoadProjectConfig returns the section of the local config stored for
// repoRoot together with the matching team profile, or (nil, nil) when the
// root has neither. A value that was edited by hand into something invalid is
// an input error naming the project (or profile) and the key.
func (l ProjectLoader) LoadProjectConfig(repoRoot string) (*domain.ProjectConfig, error) {
	if l.Repo == nil {
		return nil, nil
	}
	root := domain.CanonicalProjectRoot(repoRoot)
	doc, err := l.Repo.Load()
	if err != nil {
		return nil, err
	}
	var out *domain.ProjectConfig
	if section, ok := doc.Projects[root]; ok && !section.IsEmpty() {
		if err := section.Validate(root); err != nil {
			return nil, err
		}
		out = &domain.ProjectConfig{Path: l.Repo.Path, UserProjectConfig: section}
	}
	if l.Profiles != nil {
		profile, err := l.Profiles.MatchProfile(repoRoot)
		if err != nil {
			return nil, err
		}
		if profile != nil {
			if out == nil {
				out = &domain.ProjectConfig{Path: l.Repo.Path}
			}
			out.Profile = profile
		}
	}
	return out, nil
}
