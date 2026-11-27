package main

import (
	"context"
	"os"
	"os/signal"
	"syscall"

	"github.com/EndersonPro/flutree/internal/app"
	"github.com/EndersonPro/flutree/internal/domain"
	infraGit "github.com/EndersonPro/flutree/internal/infra/git"
	infraPub "github.com/EndersonPro/flutree/internal/infra/pub"
	"github.com/EndersonPro/flutree/internal/infra/registry"
	"github.com/EndersonPro/flutree/internal/ui"
	"github.com/spf13/cobra"
)

func newVerifyRemoteCmd() *cobra.Command {
	var analyze bool
	cmd := &cobra.Command{
		Use:   "verify-remote <workspace>",
		Short: "Check that a workspace resolves without its local overrides, as CI will",
		Long: `Check that a workspace resolves (and optionally compiles) against the git refs CI will use.

The root worktree's source tree is copied to a temporary directory outside the
workspace (without .git, .dart_tool, build and pubspec_overrides.yaml; a
pubspec.lock is the committed one), then 'pub get' runs there (flutter or dart,
detected from the pubspec) and, with --analyze, 'flutter analyze' / 'dart analyze'.
Without pubspec_overrides.yaml, git, hosted and path dependencies resolve as in
CI. Path dependencies that point outside the repository resolve against the
copy's location, so they are reported as warnings and not rewritten.

The workspace is never modified: git status --porcelain and every
pubspec_overrides.yaml are compared before and after and the report says so. The
temporary copy is always removed, also on failure and on Ctrl-C. It needs network
access and git credentials for git dependencies; git terminal prompts are
disabled, so a missing credential fails instead of waiting for input.

Exit code 0 when every step passes, 1 otherwise. --json prints the
flutree.verify_remote/v1 report on stdout.`,
		Example: `  flutree verify-remote feature-login
  flutree verify-remote feature-login --analyze --json`,
		Args: requireName("Missing workspace name.", "Usage: flutree verify-remote <workspace> [--analyze] [--json]"),
		RunE: func(cmd *cobra.Command, args []string) error {
			parent := cmd.Context()
			if parent == nil {
				parent = context.Background()
			}
			ctx, stop := signal.NotifyContext(parent, os.Interrupt, syscall.SIGTERM)
			defer stop()

			service := app.NewVerifyRemoteService(registry.NewDefault(), &infraPub.Gateway{}, &infraGit.Gateway{})
			stopLoading := func(bool) {}
			if !jsonOutput(cmd) {
				stopLoading = ui.StartLoading("Verifying against remote refs (this uses the network)...")
			}
			result, err := service.Run(ctx, domain.VerifyRemoteInput{Name: args[0], Analyze: analyze})
			stopLoading(err == nil && result.OK)
			if err != nil {
				return err
			}
			if jsonOutput(cmd) {
				printJSON(cmd.OutOrStdout(), result)
			} else {
				ui.RenderVerifyRemote(cmd.OutOrStdout(), result)
			}
			if !result.OK {
				return verifyRemoteFailure(result)
			}
			return nil
		},
	}
	cmd.Flags().BoolVar(&analyze, "analyze", false, "Also run flutter/dart analyze in the copy after pub get succeeds")
	return cmd
}

// verifyRemoteFailure is the exit-1 error for a report that is not ok.
func verifyRemoteFailure(result domain.VerifyRemoteResult) error {
	hint := "See the failed step above."
	for _, step := range result.Steps {
		if step.Status == domain.VerifyStatusFailed {
			hint = "Step '" + step.Name + "' failed"
			if step.Message != "" {
				hint += ": " + step.Message
			}
			break
		}
	}
	if !result.Worktree.Unchanged {
		hint = "The workspace changed while it was verified (not by flutree): " + result.Worktree.Differences[0]
	}
	return domain.NewError(domain.CategoryUnexpected, 1,
		"Workspace '"+result.Workspace+"' does not resolve or compile as CI would.", hint, nil)
}
