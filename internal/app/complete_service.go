package app

import (
	"errors"
	"os"
	"path/filepath"
	"strings"

	"github.com/EndersonPro/flutree/internal/domain"
)

type CompleteService struct {
	git      GitPort
	registry RegistryPort
	prompt   PromptPort
}

func NewCompleteService(git GitPort, registry RegistryPort, prompt PromptPort) *CompleteService {
	return &CompleteService{git: git, registry: registry, prompt: prompt}
}

func (s *CompleteService) Run(input domain.CompleteInput) (domain.CompleteResult, error) {
	rec, err := s.registry.Get(input.Name)
	if err != nil {
		return domain.CompleteResult{}, err
	}

	records, err := s.registry.ListRecords()
	if err != nil {
		return domain.CompleteResult{}, err
	}

	targets := associatedCompletionTargets(rec, records)
	// A legacy entry (not at <container>/root/<repo>) is fine as long as every
	// folder is already gone: there is no container to delete, only the registry
	// entries and git metadata to forget. Any other layout problem still refuses.
	var containerPath string
	var removeContainer bool
	if isLegacyRootLayout(rec) && allFoldersGone(targets) {
		containerPath, removeContainer = "", false
	} else if containerPath, removeContainer, err = completionContainerPath(rec); err != nil {
		return domain.CompleteResult{}, err
	}
	missingPathDetected := false

	for _, target := range targets {
		if _, statErr := os.Stat(target.Path); statErr != nil {
			if os.IsNotExist(statErr) {
				missingPathDetected = true
				continue
			}
			return domain.CompleteResult{}, domain.NewError(domain.CategoryPersistence, 1, "Failed to inspect worktree path during completion.", target.Path, statErr)
		}
		dirty, err := s.git.IsDirty(target.Path)
		if err != nil {
			return domain.CompleteResult{}, err
		}
		if dirty && !input.Force {
			return domain.CompleteResult{}, domain.NewError(
				domain.CategoryPrecondition, 3,
				"Worktree '"+target.Name+"' has uncommitted changes.",
				"Commit/stash changes, or use --force if you intentionally want removal.",
				nil,
			)
		}
	}

	confirmMessage := "Remove worktree '" + rec.Name + "' at '" + rec.Path + "'?"
	if len(targets) > 1 {
		confirmMessage = "Remove worktree '" + rec.Name + "' and its associated package worktrees?"
	}

	confirmed, err := s.prompt.Confirm(
		confirmMessage,
		input.NonInteractive,
		input.Yes,
	)
	if err != nil {
		return domain.CompleteResult{}, err
	}
	if !confirmed {
		return domain.CompleteResult{}, domain.NewError(domain.CategoryInput, 2, "Completion cancelled by user.", "", nil)
	}

	gone := map[string]bool{}
	for _, target := range targets {
		if _, statErr := os.Stat(target.Path); statErr != nil {
			if os.IsNotExist(statErr) {
				gone[target.Name] = true
				continue
			}
			return domain.CompleteResult{}, domain.NewError(domain.CategoryPersistence, 1, "Failed to inspect worktree path during removal.", target.Path, statErr)
		}
		if err := s.git.RemoveWorktree(target.RepoRoot, target.Path, input.Force); err != nil {
			return domain.CompleteResult{}, err
		}
	}

	if removeContainer {
		if err := os.RemoveAll(containerPath); err != nil {
			return domain.CompleteResult{}, domain.NewError(
				domain.CategoryPersistence,
				5,
				"Failed to remove worktree container directory.",
				containerPath,
				err,
			)
		}
	}

	// Worktrees deleted by hand: forget their git metadata (or they stay
	// "prunable" and block re-creating the same path) with the routine prune and
	// doctor --fix share. Best effort, because the metadata may already be gone;
	// only these exact flutree-managed paths are touched.
	remover := goneRecordRemover{git: s.git, registry: s.registry}
	for _, target := range targets {
		if gone[target.Name] {
			remover.RemoveMetadata(target)
		}
	}

	for _, target := range targets {
		if _, err := s.registry.MarkCompleted(target.Name); err != nil {
			return domain.CompleteResult{}, err
		}
	}

	result := domain.CompleteResult{
		Record:        rec,
		RemovedBranch: false,
		NextStep:      "",
		StaleCleaned:  missingPathDetected,
	}
	if input.DeleteMergedBranches {
		result.Branches = s.deleteMergedBranches(targets)
		for _, b := range result.Branches {
			if b.Status == domain.BranchDeleted {
				result.RemovedBranch = true
			}
		}
	}
	return result, nil
}

