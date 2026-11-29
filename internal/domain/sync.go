package domain

import "errors"

// SyncSchema is the versioned schema of the sync result (--json and MCP).
const SyncSchema = "flutree.sync/v1"

// Sync strategies. The default is "merge": fast-forward when the branch has no
// commits of its own, else `git merge --no-edit origin/<base>`.
const (
	SyncStrategyMerge  = "merge"
	SyncStrategyFFOnly = "ff-only"
	SyncStrategyRebase = "rebase"
)

// Sync actions of one repository. In a dry run they are the planned action.
const (
	SyncActionUpToDate    = "up_to_date"
	SyncActionFastForward = "fast_forward"
	SyncActionMerge       = "merge"
	SyncActionRebase      = "rebase"
	// SyncActionSkipped: the repository was left alone; Reason says why.
	SyncActionSkipped = "skipped"
	// SyncActionConflict: the merge or rebase conflicts. Applied for real it was
	// aborted and the worktree verified clean; Conflicts lists the files.
	SyncActionConflict = "conflict"
	// SyncActionFailed: fetch or git failed for this repository; Reason says why.
	SyncActionFailed = "failed"
)

// ErrSyncNoOrigin marks a repository with no origin remote: there is nothing to sync from.
var ErrSyncNoOrigin = errors.New("repository has no origin remote")

// ErrOriginBaseMissing marks an origin that answered but has no branch <base>.
var ErrOriginBaseMissing = errors.New("origin has no such base branch")

// SyncInput selects the workspace to sync and how.
type SyncInput struct {
	Name string
	// Strategy is one of the SyncStrategy* values; empty means merge.
	Strategy string
	// Repo limits the sync to one repository of the workspace (its folder name).
	Repo string
	// DryRun plans from the fetched origin/<base> and changes no worktree.
	DryRun bool
	// Offline plans and syncs from the origin/<base> refs already local.
	Offline bool
}

// SyncRepo is the outcome for one repository of the workspace.
type SyncRepo struct {
	Repo   string `json:"repo"`
	Role   string `json:"role"`
	Path   string `json:"path"`
	Branch string `json:"branch"`
	Base   string `json:"base"`
	// Action is what was done (or, in a dry run, would be done).
	Action string `json:"action"`
	// Applied is true when the worktree was changed.
	Applied bool   `json:"applied"`
	Reason  string `json:"reason,omitempty"`
	// Ahead and Behind count the commits of the branch missing from
	// origin/<base> and the commits of origin/<base> missing from the branch,
	// before the sync.
	Ahead     int      `json:"ahead"`
	Behind    int      `json:"behind"`
	Conflicts []string `json:"conflicts"`
	// PubspecChanged is true when the sync changed (in a dry run: would change)
	// a pubspec.yaml of the repository.
	PubspecChanged bool `json:"pubspec_changed"`
	// OverridesRegenerated lists the pubspec_overrides.yaml files rewritten
	// because a pubspec.yaml changed.
	OverridesRegenerated []string `json:"overrides_regenerated"`
}

// SyncSummary counts the repositories by outcome.
type SyncSummary struct {
	Repos     int `json:"repos"`
	UpToDate  int `json:"up_to_date"`
	Updated   int `json:"updated"`
	Skipped   int `json:"skipped"`
	Conflicts int `json:"conflicts"`
	Failed    int `json:"failed"`
}

// SyncLinkRefresh reports the link-remote refresh that follows a sync of a
// linked workspace whose pubspec.yaml files changed.
type SyncLinkRefresh struct {
	Applied bool     `json:"applied"`
	Repos   []string `json:"repos,omitempty"`
	Error   string   `json:"error,omitempty"`
}

// SyncResult is the flutree.sync/v1 document.
type SyncResult struct {
	Schema    string      `json:"schema"`
	Workspace string      `json:"workspace"`
	DryRun    bool        `json:"dry_run"`
	Offline   bool        `json:"offline"`
	Strategy  string      `json:"strategy"`
	Repos     []SyncRepo  `json:"repos"`
	Summary   SyncSummary `json:"summary"`
	// OverridesRegenerated is true when a changed pubspec.yaml made sync
	// rewrite the workspace overrides.
	OverridesRegenerated bool `json:"overrides_regenerated"`
	// OverridesError is set when rewriting the overrides failed after the sync.
	OverridesError string           `json:"overrides_error,omitempty"`
	LinkRefresh    *SyncLinkRefresh `json:"link_refresh,omitempty"`
	Warnings       []string         `json:"warnings,omitempty"`
}

// ExitCode maps the result to the process exit code: 1 when a repository
// conflicted or failed (or the overrides or link refresh that follow failed),
// 3 when any was skipped, else 0. A dry run only plans: it fails only on a
// repository that could not be examined.
func (r SyncResult) ExitCode() int {
	linkFailed := r.LinkRefresh != nil && r.LinkRefresh.Error != ""
	if r.Summary.Failed > 0 || (!r.DryRun && r.Summary.Conflicts > 0) || r.OverridesError != "" || linkFailed {
		return 1
	}
	if !r.DryRun && r.Summary.Skipped > 0 {
		return 3
	}
	return 0
}

// SyncWorktreeState is what sync needs to know about a worktree before it
// touches it.
type SyncWorktreeState struct {
	Branch string
	// Detached is true when HEAD is not on a branch.
	Detached bool
	// Operation names a merge, rebase, cherry-pick or revert in progress ("" when none).
	Operation string
}
