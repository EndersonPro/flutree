package mcp

import (
	"context"
	"strconv"
	"strings"

	mcplib "github.com/mark3labs/mcp-go/mcp"

	"github.com/EndersonPro/flutree/internal/domain"
)

// removeRepoRunner serves remove_repo. It is optional in MCPServices: without
// it the tool answers with a precondition error.
type removeRepoRunner interface {
	Run(input domain.RemoveRepoInput) (domain.RemoveRepoResult, error)
}

func buildRemoveRepoTool() mcplib.Tool {
	return mcplib.NewTool("remove_repo",
		mcplib.WithDescription("DESTRUCTIVE, needs the user's approval: take ONE package repository out of an existing workspace. It removes that repository's worktree folder, deletes its registry entry, drops it from the pubspec_overrides.yaml of the root and of the other packages and from the .code-workspace file, and, when the workspace is linked (link_remote), re-runs link_remote so the managed blocks stop naming it. The BRANCH IS KEPT (nothing is ever deleted from git): the result has branch_command (\"git branch -d <branch>\", to run in branch_repo) for when the user wants the branch gone too. Use it when the user wants a package out of a workspace that stays; use complete_worktree to finish the whole workspace. HOW TO USE: 1) ask the user which package (repo: folder name, package name or path of a package repository; list_worktrees and workspace_status show them). 2) call with dry_run=true: it changes nothing, needs no confirmation and returns the plan: path, branch, packages that leave, at_risk[] and requires_force. 3) show it to the user. A worktree with uncommitted files or with commits on no origin ref is refused (error category precondition, details.at_risk[{name, repo_root, branch, dirty_files[], dirty_count, unpushed_commits, unpushed[{sha, subject}]}]) unless force=true: uncommitted files are LOST with the folder, unpushed commits stay on the kept branch; show at_risk to the user and use force only when they agree. A managed block written by link_remote is flutree's change, not the user's work, and does not count. 4) apply with confirm=true after the user said yes (a client that can ask the user is always asked by the server). Without confirmation nothing changes and the result has needs_user_input=true. The root repository cannot be removed (input error: use complete_worktree), and neither can one package of a repository whose packages live in subfolders (repo=\"hub:pkg_a\" is an input error: remove the whole repository with repo=\"hub\"). warnings[] names packages (root included) whose pubspec.yaml still declares a removed package: tell the user, it never blocks. relink (default true): on a linked workspace link_remote runs again (never asking, on_unpushed=continue); relink=false leaves the managed blocks as they are and the result warns that link_remote must run again: use it only when the user asks. Result {schema:\"flutree.remove_repo/v1\", workspace_name, repo, name, path, branch, packages[], dry_run, removed, partial, requires_force?, at_risk[], branch_kept, branch_command, branch_repo, override_path?, package_overrides[], link_refresh?{applied, repos[{repo, status, entries[]}], warnings[], error?}, warnings[], errors[{step: registry|overrides|link, message}], container_path, agent_dir, agent_dir_reason}. When a step after the worktree removal fails the result is partial=true with errors[] (and link_refresh.error) and the tool result is an error: the worktree IS already removed, tell the user what failed. Always end by telling the user the workspace location (container_path) and the directory to open the agent from (agent_dir), and the branch_command if they want the branch deleted."),
		mcplib.WithString("name", mcplib.Required(), mcplib.Description("Root workspace name, as shown by list_worktrees.")),
		mcplib.WithString("repo", mcplib.Required(), mcplib.Description("The package repository to remove: its folder name, package name or a path (ask the user; workspace_status lists them). Not the root, and not \"<repo>:<subpath>\" (remove the whole repository instead).")),
		mcplib.WithBoolean("force", mcplib.Description("Remove the worktree although it has uncommitted changes or unpushed commits (default false). Uncommitted files are lost; unpushed commits stay on the kept branch. Use only after the user saw at_risk and agreed.")),
		mcplib.WithBoolean("dry_run", mcplib.Description("Only report the plan; changes nothing and needs no confirmation (default false).")),
		mcplib.WithBoolean("relink", mcplib.Description("On a linked workspace, re-run link_remote so the managed blocks stop naming the removed package (default true). Pass false only when the user asks to leave them as they are.")),
		mcplib.WithBoolean("confirm", mcplib.Description("Set true only after the user explicitly approved this removal. Required (unless dry_run) when the client cannot ask the user itself; a client that can ask still asks.")),
		mcplib.WithDestructiveHintAnnotation(true),
	)
}

