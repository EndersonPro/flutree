package mcp

import (
	"context"
	"encoding/json"
	"strings"

	mcplib "github.com/mark3labs/mcp-go/mcp"

	"github.com/EndersonPro/flutree/internal/domain"
)

// Ensure concrete app services satisfy the runner interfaces defined in server.go.
// These compile-time checks belong here rather than in main.go to keep the
// infra/mcp package self-contained.
//
// They are placed in tools.go because tools.go imports both the interfaces (via
// the mcp package itself) and the app services (via the domain types they share).

// makeListWorktreesHandler returns the handler for the list_worktrees tool.
func makeListWorktreesHandler(svc MCPServices) toolHandler {
	return func(_ context.Context, req mcplib.CallToolRequest) (*mcplib.CallToolResult, error) {
		return withPanicRecovery(func() (*mcpCallToolResult, error) {
			input := domain.ListInput{
				ShowAll:     req.GetBool("show_all", false),
				GlobalScope: req.GetBool("global_scope", false),
			}
			rows, err := svc.List.Run(input)
			if err != nil {
				return toToolError(err), nil
			}
			if rows == nil {
				rows = []domain.ListRow{}
			}
			return marshalResult(rows)
		})
	}
}

// makeCreateWorktreeHandler returns the handler for the create_worktree tool.
func makeCreateWorktreeHandler(svc MCPServices) toolHandler {
	return func(ctx context.Context, req mcplib.CallToolRequest) (*mcplib.CallToolResult, error) {
		return withPanicRecovery(func() (*mcpCallToolResult, error) {
			name := req.GetString("name", "")
			rootRepo := req.GetString("root_repo", "")
			scope := req.GetString("scope", "")
			baseBranch := req.GetString("base_branch", "")

			if name == "" {
				return toToolError(domain.NewError(domain.CategoryInput, 2,
					"Missing required argument: name.",
					"Provide a non-empty worktree name.",
					nil,
				)), nil
			}
			if rootRepo == "" {
				return toToolError(domain.NewError(domain.CategoryInput, 2,
					"Missing required argument: root_repo.",
					"Provide the absolute path to the root repository.",
					nil,
				)), nil
			}
			if scope == "" {
				return toToolError(domain.NewError(domain.CategoryInput, 2,
					"Missing required argument: scope.",
					"Provide the execution scope path.",
					nil,
				)), nil
			}
			if baseBranch == "" {
				return toToolError(domain.NewError(domain.CategoryInput, 2,
					"Missing required argument: base_branch.",
					"Ask the user which branch to base the new worktree on instead of guessing.",
					nil,
				)), nil
			}

			reuseExistingBranch := req.GetBool("reuse_existing_branch", false)
			_, rootFilesGiven := req.GetArguments()["copy_root_files"]
			input := domain.CreateInput{
				Name:              name,
				SyncWithRemote:    req.GetBool("sync_with_remote", false),
				RootSelector:      rootRepo,
				ExecutionScope:    scope,
				Branch:            req.GetString("branch", ""),
				BaseBranch:        baseBranch,
				NoPackage:         req.GetBool("no_package", false),
				PackageSelectors:  req.GetStringSlice("packages", nil),
				PackageBaseBranch: getStringMap(req, "package_base_branches"),
				GenerateWorkspace: req.GetBool("generate_workspace", false),
				RootFiles:         req.GetStringSlice("copy_root_files", nil),
				RootFilesGiven:    rootFilesGiven,
				Yes:               req.GetBool("yes", true),
				NonInteractive:    true,
			}

			plan, err := svc.Create.BuildDryPlan(input)
			if err != nil {
				return toToolError(err), nil
			}
			opts := domain.CreateApplyOptions{
				NonInteractive:      true,
				ReuseExistingBranch: reuseExistingBranch,
				SyncWithRemote:      req.GetBool("sync_with_remote", false),

				ConfirmLocalBaseUpdate: localBaseConfirmer(ctx),
			}
			result, err := svc.Create.Apply(plan, opts)
			if err != nil {
				return toToolError(err), nil
			}
			return marshalResult(result)
		})
	}
}

