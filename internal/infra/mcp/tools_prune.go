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
		mcplib.WithDescription("Find the workspaces that can be cleaned up and, only when asked, remove them. Read-only by default: returns the versioned report {schema:\"flutree.prune/v1\", dry_run, stale_days, candidates[{name, branch, path, status, size_bytes, age_days, stale, dirty, merged, reasons, safe, selected, would_lose, worktrees}], summary, removed[]}. A workspace is a candidate when its branch is merged into origin/<base> in every repository, when it is broken or missing (for example its source clone was deleted), or when it is older than cleanup.stale_days (default 60). safe=true means removing it loses nothing (no uncommitted changes, nothing unmerged); every other candidate lists what it would lose in would_lose (uncommitted_files, unmerged_commits, unverified_worktrees). A broken workspace whose folder still exists cannot be checked by git, so it is never safe and is only removed when named in select. With apply=true it removes the safe candidates, plus the dirty or unmerged workspaces named in select, only after the user confirms: a client that can elicit asks the user, any other client gets needs_user_input until you call again with confirm=true after asking the user. Branches are never deleted; use complete_worktree with delete_merged_branches for that. Healthy worktrees are removed like complete_worktree; broken ones have their folder and registry entry deleted, only inside ~/Documents/worktrees."),
		mcplib.WithBoolean("apply", mcplib.Description("Remove the eligible workspaces (default false: report only).")),
		mcplib.WithArray("select", mcplib.Description("Workspace names to remove even when dirty or unmerged. Only add a workspace the user explicitly chose; its uncommitted changes and unmerged commits are lost."), mcplib.WithStringItems()),
		mcplib.WithNumber("stale_days", mcplib.Description("Override cleanup.stale_days for this call (positive whole number).")),
		mcplib.WithBoolean("confirm", mcplib.Description("Set true only after the user explicitly approved the removal listed in the report. Required with apply=true when the client cannot ask the user itself; a client that can ask still asks.")),
	)
}

func describePrune(candidates []domain.PruneCandidate) string {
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
				Select:    getStringSlice(req, "select"),
				StaleDays: req.GetInt("stale_days", 0),
			}
			if _, has := req.GetArguments()["stale_days"]; has && input.StaleDays < 1 {
				return toToolError(domain.NewError(domain.CategoryInput, 2, "Invalid value for stale_days.", "Use a positive whole number of days.", nil)), nil
			}
			report, err := svc.Prune.Run(input)
			if err != nil {
				return toToolError(err), nil
			}
			if !req.GetBool("apply", false) {
				return marshalStructured(report)
			}

			var eligible []domain.PruneCandidate
			var names []string
			for _, c := range report.Candidates {
				if c.WillRemove() {
					eligible = append(eligible, c)
					names = append(names, c.Name)
				}
			}
			if len(eligible) == 0 {
				report.DryRun = false
				return marshalStructured(report)
			}
			if res, ok := requiresConfirmation(ctx, req, confirmSpec{
				Message:     describePrune(eligible),
				Always:      true,
				Pending:     map[string]any{"pruned": false, "status": "confirmation_required", "candidates": eligible},
				Instruction: "Nothing was removed. prune apply=true deletes the worktree folders of the listed workspaces. Show the user the list (and what each dirty or unmerged one would lose), and only after they explicitly say yes call prune again with the same arguments and confirm=true.",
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
