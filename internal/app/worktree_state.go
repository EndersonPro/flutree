package app

import (
	"os"
	"path/filepath"

	"github.com/EndersonPro/flutree/internal/domain"
)

// worktreeState is the validated state of one registered worktree.
type worktreeState struct {
	Status string
	Reason string
}

// sourceRepoState is what one command learned about a source repository: it is
// computed once per repository and shared by every worktree that points at it,
// so a command runs a single `git worktree list` per source repo.
type sourceRepoState struct {
	// usable is true when the folder exists, is a git repository and its
	// worktrees could be listed.
	usable     bool
	entries    []domain.GitWorktreeEntry
	registered map[string]struct{}
}

// worktreeValidator is the single place that decides the status of a
// registered worktree. list, status, doctor and the MCP tools all go through
// it, so none of them reports "active" without checking.
type worktreeValidator struct {
	git   GitPort
	repos map[string]*sourceRepoState
}

func newWorktreeValidator(git GitPort) *worktreeValidator {
	return &worktreeValidator{git: git, repos: map[string]*sourceRepoState{}}
}

// canonicalPath resolves symlinks when possible so paths git prints and paths
// the registry stores compare equal (for example /var vs /private/var).
func canonicalPath(path string) string {
	clean := filepath.Clean(path)
	if resolved, err := filepath.EvalSymlinks(clean); err == nil {
		return resolved
	}
	return clean
}

// source returns the cached state of a source repository, probing it on first use.
func (v *worktreeValidator) source(repoRoot string) *sourceRepoState {
	key := filepath.Clean(repoRoot)
	if st, ok := v.repos[key]; ok {
		return st
	}
	st := &sourceRepoState{registered: map[string]struct{}{}}
	v.repos[key] = st

	entries, listErr := v.git.ListWorktrees(key)
	if listErr == nil {
		st.entries = entries
	}
	info, statErr := os.Stat(key)
	if statErr == nil && info.IsDir() && v.git.RevParseGitDir(key) == nil && listErr == nil {
		st.usable = true
		for _, e := range entries {
			st.registered[canonicalPath(e.Path)] = struct{}{}
		}
	}
	return st
}

// Validate checks, in order: the folder exists; `git rev-parse --git-dir`
// succeeds inside it; the source repository exists and is a git repository;
// the worktree appears in the source repository's `git worktree list`.
//
// When the source clone is gone its worktrees lose their gitdir too, so both
// checks fail; the reason then names the root cause (source_repo_missing)
// instead of the symptom (gitdir_missing).
func (v *worktreeValidator) Validate(rec domain.RegistryRecord) worktreeState {
	if rec.Status == domain.StatusCompleted {
		return worktreeState{Status: domain.StatusCompleted}
	}
	if info, err := os.Stat(rec.Path); err != nil || !info.IsDir() {
		return worktreeState{Status: domain.StatusMissing}
	}
	src := v.source(rec.RepoRoot)
	_, dotGitErr := os.Lstat(filepath.Join(rec.Path, ".git"))
	if dotGitErr != nil || v.git.RevParseGitDir(rec.Path) != nil {
		if !src.usable {
			return worktreeState{Status: domain.StatusBroken, Reason: domain.ReasonSourceRepoMissing}
		}
		return worktreeState{Status: domain.StatusBroken, Reason: domain.ReasonGitdirMissing}
	}
	if !src.usable {
		return worktreeState{Status: domain.StatusBroken, Reason: domain.ReasonSourceRepoMissing}
	}
	if _, ok := src.registered[canonicalPath(rec.Path)]; !ok {
		return worktreeState{Status: domain.StatusBroken, Reason: domain.ReasonNotRegisteredInSource}
	}
	return worktreeState{Status: domain.StatusActive}
}

// rollupStates folds worktree states into the workspace state: worst first
// (broken, missing, active). The reason is the one of the first worktree with
// the winning status, so the root wins ties.
func rollupStates(states []worktreeState) worktreeState {
	statuses := make([]string, 0, len(states))
	for _, st := range states {
		statuses = append(statuses, st.Status)
	}
	status := domain.RollupStatus(statuses)
	for _, st := range states {
		if st.Status == status {
			return st
		}
	}
	return worktreeState{Status: status}
}
