package mcp

import (
	"context"
	"fmt"
	"strings"

	mcplib "github.com/mark3labs/mcp-go/mcp"

	"github.com/EndersonPro/flutree/internal/domain"
)

// pruneRunner serves the prune tool: a read-only report of the workspaces
// that can be cleaned up and, on request, their removal.
type pruneRunner interface {
	Run(input domain.PruneInput) (domain.PruneReport, error)
}

func buildPruneTool() mcplib.Tool {
	return mcplib.NewTool("prune",
		mcplib.WithDescription("Find the workspaces that can be cleaned up and, only when asked, remove them. Read-only by default: returns the versioned report {schema:\"flutree.prune/v1\", dry_run, stale_days, candidates[{name, branch, path, status, size_bytes, age_days, stale, dirty, merged, reasons, safe, selected, would_lose, worktrees[{name, role, path, branch, status, dirty, dirty_files, merged, unmerged_commits, base_branch, base_inferred, base_ambiguous, base_candidates[{base, compared_to, merged, merge_method}], base_source, merge_method, warning}]}], unregistered[{name, path, kind, symlink, repo_root, owner_from_gitdir, branch, size_bytes, dirty, dirty_files, unmerged_commits, safe, selected, removable, warning, would_lose}], summary:{candidates, safe, total_size_bytes, unregistered}, removed[{name, status, message, kind, git_metadata[{name, path, status, message, manual_fix}]}]}. A workspace is a candidate when its branch is merged into origin/<base> in every repository (also when it was squash- or rebase-merged: merge_method says ancestor, squash or forge_pr), when it is broken or missing (for example its source clone was deleted; a missing workspace is removed whatever its folder layout), or when it is older than cleanup.stale_days (default 60; stale_days=0 treats every workspace as stale). A worktree recorded without a base branch gets an inferred one (the configured default base, then origin/HEAD, then the closest of develop, main and master): base_inferred=true marks it, and base forces a base for every check. An unknown merge state stays unmerged. Base ties: when develop, main or master are equally close, the worktree has base_ambiguous=true and base_candidates[{base, compared_to, merged, merge_method}] with its merge state against every tied base, and a warning naming them; merged into only some of them it counts as unverified (never safe; unmerged_commits keeps the real count against the first candidate), so never select it without asking the user which base is right (base forces one).  safe=true means removing it loses nothing (no uncommitted changes, nothing unmerged); every other candidate lists what it would lose in would_lose (uncommitted_files, unmerged_commits, unverified_worktrees), and a warning such as \"cannot verify unpushed work: branch <b> not found locally or on origin\" means flutree cannot tell what would be lost: never select such a workspace without the user's explicit approval. A broken workspace whose folder still exists cannot be checked by git, so it is never safe and is only removed when named in select. all=true selects every registered workspace (the report still shows what would be lost). unregistered lists the folders under ~/Documents/worktrees that the registry does not know, classified by kind: live_worktree (a git worktree of a source repository; one the registry does not know has owner_from_gitdir=true and repo_root set to the repository resolved from its .git file, removed with git worktree remove in that repository), dead_git (a checkout whose git metadata is gone: its unpushed work cannot be verified), empty_or_non_git (an empty or plain folder, or a symlink) or foreign_git (its owning repository cannot be resolved; never removed). They are removed only with include_unregistered=true: the safe ones (empty folders, symlinks as links, clean live worktrees with nothing unmerged) with apply, the others only when their name (the path relative to ~/Documents/worktrees) is in select. With apply=true it removes the safe candidates, plus the dirty or unmerged workspaces named in select, only after the user confirms: a client that can elicit asks the user, any other client gets needs_user_input until you call again with confirm=true after asking the user. Branches are never deleted; use complete_worktree with delete_merged_branches for that. Healthy worktrees are removed like complete_worktree; broken ones have their folder and registry entry deleted, only inside ~/Documents/worktrees, never following symlinks. For a workspace whose folders were already gone, removed[].git_metadata says per worktree whether git's metadata was applied, already_gone, skipped or failed; when it failed the workspace has status failed, its registry entry is KEPT (so a later prune can retry) and git_metadata[].manual_fix lists the exact shell commands that drop git's metadata by hand (the second --force also removes a locked worktree; the last one is `flutree prune --yes`, the retry): show them to the user and let the user run them, then call prune again; never retry blindly."),
		mcplib.WithBoolean("apply", mcplib.Description("Remove the eligible workspaces (default false: report only).")),
		mcplib.WithArray("select", mcplib.Description("Workspace names (or, with include_unregistered, unregistered folder names as listed in unregistered[].name) to remove even when dirty, unmerged or unverifiable. Only add one the user explicitly chose; its uncommitted changes and unmerged commits are lost."), mcplib.WithStringItems()),
		mcplib.WithNumber("stale_days", mcplib.Description("Override cleanup.stale_days for this call (whole number of days; 0 treats every workspace as stale).")),
		mcplib.WithBoolean("all", mcplib.Description("Select every registered workspace, as if each were named in select (default false). Ask the user first: with apply it removes them all, and what each would lose is in the report.")),
		mcplib.WithBoolean("include_unregistered", mcplib.Description("Let prune also remove the unregistered folders listed in unregistered[] (default false: they are only listed). With all=true it selects every removable unregistered folder too.")),
		mcplib.WithString("base", mcplib.Description("Force this base branch for every merge check instead of the recorded or inferred one (for example develop). Leave empty to use the recorded base, else the inferred one.")),
		mcplib.WithBoolean("confirm", mcplib.Description("Set true only after the user explicitly approved the removal listed in the report. Required with apply=true when the client cannot ask the user itself; a client that can ask still asks.")),
	)
}

