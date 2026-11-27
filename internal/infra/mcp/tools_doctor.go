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

func buildDoctorTool() mcplib.Tool {
	return mcplib.NewTool("doctor",
		mcplib.WithDescription("Diagnose the flutree state and, only when asked, repair the safe parts. Read-only by default: returns the versioned report {schema:\"flutree.doctor/v1\", ok, summary:{ok,warn,err}, checks[{id,title,status,items[{status,subject,message,path,size_bytes}]}], fixes[]} covering registry entries whose folder is gone and orphan worktree folders, broken worktrees, prunable git worktree entries, workspaces whose source clone no longer exists, branches already merged into origin/<base>, dirty worktrees, disk size per workspace and the health of the flutree MCP binary. With fix=true it lists the safe actions in fixes (remove registry entries whose folder is gone; remove the git metadata of those flutree worktrees in their source repositories, never touching other worktrees) and applies them only after the user confirms: a client that can elicit asks the user, any other client gets needs_user_input until you call again with confirm=true after asking the user. It never deletes folders or branches."),
		mcplib.WithBoolean("fix", mcplib.Description("Apply the safe fixes listed in the report (default false: read-only).")),
		mcplib.WithBoolean("confirm", mcplib.Description("Set true only after the user explicitly approved the fixes. Required with fix=true when the client cannot ask the user itself.")),
	)
}

func describeDoctorFixes(fixes []domain.DoctorFix) string {
	var b strings.Builder
	b.WriteString("Apply these safe doctor fixes? No folder or branch is deleted.\n")
	for _, f := range fixes {
		b.WriteString("- " + f.Description + "\n")
	}
	return strings.TrimRight(b.String(), "\n")
}

func makeDoctorHandler(svc MCPServices) toolHandler {
	return func(ctx context.Context, req mcplib.CallToolRequest) (*mcplib.CallToolResult, error) {
		return withPanicRecovery(func() (*mcpCallToolResult, error) {
			report, err := svc.Doctor.Diagnose()
			if err != nil {
				return toToolError(err), nil
			}
			if !req.GetBool("fix", false) || len(report.Fixes) == 0 {
				return marshalStructured(report)
			}
			if res, ok := requiresConfirmation(ctx, req, confirmSpec{
				Message:     describeDoctorFixes(report.Fixes),
				Pending:     map[string]any{"fixed": false, "status": "confirmation_required", "fixes": report.Fixes},
				Instruction: "Nothing was changed. doctor fix=true removes registry entries whose folder is gone and removes the git worktree metadata of those flutree worktrees only. Show the fixes to the user, and only after they explicitly say yes call doctor again with fix=true and confirm=true.",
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
