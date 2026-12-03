package app

import (
	"fmt"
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

// caseInsensitivePort is the optional git capability that reads
// core.ignorecase.
type caseInsensitivePort interface {
	CaseInsensitive(repoRoot string) bool
}

// checkRefCaseCollisions compares the ref path of every new branch with the
// existing local refs in refs/heads, ignoring case. On a case-insensitive
// repository (core.ignorecase=true) a collision refuses the
// plan with exit 2: git would store the ref under the existing directory and
// leave the worktree HEAD unborn. On a case-sensitive one it only warns.
func (s *CreateService) checkRefCaseCollisions(targets []domain.PlannedWorktree, ticket string) ([]string, error) {
	var warnings []string
	for _, t := range targets {
		local, _, err := s.git.ListBranches(t.Repo.RepoRoot)
		if err != nil {
			continue
		}
		exists := false
		for _, l := range local {
			if l == t.Branch {
				exists = true
			}
		}
		if exists {
			continue // an existing branch is reused, no ref is created
		}
		collisions, omitted := domain.RefCaseCollisions(t.Branch, local)
		if len(collisions) == 0 {
			continue
		}
		var parts, refs []string
		for _, c := range collisions {
			parts = append(parts, "'"+c.Prefix+"' vs existing '"+c.Existing+"'")
			refs = append(refs, c.Refs...)
		}
		refList := strings.Join(refs, ", ")
		if omitted > 0 {
			refList += fmt.Sprintf(", and %d more", omitted)
		}
		what := "Branch '" + t.Branch + "' collides by case with existing refs of " + t.Repo.Name + ": " + strings.Join(parts, ", ") + " (" + refList + ")."
		respelled := domain.RespellBranch(t.Branch, collisions)
		ci, ok := s.git.(caseInsensitivePort)
		if !ok || !ci.CaseInsensitive(t.Repo.RepoRoot) {
			warnings = append(warnings, what+" This repository is case-sensitive, so it works here, but the spelling breaks on a case-insensitive file system (macOS, Windows); consider '"+respelled+"'.")
			continue
		}
		hint := "Nothing was created. Use the existing spelling: "
		if existing := existingTicketSpelling(ticket, collisions); existing != "" {
			hint += "--ticket " + existing + " (MCP: ticket), or "
		}
		hint += "--branch " + respelled + " (MCP: branch)."
		e := domain.NewError(domain.CategoryInput, 2,
			what+" This repository is case-insensitive (core.ignorecase=true): git would store the ref under the existing directory and leave the worktree HEAD unborn.",
			hint, nil)
		details := map[string]any{"repo": t.Repo.Name, "branch": t.Branch, "collisions": collisions, "suggested_branch": respelled}
		if omitted > 0 {
			details["omitted_refs"] = omitted
		}
		e.Details = details
		return nil, e
	}
	return warnings, nil
}

// existingTicketSpelling returns the existing spelling of ticket when a
// colliding directory differs from its existing spelling only in ticket.
func existingTicketSpelling(ticket string, collisions []domain.RefCaseCollision) string {
	if ticket == "" {
		return ""
	}
	for _, c := range collisions {
		mine, theirs := strings.Split(c.Prefix, "/"), strings.Split(c.Existing, "/")
		for i := range mine {
			if mine[i] != theirs[i] && strings.Contains(mine[i], ticket) {
				if idx := strings.Index(mine[i], ticket); idx >= 0 && len(theirs[i]) == len(mine[i]) {
					return theirs[i][idx : idx+len(ticket)]
				}
			}
		}
	}
	return ""
}

// BaseDriftPort is the optional git capability that compares the local base
// with origin/<base> from local refs (no fetch).
type BaseDriftPort interface {
	// BaseDrift counts the commits refs/heads/<base> lacks versus
	// refs/remotes/origin/<base>; local and remote say which refs exist.
	BaseDrift(repoRoot, base string) (behind int, local, remote bool)
}

// planBaseStart applies create.base_source and warns about stale local bases.
// With origin every new branch starts from refs/remotes/origin/<base> (which
// must exist locally); the source repositories are never moved. With local
// (the default) a local <base> behind origin/<base> is warned about, unless
// --sync-with-remote fetches the bases anyway.
func (s *CreateService) planBaseStart(root *domain.PlannedWorktree, packages []domain.PlannedWorktree, input domain.CreateInput, workspace string, branchPlan []domain.BranchPlanEntry) ([]string, error) {
	mode := domain.CreateBaseStartLocal
	if s.baseStart != nil {
		if v, err := s.baseStart(); err == nil && v != "" {
			mode = v
		}
	}
	drift, ok := s.git.(BaseDriftPort)
	if !ok {
		return nil, nil
	}
	var warnings []string
	targets := append([]*domain.PlannedWorktree{root}, ptrs(packages)...)
	for _, t := range targets {
		// A branch that already exists is reused: its base is never read.
		if !s.needsNewBranch(*t, input.FromExisting, branchPlan) {
			continue
		}
		behind, local, remote := drift.BaseDrift(t.Repo.RepoRoot, t.BaseBranch)
		if mode == domain.CreateBaseStartOrigin && !input.SyncWithRemote {
			if !remote {
				return nil, domain.NewError(domain.CategoryInput, 2,
					"create.base_source is origin but "+t.Repo.Name+" has no refs/remotes/origin/"+t.BaseBranch+" in its local refs.",
					"Fetch it with `git -C "+t.Repo.RepoRoot+" fetch origin "+t.BaseBranch+"`, pass --sync-with-remote, or set `flutree config set create.base_source local`.", nil)
			}
			t.StartRef = "refs/remotes/origin/" + t.BaseBranch
			continue
		}
		if input.SyncWithRemote || !local || !remote || behind == 0 {
			continue
		}
		warnings = append(warnings, fmt.Sprintf("%s: local %s is %d commit(s) behind origin/%s (local refs, not fetched); the worktree starts from the local %s. Pass --sync-with-remote, or run 'flutree sync %s --ff-only' right after creating (or set create.base_source origin).",
			t.Repo.Name, t.BaseBranch, behind, t.BaseBranch, t.BaseBranch, workspace))
	}
	return warnings, nil
}

func ptrs(in []domain.PlannedWorktree) []*domain.PlannedWorktree {
	out := make([]*domain.PlannedWorktree, len(in))
	for i := range in {
		out[i] = &in[i]
	}
	return out
}

// needsNewBranch reports whether create makes target's branch from its base:
// under --from-existing when the branch plan says new, otherwise when the
// branch does not exist locally.
func (s *CreateService) needsNewBranch(t domain.PlannedWorktree, fromExisting bool, branchPlan []domain.BranchPlanEntry) bool {
	if fromExisting {
		for _, e := range branchPlan {
			if e.Repo == t.Repo.Name {
				return e.Source == domain.BranchSourceNew
			}
		}
		return true
	}
	exists, err := s.git.BranchExists(t.Repo.RepoRoot, t.Branch)
	return err != nil || !exists
}
