package mcp

import (
	"context"
	"fmt"
	"strings"

	mcplib "github.com/mark3labs/mcp-go/mcp"

	"github.com/EndersonPro/flutree/internal/domain"
)

// pushRunner serves push_workspace: the ordered plan of a workspace's pushes
// and, once the user confirmed, the pushes themselves.
type pushRunner interface {
	Run(input domain.PushInput) (domain.PushResult, error)
}

func pushUnavailable() *mcpCallToolResult {
	return toToolError(domain.NewError(domain.CategoryPrecondition, 3, "push_workspace is not available in this server.", "Use the flutree CLI: flutree push --help.", nil))
}

func buildPushWorkspaceTool() mcplib.Tool {
	return mcplib.NewTool("push_workspace",
		mcplib.WithDescription("PUSHES TO ORIGIN, needs the user's approval: push the workspace branch of every repository of a workspace in dependency order (leaf packages first, the root last), so the CI of each repository finds the sibling branches link_remote points to. Use it when the user asks to push the workspace (workspace_status.ready_to_push says what is waiting: unpushed commits and branches missing on origin). HOW TO USE: 1) call with dry_run=true: it pushes nothing and returns the plan. 2) Show the user the plan: plan[{order, repo, role, branch, path, commits, set_upstream, new_branch, action: push|skip, reason}] (repositories with nothing to push are skipped with a reason; a branch already on origin is compared with origin/<branch> itself, so a branch that only lags behind it is skipped as \"behind origin\"), the warnings (uncommitted changes and uncommitted link_remote managed blocks are NOT pushed: push sends commits only; say so) and, when present, release_plan[{step, description, command: string|null, manual}] (present ONLY when the root reaches workspace packages through a hub, a workspace member or a git dependency of the root that is not one: the full release order, 1 merge the package PRs, 2 tag the packages if the team does so, 3 update the hub on a ticket branch to the merged or tagged refs and merge and tag it, 4 pin the hub tag in the root and remove the overrides it covers with unlink_remote pin_dependency + drop_covered, 5 merge the root; tell the user each step and which are manual), and order_source (link_graph, or fallback when the dependency graph could not be detected and the packages go before the root). 3) Only after the user explicitly said yes, call again without dry_run and with confirm=true: a client that can elicit always asks the user itself, even when you pass confirm=true; any other client gets needs_user_input (status confirmation_required) with nothing pushed until you call again with confirm=true after asking the user. It only runs git push [-u] origin <branch>: it NEVER forces (no --force, no + refspec), never pushes the base branch or a detached HEAD (precondition error), and stops at the first failure. Returns {schema:\"flutree.push/v1\", workspace, dry_run, applied, order_source, plan[], pushed[{repo, branch, commits, set_upstream}], failed: null | {repo, branch, kind: rejected|network|credentials|git, message, hint, output?}, not_attempted[{repo, branch, commits, set_upstream}], warnings[]}. When failed is set, tell the user what was pushed, what failed (hint) and what was not attempted; kind=rejected means origin has commits the branch lacks (not a fast-forward): tell the user to run sync (flutree sync <workspace>) and never retry blindly. Nothing to push is a normal result (applied=false, no confirmation). The plan asks origin with git ls-remote which branches exist (network): when origin cannot be queried it fails with category git, \"could not check branches on origin: <reason>\"; offline=true plans from local refs instead (ask the user first). Fails with category precondition when the workspace is not registered, a worktree is missing, a worktree has a detached HEAD or has its base branch checked out."),
		mcplib.WithString("name", mcplib.Required(), mcplib.Description("Workspace name, as shown by list_worktrees.")),
		mcplib.WithBoolean("dry_run", mcplib.Description("Only return the plan; pushes nothing and needs no confirmation. Always do this first. Default false.")),
		mcplib.WithBoolean("confirm", mcplib.Description("Set true only after the user explicitly approved pushing the repositories listed in the plan. Required (unless dry_run) when the client cannot ask the user itself; a client that can ask always asks.")),
		mcplib.WithBoolean("offline", mcplib.Description("Plan from local refs without asking origin which branches exist (no network for the plan; the push itself still needs it). Default false.")),
		mcplib.WithDestructiveHintAnnotation(false),
		mcplib.WithOpenWorldHintAnnotation(true),
	)
}

func describePush(plan domain.PushResult) string {
	var b strings.Builder
	b.WriteString("Push these branches to origin, in this order? Nothing is ever forced.\n")
	for _, s := range plan.ToPush() {
		flag := ""
		if s.SetUpstream {
			flag = " (sets upstream)"
		}
		fmt.Fprintf(&b, "%d. %s: %s, %d commit(s)%s\n", s.Order, s.Repo, s.Branch, s.Commits, flag)
	}
	for _, w := range plan.Warnings {
		b.WriteString("Warning: " + w + "\n")
	}
	return strings.TrimRight(b.String(), "\n")
}

func makePushWorkspaceHandler(svc MCPServices) toolHandler {
	return func(ctx context.Context, req mcplib.CallToolRequest) (*mcplib.CallToolResult, error) {
		return withPanicRecovery(func() (*mcpCallToolResult, error) {
			if svc.Push == nil {
				return pushUnavailable(), nil
			}
			name := strings.TrimSpace(req.GetString("name", ""))
			if name == "" {
				return missingArg("name", "Pass the workspace name from list_worktrees."), nil
			}
			input := domain.PushInput{Name: name, Offline: req.GetBool("offline", false)}
			plan, err := svc.Push.Run(input)
			if err != nil {
				return toToolError(err), nil
			}
			if req.GetBool("dry_run", false) || len(plan.ToPush()) == 0 {
				return marshalStructured(plan)
			}
			if res, ok := requiresConfirmation(ctx, req, confirmSpec{
				Message:     describePush(plan),
				Always:      true,
				Pending:     map[string]any{"pushed": false, "status": "confirmation_required", "plan": plan.Plan, "warnings": plan.Warnings},
				Instruction: "Nothing was pushed. push_workspace sends the listed branches to origin, in order, never forced. Show the user the plan and the warnings, and only after they explicitly say yes call push_workspace again with the same arguments and confirm=true.",
			}); !ok {
				return res, nil
			}
			input.Apply = true
			applied, err := svc.Push.Run(input)
			if err != nil {
				return toToolError(err), nil
			}
			return marshalStructured(applied)
		})
	}
}
