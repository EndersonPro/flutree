package mcp

import (
	"context"
	"fmt"
	"strings"

	mcplib "github.com/mark3labs/mcp-go/mcp"
	mcpserver "github.com/mark3labs/mcp-go/server"
)

// This file registers the MCP prompts: ready-made conversations that walk an
// agent through the three main flows with the real tools, resources and
// questions. Each prompt returns one user message with step-by-step guidance.

func registerPrompts(s *mcpserver.MCPServer) {
	s.AddPrompt(mcplib.NewPrompt("create_workspace_flow",
		mcplib.WithPromptDescription("Guide for creating a new flutree workspace (root + package worktrees) step by step: discover, ask the user, plan, confirm, create, verify."),
		mcplib.WithArgument("name", mcplib.ArgumentDescription("Workspace name, when the user already gave one.")),
		mcplib.WithArgument("root_path", mcplib.ArgumentDescription("Path of the root repository, when the user already gave one.")),
	), createWorkspaceFlowPrompt)

	s.AddPrompt(mcplib.NewPrompt("add_package_flow",
		mcplib.WithPromptDescription("Guide for adding more package repositories to an existing workspace with add_repo."),
		mcplib.WithArgument("workspace", mcplib.RequiredArgument(), mcplib.ArgumentDescription("Name of the existing workspace, as shown by list_worktrees.")),
	), addPackageFlowPrompt)

	s.AddPrompt(mcplib.NewPrompt("finish_workspace_flow",
		mcplib.WithPromptDescription("Guide for finishing a workspace safely: check dirty worktrees, get the user's approval, then complete_worktree."),
		mcplib.WithArgument("workspace", mcplib.RequiredArgument(), mcplib.ArgumentDescription("Name of the workspace to finish, as shown by list_worktrees.")),
	), finishWorkspaceFlowPrompt)
}

func promptResult(description, text string) *mcplib.GetPromptResult {
	return mcplib.NewGetPromptResult(description, []mcplib.PromptMessage{
		mcplib.NewPromptMessage(mcplib.RoleUser, mcplib.NewTextContent(text)),
	})
}

func requirePromptArg(req mcplib.GetPromptRequest, name string) (string, error) {
	v := strings.TrimSpace(req.Params.Arguments[name])
	if v == "" {
		return "", fmt.Errorf("prompt %q requires the argument %q", req.Params.Name, name)
	}
	return v, nil
}

func createWorkspaceFlowPrompt(_ context.Context, req mcplib.GetPromptRequest) (*mcplib.GetPromptResult, error) {
	name := strings.TrimSpace(req.Params.Arguments["name"])
	root := strings.TrimSpace(req.Params.Arguments["root_path"])

	var known []string
	if name != "" {
		known = append(known, fmt.Sprintf("- The user already chose the workspace name: %q (do not ask for it again).", name))
	}
	if root != "" {
		known = append(known, fmt.Sprintf("- The user already chose the root repository: %q (do not ask for it again).", root))
	}
	knownText := ""
	if len(known) > 0 {
		knownText = "\nAlready decided:\n" + strings.Join(known, "\n") + "\n"
	}
	nameArg, rootArg := "<name>", "<root repo>"
	if name != "" {
		nameArg = name
	}
	if root != "" {
		rootArg = root
	}

	text := fmt.Sprintf(`You are creating a new flutree workspace: one root worktree plus zero or more package worktrees on a shared feature branch. Follow these steps in order and never guess a decision that belongs to the user.
%s
1. Understand. Read the resource flutree://guide if you have not yet. Call list_worktrees(global_scope=true) to see which workspaces exist, so the name is free. Call get_config(key="scope.root") for the default folder to search for repositories. Call list_profiles: a team profile whose match is the root repository's origin supplies defaults (packages, base branches, branch template, ...) that plan_create applies and reports as profile; tell the user which one applies and do not ask again for what it decides.
2. Discover. Call discover_repos(scope=<scope.root or the folder the user names>) to list the Flutter repositories. Call inspect_repo(path=<repo_root>) on the root candidate: its path_dependencies show which other repositories the root needs as packages.
3. Ask the user. One question at a time, offering real choices:
   - the workspace name (if not decided);
   - which repository is the root (if not decided);
   - which repositories are packages (offer path_dependencies matches first; none is valid). A repository that has no pubspec.yaml at its root but packages one level below it is listed by discover_repos once per package with a selector like hub:pkg_a: offer those and pass the exact selectors (it gets one worktree; one package_base per repository, for example {"hub": "main"});
   - the base branch of the root and of EVERY package. Call list_branches(repo_path=<repo_root>) for each repo and offer those branches.
   - whether the ticket's branches already exist (pushed by a teammate, or kept after complete_worktree): if so pass from_existing=true to plan_create and create_workspace; the plan's branch_plan shows per repository whether its branch exists (source local, origin, both) or is new, so show it to the user. A diverged branch refuses the plan; never work around it.
   If a tool or the client asks the user directly, that is the same question: do not repeat it.
4. Plan. Call plan_create(name=%q, root_repo=%q, base_branch=<root base>, packages=[...], package_base={"<package folder>": "<base branch>"}, scope=<folder>). It changes nothing. It returns worktree paths, branches, the full pubspec_overrides.yaml and the workspace file. New-branch case collisions are checked against local refs only, not remote-tracking refs. If a local collision is refused, ask the user whether to use details.suggested_branch.
5. Show the plan to the user in plain language and wait for an explicit yes. If they want changes, go back to step 3 and plan again.
6. Create. Call create_workspace with the same arguments plus confirm=true. If the result has needs_user_input=true, nothing was created: ask the questions it lists, then call again. If the result says the user declined or cancelled, stop and ask what they want to do; never retry on your own.
7. Verify. Call workspace_status(name=%q) to check paths, branches and pubspec_overrides.yaml, then pubget(name=%q) to resolve dependencies. Report the workspace paths to the user.`,
		knownText, nameArg, rootArg, nameArg, nameArg)

	return promptResult("Create a flutree workspace step by step", text), nil
}

