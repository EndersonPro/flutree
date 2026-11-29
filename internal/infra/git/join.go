package git

import (
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"github.com/EndersonPro/flutree/internal/domain"
)

// InspectBranch reads what the repository knows about branch for
// `create --from-existing`. The name is matched case-insensitively against the
// local branches and origin's heads; the real spelling is returned in Name.
//
// Online it asks origin with `git ls-remote --heads` and fetches the matching
// branch into refs/remotes/origin/<name> (fetch only: no local branch is ever
// moved here). An origin that cannot be queried is a typed fetch error
// (domain.ErrFetchFailed). Offline it reads refs/remotes/origin/* as they are.
// A repository without an origin remote simply has no remote branches.
//
// Two names that differ only by case (for example a local feature/x and an
// origin Feature/x) are an error: flutree never guesses which one is meant.
func (g *Gateway) InspectBranch(repoRoot, branch string, offline bool) (domain.BranchState, error) {
	branch = strings.TrimSpace(branch)
	if branch == "" {
		return domain.BranchState{}, domain.NewError(domain.CategoryInput, 2, "Target branch cannot be empty.", "Pass --branch or rely on the default branch contract.", nil)
	}
	locals, err := g.branchNames(repoRoot, "refs/heads/")
	if err != nil {
		return domain.BranchState{}, err
	}
	remotes, remoteURL, err := g.remoteBranchNames(repoRoot, offline)
	if err != nil {
		return domain.BranchState{}, err
	}

	local, remote := matchFold(locals, branch), matchFold(remotes, branch)
	names := map[string]bool{}
	for _, n := range append(append([]string{}, local...), remote...) {
		names[n] = true
	}
	if len(names) > 1 {
		spellings := make([]string, 0, len(names))
		for n := range names {
			spellings = append(spellings, n)
		}
		sort.Strings(spellings)
		err := domain.NewError(domain.CategoryPrecondition, 3,
			"Branch names differ only by case in '"+filepath.Base(repoRoot)+"': "+strings.Join(spellings, ", ")+".",
			"flutree will not guess which one is meant. Pass --branch with the exact spelling, or remove the extra branch.", nil)
		err.Details = map[string]any{"repo": filepath.Base(repoRoot), "branches": spellings}
		return domain.BranchState{}, err
	}

	state := domain.BranchState{Requested: branch, Name: branch, Source: domain.BranchSourceNew, Offline: offline}
	switch {
	case len(local) > 0 && len(remote) > 0:
		state.Source = domain.BranchSourceBoth
	case len(local) > 0:
		state.Source = domain.BranchSourceLocal
	case len(remote) > 0:
		state.Source = domain.BranchSourceOrigin
	default:
		return state, nil
	}
	if len(local) > 0 {
		state.Name = local[0]
	} else {
		state.Name = remote[0]
	}

	if len(remote) > 0 && !offline {
		spec := "+refs/heads/" + state.Name + ":refs/remotes/origin/" + state.Name
		if out, code, runErr := g.runExit(repoRoot, "fetch", "origin", spec); code != 0 {
			return domain.BranchState{}, domain.NewFetchError(filepath.Base(repoRoot), "origin", remoteURL, strings.TrimSpace(out), runErr)
		}
	}
	if state.Source == domain.BranchSourceBoth {
		out, err := g.run(repoRoot, "rev-list", "--left-right", "--count", "refs/heads/"+state.Name+"...refs/remotes/origin/"+state.Name)
		if err != nil {
			return domain.BranchState{}, domain.NewError(domain.CategoryGit, 1, "Failed to compare local branch against origin.", "Branch: "+state.Name, err)
		}
		parts := strings.Fields(out)
		if len(parts) != 2 {
			return domain.BranchState{}, domain.NewError(domain.CategoryGit, 1, "Failed to parse branch divergence output.", "Branch: "+state.Name+" | Output: "+strings.TrimSpace(out), nil)
		}
		state.Ahead, _ = strconv.Atoi(parts[0])
		state.Behind, _ = strconv.Atoi(parts[1])
		state.Diverged = state.Ahead > 0 && state.Behind > 0
	}
	return state, nil
}

