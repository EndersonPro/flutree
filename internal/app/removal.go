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
	// metadataGone: git no longer lists the worktree, so there was nothing to remove.
	metadataGone = "already_gone"
)

// RemoveMetadata removes git's metadata of the worktree of rec in its source
// repository. git lists worktrees by their resolved path, so the path is
// resolved (symlinks, deepest existing parent) before it is handed to git. It returns the outcome (applied, skipped or failed) and a message.
func (r goneRecordRemover) RemoveMetadata(rec domain.RegistryRecord) (string, string) {
	switch {
	case folderExists(rec.Path):
		return fixSkipped, "the folder exists again; its git metadata was kept"
	case rec.RepoRoot == "" || !folderExists(rec.RepoRoot):
		return fixSkipped, "source repository folder is gone"
	}
	if err := r.git.RemoveWorktreeMetadata(rec.RepoRoot, canonicalLoose(rec.Path)); err != nil {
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

// recordRemoval is what RemoveRecord did to one entry: the outcome of the git
// metadata step is kept apart from the registry entry, so a caller never
// reports metadata that is still there as removed.
type recordRemoval struct {
	Name string
	Path string
	// Metadata is fixApplied, metadataGone, fixSkipped or fixFailed; MetadataMessage says why.
	Metadata        string
	MetadataMessage string
}

// RemoveRecord removes both: the git metadata and then the registry entry,
// whose failure is returned. A metadata failure never blocks the registry
// entry (the folder is gone, so there is nothing to protect) but it is
// returned in the result for the caller to show. Metadata that git does not
// list any more counts as already gone, not as a failure.
func (r goneRecordRemover) RemoveRecord(rec domain.RegistryRecord) (recordRemoval, error) {
	out := recordRemoval{Name: rec.Name, Path: rec.Path}
	if folderExists(rec.Path) {
		return out, domain.NewError(domain.CategoryPrecondition, 3, "Refusing to forget a worktree whose folder exists.", rec.Path, nil)
	}
	out.Metadata, out.MetadataMessage = r.RemoveMetadata(rec)
	if out.Metadata == fixFailed && !r.gitStillLists(rec) {
		out.Metadata, out.MetadataMessage = metadataGone, "git no longer lists the worktree"
	}
	if status, message := r.RemoveEntry(rec); status == fixFailed {
		return out, domain.NewError(domain.CategoryPersistence, 5, "Failed to remove the registry entry of '"+rec.Name+"'.", message, nil)
	}
	return out, nil
}

// gitStillLists reports whether the source repository of rec still tracks its
// (gone) folder as a linked worktree, comparing paths with symlinks resolved.
func (r goneRecordRemover) gitStillLists(rec domain.RegistryRecord) bool {
	entries, err := r.git.ListWorktrees(rec.RepoRoot)
	if err != nil {
		return true // cannot tell: never claim it is gone
	}
	want := canonicalLoose(rec.Path)
	for i, e := range entries {
		if i > 0 && !e.IsBare && canonicalLoose(e.Path) == want {
			return true
		}
	}
	return false
}
