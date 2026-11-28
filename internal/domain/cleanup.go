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
	// StaleDays overrides cleanup.stale_days when positive.
	StaleDays int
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
	Dirty         bool   `json:"dirty"`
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
}

// PruneSummary counts the report.
type PruneSummary struct {
	Candidates     int   `json:"candidates"`
	Safe           int   `json:"safe"`
	TotalSizeBytes int64 `json:"total_size_bytes"`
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
}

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
