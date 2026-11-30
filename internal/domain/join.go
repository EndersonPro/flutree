package domain

// Sources of a branch in `create --from-existing` (BranchPlanEntry.Source).
const (
	BranchSourceLocal  = "local"  // only a local branch exists
	BranchSourceOrigin = "origin" // only origin has it; a tracking branch will be created
	BranchSourceBoth   = "both"   // local and origin have it
	BranchSourceNew    = "new"    // neither has it; it will be created from the base branch
)

// BranchResolutionSameCommit is BranchPlanEntry.Resolution when several refs
// differing only by case point at the same commit and were treated as one branch.
const BranchResolutionSameCommit = "same_commit"

// BranchState is what a repository knows about one branch name, read without
// ever changing a local branch. Name is the real spelling found (a
// case-insensitive match of the requested name).
type BranchState struct {
	Requested string
	Name      string
	Source    string
	Ahead     int // commits of the local branch missing from origin
	Behind    int // commits of origin missing from the local branch
	Diverged  bool
	// Offline is true when origin was not contacted and local refs were used.
	Offline bool
	// Remote is the real spelling of the origin branch the local branch tracks
	// ("" when origin has none). It differs from Name only when case variants
	// were resolved as one branch.
	Remote string
	// CaseVariants lists every spelling (local and origin) that was treated as
	// one branch; Resolution is BranchResolutionSameCommit then.
	CaseVariants []string
	Resolution   string
}

// CaseVariantRef is one ref of a set of branches that differ only by case and
// point at different commits (the details of the refusal).
type CaseVariantRef struct {
	// Ref is the full ref: refs/heads/<name> or refs/remotes/origin/<name>.
	Ref    string `json:"ref"`
	Name   string `json:"name"`
	Remote bool   `json:"remote"`
	Commit string `json:"commit"`
	// Against is the ahead/behind count of this ref against each other ref
	// (omitted when a commit is not available locally to count).
	Against []CaseVariantCount `json:"against,omitempty"`
}

// CaseVariantCount is "Ref is Ahead commits ahead of and Behind behind Other".
type CaseVariantCount struct {
	Other  string `json:"other"`
	Ahead  int    `json:"ahead"`
	Behind int    `json:"behind"`
}

// BranchPlanEntry is one repository's line of the branch plan reported by
// plan_create and by create --from-existing: which branch is used, where it
// comes from and how far local and origin are from each other.
type BranchPlanEntry struct {
	Repo string `json:"repo"`
	// Branch is the real branch name in this repository.
	Branch string `json:"branch"`
	// RequestedBranch is the name that was asked for; present only when it
	// differs from Branch (a case-insensitive match).
	RequestedBranch string `json:"requested_branch,omitempty"`
	Source          string `json:"source"`
	Ahead           int    `json:"ahead"`
	Behind          int    `json:"behind"`
	Diverged        bool   `json:"diverged"`
	// Upstream is the remote-tracking branch the local branch will track
	// ("" when there is none to track).
	Upstream string `json:"upstream,omitempty"`
	// CaseVariants and Resolution are set when refs differing only by case
	// pointed at the same commit and were resolved as one branch
	// (Resolution "same_commit"); Branch is the local spelling reused and
	// Upstream keeps the remote's real spelling.
	CaseVariants []string `json:"case_variants,omitempty"`
	Resolution   string   `json:"resolution,omitempty"`
	// Worktree is the existing worktree that already has Branch checked out
	// and is reused (--reuse-worktree); no second checkout is made.
	Worktree string `json:"worktree,omitempty"`
}
