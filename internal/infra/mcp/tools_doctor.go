package mcp

import (
	"context"
	"strings"

	mcplib "github.com/mark3labs/mcp-go/mcp"

	"github.com/EndersonPro/flutree/internal/domain"
)

// doctorRunner serves the doctor tool: a read-only diagnosis and the safe
// repairs derived from it.
type doctorRunner interface {
	Diagnose() (domain.DoctorReport, error)
	ApplyFixes(fixes []domain.DoctorFix) []domain.DoctorFixResult
}

// doctorOptionsRunner is the optional half of the doctor service that takes
// options (a forced base, the worktree prune fix). Older fakes and embedders
// only implement Diagnose.
type doctorOptionsRunner interface {
	DiagnoseWith(opts domain.DoctorOptions) (domain.DoctorReport, error)
}

func buildDoctorTool() mcplib.Tool {
	return mcplib.NewTool("doctor",
		mcplib.WithDescription("Diagnose the flutree state and, only when asked, repair the safe parts. Read-only by default: returns the versioned report {schema:\"flutree.doctor/v1\", ok, summary:{ok,warn,err}, checks[{id,title,status,items[{status,subject,message,path,size_bytes,kind,base_branch,base_inferred,base_source,merge_method,base_ambiguous,base_candidates[{base,compared_to,merged,merge_method}]}]}], fixes[{action,subject,description}], applied[{action,subject,status,message,backup,manual_fix}]} covering registry entries whose folder is gone and unregistered folders under ~/Documents/worktrees (orphans, with kind live_worktree, dead_git, empty_or_non_git or foreign_git: doctor only lists them, prune with include_unregistered removes them), broken worktrees, prunable git worktree entries, workspaces whose source clone no longer exists, branches already merged into their base (also squash or rebase merges; when several candidate bases are equally close the item has base_ambiguous=true and base_candidates with the merged state against each one: tell the user, never complete on a guess, base forces one; a record without a recorded base gets an inferred one, marked base_inferred=true with base_source config, origin_head or closest, and base forces one), dirty worktrees, disk size per workspace and the health of the flutree MCP binary. A git_refs check appears only when it finds something: a worktree whose HEAD does not resolve (err, the message says what to check) and a source repository with a local branch literally named origin/<x> (warn: it makes refs ambiguous; flutree never deletes it). With fix=true it lists the safe actions in fixes[{action,subject,description,diff?}] (action repair_mcp_entry: subject is the AI client whose flutree MCP entry points to a missing or version-pinned binary, such as a deleted Homebrew Cellar/<version> path; it rewrites only that entry's command to the stable path, diff shows the change and the file is first copied to <file>.flutree-bak-<timestamp>, reported in applied[].backup, so tell the user to restart that client; remove registry entries whose folder is gone; remove the git metadata of those flutree worktrees in their source repositories, never touching other worktrees; with prune_worktrees=true also action prune_worktrees: git worktree prune in each known source repository, which drops the metadata of non-flutree worktrees whose folder is gone too; when git refuses to remove the metadata the applied item has status failed, the registry entry is kept and manual_fix lists the commands the user can run: tell the user) and applies them only after the user confirms: a client that can elicit asks the user, any other client gets needs_user_input until you call again with confirm=true after asking the user. It never deletes folders or branches; removing folders is what prune does."),
		mcplib.WithBoolean("fix", mcplib.Description("Apply the safe fixes listed in the report (default false: read-only).")),
		mcplib.WithBoolean("prune_worktrees", mcplib.Description("With fix=true, also plan and apply git worktree prune in every known source repository that lists worktrees whose folder is gone (default false). Ask the user first: it also drops the git metadata of worktrees that flutree does not manage.")),
		mcplib.WithString("base", mcplib.Description("Force this base branch for the merged-branches check instead of the recorded or inferred one (for example develop). Leave empty to use the recorded base, else the inferred one.")),
		mcplib.WithBoolean("confirm", mcplib.Description("Set true only after the user explicitly approved the fixes. Required with fix=true when the client cannot ask the user itself.")),
	)
}

func describeDoctorFixes(fixes []domain.DoctorFix) string {
	var b strings.Builder
	b.WriteString("Apply these safe doctor fixes? No folder or branch is deleted.\n")
	for _, f := range fixes {
		b.WriteString("- " + f.Description + "\n")
		if f.Diff != "" {
			b.WriteString(f.Diff + "\n")
		}
	}
	return strings.TrimRight(b.String(), "\n")
}

func makeDoctorHandler(svc MCPServices) toolHandler {
	return func(ctx context.Context, req mcplib.CallToolRequest) (*mcplib.CallToolResult, error) {
		return withPanicRecovery(func() (*mcpCallToolResult, error) {
			opts := domain.DoctorOptions{
				Base:           strings.TrimSpace(req.GetString("base", "")),
				PruneWorktrees: req.GetBool("prune_worktrees", false),
			}
			diagnose := func() (domain.DoctorReport, error) {
				if withOptions, ok := svc.Doctor.(doctorOptionsRunner); ok {
					return withOptions.DiagnoseWith(opts)
				}
				return svc.Doctor.Diagnose()
			}
			report, err := diagnose()
			if err != nil {
				return toToolError(err), nil
			}
			if !req.GetBool("fix", false) || len(report.Fixes) == 0 {
				return marshalStructured(report)
			}
			if res, ok := requiresConfirmation(ctx, req, confirmSpec{
				Message:     describeDoctorFixes(report.Fixes),
				Pending:     map[string]any{"fixed": false, "status": "confirmation_required", "fixes": report.Fixes},
				Instruction: "Nothing was changed. doctor fix=true removes registry entries whose folder is gone and removes the git worktree metadata of those flutree worktrees only (and rewrites the command of broken or version-pinned flutree entries in AI client configs, with a backup of each file; and, with prune_worktrees, prunes the worktree metadata of the known source repositories). Show the fixes to the user, and only after they explicitly say yes call doctor again with fix=true and confirm=true.",
			}); !ok {
				return res, nil
			}
			applied := svc.Doctor.ApplyFixes(report.Fixes)
			after, err := svc.Doctor.Diagnose()
			if err != nil {
				return toToolError(err), nil
			}
			after.Applied = applied
			return marshalStructured(after)
		})
	}
}
