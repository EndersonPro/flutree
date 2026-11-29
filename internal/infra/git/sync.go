package git

import (
	"errors"
	"os"
	"path/filepath"
	"strings"

	"github.com/EndersonPro/flutree/internal/domain"
)

// This file is the git capability behind `flutree sync` (app.SyncPort). Every
// method works on the worktree it is given and never moves a local branch other
// than the one checked out there.

// originBaseRef is the remote-tracking ref sync merges: always the full name, so
// a local branch called origin/<base> can never be picked by mistake.
func originBaseRef(base string) string { return "refs/remotes/origin/" + strings.TrimSpace(base) }

// FetchOriginBase fetches origin/<base> into its remote-tracking ref and nothing
// else: the local <base> branch and every other ref stay as they are. It returns
// domain.ErrSyncNoOrigin when there is no origin remote, domain.ErrOriginBaseMissing
// when origin answered without that branch, and a typed domain.ErrFetchFailed
// error when origin could not be reached.
func (g *Gateway) FetchOriginBase(path, base string) error {
	base = strings.TrimSpace(base)
	found, remoteURL, err := g.lsRemoteHead(path, base)
	if errors.Is(err, errNoOrigin) {
		return domain.ErrSyncNoOrigin
	}
	if err != nil {
		return err
	}
	if !found {
		return domain.ErrOriginBaseMissing
	}
	refspec := "+refs/heads/" + base + ":" + originBaseRef(base)
	if out, code, runErr := g.runExit(path, "fetch", "--no-tags", "origin", refspec); code != 0 {
		return domain.NewFetchError(filepath.Base(path), "origin", remoteURL, strings.TrimSpace(out), runErr)
	}
	return nil
}

// OriginBaseExists reports whether refs/remotes/origin/<base> exists locally.
func (g *Gateway) OriginBaseExists(path, base string) bool {
	return g.refExists(path, originBaseRef(base)+"^{commit}")
}

// SyncWorktreeState reports the checked-out branch and any merge, rebase,
// cherry-pick or revert in progress in the worktree.
func (g *Gateway) SyncWorktreeState(path string) (domain.SyncWorktreeState, error) {
	gitDir, err := g.run(path, "rev-parse", "--absolute-git-dir")
	if err != nil {
		return domain.SyncWorktreeState{}, err
	}
	gitDir = strings.TrimSpace(gitDir)
	state := domain.SyncWorktreeState{Operation: operationInProgress(gitDir)}
	if branch, symErr := g.run(path, "symbolic-ref", "--short", "-q", "HEAD"); symErr == nil {
		state.Branch = strings.TrimSpace(branch)
	}
	state.Detached = state.Branch == ""
	return state, nil
}

func operationInProgress(gitDir string) string {
	for _, op := range []struct{ file, name string }{
		{"MERGE_HEAD", "merge"},
		{"rebase-merge", "rebase"},
		{"rebase-apply", "rebase"},
		{"CHERRY_PICK_HEAD", "cherry-pick"},
		{"REVERT_HEAD", "revert"},
	} {
		if _, err := os.Stat(filepath.Join(gitDir, op.file)); err == nil {
			return op.name
		}
	}
	return ""
}

// AheadBehindOrigin counts the commits of HEAD missing from origin/<base>
// (ahead) and the commits of origin/<base> missing from HEAD (behind), from the
// local remote-tracking ref (no network).
func (g *Gateway) AheadBehindOrigin(path, base string) (int, int, error) {
	return g.countAheadBehind(path, originBaseRef(base))
}

// PredictSyncConflicts lists the files a merge of origin/<base> into HEAD would
// conflict in, without touching the worktree or the index (git merge-tree).
func (g *Gateway) PredictSyncConflicts(path, base string) ([]string, error) {
	out, code, runErr := g.runExit(path, "merge-tree", "--write-tree", "--name-only", "--no-messages", "HEAD", originBaseRef(base))
	switch code {
	case 0:
		return []string{}, nil
	case 1:
		files := []string{}
		lines := strings.Split(strings.TrimSpace(out), "\n")
		for _, line := range lines[min(1, len(lines)):] {
			if line = strings.TrimSpace(line); line == "" {
				break
			}
			files = append(files, line)
		}
		return files, nil
	}
	return nil, domain.NewError(domain.CategoryGit, 1, "Could not predict conflicts with git merge-tree.", strings.TrimSpace(out), runErr)
}