// deleteMergedBranches runs after the worktrees are gone. For each repository
// and workspace branch it deletes the branch with `git branch -d` only when it
// is merged into origin/<base> (the local base without an origin ref), and
// reports every branch as deleted or kept with the reason. It never uses -D
// and never fails the completion: the worktrees are already removed.
func (s *CompleteService) deleteMergedBranches(targets []domain.RegistryRecord) []domain.BranchOutcome {
	var out []domain.BranchOutcome
	seen := map[string]struct{}{}
	for _, t := range targets {
		key := t.RepoRoot + "\x00" + t.Branch
		if _, dup := seen[key]; dup {
			continue
		}
		seen[key] = struct{}{}
		outcome := domain.BranchOutcome{RepoRoot: t.RepoRoot, Branch: t.Branch, Status: domain.BranchKept}
		switch {
		case strings.TrimSpace(t.Branch) == "" || strings.TrimSpace(t.RepoRoot) == "":
			outcome.Reason = "no branch or repository recorded"
		case strings.TrimSpace(t.BaseBranch) == "":
			outcome.Reason = "no base branch recorded, so it cannot be checked for merge"
		default:
			s.deleteOne(&outcome, t)
		}
		out = append(out, outcome)
	}
	return out
}

func (s *CompleteService) deleteOne(outcome *domain.BranchOutcome, t domain.RegistryRecord) {
	merged, comparedTo, err := s.git.BranchMergedInto(t.RepoRoot, t.Branch, t.BaseBranch)
	outcome.ComparedTo = comparedTo
	if err != nil {
		outcome.Reason = "could not check whether it is merged: " + errorDetail(err)
		return
	}
	if !merged {
		outcome.Reason = "not merged into " + comparedTo
		return
	}
	if entries, listErr := s.git.ListWorktrees(t.RepoRoot); listErr == nil {
		for _, e := range entries {
			if e.Branch == t.Branch {
				outcome.Reason = "checked out in " + e.Path
				return
			}
		}
	}
	if err := s.git.DeleteMergedBranch(t.RepoRoot, t.Branch); err != nil {
		outcome.Reason = "git refused to delete it: " + errorDetail(err)
		return
	}
	outcome.Status = domain.BranchDeleted
}

// errorDetail is the most specific text of an error: the hint of an AppError
// (git's own output) when present, else its message.
func errorDetail(err error) string {
	var appErr *domain.AppError
	if errors.As(err, &appErr) && strings.TrimSpace(appErr.Hint) != "" {
		return strings.TrimSpace(appErr.Hint)
	}
	return err.Error()
}

// isLegacyRootLayout reports whether a root record is not at
// <container>/root/<repository>.
func isLegacyRootLayout(record domain.RegistryRecord) bool {
	if _, isPackage := splitPackageRecordName(record.Name); isPackage {
		return false
	}
	return filepath.Base(filepath.Dir(filepath.Clean(record.Path))) != "root"
}

// allFoldersGone reports whether none of the targets has a folder on disk.
func allFoldersGone(targets []domain.RegistryRecord) bool {
	for _, t := range targets {
		if _, err := os.Lstat(t.Path); !os.IsNotExist(err) {
			return false
		}
	}
	return true
}

func associatedCompletionTargets(record domain.RegistryRecord, records []domain.RegistryRecord) []domain.RegistryRecord {
	if _, isPackage := splitPackageRecordName(record.Name); isPackage {
		return []domain.RegistryRecord{record}
	}

	targets := []domain.RegistryRecord{record}
	prefix := record.Name + "__pkg__"
	for _, candidate := range records {
		if len(candidate.Name) > len(prefix) && candidate.Name[:len(prefix)] == prefix {
			targets = append(targets, candidate)
		}
	}
	return targets
}

func completionContainerPath(record domain.RegistryRecord) (string, bool, error) {
	if _, isPackage := splitPackageRecordName(record.Name); isPackage {
		return "", false, nil
	}

	recordPath := filepath.Clean(record.Path)
	rootSegment := filepath.Dir(recordPath)
	if filepath.Base(rootSegment) != "root" {
		return "", false, domain.NewError(
			domain.CategoryPrecondition,
			3,
			"Cannot determine worktree container for root completion.",
			"Expected root worktree path in '<container>/root/<repository>'.",
			nil,
		)
	}

	container := filepath.Clean(filepath.Dir(rootSegment))
	if container == "" || container == "." || container == string(filepath.Separator) {
		return "", false, domain.NewError(
			domain.CategoryPrecondition,
			3,
			"Cannot determine safe container path for completion.",
			"Container path resolved to a protected location.",
			nil,
		)
	}

	scope := filepath.Clean(destinationRoot())
	if !isPathWithinScope(container, scope) {
		return "", false, domain.NewError(
			domain.CategoryPrecondition,
			3,
			"Refusing to remove container outside managed destination root.",
			"Container: "+container+" | Expected root: "+scope,
			nil,
		)
	}

	if filepath.Base(container) != normalizeWorktreeName(record.Name) {
		return "", false, domain.NewError(
			domain.CategoryPrecondition,
			3,
			"Refusing to remove container with mismatched worktree name.",
			"Container folder: "+filepath.Base(container)+" | Record name: "+normalizeWorktreeName(record.Name),
			nil,
		)
	}

	return container, true, nil
}

func isPathWithinScope(path, scope string) bool {
	if path == "" || scope == "" {
		return false
	}
	rel, err := filepath.Rel(scope, path)
	if err != nil {
		return false
	}
	if rel == "." || rel == ".." {
		return false
	}
	return !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}
