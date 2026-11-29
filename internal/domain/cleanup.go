package domain

import "fmt"

// PruneSchema is the stable identifier of the `flutree prune --json` document.
const PruneSchema = "flutree.prune/v1"

// Reasons a workspace is a prune candidate.
const (
	PruneReasonMerged   = "merged"
	PruneReasonStale    = "stale"
	PruneReasonMissing  = "missing"
	PruneReasonBroken   = "broken"
	PruneReasonSelected = "selected"
)

// Outcomes of removing one workspace.
const (
	PruneRemoved = "removed"
	PruneFailed  = "failed"
	PruneSkipped = "skipped"
)

// PruneInput drives one prune run.
type PruneInput struct {
	// Select names workspaces that may be removed even when dirty or unmerged.
	Select []string
	// StaleDays overrides cleanup.stale_days when positive. With StaleDaysSet it
	// is used as given, and 0 means "everything is stale".
	StaleDays    int
	StaleDaysSet bool
	// All selects every registered workspace, as if each were named in Select.
	All bool
	// IncludeUnregistered lets prune remove the unregistered folders it lists
	// under the workspaces root, under the same safety rules.
	IncludeUnregistered bool
	// Base forces the base branch used for the merge checks of every worktree
	// (it wins over the recorded base).
	Base string
	// Apply removes what is eligible; without it the run only reports.
	Apply bool
	// Only restricts removal to these workspaces (the ones a user or an agent
	// confirmed); empty means every eligible candidate.
	Only []string
}

// PruneWorktree is the state of one worktree of a candidate workspace.
type PruneWorktree struct {
	Name     string `json:"name"`
	Role     string `json:"role"`
	Path     string `json:"path"`
	RepoRoot string `json:"repo_root"`
	Branch   string `json:"branch"`
	Status   string `json:"status"`
	Reason   string `json:"reason,omitempty"`
	// DirtyFiles counts the entries of `git status --porcelain`; the fields
	// below are only filled for worktrees that pass validation.
	Dirty      bool   `json:"dirty"`
	DirtyFiles int    `json:"dirty_files"`
	Merged     bool   `json:"merged"`
	ComparedTo string `json:"compared_to,omitempty"`
	// UnmergedCommits counts the commits of the worktree HEAD that are not in
	// the compared ref. It is -1 when the base could not be compared.
	UnmergedCommits int `json:"unmerged_commits"`
	// BaseBranch is the base the checks used. BaseInferred is true when it did
	// not come from the registry record (see BaseSource: flag, config,
	// origin_head or closest).
	BaseBranch   string `json:"base_branch,omitempty"`
	BaseInferred bool   `json:"base_inferred"`
	BaseSource   string `json:"base_source,omitempty"`
	// BaseAmbiguous is true when several candidate bases were at the same
	// distance (only with base_source "closest"). BaseCandidates then lists every
	// one with its own merged state, and BaseBranch is just the first of them.
	// Merged into some but not all of them is never safe: the worktree counts as
	// unverified (never safe; unmerged_commits keeps the real count against the
	// first candidate) until a base is forced with --base.
	BaseAmbiguous  bool            `json:"base_ambiguous"`
	BaseCandidates []BaseCandidate `json:"base_candidates,omitempty"`
	// MergeMethod says how Merged was established: ancestor, squash or forge_pr.
	MergeMethod string `json:"merge_method,omitempty"`
	// Warning explains a loss flutree cannot verify, for example
	// "cannot verify unpushed work: branch <b> not found locally or on origin".
	Warning string `json:"warning,omitempty"`
}

// BaseCandidate is one of several bases at the same distance from a branch:
// the closest-base inference found a tie, so each candidate is checked.
type BaseCandidate struct {
	Base       string `json:"base"`
	ComparedTo string `json:"compared_to,omitempty"`
	// Merged is true when the branch is merged into this candidate (MergeMethod
	// says how: ancestor, squash or forge_pr).
	Merged      bool   `json:"merged"`
	MergeMethod string `json:"merge_method,omitempty"`
}