// makeAddRepoHandler returns the handler for the add_repo tool.
func makeAddRepoHandler(svc MCPServices) toolHandler {
	return func(ctx context.Context, req mcplib.CallToolRequest) (*mcplib.CallToolResult, error) {
		return withPanicRecovery(func() (*mcpCallToolResult, error) {
			_, rootFilesGiven := req.GetArguments()["copy_root_files"]
			input := domain.AddRepoInput{
				WorkspaceName:       req.GetString("workspace_name", ""),
				RepoSelectors:       req.GetStringSlice("repos", nil),
				ExecutionScope:      req.GetString("scope", ""),
				PackageBranchSource: getStringMap(req, "package_branch_source"),
				PackageBaseBranch:   getStringMap(req, "package_base"),
				SyncPolicy:          domain.AddRepoSyncPolicy(req.GetString("sync_policy", string(domain.AddRepoSyncAuto))),
				ReuseExistingBranch: req.GetBool("reuse_existing_branch", false),
				RootFiles:           req.GetStringSlice("copy_root_files", nil),
				RootFilesGiven:      rootFilesGiven,
				NonInteractive:      true,
				NoRelink:            !req.GetBool("relink", true),

				ConfirmLocalBaseUpdate: localBaseConfirmer(ctx),
			}
			result, err := svc.AddRepo.Run(input)
			if err != nil {
				return toToolError(err), nil
			}
			out, err := marshalResult(result)
			if err == nil && out != nil && result.LinkRefresh != nil && result.LinkRefresh.Error != "" {
				// The repositories were added; only the refresh of the managed
				// blocks failed (the CLI exits 1 for the same case).
				out.IsError = true
			}
			return out, err
		})
	}
}

// describeCompletion renders what complete_worktree will delete and keep, for
// the confirmation question. status may be nil when it could not be read.
func describeCompletion(name string, force, deleteMerged bool, status *domain.WorkspaceStatus) string {
	var b strings.Builder
	b.WriteString("Complete workspace '" + name + "'? This DELETES its worktree folders from disk")
	if status == nil {
		b.WriteString(" (root and every package worktree) and marks it completed in the registry.\n")
		b.WriteString("The local branches are kept" + branchesNote(deleteMerged) + ".")
	} else {
		b.WriteString(" and marks it completed in the registry:\n")
		branches := []string{}
		seen := map[string]bool{}
		all := append([]domain.WorktreeStatus{status.Root}, status.Packages...)
		for _, wt := range all {
			if wt.Path == "" {
				continue
			}
			line := "- delete " + wt.Path + " (branch " + wt.Branch + ")"
			if wt.Dirty {
				line += " HAS UNCOMMITTED CHANGES"
			}
			b.WriteString(line + "\n")
			if wt.Branch != "" && !seen[wt.Branch] {
				seen[wt.Branch] = true
				branches = append(branches, wt.Branch)
			}
		}
		b.WriteString("The local branches are kept" + branchesNote(deleteMerged) + ": " + strings.Join(branches, ", ") + ".")
	}
	if force {
		b.WriteString("\nforce=true: worktrees with uncommitted changes are removed too and those changes are lost.")
	}
	return b.String()
}

func branchesNote(deleteMerged bool) string {
	if deleteMerged {
		return " except the ones merged into origin/<base>, which are deleted (git branch -d, or -D when a squash or rebase merge is proven)"
	}
	return ""
}

// makeCompleteWorktreeHandler returns the handler for the complete_worktree tool.
// It is destructive: a client that supports elicitation is always asked; any
// other client gets needs_user_input until the agent calls again with
// confirm=true after asking the user.
func makeCompleteWorktreeHandler(svc MCPServices) toolHandler {
	return func(ctx context.Context, req mcplib.CallToolRequest) (*mcplib.CallToolResult, error) {
		return withPanicRecovery(func() (*mcpCallToolResult, error) {
			name := req.GetString("name", "")
			force := req.GetBool("force", false)

			var status *domain.WorkspaceStatus
			if svc.Inspect != nil && strings.TrimSpace(name) != "" {
				st, err := svc.Inspect.WorkspaceStatus(name)
				if err != nil {
					return toToolError(err), nil
				}
				status = &st
			}
			if res, ok := requiresConfirmation(ctx, req, confirmSpec{
				Message: describeCompletion(name, force, req.GetBool("delete_merged_branches", false), status),
				Always:  true,
				Pending: map[string]any{"completed": false, "status": "confirmation_required"},
				Instruction: "Nothing was removed. complete_worktree deletes the worktree folders. Ask the user whether to remove workspace '" + name +
					"' (use workspace_status to show what is dirty), and only after they explicitly say yes call complete_worktree again with the same arguments and confirm=true.",
			}); !ok {
				return res, nil
			}

			input := domain.CompleteInput{
				Name:           name,
				Force:          force,
				NonInteractive: true,
				Yes:            true,

				DeleteMergedBranches: req.GetBool("delete_merged_branches", false),
			}
			result, err := svc.Complete.Run(input)
			if err != nil {
				return toToolError(err), nil
			}
			return marshalResult(result)
		})
	}
}