// describeRemoval renders what remove_repo will delete and keep, for the
// confirmation question.
func describeRemoval(plan domain.RemoveRepoResult, force bool) string {
	var b strings.Builder
	b.WriteString("Remove repository '" + plan.Repo + "' from workspace '" + plan.WorkspaceName + "'? This DELETES its worktree folder " + plan.Path + " (branch " + plan.Branch + ")")
	b.WriteString(", its registry entry and its entries in the pubspec overrides.\nThe branch is kept; delete it later with: " + plan.BranchCommand + " (in " + plan.BranchRepo + ").")
	if len(plan.Packages) > 0 {
		b.WriteString("\nPackages leaving the workspace: " + strings.Join(plan.Packages, ", ") + ".")
	}
	for _, risk := range plan.AtRisk {
		if risk.DirtyCount > 0 {
			b.WriteString("\nUNCOMMITTED FILES ARE LOST (force=true): " + strings.Join(risk.DirtyFiles, ", ") + ".")
		}
		if risk.UnpushedCommits > 0 {
			b.WriteString("\nUnpushed commits stay on the kept branch: " + strconv.Itoa(risk.UnpushedCommits) + " commit(s)" + ".")
		}
	}
	for _, warning := range plan.Warnings {
		b.WriteString("\nNote: " + warning)
	}
	return b.String()
}

// makeRemoveRepoHandler returns the handler for the remove_repo tool. It is
// destructive: a dry run needs nothing, but applying always asks the user when
// the client can elicit, and otherwise needs confirm=true after the agent asked.
func makeRemoveRepoHandler(svc MCPServices) toolHandler {
	return func(ctx context.Context, req mcplib.CallToolRequest) (*mcplib.CallToolResult, error) {
		return withPanicRecovery(func() (*mcpCallToolResult, error) {
			if svc.RemoveRepo == nil {
				return toToolError(domain.NewError(domain.CategoryPrecondition, 3, "remove_repo is not available in this server.", "Use the flutree CLI: flutree remove-repo --help.", nil)), nil
			}
			name := strings.TrimSpace(req.GetString("name", ""))
			force := req.GetBool("force", false)
			input := domain.RemoveRepoInput{
				WorkspaceName:  name,
				Repo:           strings.TrimSpace(req.GetString("repo", "")),
				Force:          force,
				DryRun:         true,
				NoRelink:       !req.GetBool("relink", true),
				Yes:            true,
				NonInteractive: true,
			}
			plan, err := svc.RemoveRepo.Run(input)
			if err != nil {
				return toToolError(err), nil
			}
			if req.GetBool("dry_run", false) {
				return marshalStructured(plan)
			}
			if plan.RequiresForce {
				return toToolError(domain.RemoveRepoRefusal(plan.Repo, plan.AtRisk)), nil
			}

			if res, ok := requiresConfirmation(ctx, req, confirmSpec{
				Message: describeRemoval(plan, force),
				Always:  true,
				Pending: map[string]any{"removed": false, "status": "confirmation_required", "plan": plan},
				Instruction: "Nothing was removed. remove_repo deletes the worktree folder of '" + plan.Repo + "'. Ask the user whether to remove it from workspace '" + name +
					"' (show path, branch, at_risk and warnings from the plan), and only after they explicitly say yes call remove_repo again with the same arguments and confirm=true.",
			}); !ok {
				return res, nil
			}

			input.DryRun = false
			result, err := svc.RemoveRepo.Run(input)
			if err != nil {
				return toToolError(err), nil
			}
			out, err := marshalStructured(result)
			if err == nil && out != nil && result.Partial {
				// The worktree is gone but a later step failed (the CLI exits 1).
				out.IsError = true
			}
			return out, err
		})
	}
}
