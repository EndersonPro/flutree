package main

import (
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/EndersonPro/flutree/internal/app"
	"github.com/EndersonPro/flutree/internal/domain"
	infraGit "github.com/EndersonPro/flutree/internal/infra/git"
	"github.com/EndersonPro/flutree/internal/infra/prompt"
	"github.com/EndersonPro/flutree/internal/infra/registry"
	"github.com/EndersonPro/flutree/internal/ui"
	"github.com/spf13/cobra"
)

func newSyncService() *app.SyncService {
	return app.NewSyncService(registry.NewDefault(), &infraGit.Gateway{}).WithLinkRefresh(newLinkRemoteService())
}

// syncExit ends the process with the exit code of a partial sync (3 when a
// repository was skipped); the runtime itself only knows 1 and 2.
var syncExit = os.Exit

func newSyncCmd() *cobra.Command {
	var dryRun, rebase, ffOnly, offline, yes, nonInteractive bool
	var repoName string
	cmd := &cobra.Command{
		Use:   "sync <workspace>",
		Short: "Bring origin/<base> into every repository of a workspace",
		Long: `Fetch origin/<base> in every repository of the workspace (the root and each package) and bring it into the workspace branch, one repository at a time, with a per-repository report.

By default a branch with no commits of its own is fast-forwarded and a branch with its own commits gets 'git merge --no-edit origin/<base>'. --ff-only never creates a commit: a diverged branch is skipped. --rebase replays the own commits on origin/<base> instead. --rebase and --ff-only exclude each other.

A repository is skipped, with the reason in the report, when it has uncommitted changes (a pubspec.yaml that only holds the link-remote managed block does not count), a detached HEAD, a merge/rebase/cherry-pick in progress, no recorded base branch or no origin. A conflict is never left behind: the merge or rebase is aborted, the worktree is verified to be back where it was, the conflicting files are reported and the other repositories still sync. The local <base> branch of the source repositories is never moved.

When a pubspec.yaml changed, the pubspec_overrides.yaml files and the .code-workspace are regenerated, and a workspace linked with link-remote gets its managed blocks refreshed.

Sync changes the worktrees, so applying needs --yes (or an interactive confirmation after the plan). --dry-run fetches origin/<base> (only the remote-tracking ref is updated) and reports what would happen without changing any worktree; --offline plans and syncs from the origin/<base> refs already local and never touches the network.

Exit codes: 0 every repository is synced or up to date, 1 a conflict or a failure (fetch, git, overrides), 2 invalid input or no confirmation, 3 a repository was skipped. --dry-run exits 0 unless a repository could not be examined.

--json prints the stable document with schema "flutree.sync/v1".`,
		Example: `  flutree sync feature-login --dry-run
  flutree sync feature-login --yes
  flutree sync feature-login --ff-only --yes --json
  flutree sync feature-login --rebase --repo core --yes
  flutree sync feature-login --offline --dry-run`,
		Args: requireName("Missing workspace name.", "Usage: flutree sync <workspace> [--dry-run] [--yes]"),
		RunE: func(cmd *cobra.Command, args []string) error {
			if rebase && ffOnly {
				return domain.NewError(domain.CategoryInput, 2, "--rebase and --ff-only exclude each other.", "Pick one strategy, or neither for the default merge.", nil)
			}
			input := domain.SyncInput{Name: strings.TrimSpace(args[0]), Strategy: domain.SyncStrategyMerge, Repo: repoName, DryRun: dryRun, Offline: offline}
			if rebase {
				input.Strategy = domain.SyncStrategyRebase
			}
			if ffOnly {
				input.Strategy = domain.SyncStrategyFFOnly
			}
			svc := newSyncService()
			out := cmd.OutOrStdout()
			asJSON := jsonOutput(cmd)

			if planOnlyRequested(nonInteractive, yes, dryRun) {
				plan := input
				plan.DryRun = true
				preview, err := svc.Run(plan)
				if err != nil {
					return err
				}
				return planOnly(cmd, "sync", preview, func(w io.Writer) { renderSync(w, preview) })
			}

			if !dryRun && !yes {
				interactive := ui.SupportsInteractiveWizard() && !asJSON
				if !interactive {
					return domain.NewError(domain.CategoryInput, 2, "Confirmation required in non-interactive mode.", "sync changes the worktrees: preview with --dry-run, then re-run with --yes.", nil)
				}
				plan := input
				plan.DryRun = true
				preview, err := svc.Run(plan)
				if err != nil {
					return err
				}
				renderSync(out, preview)
				confirmed, err := prompt.New().Confirm("Apply this sync?", false, false)
				if err != nil {
					return err
				}
				if !confirmed {
					fmt.Fprintln(out, "Cancelled; nothing was changed.")
					return nil
				}
			}

			result, err := svc.Run(input)
			if err != nil {
				return err
			}
			if asJSON {
				printJSON(out, result)
			} else {
				renderSync(out, result)
			}
			return syncOutcome(result)
		},
	}
	f := cmd.Flags()
	f.BoolVar(&dryRun, "dry-run", false, "Report what would happen (fetches origin/<base>) without changing any worktree")
	f.BoolVar(&rebase, "rebase", false, "Rebase the own commits on origin/<base> instead of merging it (aborted on conflict)")
	f.BoolVar(&ffOnly, "ff-only", false, "Only fast-forward: a branch with its own commits is skipped, no commit is created")
	f.StringVar(&repoName, "repo", "", "Sync only this repository of the workspace (its folder name)")
	f.BoolVar(&offline, "offline", false, "Plan and sync from the origin/<base> refs already local; never touch the network")
	addNonInteractiveFlags(cmd, &nonInteractive, &yes)
	return cmd
}

