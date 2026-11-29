package domain

// RemoveRepoSchema is the schema of the JSON document `flutree remove-repo`
// and the MCP tool remove_repo return.
const RemoveRepoSchema = "flutree.remove_repo/v1"

// LinkRefreshRepo is the outcome of a managed-block refresh for one repository
// of a linked workspace (see LinkRemoteRepo).
type LinkRefreshRepo struct {
	Repo string `json:"repo"`
	// Status is linked, unchanged, unlinked (an earlier block was taken out) or
	// planned.
	Status  string            `json:"status"`
	Entries []LinkRemoteEntry `json:"entries"`
}

// LinkRefresh reports what add-repo and remove-repo did to the managed blocks
// of a workspace that link-remote had linked. It is absent for a workspace that
// is not linked.
type LinkRefresh struct {
	// Applied is false when the refresh was skipped (--no-relink), when nothing
	// needed to change and when it failed (then Error says why).
	Applied bool              `json:"applied"`
	Repos   []LinkRefreshRepo `json:"repos"`
	// Warnings come from link-remote (a branch that is not on origin yet, a
	// lockfile that must be refreshed) or say why the refresh was skipped.
	Warnings []string `json:"warnings,omitempty"`
	// Error is set when the refresh failed after the add or the removal was
	// done: the change is kept and the command exits 1.
	Error string `json:"error,omitempty"`
}

// RemoveRepoInput selects the repository to take out of a workspace.
type RemoveRepoInput struct {
	WorkspaceName string
	// Repo selects a package repository of the workspace: its folder name, its
	// package name, its registry name or a path to it.
	Repo string
	// Force removes the worktree although it has uncommitted changes or
	// commits that are on no origin ref; they are listed in the result.
	Force bool
	// DryRun reports what would happen and changes nothing.
	DryRun bool
	// NoRelink leaves the managed blocks of a linked workspace as they are.
	NoRelink bool
	// Yes is the user's confirmation; without it (and without a terminal to ask)
	// nothing is removed.
	Yes            bool
	NonInteractive bool
}

// RemoveRepoStepError is one step that failed after the worktree was removed.
type RemoveRepoStepError struct {
	// Step is registry, overrides or link.
	Step    string `json:"step"`
	Message string `json:"message"`
}

// RemoveRepoResult is the report of `flutree remove-repo`.
type RemoveRepoResult struct {
	Schema        string `json:"schema"`
	WorkspaceName string `json:"workspace_name"`
	// Repo is the folder name of the repository that was (or would be) removed.
	Repo string `json:"repo"`
	// Name is its registry name.
	Name string `json:"name"`
	// Path is its worktree.
	Path   string `json:"path"`
	Branch string `json:"branch"`
	// Packages lists the workspace packages that leave with it.
	Packages []string `json:"packages"`
	DryRun   bool     `json:"dry_run"`
	// Removed is true once the worktree is gone.
	Removed bool `json:"removed"`
	// Partial is true when the worktree was removed but a later step failed
	// (Errors says which); the command exits 1.
	Partial bool `json:"partial"`
	// RequiresForce is set by a dry run when the real run would be refused
	// because AtRisk is not empty.
	RequiresForce bool `json:"requires_force,omitempty"`
	// AtRisk lists the uncommitted files and the unpushed commits of the
	// worktree: lost with the folder (files) or kept on the branch (commits).
	AtRisk []WorktreeAtRisk `json:"at_risk,omitempty"`
	// BranchKept is always true: remove-repo never deletes a branch.
	BranchKept bool `json:"branch_kept"`
	// BranchCommand deletes the kept branch (run it in BranchRepo).
	BranchCommand string `json:"branch_command"`
	BranchRepo    string `json:"branch_repo"`
	OverridePath  string `json:"override_path,omitempty"`
	// PackageOverrides reports the pubspec_overrides.yaml of the remaining packages.
	PackageOverrides []PackageOverrideResult `json:"package_overrides,omitempty"`
	// LinkRefresh is present only for a linked workspace.
	LinkRefresh *LinkRefresh `json:"link_refresh,omitempty"`
	// Warnings are never blocking: a remaining package that still depends on
	// the removed one, a managed block that was not refreshed.
	Warnings []string              `json:"warnings,omitempty"`
	Errors   []RemoveRepoStepError `json:"errors,omitempty"`
	// ContainerPath, AgentDir and AgentDirReason: see CreateResult.
	ContainerPath  string `json:"container_path,omitempty"`
	AgentDir       string `json:"agent_dir,omitempty"`
	AgentDirReason string `json:"agent_dir_reason,omitempty"`
}

// RemoveRepoRefusal is the precondition error of a removal that would lose work:
// the worktree has uncommitted files or commits on no origin ref and force was
// not given. Details carry at_risk for agents.
func RemoveRepoRefusal(repo string, atRisk []WorktreeAtRisk) *AppError {
	err := NewError(CategoryPrecondition, 3,
		"Repository '"+repo+"' has uncommitted changes or unpushed commits.",
		"Commit, stash or push them, or use force to remove the worktree anyway (uncommitted files are lost; unpushed commits stay on the kept branch).", nil)
	err.Details = map[string]any{"at_risk": atRisk}
	return err
}