// SetUpstream makes local branch track origin/<branch> (git branch
// --set-upstream-to); the remote-tracking ref must exist.
func (g *Gateway) SetUpstream(repoRoot, branch string) error {
	if _, err := g.run(repoRoot, "branch", "--set-upstream-to=origin/"+branch, branch); err != nil {
		return domain.NewError(domain.CategoryGit, 1, "Failed to set the upstream of '"+branch+"' to origin/"+branch+".", "Repository: "+filepath.Base(repoRoot), err)
	}
	return nil
}

// CreateBranchFromOrigin creates local branch from refs/remotes/origin/<branch>
// (which InspectBranch fetched), tracking it. It never overwrites a branch.
func (g *Gateway) CreateBranchFromOrigin(repoRoot, branch string) error {
	if _, err := g.run(repoRoot, "branch", "--track", branch, "refs/remotes/origin/"+branch); err != nil {
		return domain.NewError(domain.CategoryGit, 1, "Failed to create local branch '"+branch+"' from origin/"+branch+".", "Repository: "+filepath.Base(repoRoot), err)
	}
	return nil
}

// FastForwardBranch moves local branch to origin/<branch> only when the local
// branch has no commit of its own (it is an ancestor of the origin ref), so no
// work can be lost. Anything else is refused; it never resets or forces a
// branch that holds commits missing from origin.
func (g *Gateway) FastForwardBranch(repoRoot, branch string) error {
	local, remote := "refs/heads/"+branch, "refs/remotes/origin/"+branch
	if _, code, _ := g.runExit(repoRoot, "merge-base", "--is-ancestor", local, remote); code != 0 {
		return domain.NewError(domain.CategoryPrecondition, 3, "Local branch '"+branch+"' has commits that origin does not have; it was not moved.", "Repository: "+filepath.Base(repoRoot), nil)
	}
	if _, err := g.run(repoRoot, "branch", "-f", branch, remote); err != nil {
		return domain.NewError(domain.CategoryGit, 1, "Failed to fast-forward local branch '"+branch+"' from origin.", "Repository: "+filepath.Base(repoRoot), err)
	}
	return nil
}

// branchNames lists the branch names under prefix (refs/heads/ or
// refs/remotes/origin/), without the prefix.
func (g *Gateway) branchNames(repoRoot, prefix string) ([]string, error) {
	out, err := g.run(repoRoot, "for-each-ref", "--format=%(refname)", prefix)
	if err != nil {
		return nil, domain.NewError(domain.CategoryGit, 1, "Failed to list branches.", "Repository: "+filepath.Base(repoRoot), err)
	}
	var names []string
	for _, line := range strings.Split(out, "\n") {
		name := strings.TrimPrefix(strings.TrimSpace(line), prefix)
		if name == "" || (prefix != "refs/heads/" && name == "HEAD") {
			continue
		}
		names = append(names, name)
	}
	return names, nil
}

// remoteBranchNames lists origin's branches: asking origin when online, the
// remote-tracking refs when offline. Without an origin remote there are none.
func (g *Gateway) remoteBranchNames(repoRoot string, offline bool) (names []string, remoteURL string, err error) {
	url, urlErr := g.run(repoRoot, "remote", "get-url", "origin")
	if urlErr != nil {
		return nil, "", nil
	}
	remoteURL = strings.TrimSpace(url)
	if offline {
		names, err = g.branchNames(repoRoot, "refs/remotes/origin/")
		return names, remoteURL, err
	}
	out, code, runErr := g.runExit(repoRoot, "ls-remote", "--heads", "origin")
	if code != 0 {
		return nil, remoteURL, domain.NewFetchError(filepath.Base(repoRoot), "origin", remoteURL, strings.TrimSpace(out), runErr)
	}
	for _, line := range strings.Split(out, "\n") {
		if _, ref, ok := strings.Cut(strings.TrimSpace(line), "\t"); ok && strings.HasPrefix(ref, "refs/heads/") {
			names = append(names, strings.TrimPrefix(ref, "refs/heads/"))
		}
	}
	return names, remoteURL, nil
}

func matchFold(names []string, want string) []string {
	var out []string
	for _, n := range names {
		if strings.EqualFold(n, want) {
			out = append(out, n)
		}
	}
	return out
}