// syncOutcome turns the result into the process exit: 1 for a conflict or
// failure, 3 when a repository was skipped.
func syncOutcome(result domain.SyncResult) error {
	switch code := result.ExitCode(); code {
	case 0:
		return nil
	case 3:
		syncExit(3)
		return nil
	default:
		return domain.NewError(domain.CategoryGit, 1, "flutree sync did not complete for every repository.", syncFailureSummary(result), nil)
	}
}

func syncFailureSummary(result domain.SyncResult) string {
	var parts []string
	for _, repo := range result.Repos {
		switch repo.Action {
		case domain.SyncActionConflict:
			parts = append(parts, repo.Repo+": conflict in "+strings.Join(repo.Conflicts, ", "))
		case domain.SyncActionFailed:
			parts = append(parts, repo.Repo+": "+repo.Reason)
		}
	}
	if result.OverridesError != "" {
		parts = append(parts, "overrides: "+result.OverridesError)
	}
	if result.LinkRefresh != nil && result.LinkRefresh.Error != "" {
		parts = append(parts, "link-remote refresh: "+result.LinkRefresh.Error)
	}
	return strings.Join(parts, "; ")
}

func renderSync(w io.Writer, result domain.SyncResult) {
	mode := "Sync"
	if result.DryRun {
		mode = "Sync plan (dry run, nothing changed)"
	}
	fmt.Fprintf(w, "%s of workspace %s (strategy: %s)\n", mode, result.Workspace, result.Strategy)
	for _, repo := range result.Repos {
		label := fmt.Sprintf("%s (%s, %s <- origin/%s)", repo.Repo, repo.Role, repo.Branch, repo.Base)
		switch repo.Action {
		case domain.SyncActionUpToDate:
			fmt.Fprintf(w, "  = %s: up to date\n", label)
		case domain.SyncActionSkipped:
			fmt.Fprintf(w, "  - %s: SKIPPED, %s\n", label, repo.Reason)
		case domain.SyncActionFailed:
			fmt.Fprintf(w, "  ! %s: FAILED, %s\n", label, repo.Reason)
		case domain.SyncActionConflict:
			verb := "CONFLICT, aborted and left unchanged"
			if result.DryRun {
				verb = "would CONFLICT"
			}
			fmt.Fprintf(w, "  x %s: %s in %s\n", label, verb, strings.Join(repo.Conflicts, ", "))
		default:
			verb := strings.ReplaceAll(repo.Action, "_", "-")
			if result.DryRun {
				verb = "would " + verb
			}
			note := fmt.Sprintf("%d commit(s) from origin/%s", repo.Behind, repo.Base)
			if repo.Ahead > 0 {
				note += fmt.Sprintf(", %d own", repo.Ahead)
			}
			if repo.PubspecChanged {
				note += ", pubspec.yaml changed"
			}
			fmt.Fprintf(w, "  + %s: %s (%s)\n", label, verb, note)
		}
	}
	s := result.Summary
	fmt.Fprintf(w, "Summary: %d repo(s), %d updated, %d up to date, %d skipped, %d conflict(s), %d failed.\n", s.Repos, s.Updated, s.UpToDate, s.Skipped, s.Conflicts, s.Failed)
	if result.OverridesRegenerated {
		fmt.Fprintln(w, "pubspec_overrides.yaml regenerated after a pubspec.yaml change.")
	}
	if result.OverridesError != "" {
		fmt.Fprintf(w, "Could not regenerate the overrides: %s\n", result.OverridesError)
	}
	if link := result.LinkRefresh; link != nil {
		if link.Error != "" {
			fmt.Fprintf(w, "link-remote refresh failed: %s\n", link.Error)
		} else {
			fmt.Fprintln(w, "link-remote managed blocks refreshed.")
		}
	}
	for _, warning := range result.Warnings {
		fmt.Fprintf(w, "Warning: %s\n", warning)
	}
}