// UpstreamChangedFiles lists the files origin/<base> changed since it diverged
// from HEAD (git diff HEAD...origin/<base>), slash-separated: what a sync
// would bring in.
func (g *Gateway) UpstreamChangedFiles(path, base string) ([]string, error) {
	return g.ChangedFiles(path, "HEAD..."+originBaseRef(base), "")
}

// HeadSHA returns the commit HEAD points to.
func (g *Gateway) HeadSHA(path string) (string, error) {
	out, err := g.run(path, "rev-parse", "HEAD")
	return strings.TrimSpace(out), err
}

// ChangedFiles lists the files that differ between two commits, slash-separated
// (from alone may be a three-dot range).
func (g *Gateway) ChangedFiles(path, from, to string) ([]string, error) {
	args := []string{"diff", "--name-only", from}
	if to != "" {
		args = append(args, to)
	}
	out, err := g.run(path, args...)
	if err != nil {
		return nil, err
	}
	files := []string{}
	for _, line := range strings.Split(out, "\n") {
		if line = strings.TrimSpace(line); line != "" {
			files = append(files, line)
		}
	}
	return files, nil
}

// SyncUpdate brings origin/<base> into the worktree: action is
// domain.SyncActionFastForward (`merge --ff-only`), SyncActionMerge
// (`merge --no-edit`) or SyncActionRebase. On a conflict it aborts the merge or
// rebase, verifies the worktree is back where it started and returns the
// conflicting files with a nil error. Any other failure aborts too and is
// returned as an error.
func (g *Gateway) SyncUpdate(path, base, action string) ([]string, error) {
	ref := originBaseRef(base)
	before, err := g.HeadSHA(path)
	if err != nil {
		return nil, err
	}
	var args []string
	switch action {
	case domain.SyncActionFastForward:
		args = []string{"merge", "--ff-only", ref}
	case domain.SyncActionMerge:
		args = []string{"merge", "--no-edit", ref}
	case domain.SyncActionRebase:
		args = []string{"rebase", ref}
	default:
		return nil, domain.NewError(domain.CategoryInput, 2, "Unknown sync action: "+action+".", "", nil)
	}
	out, code, runErr := g.runExit(path, args...)
	if code == 0 {
		return nil, nil
	}
	conflicts := g.unmergedFiles(path)
	abortArgs := []string{"merge", "--abort"}
	if action == domain.SyncActionRebase {
		abortArgs = []string{"rebase", "--abort"}
	}
	gitDir, _ := g.run(path, "rev-parse", "--absolute-git-dir")
	if operationInProgress(strings.TrimSpace(gitDir)) != "" {
		if abortOut, abortCode, abortErr := g.runExit(path, abortArgs...); abortCode != 0 {
			return nil, domain.NewError(domain.CategoryGit, 1, "git "+strings.Join(abortArgs, " ")+" failed after a conflict.", strings.TrimSpace(abortOut), abortErr)
		}
	}
	if err := g.verifyRestored(path, before); err != nil {
		return nil, err
	}
	if len(conflicts) > 0 {
		return conflicts, nil
	}
	return nil, domain.NewError(domain.CategoryGit, 1, "git "+strings.Join(args, " ")+" failed.", strings.TrimSpace(out), runErr)
}

// unmergedFiles lists the paths with unresolved conflicts.
func (g *Gateway) unmergedFiles(path string) []string {
	out, err := g.run(path, "diff", "--name-only", "--diff-filter=U")
	if err != nil {
		return nil
	}
	files := []string{}
	for _, line := range strings.Split(out, "\n") {
		if line = strings.TrimSpace(line); line != "" {
			files = append(files, line)
		}
	}
	return files
}

// verifyRestored checks that an aborted merge or rebase left the worktree on
// HEAD before, with no operation in progress and no unresolved path.
func (g *Gateway) verifyRestored(path, before string) error {
	state, err := g.SyncWorktreeState(path)
	if err != nil {
		return err
	}
	head, err := g.HeadSHA(path)
	if err != nil {
		return err
	}
	if state.Operation != "" || head != before || len(g.unmergedFiles(path)) > 0 {
		return domain.NewError(domain.CategoryGit, 1, "The worktree was not restored after aborting the sync.",
			"Path: "+path+" | run 'git status' there; expected HEAD "+before+", found "+head+" with operation '"+state.Operation+"'.", nil)
	}
	return nil
}
