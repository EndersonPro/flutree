package mcp

import (
	"context"
	"strings"

	mcplib "github.com/mark3labs/mcp-go/mcp"

	"github.com/EndersonPro/flutree/internal/domain"
)

// verifyRemoteRunner serves verify_remote: it checks, in a temporary copy of the
// root worktree without pubspec_overrides.yaml, that the workspace resolves and
// compiles against the git refs CI will use.
type verifyRemoteRunner interface {
	Run(ctx context.Context, input domain.VerifyRemoteInput) (domain.VerifyRemoteResult, error)
}

func buildVerifyRemoteTool() mcplib.Tool {
	return mcplib.NewTool("verify_remote",
		mcplib.WithDescription("Check that a workspace resolves (and optionally compiles) the way CI will see it, without the local pubspec_overrides.yaml. It copies the root worktree's source tree to a temporary directory outside the workspace (without .git, .dart_tool, build and pubspec_overrides.yaml), runs pub get there (flutter or dart, auto-detected) and, with analyze=true, flutter/dart analyze, then removes the copy. READ-ONLY for the workspace: no worktree file, branch or registry entry changes, and the result proves it ({worktree:{unchanged, checked[]}}). It RUNS NETWORK COMMANDS: git, hosted and path dependencies are fetched, so it needs network access and git credentials; it can take a while. Network or credential failures are reported in the step (kind=network|credentials). Path dependencies that point outside the repository resolve against the temporary copy, so they are listed in warnings and not rewritten. Returns {schema:\"flutree.verify_remote/v1\", workspace, root, tool, analyze, ok, steps[{name:copy|pub_get|analyze, status:passed|failed|skipped, command, exit_code, output_tail, message, kind}], warnings[], temp_dir, temp_dir_removed, worktree}. ok=false is a normal result (the code does not resolve or compile against the remote refs): show the failed step's output_tail to the user. Fails with category precondition when the workspace is not registered."),
		mcplib.WithString("name", mcplib.Required(), mcplib.Description("Workspace name, as shown by list_worktrees.")),
		mcplib.WithBoolean("analyze", mcplib.Description("Also run flutter/dart analyze in the copy after pub get succeeds. Default false.")),
		mcplib.WithReadOnlyHintAnnotation(true), mcplib.WithDestructiveHintAnnotation(false),
		mcplib.WithOpenWorldHintAnnotation(true),
	)
}

func makeVerifyRemoteHandler(svc MCPServices) toolHandler {
	return func(ctx context.Context, req mcplib.CallToolRequest) (*mcplib.CallToolResult, error) {
		return withPanicRecovery(func() (*mcpCallToolResult, error) {
			name := strings.TrimSpace(req.GetString("name", ""))
			if name == "" {
				return missingArg("name", "Pass the workspace name from list_worktrees."), nil
			}
			result, err := svc.VerifyRemote.Run(ctx, domain.VerifyRemoteInput{Name: name, Analyze: req.GetBool("analyze", false)})
			if err != nil {
				return toToolError(err), nil
			}
			return marshalStructured(result)
		})
	}
}
