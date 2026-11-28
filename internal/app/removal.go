package app

import (
	"github.com/EndersonPro/flutree/internal/domain"
)

// goneRecordRemover is the one routine that forgets a registered worktree whose
// folder no longer exists: it drops git's metadata for that exact path in the
// source repository and removes the registry entry. It never needs the
// <container>/root/<repo> layout, so legacy entries are handled like any other.
//
// prune, complete and doctor --fix all go through it. It never deletes a folder
// or a branch and refuses to act when the folder exists again.
type goneRecordRemover struct {
	git      GitPort
	registry RegistryPort
}

const (
	fixApplied = "applied"
	fixSkipped = "skipped"
	fixFailed  = "failed"
)

// RemoveMetadata removes git's metadata of the worktree of rec in its source
// repository. It returns the outcome (applied, skipped or failed) and a message.
func (r goneRecordRemover) RemoveMetadata(rec domain.RegistryRecord) (string, string) {
	switch {
	case folderExists(rec.Path):
		return fixSkipped, "the folder exists again; its git metadata was kept"
	case rec.RepoRoot == "" || !folderExists(rec.RepoRoot):
		return fixSkipped, "source repository folder is gone"
	}
	if err := r.git.RemoveWorktreeMetadata(rec.RepoRoot, rec.Path); err != nil {
		return fixFailed, err.Error()
	}
	return fixApplied, "git metadata removed"
}

// RemoveEntry removes the registry entry of rec.
func (r goneRecordRemover) RemoveEntry(rec domain.RegistryRecord) (string, string) {
	current, err := r.registry.Get(rec.Name)
	switch {
	case err != nil:
		return fixSkipped, "registry entry no longer exists"
	case folderExists(current.Path):
		return fixSkipped, "the folder exists again; the entry was kept"
	}
	if _, err := r.registry.Remove(rec.Name); err != nil {
		return fixFailed, err.Error()
	}
	return fixApplied, "registry entry removed"
}

// RemoveRecord removes both: the git metadata (best effort: it may already be
// gone) and then the registry entry, whose failure is returned.
func (r goneRecordRemover) RemoveRecord(rec domain.RegistryRecord) error {
	if folderExists(rec.Path) {
		return domain.NewError(domain.CategoryPrecondition, 3, "Refusing to forget a worktree whose folder exists.", rec.Path, nil)
	}
	r.RemoveMetadata(rec)
	if status, message := r.RemoveEntry(rec); status == fixFailed {
		return domain.NewError(domain.CategoryPersistence, 5, "Failed to remove the registry entry of '"+rec.Name+"'.", message, nil)
	}
	return nil
}
