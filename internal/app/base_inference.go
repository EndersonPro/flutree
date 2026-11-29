package app

import (
	"path/filepath"
	"strings"

	"github.com/EndersonPro/flutree/internal/domain"
)

// Where the base used for a merge check came from.
const (
	BaseSourceRecorded   = "recorded"    // base_branch of the registry record
	BaseSourceFlag       = "flag"        // --base / the base argument
	BaseSourceConfig     = "config"      // the configured default base of the repository
	BaseSourceOriginHead = "origin_head" // the default branch of origin (origin/HEAD)
	BaseSourceClosest    = "closest"     // the closest of develop, main, master
)

// Merge evidence, in the order they are tried.
const (
	MergeMethodAncestor = "ancestor" // the branch tip is an ancestor of the base
	MergeMethodSquash   = "squash"   // the branch content is already in the base
	MergeMethodForgePR  = "forge_pr" // origin deleted the branch and a forge reports a merged PR
)

// BaseInferencePort is the optional git capability behind base inference. A git
// adapter without it simply cannot infer a base.
type BaseInferencePort interface {
	// OriginDefaultBranch is the default branch of origin ("main" for
	// origin/HEAD -> origin/main), read from local refs only.
	OriginDefaultBranch(repoRoot string) (string, bool)
	// ClosestBase picks, among candidates, the base closest to branch by
	// merge-base distance.
	ClosestBase(repoRoot, branch string, candidates []string) (string, bool)
}

// BaseTiePort is the optional git capability that reports ties: every
// candidate at the smallest distance, in candidate order. Without it the
// closest base is the single answer of BaseInferencePort.ClosestBase.
type BaseTiePort interface {
	ClosestBases(repoRoot, branch string, candidates []string) ([]string, bool)
}

// MergeDetectionPort is the optional git capability behind squash and
// deleted-on-origin detection. A git adapter without it only detects
// ancestry (a plain or fast-forward merge).
type MergeDetectionPort interface {
	// SquashMergedInto reports whether the branch content is already in base.
	SquashMergedInto(repoRoot, branch, base string) (bool, error)
	// BranchGoneFromOrigin reports whether origin deleted a branch that tracked it.
	BranchGoneFromOrigin(repoRoot, branch string) bool
	// BranchPRMerged asks a forge CLI for a merged pull request of the branch.
	// known is false when the answer is not available; that is never an error.
	BranchPRMerged(repoRoot, branch string) (merged bool, known bool)
}

// DefaultBaseSource returns the configured default base branch of the
// repository of rec ("" when none is configured).
type DefaultBaseSource func(rec domain.RegistryRecord) string

// closestBaseCandidates are the branches tried, in order, when nothing else
// tells the base.
var closestBaseCandidates = []string{"develop", "main", "master"}

// baseExistsGit is what the resolver needs of git beyond the optional
// BaseInferencePort and BaseTiePort capabilities it looks for on the same value.
type baseExistsGit interface {
	BaseBranchExists(repoRoot, branch string) (bool, error)
}

// baseInference is the base chosen for one worktree.
type baseInference struct {
	Base string
	// Source is one of the BaseSource constants.
	Source string
	// Inferred is true when the base did not come from the registry record.
	Inferred bool
	// Ambiguous is true when several candidate bases were equally close: Base is
	// the first of Candidates, which lists all of them.
	Ambiguous  bool
	Candidates []string
}

// baseResolver decides the base of a worktree: the forced one (--base), else
// the recorded one, else it infers one: the configured default base, then
// origin/HEAD, then the closest of develop, main and master. An inferred base
// must resolve in the repository; when nothing does, Base is empty and the
// worktree stays unverified (never assumed merged).
type baseResolver struct {
	git         baseExistsGit
	forced      string
	defaultBase DefaultBaseSource
}

func (r baseResolver) resolve(rec domain.RegistryRecord) baseInference {
	if forced := strings.TrimSpace(r.forced); forced != "" {
		return baseInference{Base: forced, Source: BaseSourceFlag, Inferred: true}
	}
	if recorded := strings.TrimSpace(rec.BaseBranch); recorded != "" {
		return baseInference{Base: recorded, Source: BaseSourceRecorded}
	}
	exists := func(base string) bool {
		ok, err := r.git.BaseBranchExists(rec.RepoRoot, base)
		return err == nil && ok
	}
	if r.defaultBase != nil {
		if base := strings.TrimSpace(r.defaultBase(rec)); base != "" && exists(base) {
			return baseInference{Base: base, Source: BaseSourceConfig, Inferred: true}
		}
	}
	port, ok := r.git.(BaseInferencePort)
	if !ok {
		return baseInference{}
	}
	if base, found := port.OriginDefaultBranch(rec.RepoRoot); found && exists(base) {
		return baseInference{Base: base, Source: BaseSourceOriginHead, Inferred: true}
	}
	if ties, ok := r.git.(BaseTiePort); ok {
		if bases, found := ties.ClosestBases(rec.RepoRoot, rec.Branch, closestBaseCandidates); found {
			inf := baseInference{Base: bases[0], Source: BaseSourceClosest, Inferred: true}
			if len(bases) > 1 {
				inf.Ambiguous, inf.Candidates = true, bases
			}
			return inf
		}
		return baseInference{}
	}
	if base, found := port.ClosestBase(rec.RepoRoot, rec.Branch, closestBaseCandidates); found {
		return baseInference{Base: base, Source: BaseSourceClosest, Inferred: true}
	}
	return baseInference{}
}

