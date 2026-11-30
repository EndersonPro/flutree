package git

import (
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/EndersonPro/flutree/internal/domain"
)

// OriginBranchTracked reports, from local refs only (nothing touches the
// network), whether refs/remotes/origin/<branch> exists. known is false when
// the repository has no origin remote-tracking ref at all (no origin, or never
// fetched/pushed): then the absence of the ref proves nothing.
func (g *Gateway) OriginBranchTracked(repoRoot, branch string) (tracked, known bool, err error) {
	branch = strings.TrimSpace(branch)
	if branch == "" {
		return false, false, nil
	}
	refs, err := g.run(repoRoot, "for-each-ref", "--count=1", "--format=%(refname)", "refs/remotes/origin/")
	if err != nil {
		return false, false, err
	}
	if strings.TrimSpace(refs) == "" {
		return false, false, nil
	}
	return g.refExists(repoRoot, "refs/remotes/origin/"+branch), true, nil
}

// OriginBranchDelta counts the commits of branch that refs/remotes/origin/<branch>
// lacks (ahead) and the commits of that ref the branch lacks (behind), from
// local refs only. known is false when either ref does not exist.
func (g *Gateway) OriginBranchDelta(repoRoot, branch string) (ahead, behind int, known bool, err error) {
	branch = strings.TrimSpace(branch)
	if branch == "" || !g.refExists(repoRoot, "refs/remotes/origin/"+branch+"^{commit}") || !g.refExists(repoRoot, "refs/heads/"+branch+"^{commit}") {
		return 0, 0, false, nil
	}
	out, err := g.run(repoRoot, "rev-list", "--left-right", "--count", "refs/remotes/origin/"+branch+"...refs/heads/"+branch)
	if err != nil {
		return 0, 0, false, err
	}
	parts := strings.Fields(out)
	if len(parts) != 2 {
		return 0, 0, false, domain.NewError(domain.CategoryGit, 1, "Unexpected rev-list output.", out, nil)
	}
	behind, errB := strconv.Atoi(parts[0])
	ahead, errA := strconv.Atoi(parts[1])
	if errB != nil || errA != nil {
		return 0, 0, false, domain.NewError(domain.CategoryGit, 1, "Failed to parse the ahead/behind counters.", out, nil)
	}
	return ahead, behind, true, nil
}

// UpstreamIsOrigin reports whether branch already tracks origin/<branch>
// (branch.<branch>.remote=origin and branch.<branch>.merge=refs/heads/<branch>).
// A branch created from origin/<base> tracks <base> instead, so it is not.
func (g *Gateway) UpstreamIsOrigin(repoRoot, branch string) bool {
	branch = strings.TrimSpace(branch)
	if branch == "" {
		return false
	}
	remote, err := g.run(repoRoot, "config", "--get", "branch."+branch+".remote")
	if err != nil || strings.TrimSpace(remote) != "origin" {
		return false
	}
	merge, err := g.run(repoRoot, "config", "--get", "branch."+branch+".merge")
	return err == nil && strings.TrimSpace(merge) == "refs/heads/"+branch
}

// PushBranch runs `git push [-u] origin <branch>` in repoRoot and nothing else:
// no force flag and no "+" refspec exist in this adapter. It returns git's
// combined output; a non-nil error means git rejected or could not push, and
// the output says why (the caller classifies it). Prompting for credentials is
// disabled so a missing credential fails instead of hanging.
func (g *Gateway) PushBranch(repoRoot, branch string, setUpstream bool) (string, error) {
	args := []string{"push"}
	if setUpstream {
		args = append(args, "-u")
	}
	args = append(args, "origin", strings.TrimSpace(branch))
	cmd := exec.Command("git", args...)
	cmd.Dir = repoRoot
	cmd.Env = append(os.Environ(), "GIT_TERMINAL_PROMPT=0")
	out, err := cmd.CombinedOutput()
	return string(out), err
}

// LocalRefsFetchedAt reports when the remote-tracking refs of the repository
// (or worktree) at path were last updated: the modification time of FETCH_HEAD
// in the common git dir. ok is false when git never fetched there (no
// FETCH_HEAD), so the age of the refs is unknown. Read-only.
func (g *Gateway) LocalRefsFetchedAt(path string) (at time.Time, ok bool) {
	dir, err := g.run(path, "rev-parse", "--path-format=absolute", "--git-common-dir")
	if err != nil {
		return time.Time{}, false
	}
	info, err := os.Stat(filepath.Join(strings.TrimSpace(dir), "FETCH_HEAD"))
	if err != nil {
		return time.Time{}, false
	}
	return info.ModTime(), true
}