// PruneLoss is what removing a workspace would throw away.
type PruneLoss struct {
	UncommittedFiles int `json:"uncommitted_files"`
	UnmergedCommits  int `json:"unmerged_commits"`
	// Unverified counts the worktrees whose base could not be compared, so
	// their unmerged commits are unknown.
	Unverified int `json:"unverified_worktrees,omitempty"`
}

// PruneCandidate is one workspace prune would offer for removal.
type PruneCandidate struct {
	Name          string `json:"name"`
	Branch        string `json:"branch"`
	Path          string `json:"path"`
	ContainerPath string `json:"container_path,omitempty"`
	Status        string `json:"status"`
	Reason        string `json:"reason,omitempty"`
	SizeBytes     int64  `json:"size_bytes"`
	AgeDays       int    `json:"age_days"`
	Stale         bool   `json:"stale"`
	// StaleProfile names the team profile whose cleanup.stale_days decided
	// Stale for this workspace (omitted when the flag, the global config or the
	// default decided it).
	StaleProfile string `json:"stale_profile,omitempty"`
	Dirty        bool   `json:"dirty"`
	// Merged is true when every checked worktree has nothing unmerged and at
	// least one of them carries merged work of its own.
	Merged  bool     `json:"merged"`
	Reasons []string `json:"reasons"`
	// Safe candidates are removed by --yes: broken or missing ones, and the
	// ones with no uncommitted changes and nothing unmerged. Everything else
	// needs --select.
	Safe     bool `json:"safe"`
	Selected bool `json:"selected"`
	// WouldLose is present for every candidate that is not safe.
	WouldLose *PruneLoss      `json:"would_lose,omitempty"`
	Worktrees []PruneWorktree `json:"worktrees"`
}

// PruneRemoval reports what happened to one workspace when prune applied.
type PruneRemoval struct {
	Name    string `json:"name"`
	Status  string `json:"status"` // removed | failed | skipped
	Message string `json:"message,omitempty"`
	// Kind is "unregistered" for a folder removed with --include-unregistered.
	Kind string `json:"kind,omitempty"`
	// GitMetadata reports, per worktree whose folder was already gone, what
	// happened to git's metadata in the source repository (applied,
	// already_gone, skipped or failed). A "failed" entry means git still lists that worktree: the
	// message never says the metadata was removed then.
	GitMetadata []PruneMetadataResult `json:"git_metadata,omitempty"`
}

// PruneMetadataResult is the outcome of removing git's metadata of one worktree.
type PruneMetadataResult struct {
	Name    string `json:"name"`
	Path    string `json:"path"`
	Status  string `json:"status"` // applied | already_gone | skipped | failed
	Message string `json:"message,omitempty"`
	// ManualFix is present on a failed entry: the exact shell commands the user
	// can run to drop git's metadata by hand. The registry entry is kept, so the
	// last command (`flutree prune --yes`) then forgets it.
	ManualFix []string `json:"manual_fix,omitempty"`
}

// PruneSummary counts the report.
type PruneSummary struct {
	Candidates     int   `json:"candidates"`
	Safe           int   `json:"safe"`
	TotalSizeBytes int64 `json:"total_size_bytes"`
	// Unregistered counts the unregistered folders found under the workspaces root.
	Unregistered int `json:"unregistered"`
}

// PruneReport is the document printed by `flutree prune --json` and returned
// by the MCP prune tool.
type PruneReport struct {
	Schema    string `json:"schema"`
	DryRun    bool   `json:"dry_run"`
	StaleDays int    `json:"stale_days"`
	// Candidates are sorted by name.
	Candidates []PruneCandidate `json:"candidates"`
	Summary    PruneSummary     `json:"summary"`
	// Removed lists the outcome of every removal attempted; it is empty for a
	// dry run.
	Removed []PruneRemoval `json:"removed"`
	// Unregistered lists the folders under the workspaces root that the registry
	// does not know, classified. They are removed only with IncludeUnregistered.
	Unregistered []UnregisteredEntry `json:"unregistered"`
}