// makePubGetHandler returns the handler for the pubget tool. force=true is
// gated like a destructive action; a plain pub get needs no confirmation.
func makePubGetHandler(svc MCPServices) toolHandler {
	return func(ctx context.Context, req mcplib.CallToolRequest) (*mcplib.CallToolResult, error) {
		return withPanicRecovery(func() (*mcpCallToolResult, error) {
			name := req.GetString("name", "")
			force := req.GetBool("force", false)
			if force {
				if res, ok := requiresConfirmation(ctx, req, confirmSpec{
					Message:     "Force pub get in workspace '" + name + "'? It runs even when dependencies are up to date and can rewrite pubspec.lock in every worktree.",
					Pending:     map[string]any{"executed": false, "status": "confirmation_required"},
					Instruction: "Nothing was run. force=true needs the user's approval: ask the user, and only after they explicitly say yes call pubget again with the same arguments and confirm=true.",
				}); !ok {
					return res, nil
				}
			}
			input := domain.PubGetInput{
				Name:  name,
				Force: force,
			}
			result, err := svc.PubGet.Run(input)
			if err != nil {
				return toToolError(err), nil
			}
			return marshalResult(result)
		})
	}
}

// makeCleanWorktreeHandler returns the handler for the clean_worktree tool.
func makeCleanWorktreeHandler(svc MCPServices) toolHandler {
	return func(_ context.Context, req mcplib.CallToolRequest) (*mcplib.CallToolResult, error) {
		return withPanicRecovery(func() (*mcpCallToolResult, error) {
			input := domain.CleanInput{
				Force: req.GetBool("force", false),
			}
			result, err := svc.Clean.Run(input)
			if err != nil {
				return toToolError(err), nil
			}
			return marshalResult(result)
		})
	}
}

// projectArg returns the canonical-ready project argument. present reports
// that the caller passed `project` at all: a blank value is then an input
// error, never a silent fall back to the global config.
func projectArg(req mcplib.CallToolRequest) (project string, present bool, bad *mcpCallToolResult) {
	raw, ok := req.GetArguments()["project"]
	if !ok || raw == nil {
		return "", false, nil
	}
	project = strings.TrimSpace(req.GetString("project", ""))
	if project == "" {
		return "", true, inputError("Invalid project.", "Pass the absolute path of the root repository as project, or omit it for the global config.")
	}
	return project, true, nil
}

// projectConfig returns the per-project config service, or a tool error when
// the configured service cannot do per-project operations.
func projectConfig(svc MCPServices) (projectConfigRunner, *mcpCallToolResult) {
	pc, ok := svc.Config.(projectConfigRunner)
	if !ok {
		return nil, toToolError(domain.NewError(domain.CategoryPrecondition, 3, "Per-project config is not available in this server.", "Use the global keys without project.", nil))
	}
	return pc, nil
}

// makeGetConfigHandler returns the handler for the get_config tool.
func makeGetConfigHandler(svc MCPServices) toolHandler {
	return func(_ context.Context, req mcplib.CallToolRequest) (*mcplib.CallToolResult, error) {
		return withPanicRecovery(func() (*mcpCallToolResult, error) {
			key := req.GetString("key", "")
			project, present, bad := projectArg(req)
			if bad != nil {
				return bad, nil
			}
			if present {
				pc, unavailable := projectConfig(svc)
				if unavailable != nil {
					return unavailable, nil
				}
				value, source, err := pc.GetProject(key, project)
				if err != nil {
					return toToolError(err), nil
				}
				return marshalResult(map[string]string{"project": project, "key": key, "value": value, "source": string(source)})
			}
			value, err := svc.Config.Get(key)
			if err != nil {
				return toToolError(err), nil
			}
			return marshalResult(map[string]string{key: value})
		})
	}
}

