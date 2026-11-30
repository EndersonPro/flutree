package main

import (
	"io"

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
			"then, once the worktrees are gone, each workspace branch is checked with the merge detector prune and doctor use. A branch merged into origin/<base> " +
			"(the local base when there is no origin ref) is deleted with `git branch -d`; a squash or rebase merge whose content is proven to be in origin/<base> is deleted with `git branch -D` " +
			"(merge_method says which); anything unproven is kept and `-D` is never used otherwise. A record without a recorded base gets an inferred one like prune does " +
			"(base_inferred, base_source); on a tie between bases the branch is kept and base_candidates lists them (complete has no --base: record the base with 'flutree config set --project <root> base_branch <branch>' and run it again). A branch with commits on no origin ref (unpushed) is never deleted, " +
			"and one that is not merged, is checked out elsewhere or that git refuses to delete is kept; the output (and the `branches` field of --json) says why. " +
			"When a dirty worktree is refused (no --force) the error lists, per repository, the uncommitted files and the unpushed commits (`details.at_risk` with --json); " +
			"unpushed commits warn but never block, because the branch is kept (`at_risk` in the --json result).",
		Args: requireName("Missing worktree name.", "Usage: flutree complete <name> [flags]"),
		RunE: func(cmd *cobra.Command, args []string) error {
			if planOnlyRequested(nonInteractive, yes, false) {
				actions := []string{"remove the worktree folders of the workspace (root and every package) and mark it completed in the registry"}
				if deleteMerged {
					actions = append(actions, "then delete each workspace branch whose merge into origin/<base> is proven")
				} else {
					actions = append(actions, "keep the local branches")
				}
				if force {
					actions = append(actions, "--force: worktrees with uncommitted changes are removed too")
				}
				plan, err := buildWorkspacePlan("complete", args[0], actions, map[string]any{"force": force, "delete_merged_branches": deleteMerged})
				if err != nil {
					return err
				}
				return planOnly(cmd, "complete", plan, func(w io.Writer) { renderGenericPlan(w, plan) })
			}
			service := newCompleteService()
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
	addNonInteractiveFlags(cmd, &nonInteractive, &yes)
	cmd.Flags().BoolVar(&force, "force", false, "Force worktree removal")
	cmd.Flags().BoolVar(&deleteMerged, "delete-merged-branches", false, "After removing the worktrees, delete each workspace branch whose merge into origin/<base> is proven (git branch -d, or -D for a proven squash/rebase merge); report the ones kept and why")
	return cmd
}

// newCompleteService wires complete with the real git, registry and prompt, plus
// the configured default base that --delete-merged-branches uses to infer the
// base of a record without base_branch. The CLI and the MCP tool share it.
func newCompleteService() *app.CompleteService {
	reg := registry.NewDefault()
	return app.NewCompleteService(&infraGit.Gateway{}, reg, prompt.New()).
		WithDefaultBase(newDefaultBaseSource(reg))
}
