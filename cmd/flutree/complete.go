package main

import (
	"github.com/EndersonPro/flutree/internal/app"
	"github.com/EndersonPro/flutree/internal/domain"
	infraGit "github.com/EndersonPro/flutree/internal/infra/git"
	"github.com/EndersonPro/flutree/internal/infra/prompt"
	"github.com/EndersonPro/flutree/internal/infra/registry"
	"github.com/EndersonPro/flutree/internal/ui"
	"github.com/spf13/cobra"
)

func newCompleteCmd() *cobra.Command {
	var yes, force, nonInteractive, deleteMerged bool
	cmd := &cobra.Command{
		Use:   "complete <name>",
		Short: "Complete and remove a worktree",
		Long: "Removes the worktrees of a workspace and its registry entry. The local branches are kept unless --delete-merged-branches is passed: " +
			"then, once the worktrees are gone, each workspace branch that is merged into origin/<base> (the local base when there is no origin ref) " +
			"is deleted with `git branch -d`, never `-D`. A branch that is not merged, has no recorded base, is checked out elsewhere or that git refuses to delete is kept, " +
			"and the output (and the `branches` field of --json) says why.",
		Args: requireName("Missing worktree name.", "Usage: flutree complete <name> [flags]"),
		RunE: func(cmd *cobra.Command, args []string) error {
			service := app.NewCompleteService(&infraGit.Gateway{}, registry.NewDefault(), prompt.New())
			result, err := service.Run(domain.CompleteInput{
				Name:           args[0],
				Yes:            yes,
				Force:          force,
				NonInteractive: nonInteractive,

				DeleteMergedBranches: deleteMerged,
			})
			if err != nil {
				return err
			}
			if jsonOutput(cmd) {
				printJSON(cmd.OutOrStdout(), result)
				return nil
			}
			ui.RenderCompleteSuccess(result)
			return nil
		},
	}
	cmd.Flags().BoolVar(&yes, "yes", false, "Skip interactive confirmation")
	cmd.Flags().BoolVar(&force, "force", false, "Force worktree removal")
	cmd.Flags().BoolVar(&nonInteractive, "non-interactive", false, "Disable prompts")
	cmd.Flags().BoolVar(&deleteMerged, "delete-merged-branches", false, "After removing the worktrees, delete each workspace branch merged into origin/<base> (git branch -d, never -D); report the ones kept and why")
	return cmd
}
