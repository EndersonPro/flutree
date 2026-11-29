package app

import (
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/EndersonPro/flutree/internal/domain"
)

type CompleteService struct {
	git      GitPort
	registry RegistryPort
	prompt   PromptPort
	// defaultBase reads the configured default base of a repository, used to
	// infer the base of a record without base_branch (like prune does).
	defaultBase DefaultBaseSource
}

// WithDefaultBase sets where the configured default base of a repository is
// read when --delete-merged-branches has to infer a base.
func (s *CompleteService) WithDefaultBase(source DefaultBaseSource) *CompleteService {
	s.defaultBase = source
	return s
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

	var atRisk []domain.WorktreeAtRisk
	var firstDirty *domain.RegistryRecord
	for i, target := range targets {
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
		if report, risky := s.worktreeAtRisk(target, dirty); risky {
			atRisk = append(atRisk, report)
		}
		if dirty && firstDirty == nil {
			firstDirty = &targets[i]
		}
	}
	if firstDirty != nil && !input.Force {
		err := domain.NewError(
			domain.CategoryPrecondition, 3,
			"Worktree '"+firstDirty.Name+"' has uncommitted changes.",
			"Commit/stash changes, or use --force if you intentionally want removal."+describeAtRisk(atRisk),
			nil,
		)
		err.Details = map[string]any{"at_risk": atRisk}
		return domain.CompleteResult{}, err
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
		AtRisk:        atRisk,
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
// and workspace branch it decides with the merge detector prune and doctor use
// (a record without base_branch gets an inferred base, like prune's):
//   - merged into origin/<base> (ancestor): deleted with `git branch -d`;
//   - its content is already in origin/<base> (squash or rebase merge): deleted
//     with `git branch -D`, only because the detector proved it;
//   - anything else, a tie between bases, or a branch with commits on no origin
//     ref: kept, with the reason.
//
// It reports every branch as deleted or kept and never fails the completion:
// the worktrees are already removed.
func (s *CompleteService) deleteMergedBranches(targets []domain.RegistryRecord) []domain.BranchOutcome {
	var out []domain.BranchOutcome
	seen := map[string]struct{}{}
	bases := baseResolver{git: s.git, defaultBase: s.defaultBase}
	for _, t := range targets {
		key := t.RepoRoot + "\x00" + t.Branch
		if _, dup := seen[key]; dup {
			continue
		}
		seen[key] = struct{}{}
		outcome := domain.BranchOutcome{RepoRoot: t.RepoRoot, Branch: t.Branch, Status: domain.BranchKept}
		if strings.TrimSpace(t.Branch) == "" || strings.TrimSpace(t.RepoRoot) == "" {
			outcome.Reason = "no branch or repository recorded"
		} else {
			s.deleteOne(&outcome, t, bases.resolve(t))
		}
		out = append(out, outcome)
	}
	return out
}

func (s *CompleteService) deleteOne(outcome *domain.BranchOutcome, t domain.RegistryRecord, inferred baseInference) {
	if inferred.Base == "" {
		outcome.Reason = "no base branch recorded and none could be inferred, so it cannot be checked for merge"
		return
	}
	if inferred.Inferred {
		outcome.BaseBranch, outcome.BaseInferred, outcome.BaseSource = inferred.Base, true, inferred.Source
	}
	if inferred.Ambiguous {
		outcome.BaseAmbiguous = true
		outcome.BaseCandidates = evaluateBaseCandidates(s.git, t.RepoRoot, t.Branch, inferred.Candidates)
		outcome.Reason = describeAmbiguousBase(outcome.BaseCandidates, "record the base with 'flutree config set --project "+t.RepoRoot+" base_branch <branch>' and run complete again")
		return
	}
	verdict := detectMerge(s.git, t.RepoRoot, t.Branch, inferred.Base)
	outcome.ComparedTo = verdict.ComparedTo
	if verdict.Err != nil {
		outcome.Reason = "could not check whether it is merged: " + errorDetail(verdict.Err)
		return
	}
	if !verdict.Merged {
		outcome.Reason = "not merged into " + verdict.ComparedTo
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
	if port, ok := s.git.(UnpushedPort); ok {
		if commits, known, err := port.UnpushedCommits(t.RepoRoot, t.Branch); err == nil && known && len(commits) > 0 {
			outcome.UnpushedCommits = len(commits)
			outcome.Reason = plural(len(commits), "commit") + " on no origin ref (unpushed), so the branch is kept"
			return
		}
	}
	if err := s.git.DeleteMergedBranch(t.RepoRoot, t.Branch); err == nil {
		outcome.Status, outcome.MergeMethod = domain.BranchDeleted, verdict.Method
		return
	} else if verdict.Method != MergeMethodSquash || !strings.HasPrefix(verdict.ComparedTo, "origin/") {
		outcome.Reason = refusalReason(verdict, err)
		return
	}
	// git branch -d refuses a squash or rebase merge. The detector proved the
	// content is in origin/<base>, so -D loses nothing.
	if err := s.git.DeleteBranch(t.RepoRoot, t.Branch); err != nil {
		outcome.Reason = "git refused to delete it: " + errorDetail(err)
		return
	}
	outcome.Status, outcome.MergeMethod = domain.BranchDeleted, verdict.Method
}

// refusalReason explains a branch git branch -d refused and that is not
// proven to be in origin/<base>, so it is never force-deleted.
func refusalReason(verdict mergeVerdict, err error) string {
	switch {
	case verdict.Method == MergeMethodForgePR:
		return "a merged pull request was reported, but its content is not proven to be in " + verdict.ComparedTo + ", so it is not force-deleted"
	case verdict.Method == MergeMethodSquash:
		return "its content is in " + verdict.ComparedTo + ", but that is not the remote base, so it is not force-deleted"
	}
	return "git refused to delete it: " + errorDetail(err)
}

func plural(n int, noun string) string {
	if n == 1 {
		return "1 " + noun
	}
	return strconv.Itoa(n) + " " + noun + "s"
}

// atRiskListLimit caps the dirty files and unpushed commits listed per worktree.
const (
	atRiskFileLimit   = 50
	atRiskCommitLimit = 20
)

// worktreeAtRisk reports the uncommitted files and the unpushed commits of one
// worktree that still exists. risky is false when there is nothing to report.
func (s *CompleteService) worktreeAtRisk(target domain.RegistryRecord, dirty bool) (domain.WorktreeAtRisk, bool) {
	report := domain.WorktreeAtRisk{Name: target.Name, RepoRoot: target.RepoRoot, Branch: target.Branch}
	if dirty {
		if port, ok := s.git.(WorktreeStatusPort); ok {
			if entries, err := port.StatusEntries(target.Path); err == nil {
				report.DirtyCount = len(entries)
				for _, e := range entries {
					if len(report.DirtyFiles) < atRiskFileLimit {
						report.DirtyFiles = append(report.DirtyFiles, e.Path)
					}
				}
			}
		}
		if report.DirtyCount == 0 {
			if n, err := s.git.DirtyFileCount(target.Path); err == nil {
				report.DirtyCount = n
			}
		}
	}
	if port, ok := s.git.(UnpushedPort); ok {
		if commits, known, err := port.UnpushedCommits(target.RepoRoot, target.Branch); err == nil && known {
			report.UnpushedCommits = len(commits)
			if len(commits) > atRiskCommitLimit {
				commits = commits[:atRiskCommitLimit]
			}
			report.Unpushed = commits
		}
	}
	return report, report.DirtyCount > 0 || report.UnpushedCommits > 0 || dirty
}

// describeAtRisk renders the at-risk worktrees for the text refusal.
func describeAtRisk(list []domain.WorktreeAtRisk) string {
	var b strings.Builder
	for _, r := range list {
		b.WriteString("\n  " + r.Name + " (" + r.Branch + "):")
		if r.DirtyCount > 0 {
			b.WriteString("\n    " + plural(r.DirtyCount, "uncommitted file") + ": " + strings.Join(r.DirtyFiles, ", "))
			if r.DirtyCount > len(r.DirtyFiles) {
				b.WriteString(", ...")
			}
		}
		if r.UnpushedCommits > 0 {
			b.WriteString("\n    " + plural(r.UnpushedCommits, "unpushed commit") + " (kept on the branch, they do not block):")
			for _, c := range r.Unpushed {
				b.WriteString("\n      " + c.Sha + " " + c.Subject)
			}
		}
	}
	return b.String()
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