// makeSetConfigHandler returns the handler for the set_config tool.
func makeSetConfigHandler(svc MCPServices) toolHandler {
	return func(_ context.Context, req mcplib.CallToolRequest) (*mcplib.CallToolResult, error) {
		return withPanicRecovery(func() (*mcpCallToolResult, error) {
			key := req.GetString("key", "")
			value := req.GetString("value", "")
			project, present, bad := projectArg(req)
			if bad != nil {
				return bad, nil
			}
			if present {
				pc, unavailable := projectConfig(svc)
				if unavailable != nil {
					return unavailable, nil
				}
				stored, err := pc.SetProject(project, key, value)
				if err != nil {
					return toToolError(err), nil
				}
				return marshalResult(map[string]string{"project": domain.CanonicalProjectRoot(project), "key": key, "value": stored})
			}
			newValue, err := svc.Config.Set(key, value)
			if err != nil {
				return toToolError(err), nil
			}
			return marshalResult(map[string]string{key: newValue})
		})
	}
}

// makeUnsetConfigHandler returns the handler for the unset_config tool.
func makeUnsetConfigHandler(svc MCPServices) toolHandler {
	return func(_ context.Context, req mcplib.CallToolRequest) (*mcplib.CallToolResult, error) {
		return withPanicRecovery(func() (*mcpCallToolResult, error) {
			project, present, bad := projectArg(req)
			if bad != nil {
				return bad, nil
			}
			if !present {
				return inputError("unset_config needs project.", "Pass the absolute path of the root repository as project; only per-project values can be unset."), nil
			}
			pc, unavailable := projectConfig(svc)
			if unavailable != nil {
				return unavailable, nil
			}
			key := strings.TrimSpace(req.GetString("key", ""))
			if err := pc.UnsetProject(project, key); err != nil {
				return toToolError(err), nil
			}
			return marshalResult(map[string]string{"project": domain.CanonicalProjectRoot(project), "key": key})
		})
	}
}

// makeListConfigHandler returns the handler for the list_config tool.
func makeListConfigHandler(svc MCPServices) toolHandler {
	return func(_ context.Context, req mcplib.CallToolRequest) (*mcplib.CallToolResult, error) {
		return withPanicRecovery(func() (*mcpCallToolResult, error) {
			project, present, bad := projectArg(req)
			if bad != nil {
				return bad, nil
			}
			pc, unavailable := projectConfig(svc)
			if unavailable != nil {
				return unavailable, nil
			}
			if present {
				entries, err := pc.ProjectSettings(project)
				if err != nil {
					return toToolError(err), nil
				}
				return marshalResult(map[string]any{"project": domain.CanonicalProjectRoot(project), "settings": nonNilEntries(entries)})
			}
			entries, err := pc.GlobalSettings()
			if err != nil {
				return toToolError(err), nil
			}
			roots, err := pc.ProjectRoots()
			if err != nil {
				return toToolError(err), nil
			}
			if roots == nil {
				roots = []string{}
			}
			return marshalResult(map[string]any{"settings": nonNilEntries(entries), "projects": roots})
		})
	}
}

func nonNilEntries(entries []domain.ConfigEntry) []domain.ConfigEntry {
	if entries == nil {
		return []domain.ConfigEntry{}
	}
	return entries
}

// makeGetVersionHandler returns the handler for the get_version tool.
// version is the single authoritative value from BuildServer's parameter.
func makeGetVersionHandler(version string, _ MCPServices) toolHandler {
	return func(_ context.Context, _ mcplib.CallToolRequest) (*mcplib.CallToolResult, error) {
		return withPanicRecovery(func() (*mcpCallToolResult, error) {
			return marshalResult(map[string]string{"version": version})
		})
	}
}

// getStringMap reads an object argument from the request as map[string]string.
// Keys whose values are not strings are silently skipped.
// Returns nil when the key is absent or not an object.
func getStringMap(req mcplib.CallToolRequest, key string) map[string]string {
	args := req.GetArguments()
	raw, ok := args[key]
	if !ok || raw == nil {
		return nil
	}
	m, ok := raw.(map[string]any)
	if !ok {
		return nil
	}
	result := make(map[string]string, len(m))
	for k, v := range m {
		if s, ok := v.(string); ok {
			result[k] = s
		}
	}
	if len(result) == 0 {
		return nil
	}
	return result
}

// marshalResult JSON-encodes v and returns it as a tool text result.
func marshalResult(v any) (*mcpCallToolResult, error) {
	raw, err := json.Marshal(v)
	if err != nil {
		return toToolError(domain.NewError(domain.CategoryUnexpected, 1,
			"failed to marshal result: "+err.Error(), "", err)), nil
	}
	return newToolResultText(string(raw)), nil
}
