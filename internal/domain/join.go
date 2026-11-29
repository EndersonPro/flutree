package domain

// Sources of a branch in `create --from-existing` (BranchPlanEntry.Source).
const (
	BranchSourceLocal  = "local"  // only a local branch exists
	BranchSourceOrigin = "origin" // only origin has it; a tracking branch will be created
	BranchSourceBoth   = "both"   // local and origin have it
	BranchSourceNew    = "new"    // neither has it; it will be created from the base branch
)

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
}
