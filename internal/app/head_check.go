package app

import "github.com/EndersonPro/flutree/internal/domain"

// HeadPort is the optional git capability that checks a worktree HEAD. A git
// adapter without it cannot tell an unborn HEAD, and every HEAD counts as
// resolving.
type HeadPort interface {
	// HeadResolves runs rev-parse --verify HEAD in the worktree. ref is the
	// ref HEAD points to (refs/heads/<branch>), empty when HEAD is detached
	// or unreadable.
	HeadResolves(worktreePath string) (ok bool, ref string)
}

// headResolves asks git when the adapter can tell; otherwise HEAD resolves.
func headResolves(git any, worktreePath string) (bool, string) {
	if port, ok := git.(HeadPort); ok {
		return port.HeadResolves(worktreePath)
	}
	return true, ""
}

// brokenHeadHint is what to check when a worktree HEAD does not resolve.
func brokenHeadHint(path, repoRoot, ref string) string {
	return "Check `git -C " + path + " symbolic-ref HEAD` and `git -C " + repoRoot + " for-each-ref " + ref + "`: on a case-insensitive file system a directory of the ref path spelled with other case (for example feature/abc-1/ against feature/ABC-1/) hides the branch. Recreate the worktree with the existing spelling."
}

// verifyHead checks that the new worktree's HEAD resolves. An unborn HEAD (a
// case collision in the ref path on a case-insensitive file system stores the
// ref under another spelling) is never left behind: the caller rolls back the
// worktree and the branch this run created.
func (s *CreateService) verifyHead(target domain.PlannedWorktree) error {
	ok, ref := headResolves(s.git, target.Path)
	if ok {
		return nil
	}
	e := domain.NewError(domain.CategoryGit, 1,
		"The worktree of "+target.Repo.Name+" was created but its HEAD does not resolve ("+ref+"); it was rolled back with the branch this run created.",
		brokenHeadHint(target.Path, target.Repo.RepoRoot, ref), nil)
	e.Details = map[string]any{"repo": target.Repo.Name, "branch": target.Branch, "head_ref": ref, "rolled_back": true}
	return e
}
