package app

import (
	"strings"

	"github.com/EndersonPro/flutree/internal/domain"
)

// Where a create base branch came from when no flag or config decided it.
const (
	CreateBaseSourceOriginHead   = "origin_head"   // origin/HEAD, read from local refs
	CreateBaseSourceLocalDefault = "local_default" // the local default branch
	CreateBaseSourcePrompt       = "prompt"        // answered at the prompt
)

// localDefaultCandidates are the branch names taken as the local default
// branch, in order of preference.
var localDefaultCandidates = []string{"main", "master", "develop"}

// IsDetectedBaseSource reports whether source names a detected base (not given
// by a flag, the config or the user).
func IsDetectedBaseSource(source string) bool {
	return source == CreateBaseSourceOriginHead || source == CreateBaseSourceLocalDefault
}

// detectBase decides the base of a repository when no flag or config gave one:
// origin/HEAD (local refs only) when it resolves, else the local default branch:
// the checked-out branch when it is one of main, master or develop, else the
// only one of them that exists locally. ok is false when nothing can be
// detected; branches then lists the local branches for the error.
func (s *CreateService) detectBase(repoRoot string) (base, source string, branches []string, ok bool) {
	exists := func(b string) bool {
		found, err := s.git.BaseBranchExists(repoRoot, b)
		return err == nil && found
	}
	if port, has := s.git.(BaseInferencePort); has {
		if b, found := port.OriginDefaultBranch(repoRoot); found && exists(b) {
			return b, CreateBaseSourceOriginHead, nil, true
		}
	}
	local, _, _ := s.git.ListBranches(repoRoot)
	present := []string{}
	for _, c := range localDefaultCandidates {
		for _, l := range local {
			if l == c {
				present = append(present, c)
			}
		}
	}
	if current, err := s.git.CurrentBranch(repoRoot); err == nil {
		for _, p := range present {
			if p == current {
				return p, CreateBaseSourceLocalDefault, nil, true
			}
		}
	}
	if len(present) == 1 {
		return present[0], CreateBaseSourceLocalDefault, nil, true
	}
	return "", "", local, false
}

// existingBranchesHint lists the local branches for a base error.
func existingBranchesHint(branches []string) string {
	if len(branches) == 0 {
		return "The repository has no local branches."
	}
	return "Existing branches: " + strings.Join(branches, ", ") + "."
}

// missingBaseError is the input error for a base nothing could detect.
func missingBaseError(what, repo, flag string, branches []string) error {
	return domain.NewError(domain.CategoryInput, 2,
		"No base branch for "+what+" '"+repo+"': none was given and none could be detected (origin/HEAD, local main, master or develop).",
		"Pass "+flag+". "+existingBranchesHint(branches), nil)
}

// StrayOriginBranches lists the local branches literally named origin/<x>:
// each makes the short name origin/<x> ambiguous with the remote-tracking
// branch. flutree uses full ref names and never deletes them; it warns.
func StrayOriginBranches(local []string) []string {
	var out []string
	for _, b := range local {
		if strings.HasPrefix(b, "origin/") {
			out = append(out, b)
		}
	}
	return out
}

// StrayOriginWarning is the warning create and doctor give for a stray local
// origin/<x> branch of repo.
func StrayOriginWarning(repo, branch string) string {
	return repo + ": local branch '" + branch + "' makes '" + branch + "' ambiguous with the remote-tracking branch. flutree uses full ref names and leaves it alone; plain git commands may pick the local branch. Rename or delete it with git if it is a mistake."
}

// strayOriginWarnings warns once per repository of targets about its stray
// local origin/<x> branches.
func (s *CreateService) strayOriginWarnings(targets []domain.PlannedWorktree) []string {
	var out []string
	seen := map[string]bool{}
	for _, t := range targets {
		if seen[t.Repo.RepoRoot] {
			continue
		}
		seen[t.Repo.RepoRoot] = true
		local, _, err := s.git.ListBranches(t.Repo.RepoRoot)
		if err != nil {
			continue
		}
		for _, b := range StrayOriginBranches(local) {
			out = append(out, StrayOriginWarning(t.Repo.Name, b))
		}
	}
	return out
}
