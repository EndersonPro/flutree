package main

import (
	"github.com/EndersonPro/flutree/internal/app"
	"github.com/EndersonPro/flutree/internal/domain"
	infraGit "github.com/EndersonPro/flutree/internal/infra/git"
	"github.com/EndersonPro/flutree/internal/infra/registry"
	"github.com/EndersonPro/flutree/internal/ui"
	"github.com/spf13/cobra"
)

// newPushService wires push with the real git and registry. The CLI and the
// MCP push_workspace tool share it.
func newPushService() *app.PushService {
	git := &infraGit.Gateway{}
	reg := registry.NewDefault()
	return app.NewPushService(reg, git, newLinkRemoteService()).WithDefaultBase(newDefaultBaseSource(reg))
}

func newPushCmd() *cobra.Command {
	var dryRun, yes, nonInteractive, offline bool
	cmd := &cobra.Command{
		Use:   "push <workspace>",
		Short: "Push the branches of a workspace in dependency order (never forced)",
		Long: `Push the workspace branch of every repository of a workspace, leaves first and the root last, so the CI of each repository finds the sibling branches it points to (see link-remote).

Without --yes (or with --dry-run) it only prints the ordered plan: for each repository the order, the branch, the number of commits not on origin, whether -u (set upstream) is used and the action, push or skip, with the reason. Nothing is pushed.

With --yes it pushes in that order with 'git push [-u] origin <branch>' and nothing else: there is no force option, no '+' refspec and no other git command. It stops at the first failure and reports pushed[], failed and not_attempted[] (--json: schema "flutree.push/v1"; exit 1 on a failure). A non-fast-forward rejection stops with a hint to run 'flutree sync'; origin is never overwritten.

The order is the dependency order link-remote reports (leaf packages first, the root last). When the dependency graph cannot be detected the packages go before the root and a warning says so. Repositories with nothing to push are skipped. The base branch (recorded, or inferred like prune does when none is recorded) and a detached HEAD are refused (precondition error, exit 1). Uncommitted changes and uncommitted link-remote managed blocks are warned about: push sends commits only.

When the root reaches workspace packages through a hub (a member or not), the plan also prints the full release order (merge the package PRs, tag them, update and tag the hub, pin the hub tag in the root with 'flutree unlink-remote <workspace> --pin-dependency <hub>=<tag> --drop-covered', merge the root), each step with its command or "manual"; --json has it in release_plan (absent without a hub). With the hub as a workspace member (<repo>:<subpath>) the push order is packages, then the hub, then the root.

The plan asks origin with 'git ls-remote' which branches exist (an origin that cannot be queried is a typed error "could not check branches on origin"); --offline plans from the local refs without asking.`,
		Example: `  flutree push feature-login --dry-run
  flutree push feature-login --yes
  flutree push feature-login --yes --json`,
		Args: requireName("Missing workspace name.", "Usage: flutree push <workspace> [--dry-run] [--yes] [--offline]"),
		RunE: func(cmd *cobra.Command, args []string) error {
			result, err := newPushService().Run(domain.PushInput{
				Name: args[0], Apply: yes && !dryRun, DryRun: dryRun, Offline: offline,
			})
			if err != nil {
				return err
			}
			if jsonOutput(cmd) {
				printJSON(cmd.OutOrStdout(), result)
			} else {
				ui.RenderPush(cmd.OutOrStdout(), result)
				renderReleasePlan(cmd.OutOrStdout(), result.ReleasePlan)
			}
			if planOnlyRequested(nonInteractive, yes, dryRun) {
				// The plan was printed above; --non-interactive without --yes pushes nothing.
				return domain.NewPlanOnlyError("push", result)
			}
			return app.PushError(result)
		},
	}
	f := cmd.Flags()
	f.BoolVar(&dryRun, "dry-run", false, "Only print the ordered plan; never push (the default without --yes)")
	addNonInteractiveFlags(cmd, &nonInteractive, &yes)
	f.BoolVar(&offline, "offline", false, "Plan from local refs without asking origin which branches exist")
	return cmd
}