func addPackageFlowPrompt(_ context.Context, req mcplib.GetPromptRequest) (*mcplib.GetPromptResult, error) {
	ws, err := requirePromptArg(req, "workspace")
	if err != nil {
		return nil, err
	}
	text := fmt.Sprintf(`You are adding package repositories to the existing flutree workspace %[1]q. Follow these steps in order and never guess a decision that belongs to the user.

1. Inspect the workspace. Call workspace_status(name=%[1]q) (or read flutree://workspace/%[1]s): note its branch, its current packages and any dirty worktree. If it is unknown, call list_worktrees(global_scope=true) and ask the user which workspace they mean.
2. Discover. Call get_config(key="scope.root"), then discover_repos(scope=<that folder or the one the user names>). Do not offer repositories that are already in the workspace.
3. Ask the user which repositories to add. Call inspect_repo on candidates; the root's path_dependencies hint at what is missing. A repository without a pubspec.yaml at its root is attached one package at a time with its selector (hub:pkg_a); another package of an already attached one joins the same worktree.
4. Ask the user the base branch of EACH repository to add. Call list_branches(repo_path=<repo_root>) for each and offer those branches.
5. Summarize what will happen (new worktrees on the workspace branch, pubspec_overrides.yaml regenerated) and wait for an explicit yes: add_repo has no dry run.
6. Add. Call add_repo(workspace_name=%[1]q, repos=[<selectors>], scope=<folder>, package_base={"<repo folder>": "<base branch>"}).
7. Verify. Call workspace_status(name=%[1]q) to confirm the new package worktrees and the regenerated overrides, then pubget(name=%[1]q). If the workspace is linked (workspace_status linked=true) add_repo also re-ran link_remote: read link_refresh in the result, tell the user about its warnings (the new branch is not on origin until pushed) and its error if any (the repositories stay added).`, ws)
	return promptResult("Add packages to flutree workspace "+ws, text), nil
}

func finishWorkspaceFlowPrompt(_ context.Context, req mcplib.GetPromptRequest) (*mcplib.GetPromptResult, error) {
	ws, err := requirePromptArg(req, "workspace")
	if err != nil {
		return nil, err
	}
	text := fmt.Sprintf(`You are finishing the flutree workspace %[1]q. This DELETES its worktree folders from disk (the local branches are kept), so be careful and never skip the user's approval.

1. Inspect. Call workspace_status(name=%[1]q). List for the user every worktree path and branch, and flag each one with dirty=true (uncommitted changes).
1b. Only one package? If the user wants to take a single package repository out of the workspace and keep working in it, do not complete it: ask which package, call remove_repo(name=%[1]q, repo=<package>, dry_run=true), show the plan (its branch is kept), and after an explicit yes call remove_repo again with confirm=true. The root cannot be removed that way.
2. Dirty worktrees. If any is dirty, tell the user exactly what is at risk and ask whether to commit or stash first. Never use force=true unless the user explicitly says to discard those changes.
2b. Remote link. If workspace_status shows linked=true, the pubspec.yaml files in linked_files hold temporary link_remote overrides (committed or not): tell the user they must be removed before merging and offer unlink_remote(name=%[1]q) (it asks the user; pin={package: tag} keeps a merged, tagged package pinned).
3. Branches. Remind the user that the branches (%[2]s by default) stay in the original repositories; unpushed work lives there.
4. Ask for explicit approval to remove the workspace. The client may ask the user directly when you call complete_worktree; that answer counts as the approval and you must not ask twice.
5. Complete. Call complete_worktree(name=%[1]q, confirm=true) after the user approved (add force=true only if they accepted losing uncommitted changes). If the result has needs_user_input=true or says the user declined or cancelled, nothing was removed: stop and ask what the user wants.
6. Verify. Call list_worktrees(global_scope=true): the workspace should now show status completed. Tell the user which branches remain.`, ws, "feature/<name>")
	return promptResult("Finish flutree workspace "+ws, text), nil
}
