package git

import (
	"fmt"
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
// Refs that differ only by case (for example a local feature/x and an origin
// Feature/x) are one branch when they all point at the same commit: the local
// branch is reused and tracks the remote's real spelling (Resolution
// "same_commit", CaseVariants lists them). At different commits it is an error
// that lists each ref with its commit and ahead/behind counts: flutree never
// guesses which one is meant (InspectBranchExact picks one).
func (g *Gateway) InspectBranch(repoRoot, branch string, offline bool) (domain.BranchState, error) {
	return g.inspectBranch(repoRoot, branch, offline, false)
}

// InspectBranchExact is InspectBranch for an exact, case-sensitive ref
// (--branch-for): only the branch spelled exactly like ref (as a local branch,
// an origin branch or both) is considered; its case variants are ignored.
// ref may carry the refs/heads/, refs/remotes/origin/ or origin/ prefix.
func (g *Gateway) InspectBranchExact(repoRoot, ref string, offline bool) (domain.BranchState, error) {
	return g.inspectBranch(repoRoot, ref, offline, true)
}

// InspectBranchPair re-reads a branch decision already made: the local branch
// spelled exactly local and the origin branch spelled exactly remote (either may
// be empty for none). create uses it when it applies a plan, so the choice made
// at planning time (a case-variant resolution, a --branch-for pick) is not
// reopened.
func (g *Gateway) InspectBranchPair(repoRoot, local, remote string, offline bool) (domain.BranchState, error) {
	return g.inspect(repoRoot, local, offline, false, func(locals, remotes []refInfo) ([]refInfo, []refInfo) {
		var l, r []refInfo
		if local != "" {
			l = matchExact(locals, local)
		}
		if remote != "" {
			r = matchExact(remotes, remote)
		}
		return l, r
	})
}

type refInfo struct{ name, sha string }

func (g *Gateway) inspectBranch(repoRoot, branch string, offline, exact bool) (domain.BranchState, error) {
	return g.inspect(repoRoot, branch, offline, exact, nil)
}

func (g *Gateway) inspect(repoRoot, branch string, offline, exact bool, pick func(locals, remotes []refInfo) ([]refInfo, []refInfo)) (domain.BranchState, error) {
	branch = strings.TrimSpace(branch)
	if branch == "" {
		return domain.BranchState{}, domain.NewError(domain.CategoryInput, 2, "Target branch cannot be empty.", "Pass --branch or rely on the default branch contract.", nil)
	}
	locals, err := g.branchRefs(repoRoot, "refs/heads/")
	if err != nil {
		return domain.BranchState{}, err
	}
	remotes, remoteURL, err := g.remoteBranchRefs(repoRoot, offline)
	if err != nil {
		return domain.BranchState{}, err
	}

	var local, remote []refInfo
	requested := branch
	if pick != nil {
		local, remote = pick(locals, remotes)
	} else if exact {
		branch = strings.TrimPrefix(strings.TrimPrefix(branch, "refs/heads/"), "refs/remotes/origin/")
		local, remote = matchExact(locals, branch), matchExact(remotes, branch)
		if stripped := strings.TrimPrefix(branch, "origin/"); len(local)+len(remote) == 0 && stripped != branch {
			if l, r := matchExact(locals, stripped), matchExact(remotes, stripped); len(l)+len(r) > 0 {
				branch, local, remote = stripped, l, r
			}
		}
		if len(local)+len(remote) == 0 {
			if variants := append(matchFold(locals, branch), matchFold(remotes, branch)...); len(variants) > 0 {
				names := distinctNames(variants)
				return domain.BranchState{}, domain.NewError(domain.CategoryInput, 2,
					"No branch is spelled exactly '"+branch+"' in '"+filepath.Base(repoRoot)+"'.",
					"Spellings found: "+strings.Join(names, ", ")+". Pass one of them exactly.", nil)
			}
		}
	} else {
		local, remote = matchFold(locals, branch), matchFold(remotes, branch)
	}

	state := domain.BranchState{Requested: requested, Name: branch, Source: domain.BranchSourceNew, Offline: offline}
	if exact {
		state.Requested = branch
	}
	all := append(append([]refInfo{}, local...), remote...)
	names := distinctNames(all)
	switch {
	case len(local) == 0 && len(remote) == 0:
		return state, nil
	case len(names) > 1:
		if !sameCommit(all) {
			return domain.BranchState{}, g.caseVariantsError(repoRoot, local, remote, offline)
		}
		state.CaseVariants = names
		state.Resolution = domain.BranchResolutionSameCommit
		localName, remoteName := pickSpelling(local, branch), pickSpelling(remote, branch)
		state.Name, state.Remote = localName, remoteName
		if localName == "" {
			state.Name = remoteName
		}
	default:
		state.Name = names[0]
		if len(remote) > 0 {
			state.Remote = remote[0].name
		}
	}
	switch {
	case len(local) > 0 && len(remote) > 0:
		state.Source = domain.BranchSourceBoth
	case len(local) > 0:
		state.Source = domain.BranchSourceLocal
	default:
		state.Source = domain.BranchSourceOrigin
	}

	if state.Source == domain.BranchSourceOrigin && g.CaseInsensitive(repoRoot) {
		// The local branch would be created from origin's spelling, and a local
		// branch of another spelling already holds that name on this file system.
		if clash := matchFold(locals, state.Name); len(clash) > 0 {
			return domain.BranchState{}, caseCollisionError(repoRoot, state.Name, clash[0].name)
		}
	}

	if len(remote) > 0 && !offline {
		// With case variants the tracking ref of the remote's spelling may
		// already be there and current; a fetch would only risk colliding with
		// a variant's ref on a case-insensitive file system.
		if !(state.Resolution != "" && g.trackingRefAt(repoRoot, state.Remote, remoteSHA(remote, state.Remote))) {
			spec := "+refs/heads/" + state.Remote + ":refs/remotes/origin/" + state.Remote
			if out, code, runErr := g.runExit(repoRoot, "fetch", "origin", spec); code != 0 {
				return domain.BranchState{}, domain.NewFetchError(filepath.Base(repoRoot), "origin", remoteURL, strings.TrimSpace(out), runErr)
			}
		}
	}
	if state.Source == domain.BranchSourceBoth {
		out, err := g.run(repoRoot, "rev-list", "--left-right", "--count", "refs/heads/"+state.Name+"...refs/remotes/origin/"+state.Remote)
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

// caseVariantsError is the refusal for refs that differ only by case and point
// at different commits: every ref with its commit and ahead/behind counts
// against the others, and how to pick one.
func (g *Gateway) caseVariantsError(repoRoot string, local, remote []refInfo, offline bool) error {
	repo := filepath.Base(repoRoot)
	var refs []domain.CaseVariantRef
	for _, l := range local {
		refs = append(refs, domain.CaseVariantRef{Ref: "refs/heads/" + l.name, Name: l.name, Commit: l.sha})
	}
	for _, r := range remote {
		refs = append(refs, domain.CaseVariantRef{Ref: "refs/remotes/origin/" + r.name, Name: r.name, Remote: true, Commit: r.sha})
		if !offline && !g.hasCommit(repoRoot, r.sha) {
			// Bring the objects of origin's variant to count against it (fetch only).
			g.runExit(repoRoot, "fetch", "origin", "refs/heads/"+r.name)
		}
	}
	for i := range refs {
		for j := range refs {
			if i == j || refs[i].Commit == refs[j].Commit {
				continue
			}
			out, err := g.run(repoRoot, "rev-list", "--left-right", "--count", refs[i].Commit+"..."+refs[j].Commit)
			if err != nil {
				continue
			}
			if parts := strings.Fields(out); len(parts) == 2 {
				ahead, _ := strconv.Atoi(parts[0])
				behind, _ := strconv.Atoi(parts[1])
				refs[i].Against = append(refs[i].Against, domain.CaseVariantCount{Other: refs[j].Ref, Ahead: ahead, Behind: behind})
			}
		}
	}
	spellings := distinctNames(append(append([]refInfo{}, local...), remote...))
	var hint strings.Builder
	hint.WriteString("They point at different commits, so flutree will not guess which one is meant:\n")
	for _, ref := range refs {
		hint.WriteString("  " + ref.Ref + " @ " + shortSHA(ref.Commit))
		var counts []string
		for _, c := range ref.Against {
			counts = append(counts, fmt.Sprintf("ahead %d, behind %d vs %s", c.Ahead, c.Behind, c.Other))
		}
		if len(counts) > 0 {
			hint.WriteString(" (" + strings.Join(counts, "; ") + ")")
		}
		hint.WriteString("\n")
	}
	example := spellings[0]
	if g.CaseInsensitive(repoRoot) && len(local) > 0 {
		// This file system cannot hold a second local branch spelled differently:
		// only the local spelling can be used here.
		example = distinctNames(local)[0]
		hint.WriteString("This repository is on a case-insensitive file system, which cannot hold both spellings as local branches, so only the local spelling '" + example + "' can be used here.\n")
	}
	hint.WriteString("Pick one with --branch-for " + repo + "=<exact ref> (for example --branch-for " + repo + "=" + example + "; MCP: branch_for={\"" + repo + "\": \"<exact ref>\"}); --branch keeps applying to every other repository. Or remove the extra branch.")
	err := domain.NewError(domain.CategoryPrecondition, 3,
		"Branch names differ only by case in '"+repo+"': "+strings.Join(spellings, ", ")+".", hint.String(), nil)
	err.Details = map[string]any{"repo": repo, "branches": spellings, "refs": refs}
	return err
}

// CaseInsensitive reports whether the repository sits on a case-insensitive
// file system, as git itself recorded it (core.ignorecase; unset means false).
func (g *Gateway) CaseInsensitive(repoRoot string) bool {
	out, code, _ := g.runExit(repoRoot, "config", "--bool", "core.ignorecase")
	return code == 0 && strings.TrimSpace(out) == "true"
}

// caseCollisionError refuses creating local branch want while local branch
// have, which differs only by case, exists in a case-insensitive repository.
func caseCollisionError(repoRoot, want, have string) error {
	repo := filepath.Base(repoRoot)
	err := domain.NewError(domain.CategoryPrecondition, 3,
		"Cannot create local branch '"+want+"' in '"+repo+"': local branch '"+have+"' already exists and this file system cannot hold both spellings.",
		"Nothing was created. Work on the existing local branch with --branch-for "+repo+"="+have+" (MCP: branch_for={\""+repo+"\": \""+have+"\"}), or rename it first with `git -C "+repoRoot+" branch -m "+have+" <new name>`.", nil)
	err.Details = map[string]any{"repo": repo, "branch": want, "local_branch": have}
	return err
}

func (g *Gateway) hasCommit(repoRoot, sha string) bool {
	_, code, _ := g.runExit(repoRoot, "cat-file", "-e", sha+"^{commit}")
	return code == 0
}

// trackingRefAt reports whether refs/remotes/origin/<name> exists exactly
// spelled like that (not only as a case variant) and points at sha.
func (g *Gateway) trackingRefAt(repoRoot, name, sha string) bool {
	if name == "" || sha == "" {
		return false
	}
	refs, err := g.branchRefs(repoRoot, "refs/remotes/origin/")
	if err != nil {
		return false
	}
	for _, r := range refs {
		if r.name == name && r.sha == sha {
			return true
		}
	}
	return false
}

func shortSHA(sha string) string {
	if len(sha) > 7 {
		return sha[:7]
	}
	return sha
}

func distinctNames(refs []refInfo) []string {
	seen := map[string]bool{}
	var names []string
	for _, r := range refs {
		if !seen[r.name] {
			seen[r.name] = true
			names = append(names, r.name)
		}
	}
	sort.Strings(names)
	return names
}

func sameCommit(refs []refInfo) bool {
	for _, r := range refs {
		if r.sha != refs[0].sha {
			return false
		}
	}
	return true
}

// pickSpelling returns the spelling to use among refs: the one equal to want,
// else the first in sorted order; "" when there is none.
func pickSpelling(refs []refInfo, want string) string {
	names := distinctNames(refs)
	for _, n := range names {
		if n == want {
			return n
		}
	}
	if len(names) > 0 {
		return names[0]
	}
	return ""
}

func remoteSHA(refs []refInfo, name string) string {
	for _, r := range refs {
		if r.name == name {
			return r.sha
		}
	}
	return ""
}

// SetUpstream makes local branch track origin/<remote> (git branch
// --set-upstream-to); the remote-tracking ref must exist. remote is the real
// spelling on origin; empty means the same as branch.
func (g *Gateway) SetUpstream(repoRoot, branch, remote string) error {
	if remote == "" {
		remote = branch
	}
	if _, err := g.run(repoRoot, "branch", "--set-upstream-to=origin/"+remote, branch); err != nil {
		return domain.NewError(domain.CategoryGit, 1, "Failed to set the upstream of '"+branch+"' to origin/"+remote+".", "Repository: "+filepath.Base(repoRoot), err)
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

// branchRefs lists the branches under prefix (refs/heads/ or
// refs/remotes/origin/), without the prefix, with the commit each points at.
func (g *Gateway) branchRefs(repoRoot, prefix string) ([]refInfo, error) {
	out, err := g.run(repoRoot, "for-each-ref", "--format=%(objectname) %(refname)", prefix)
	if err != nil {
		return nil, domain.NewError(domain.CategoryGit, 1, "Failed to list branches.", "Repository: "+filepath.Base(repoRoot), err)
	}
	var refs []refInfo
	for _, line := range strings.Split(out, "\n") {
		sha, ref, ok := strings.Cut(strings.TrimSpace(line), " ")
		name := strings.TrimPrefix(ref, prefix)
		if !ok || name == "" || (prefix != "refs/heads/" && name == "HEAD") {
			continue
		}
		refs = append(refs, refInfo{name: name, sha: sha})
	}
	return refs, nil
}

// remoteBranchRefs lists origin's branches: asking origin when online, the
// remote-tracking refs when offline. Without an origin remote there are none.
func (g *Gateway) remoteBranchRefs(repoRoot string, offline bool) (refs []refInfo, remoteURL string, err error) {
	url, urlErr := g.run(repoRoot, "remote", "get-url", "origin")
	if urlErr != nil {
		return nil, "", nil
	}
	remoteURL = strings.TrimSpace(url)
	if offline {
		refs, err = g.branchRefs(repoRoot, "refs/remotes/origin/")
		return refs, remoteURL, err
	}
	out, code, runErr := g.runExit(repoRoot, "ls-remote", "--heads", "origin")
	if code != 0 {
		return nil, remoteURL, domain.NewFetchError(filepath.Base(repoRoot), "origin", remoteURL, strings.TrimSpace(out), runErr)
	}
	for _, line := range strings.Split(out, "\n") {
		if sha, ref, ok := strings.Cut(strings.TrimSpace(line), "\t"); ok && strings.HasPrefix(ref, "refs/heads/") {
			refs = append(refs, refInfo{name: strings.TrimPrefix(ref, "refs/heads/"), sha: sha})
		}
	}
	return refs, remoteURL, nil
}

func matchFold(refs []refInfo, want string) []refInfo {
	var out []refInfo
	for _, r := range refs {
		if strings.EqualFold(r.name, want) {
			out = append(out, r)
		}
	}
	return out
}

func matchExact(refs []refInfo, want string) []refInfo {
	var out []refInfo
	for _, r := range refs {
		if r.name == want {
			out = append(out, r)
		}
	}
	return out
}
