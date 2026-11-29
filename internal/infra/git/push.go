package git

import (
	"os"
	"os/exec"
	"strings"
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
