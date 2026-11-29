package mcp

import (
	"context"
	"fmt"
	"strings"

	mcplib "github.com/mark3labs/mcp-go/mcp"

	"github.com/EndersonPro/flutree/internal/domain"
)

// syncRunner serves the sync_workspace tool.
type syncRunner interface {
	Run(input domain.SyncInput) (domain.SyncResult, error)
}

func buildSyncWorkspaceTool() mcplib.Tool {
	return mcplib.NewTool("sync_workspace",
		mcplib.WithDescription("CHANGES WORKTREES: bring origin/<base> into every repository of a workspace (the root and each package), so the ticket branches catch up with their base. Use it when the user asks to update, sync or catch up a workspace with its base (for example when origin/<base> moved, a package changed upstream, or before pushing). Per repository it fetches origin/<base> (only the remote-tracking ref is updated; the local <base> branch is NEVER moved) and then: up_to_date when there is nothing new; fast_forward when the branch has no commits of its own; merge (git merge --no-edit origin/<base>, the default strategy) when it has; rebase only with strategy=rebase; strategy=ff-only never creates a commit and skips a diverged branch. A repository is skipped, never forced, with the reason in the report, when it has uncommitted changes (a pubspec.yaml that only holds the link_remote managed block does not count: it is set aside while the branch updates and restored or regenerated afterwards, exactly as before when the update fails or conflicts), a detached HEAD, a merge/rebase/cherry-pick in progress, no recorded base branch or no origin. A conflict is never left behind: the merge or rebase is aborted, the worktree is verified to be back where it was, the conflicting files are reported (action conflict, conflicts[]) and the other repositories still sync. When a pubspec.yaml changed, the pubspec_overrides.yaml files and the .code-workspace are regenerated, and a workspace linked with link_remote gets its managed blocks refreshed (link_refresh). HOW TO USE: 1) call with dry_run=true: it changes no worktree and returns the plan (it only fetches origin/<base>; offline=true skips the network and plans from the origin/<base> refs already local). 2) Show it to the user: which repositories would fast-forward, merge or rebase, which would conflict (conflicts[] lists the files; with a conflict ask whether to sync anyway, since the others still sync and the conflicting one is left unchanged, or to resolve it by hand first), and which are skipped and why (ask the user to commit or stash, never do it for them). 3) After the user agrees, call again without dry_run and with confirm=true; a client that can elicit asks the user itself, any other client gets needs_user_input until you call again with confirm=true after asking. Returns {schema:\"flutree.sync/v1\", workspace, dry_run, offline, strategy: merge|ff-only|rebase, repos[{repo, role, path, branch, base, action: up_to_date|fast_forward|merge|rebase|skipped|conflict|failed (in a dry run the planned action), applied, reason?, ahead, behind, conflicts[], pubspec_changed, overrides_regenerated[]}], summary:{repos, up_to_date, updated, skipped, conflicts, failed}, overrides_regenerated, overrides_error?, link_refresh?:{applied, repos[], error?}, warnings[]}. The CLI exit codes (flutree sync) are 0 all synced, 1 conflict or failure, 3 something skipped; here read summary instead: skipped, conflicts or failed greater than 0 means the sync is partial, so tell the user which repositories were not synced and why. Fails with category precondition when the workspace is not registered and with category input for an unknown repo or strategy; a repository whose origin cannot be reached is reported as action failed with the git error (check the network and credentials), never silently skipped. It never commits anything but the merge commit of a merge, never pushes, and never touches the local base branch."),
		mcplib.WithString("name", mcplib.Required(), mcplib.Description("Workspace name, as shown by list_worktrees.")),
		mcplib.WithString("strategy", mcplib.Description("merge (default): fast-forward when the branch has no own commits, else git merge --no-edit origin/<base>. ff-only: only fast-forward, skip a diverged branch, create no commit. rebase: replay the own commits on origin/<base> (aborted on conflict). Ask the user before using rebase: it rewrites the branch's commits."), mcplib.Enum(domain.SyncStrategyMerge, domain.SyncStrategyFFOnly, domain.SyncStrategyRebase)),
		mcplib.WithString("repo", mcplib.Description("Sync only this repository of the workspace (its folder name, as in repos[].repo). Default: every repository.")),
		mcplib.WithBoolean("dry_run", mcplib.Description("Only report the plan (fetches origin/<base>, changes no worktree) and ask nothing. Default false: it applies, after confirmation.")),
		mcplib.WithBoolean("offline", mcplib.Description("Never touch the network: plan and sync from the origin/<base> refs already local (they may be stale). Use it only when the user cannot reach origin and agrees. Default false.")),
		mcplib.WithBoolean("confirm", mcplib.Description("Set true only after the user explicitly approved the sync shown by the dry run. Required (unless dry_run) when the client cannot ask the user itself; a client that can ask still asks unless you pass it.")),
		mcplib.WithDestructiveHintAnnotation(false),
		mcplib.WithOpenWorldHintAnnotation(true),
	)
}