func describePrune(candidates []domain.PruneCandidate, unregistered []domain.UnregisteredEntry) string {
	var b strings.Builder
	b.WriteString("Remove these workspaces? Their worktree folders are DELETED from disk; branches are kept.\n")
	for _, c := range candidates {
		line := fmt.Sprintf("- %s (%s, %s, %dd old)", c.Name, strings.Join(c.Reasons, "+"), domain.FormatBytes(c.SizeBytes), c.AgeDays)
		if c.WouldLose != nil {
			line += fmt.Sprintf(" LOSES %d uncommitted file(s) and %d unmerged commit(s)", c.WouldLose.UncommittedFiles, c.WouldLose.UnmergedCommits)
			if c.WouldLose.Unverified > 0 {
				line += fmt.Sprintf(" (%d worktree(s) could not be compared with their base)", c.WouldLose.Unverified)
			}
		}
		b.WriteString(line + "\n")
	}
	for _, e := range unregistered {
		line := fmt.Sprintf("- %s (unregistered %s, %s)", e.Name, e.Kind, domain.FormatBytes(e.SizeBytes))
		if e.WouldLose != nil {
			line += fmt.Sprintf(" LOSES %d file(s) and %d unmerged commit(s)", e.WouldLose.UncommittedFiles, e.WouldLose.UnmergedCommits)
		}
		if e.Warning != "" {
			line += ": " + e.Warning
		}
		b.WriteString(line + "\n")
	}
	return strings.TrimRight(b.String(), "\n")
}

func getStringSlice(req mcplib.CallToolRequest, key string) []string {
	raw, ok := req.GetArguments()[key].([]any)
	if !ok {
		return nil
	}
	out := make([]string, 0, len(raw))
	for _, v := range raw {
		if s, ok := v.(string); ok && strings.TrimSpace(s) != "" {
			out = append(out, s)
		}
	}
	return out
}

func makePruneHandler(svc MCPServices) toolHandler {
	return func(ctx context.Context, req mcplib.CallToolRequest) (*mcplib.CallToolResult, error) {
		return withPanicRecovery(func() (*mcpCallToolResult, error) {
			input := domain.PruneInput{
				Select:              getStringSlice(req, "select"),
				StaleDays:           req.GetInt("stale_days", 0),
				All:                 req.GetBool("all", false),
				IncludeUnregistered: req.GetBool("include_unregistered", false),
				Base:                strings.TrimSpace(req.GetString("base", "")),
			}
			if _, has := req.GetArguments()["stale_days"]; has {
				if input.StaleDays < 0 {
					return toToolError(domain.NewError(domain.CategoryInput, 2, "Invalid value for stale_days.", "Use a whole number of days; 0 treats every workspace as stale.", nil)), nil
				}
				input.StaleDaysSet = true
			}
			report, err := svc.Prune.Run(input)
			if err != nil {
				return toToolError(err), nil
			}
			if !req.GetBool("apply", false) {
				return marshalStructured(report)
			}

			var eligible []domain.PruneCandidate
			var eligibleFolders []domain.UnregisteredEntry
			var names []string
			for _, c := range report.Candidates {
				if c.WillRemove() {
					eligible = append(eligible, c)
					names = append(names, c.Name)
				}
			}
			if input.IncludeUnregistered {
				for _, e := range report.Unregistered {
					if e.WillRemove() {
						eligibleFolders = append(eligibleFolders, e)
						names = append(names, e.Name)
					}
				}
			}
			if len(eligible) == 0 && len(eligibleFolders) == 0 {
				report.DryRun = false
				return marshalStructured(report)
			}
			if res, ok := requiresConfirmation(ctx, req, confirmSpec{
				Message:     describePrune(eligible, eligibleFolders),
				Always:      true,
				Pending:     map[string]any{"pruned": false, "status": "confirmation_required", "candidates": eligible, "unregistered": eligibleFolders},
				Instruction: "Nothing was removed. prune apply=true deletes the worktree folders of the listed workspaces. Show the user the list (and what each dirty, unmerged or unverifiable one would lose), and only after they explicitly say yes call prune again with the same arguments and confirm=true.",
			}); !ok {
				return res, nil
			}

			input.Apply = true
			input.Only = names // never remove something the user was not shown
			applied, err := svc.Prune.Run(input)
			if err != nil {
				return toToolError(err), nil
			}
			return marshalStructured(applied)
		})
	}
}
