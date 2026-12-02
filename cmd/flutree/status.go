package main

import (
	"fmt"

	"github.com/EndersonPro/flutree/internal/app"
	infraGit "github.com/EndersonPro/flutree/internal/infra/git"
	"github.com/EndersonPro/flutree/internal/infra/registry"
	infraSDK "github.com/EndersonPro/flutree/internal/infra/sdk"
	"github.com/EndersonPro/flutree/internal/ui"
	"github.com/spf13/cobra"
)

func newStatusCmd() *cobra.Command {
	var remote bool
	cmd := &cobra.Command{
		Use:   "status <workspace>",
		Short: "Show the validated state of a workspace",
		Long: "Show a workspace's worktrees with their validated status, dirtiness and ahead/behind.\n\n" +
			"Every worktree is checked, never assumed: the folder exists, git accepts it, the source repository " +
			"exists and lists the worktree. The status is active, missing (folder gone), broken (with a reason: " +
			"source_repo_missing, gitdir_missing or not_registered_in_source) or completed; the workspace takes the " +
			"worst status of its worktrees. A worktree whose HEAD does not resolve (an unborn HEAD, for example after a " +
			"case collision in the ref path) is \"broken: HEAD does not resolve (<ref>)\", never clean, with no ahead/behind; " +
			"the JSON has head_ok (false) and head_ref for every existing active worktree.\n\n" +
			"When origin/<base> exists, ahead/behind are measured against it and a warning says how far the local " +
			"<base> is behind. Nothing is fetched: refs are used as they are.\n\n" +
			"When the workspace is linked (link-remote), each managed-block override is compared with the branch actually checked out in the repository it points to: a mismatch is listed as a stale override (JSON: stale_overrides[{file, package, ref, branch}], always present, empty when none) and 'flutree link-remote <workspace>' refreshes it.\n\n" +
			"It also summarizes what is ready to push (JSON: ready_to_push{repos[{repo, role, branch, unpushed_commits, on_origin: true|false|null, on_origin_local?, refs_fetched_at?, new_branch}], total_unpushed, missing_on_origin[], remote_checked}), " +
			"computed from local refs only: status stays fetch-free, so on_origin is null (origin was not checked) and the local answer is in on_origin_local (true when refs/remotes/origin/<branch> exists, false when the repository has origin refs but not that branch, \"unknown\" when it has no origin ref at all) with refs_fetched_at (mtime of FETCH_HEAD); the text says \"not seen on origin: <repos> (local refs from <time>, may be stale)\", never \"branch not on origin\". missing_on_origin lists only new branches with commits of their own, like push. With --remote, origin is asked with git ls-remote whether each branch exists and on_origin is true or false (text: \"branch not on origin: <repos>\"). An origin that cannot be queried never fails the command (exit 0): that repository reports on_origin: null, remote_checked: false and remote_error{kind: network|credentials|no_origin|unreachable, message, hint}, the text says \"origin not checked: <repo> (<kind>: <reason>)\" and it is never listed in missing_on_origin. In the default local-refs mode every repository carries remote_source: local_refs and local_refs_fetched_at (mtime of FETCH_HEAD) and the text says \"based on local refs from <time>, may be stale\"; the block adds remote_source (origin|local_refs|mixed). 'flutree push <workspace>' pushes it.\n\n" +
			"When the root reaches workspace packages through a hub (a member or a git dependency of the root that is not one), status prints the release order (JSON: release_plan[{step, description, command, manual}], absent without a hub): merge the package PRs, tag them, update and tag the hub, pin the hub tag in the root ('flutree unlink-remote <workspace> --pin-dependency <hub>=<tag> --drop-covered'), merge the root. A hub that is not a member is found from the pub cache or a local clone; --remote also reads it from its origin. Read-only.",
		Args: requireName("Missing workspace name.", "Usage: flutree status <workspace> [--json]"),
		RunE: func(cmd *cobra.Command, args []string) error {
			service := app.NewInspectService(&infraGit.Gateway{}, &infraSDK.Gateway{}, registry.NewDefault())
			status, err := service.WorkspaceStatusWithRemote(args[0], remote)
			if err != nil {
				return err
			}
			if jsonOutput(cmd) {
				printJSON(cmd.OutOrStdout(), status)
				return nil
			}
			ui.RenderWorkspaceStatus(status)
			renderReleasePlan(cmd.OutOrStdout(), status.ReleasePlan)
			for _, st := range status.StaleOverrides {
				fmt.Fprintf(cmd.OutOrStdout(), "Stale override: %s in %s points at ref '%s' but the repository is on branch '%s'; run 'flutree link-remote %s' again to refresh it\n",
					st.Package, st.File, st.Ref, st.Branch, status.Name)
			}
			return nil
		},
	}
	cmd.Flags().BoolVar(&remote, "remote", false, "Ask origin (git ls-remote) which workspace branches exist instead of reading local refs")
	return cmd
}