func describeSync(plan domain.SyncResult) string {
	var b strings.Builder
	b.WriteString(fmt.Sprintf("Sync workspace %s with origin/<base> (strategy %s)? These worktrees will change:\n", plan.Workspace, plan.Strategy))
	for _, r := range plan.Repos {
		switch r.Action {
		case domain.SyncActionFastForward, domain.SyncActionMerge, domain.SyncActionRebase:
			b.WriteString(fmt.Sprintf("- %s: %s %d commit(s) from origin/%s\n", r.Repo, r.Action, r.Behind, r.Base))
		case domain.SyncActionConflict:
			b.WriteString(fmt.Sprintf("- %s: would conflict in %s; it is aborted and left unchanged\n", r.Repo, strings.Join(r.Conflicts, ", ")))
		case domain.SyncActionSkipped:
			b.WriteString(fmt.Sprintf("- %s: skipped (%s)\n", r.Repo, r.Reason))
		}
	}
	return strings.TrimRight(b.String(), "\n")
}

func makeSyncWorkspaceHandler(svc MCPServices) toolHandler {
	return func(ctx context.Context, req mcplib.CallToolRequest) (*mcplib.CallToolResult, error) {
		return withPanicRecovery(func() (*mcpCallToolResult, error) {
			name := strings.TrimSpace(req.GetString("name", ""))
			if name == "" {
				return missingArg("name", "Pass the workspace name from list_worktrees."), nil
			}
			if svc.Sync == nil {
				return toToolError(domain.NewError(domain.CategoryPrecondition, 3, "sync is not available in this server.", "", nil)), nil
			}
			input := domain.SyncInput{
				Name:     name,
				Strategy: strings.TrimSpace(req.GetString("strategy", "")),
				Repo:     strings.TrimSpace(req.GetString("repo", "")),
				Offline:  req.GetBool("offline", false),
			}
			plan := input
			plan.DryRun = true
			planned, err := svc.Sync.Run(plan)
			if err != nil {
				return toToolError(err), nil
			}
			if req.GetBool("dry_run", false) {
				return marshalStructured(planned)
			}
			if planned.Summary.Updated == 0 {
				// Nothing would change: report the plan, there is nothing to confirm.
				planned.Warnings = append(planned.Warnings, "Nothing would change, so nothing was applied.")
				return marshalStructured(planned)
			}
			if res, ok := requiresConfirmation(ctx, req, confirmSpec{
				Message:     describeSync(planned),
				Pending:     map[string]any{"applied": false, "status": "confirmation_required", "plan": planned},
				Instruction: "Nothing was changed. sync_workspace merges, fast-forwards or rebases the worktrees listed in the plan. Show the user the plan (repositories that would conflict or are skipped included) and only after they explicitly agree call sync_workspace again with the same arguments and confirm=true.",
			}); !ok {
				return res, nil
			}
			applied, err := svc.Sync.Run(input)
			if err != nil {
				return toToolError(err), nil
			}
			return marshalStructured(applied)
		})
	}
}