// mergeVerdict is whether a branch is merged into its base and how that was
// established. Err is set when the state could not be determined; callers keep
// the worktree unmerged then (domain.ErrMergeStateUnknown stays the safe side).
type mergeVerdict struct {
	Merged     bool
	ComparedTo string
	Method     string
	Err        error
}

// detectMerge checks, from the cheapest evidence to the weakest: the branch is
// an ancestor of the base; its content is already in the base (squash or
// rebase merge); origin deleted the branch and a forge CLI, when there is one,
// reports a merged pull request. Only the first one is required; the others
// need the optional MergeDetectionPort and degrade silently.
func detectMerge(git GitPort, repoRoot, branch, base string) mergeVerdict {
	merged, comparedTo, err := git.BranchMergedInto(repoRoot, branch, base)
	if err != nil {
		return mergeVerdict{ComparedTo: comparedTo, Err: err}
	}
	if merged {
		return mergeVerdict{Merged: true, ComparedTo: comparedTo, Method: MergeMethodAncestor}
	}
	port, ok := git.(MergeDetectionPort)
	if !ok {
		return mergeVerdict{ComparedTo: comparedTo}
	}
	if squashed, squashErr := port.SquashMergedInto(repoRoot, branch, base); squashErr == nil && squashed {
		return mergeVerdict{Merged: true, ComparedTo: comparedTo, Method: MergeMethodSquash}
	}
	if port.BranchGoneFromOrigin(repoRoot, branch) {
		if prMerged, known := port.BranchPRMerged(repoRoot, branch); known && prMerged {
			return mergeVerdict{Merged: true, ComparedTo: comparedTo, Method: MergeMethodForgePR}
		}
	}
	return mergeVerdict{ComparedTo: comparedTo}
}

// evaluateBaseCandidates checks the branch against every tied base.
func evaluateBaseCandidates(git GitPort, repoRoot, branch string, bases []string) []domain.BaseCandidate {
	out := make([]domain.BaseCandidate, 0, len(bases))
	for _, base := range bases {
		verdict := detectMerge(git, repoRoot, branch, base)
		out = append(out, domain.BaseCandidate{
			Base: base, ComparedTo: verdict.ComparedTo,
			Merged: verdict.Err == nil && verdict.Merged, MergeMethod: methodIfMerged(verdict),
		})
	}
	return out
}

func methodIfMerged(v mergeVerdict) string {
	if v.Err == nil && v.Merged {
		return v.Method
	}
	return ""
}

// baseChoiceHint says how to choose the base in prune and doctor.
const baseChoiceHint = "pass --base to choose"

// describeAmbiguousBase explains a tie: which bases are equally close and
// which of them the branch is merged into. choice says how the user resolves
// it in the calling command (baseChoiceHint for commands with --base).
func describeAmbiguousBase(candidates []domain.BaseCandidate, choice string) string {
	names := make([]string, 0, len(candidates))
	var merged, open []string
	for _, c := range candidates {
		names = append(names, c.Base)
		if c.Merged {
			label := c.Base
			if c.MergeMethod != "" && c.MergeMethod != MergeMethodAncestor {
				label += " (" + c.MergeMethod + ")"
			}
			merged = append(merged, label)
		} else {
			open = append(open, c.Base)
		}
	}
	msg := "base is ambiguous: " + strings.Join(names, " and ") + " are equally close"
	switch {
	case len(merged) > 0 && len(open) > 0:
		msg += "; merged into " + strings.Join(merged, ", ") + " but not into " + strings.Join(open, ", ")
	case len(merged) > 0:
		msg += "; merged into every one of them"
	default:
		msg += "; not merged into any of them"
	}
	return msg + "; " + choice
}

// NewDefaultBaseSource reads the configured default base of a record from the
// project section of the local config: base_branch for a root repository,
// package_base for a package (resolved through its workspace root), and the
// base_branch of the repository itself when it has a section of its own.
func NewDefaultBaseSource(resolver *ConfigResolver, registry RegistryPort) DefaultBaseSource {
	if resolver == nil {
		return nil
	}
	return func(rec domain.RegistryRecord) string {
		if rootName, isPackage := splitPackageRecordName(rec.Name); isPackage && registry != nil {
			if root, err := registry.Get(rootName); err == nil {
				if pc, err := resolver.Load(root.RepoRoot); err == nil && pc != nil {
					repo := domain.DiscoveredFlutterRepo{Name: filepath.Base(rec.RepoRoot), RepoRoot: rec.RepoRoot}
					if base, ok := domain.LookupPackageBase(pc.ResolvedPackageBase(root.RepoRoot), repo); ok {
						return base
					}
				}
			}
		}
		if pc, err := resolver.Load(rec.RepoRoot); err == nil && pc != nil {
			return strings.TrimSpace(pc.BaseBranch)
		}
		return ""
	}
}
