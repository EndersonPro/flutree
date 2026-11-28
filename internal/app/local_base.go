package app

import (
	"fmt"
	"path/filepath"

	"github.com/EndersonPro/flutree/internal/domain"
)

const updateLocalBaseKey = "sync.update_local_base"

// syncedBase is a base branch whose origin/<base> was just fetched.
type syncedBase struct {
	repoRoot string
	base     string
}

// updateLocalBases offers, for every base branch fetched from origin, to
// fast-forward the local <base> to origin/<base>. It is safe by construction:
//
//   - nothing moves unless the local base has no commit outside origin/<base>;
//   - a base checked out in a worktree is only touched when that worktree is
//     clean, and then through `git merge --ff-only` inside it;
//   - a base checked out nowhere moves through `git fetch origin <base>:<base>`;
//   - it never rebases, resets or forces.
//
// A failure is reported, never returned: it must not fail the create.
// confirm answers the "ask" policy; nil means nobody can be asked.
func updateLocalBases(git GitPort, policyFn func() (string, error), confirm func(string) (bool, error), bases []syncedBase) []domain.LocalBaseUpdate {
	port, ok := git.(LocalBasePort)
	if !ok || policyFn == nil || len(bases) == 0 {
		return nil
	}
	policy, policyErr := policyFn()
	out := []domain.LocalBaseUpdate{}
	seen := map[string]bool{}
	for _, b := range bases {
		key := filepath.Clean(b.repoRoot) + "\x00" + b.base
		if seen[key] {
			continue
		}
		seen[key] = true
		u := domain.LocalBaseUpdate{Repo: filepath.Base(b.repoRoot), Base: b.base}
		switch {
		case policyErr != nil:
			u.Status, u.Reason = domain.LocalBaseFailed, "read "+updateLocalBaseKey+": "+policyErr.Error()
		case policy == domain.LocalBasePolicyNone:
			u.Status, u.Reason = domain.LocalBaseSkipped, "never ("+updateLocalBaseKey+"=never)"
		default:
			updateOne(git, port, policy, confirm, b, &u)
		}
		out = append(out, u)
	}
	return out
}

func updateOne(git GitPort, port LocalBasePort, policy string, confirm func(string) (bool, error), b syncedBase, u *domain.LocalBaseUpdate) {
	skip := func(reason string) { u.Status, u.Reason = domain.LocalBaseSkipped, reason }
	state, err := port.LocalBaseState(b.repoRoot, b.base)
	if err != nil {
		u.Status, u.Reason = domain.LocalBaseFailed, err.Error()
		return
	}
	switch {
	case !state.LocalExists:
		skip("no local branch " + b.base)
		return
	case !state.RemoteExists:
		skip("no origin/" + b.base + " ref")
		return
	case state.Ahead > 0 && state.Behind > 0:
		skip(fmt.Sprintf("diverged (local has %d commit(s) origin/%s lacks, origin has %d the local lacks)", state.Ahead, b.base, state.Behind))
		return
	case state.Ahead > 0:
		skip(fmt.Sprintf("local %s is ahead of origin/%s by %d commit(s)", b.base, b.base, state.Ahead))
		return
	case state.Behind == 0:
		u.Status = domain.LocalBaseUpToDate
		return
	}
	if state.CheckedOutAt != "" {
		dirty, err := git.IsDirty(state.CheckedOutAt)
		if err != nil {
			skip("cannot read the status of the checkout at " + state.CheckedOutAt + ": " + err.Error())
			return
		}
		if dirty {
			skip("dirty checkout at " + state.CheckedOutAt)
			return
		}
	}
	if policy != domain.LocalBasePolicyAll {
		if confirm == nil {
			skip("non-interactive (" + updateLocalBaseKey + "=ask; set it to always to update without asking)")
			return
		}
		where := "not checked out anywhere"
		if state.CheckedOutAt != "" {
			where = "checked out at " + state.CheckedOutAt
		}
		yes, err := confirm(fmt.Sprintf("Fast-forward local '%s' of %s by %d commit(s) to origin/%s (%s)?", b.base, u.Repo, state.Behind, b.base, where))
		if err != nil {
			skip("non-interactive: " + err.Error())
			return
		}
		if !yes {
			skip("declined")
			return
		}
	}
	if err := port.FastForwardLocalBase(b.repoRoot, b.base, state.CheckedOutAt); err != nil {
		u.Status, u.Reason = domain.LocalBaseFailed, err.Error()
		return
	}
	u.Status, u.Commits = domain.LocalBaseUpdated, state.Behind
}