// Classes of an unregistered folder.
const (
	// UnregisteredLiveWorktree is a git worktree of a source repository: a known
	// one, or one resolved from its gitdir (owner_from_gitdir).
	UnregisteredLiveWorktree = "live_worktree"
	// UnregisteredDeadGit is a checkout whose git metadata is gone.
	UnregisteredDeadGit = "dead_git"
	// UnregisteredEmptyOrNonGit is an empty or plain (non-git) folder, or a symlink.
	UnregisteredEmptyOrNonGit = "empty_or_non_git"
	// UnregisteredForeignGit is a healthy git checkout whose owning repository
	// cannot be resolved (neither from the registry nor from its gitdir). It is
	// listed but never removed by prune.
	UnregisteredForeignGit = "foreign_git"
)

// UnregisteredEntry is a folder under the workspaces root that is not in the
// registry. Name is its path relative to the workspaces root; it is what
// select and only take.
type UnregisteredEntry struct {
	Name     string `json:"name"`
	Path     string `json:"path"`
	Kind     string `json:"kind"`
	Symlink  bool   `json:"symlink,omitempty"`
	RepoRoot string `json:"repo_root,omitempty"`
	Branch   string `json:"branch,omitempty"`
	// OwnerFromGitdir is true for a live_worktree whose repository (repo_root)
	// the registry does not know: it was resolved from the gitdir in the
	// folder's .git file and confirmed by that repository's worktree list.
	OwnerFromGitdir bool `json:"owner_from_gitdir,omitempty"`
	// SizeBytes sums regular files; symlinks are never followed.
	SizeBytes int64 `json:"size_bytes"`
	// Dirty/DirtyFiles: uncommitted files of a live worktree, or the files a
	// non-git folder holds. UnmergedCommits is -1 when it cannot be verified.
	Dirty           bool   `json:"dirty"`
	DirtyFiles      int    `json:"dirty_files"`
	UnmergedCommits int    `json:"unmerged_commits"`
	BaseBranch      string `json:"base_branch,omitempty"`
	BaseInferred    bool   `json:"base_inferred"`
	// BaseSource is the one of PruneWorktree: config, origin_head, closest or flag.
	BaseSource string `json:"base_source,omitempty"`
	// BaseAmbiguous and BaseCandidates are the ones of PruneWorktree.
	BaseAmbiguous  bool            `json:"base_ambiguous"`
	BaseCandidates []BaseCandidate `json:"base_candidates,omitempty"`
	// Safe entries are removed by --include-unregistered --yes; the others need
	// select. Removable is false for foreign_git: prune never removes it.
	Safe      bool `json:"safe"`
	Selected  bool `json:"selected"`
	Removable bool `json:"removable"`
	// Warning explains what cannot be verified, for example
	// "cannot verify unpushed work: branch <b> not found locally or on origin".
	Warning   string     `json:"warning,omitempty"`
	WouldLose *PruneLoss `json:"would_lose,omitempty"`
}

// WillRemove reports whether apply would remove the entry.
func (e UnregisteredEntry) WillRemove() bool { return e.Removable && (e.Safe || e.Selected) }

// WillRemove reports whether apply would remove the candidate: safe ones, and
// the ones the user named.
func (c PruneCandidate) WillRemove() bool { return c.Safe || c.Selected }

// FormatBytes renders a size such as "1.5 MiB".
func FormatBytes(n int64) string {
	const unit = 1024
	if n < unit {
		return fmt.Sprintf("%d B", n)
	}
	div, exp := int64(unit), 0
	for m := n / unit; m >= unit; m /= unit {
		div *= unit
		exp++
	}
	return fmt.Sprintf("%.1f %ciB", float64(n)/float64(div), "KMGTPE"[exp])
}
