package main

import (
	"fmt"
	"io"
	"strings"

	"github.com/EndersonPro/flutree/internal/app"
	"github.com/EndersonPro/flutree/internal/domain"
	infraGit "github.com/EndersonPro/flutree/internal/infra/git"
	"github.com/EndersonPro/flutree/internal/infra/prompt"
	"github.com/EndersonPro/flutree/internal/infra/registry"
	"github.com/EndersonPro/flutree/internal/ui"
	"github.com/spf13/cobra"
)

// newRemoveRepoService wires remove-repo with the real git, registry, prompt
// and link-remote. The CLI and the MCP tool share it.
func newRemoveRepoService() *app.RemoveRepoService {
	return app.NewRemoveRepoService(&infraGit.Gateway{}, registry.NewDefault(), prompt.New()).
		WithLinkRefresh(newLinkRemoteService())
}

func newRemoveRepoCmd() *cobra.Command {
	var repo string
	var force, dryRun, yes, nonInteractive, noRelink bool
	cmd := &cobra.Command{
		Use:   "remove-repo <workspace> --repo <selector>",
		Short: "Remove one package repository from a workspace (its worktree and registry entry); the branch is kept",
		Long: `Takes one package repository out of an existing workspace: removes its worktree, its registry entry and its entries in the root's and the other packages' pubspec_overrides.yaml, and updates the .code-workspace file. The branch is never deleted: the output prints the command that deletes it (` + "`git branch -d <branch>`" + `, run in the repository).

--repo selects the package repository by folder name, package name or path (a repository whose packages live in subfolders is removed whole, with all its packages: --repo hub). The root cannot be removed (exit 2; use ` + "`flutree complete <workspace>`" + ` to remove the whole workspace), and neither can one package of a multi-package repository (--repo hub:pkg_a is an input error, exit 2).

A worktree with uncommitted changes or with commits that are on no origin ref is refused (precondition error; --json lists what is at risk in details.at_risk) unless --force is given: uncommitted files are lost with the folder, unpushed commits stay on the kept branch. A managed block that link-remote wrote is flutree's change, not yours, and does not count. --dry-run reports the plan (path, branch, packages, at_risk, requires_force) and changes nothing.

Applying needs a confirmation: answer the prompt in a terminal, or pass --yes (without a terminal and without --yes it exits 2 and changes nothing).

When another package's pubspec.yaml still declares the removed package, a warning names it (never blocking). When the workspace is linked (link-remote managed blocks), remove-repo re-runs link-remote (never asking, --on-unpushed continue) so the blocks stop naming the removed package; --no-relink leaves them as they are. If a step after the worktree removal fails (registry, overrides, link) the report is partial (--json: partial, errors[], link_refresh.error) and the exit code is 1.

The output shows the workspace Location and "Open your agent from"; --json adds container_path, agent_dir and agent_dir_reason.`,
		Example: `  flutree remove-repo feature-login --repo core --dry-run
  flutree remove-repo feature-login --repo core --yes
  flutree remove-repo feature-login --repo core --yes --force --json
  flutree remove-repo abc-1 --repo hub --yes          # a repository with packages in subfolders, whole`,
		Args: requireName("Missing workspace name.", "Usage: flutree remove-repo <workspace> --repo <selector> [flags]"),
		RunE: func(cmd *cobra.Command, args []string) error {
			stopAfterPlan := planOnlyRequested(nonInteractive, yes, dryRun)
			result, err := newRemoveRepoService().Run(domain.RemoveRepoInput{
				WorkspaceName:  strings.TrimSpace(args[0]),
				Repo:           repo,
				Force:          force,
				DryRun:         dryRun || stopAfterPlan,
				NoRelink:       noRelink,
				Yes:            yes,
				NonInteractive: nonInteractive || !ui.SupportsInteractiveWizard(),
			})
			if err != nil {
				return err
			}
			if stopAfterPlan {
				return planOnly(cmd, "remove-repo", result, func(w io.Writer) { renderRemoveRepo(w, result) })
			}
			if jsonOutput(cmd) {
				printJSON(cmd.OutOrStdout(), result)
			} else {
				renderRemoveRepo(cmd.OutOrStdout(), result)
			}
			if result.Partial {
				return domain.NewError(domain.CategoryUnexpected, 1, "The repository was removed, but a later step failed.", partialSummary(result), nil)
			}
			return nil
		},
	}
	f := cmd.Flags()
	f.StringVar(&repo, "repo", "", "Package repository to remove: folder name, package name or path (required)")
	f.BoolVar(&force, "force", false, "Remove the worktree although it has uncommitted changes or unpushed commits (uncommitted files are lost; the branch keeps the commits)")
	f.BoolVar(&dryRun, "dry-run", false, "Report what would be removed and what is at risk; change nothing")
	addNonInteractiveFlags(cmd, &nonInteractive, &yes)
	f.BoolVar(&noRelink, "no-relink", false, "On a linked workspace, do not re-run link-remote (the managed blocks stay as they are)")
	return cmd
}

func partialSummary(result domain.RemoveRepoResult) string {
	parts := make([]string, 0, len(result.Errors))
	for _, e := range result.Errors {
		parts = append(parts, e.Step+": "+e.Message)
	}
	return strings.Join(parts, "; ")
}

// renderRemoveRepo prints the text report of remove-repo.
func renderRemoveRepo(w io.Writer, result domain.RemoveRepoResult) {
	var b strings.Builder
	b.WriteString(ui.KeyValue("Workspace", result.WorkspaceName))
	b.WriteString("\n" + ui.KeyValue("Repository", result.Repo))
	b.WriteString("\n" + ui.KeyValue("Worktree", result.Path))
	b.WriteString("\n" + ui.KeyValue("Branch", result.Branch+" (kept)"))
	if len(result.Packages) > 0 {
		b.WriteString("\n" + ui.KeyValue("Packages", strings.Join(result.Packages, ", ")))
	}
	for _, risk := range result.AtRisk {
		if risk.DirtyCount > 0 {
			b.WriteString("\n" + ui.KeyValue("Uncommitted", fmt.Sprintf("%d file(s): %s", risk.DirtyCount, strings.Join(risk.DirtyFiles, ", "))))
		}
		if risk.UnpushedCommits > 0 {
			b.WriteString("\n" + ui.KeyValue("Unpushed", fmt.Sprintf("%d commit(s) stay on the branch", risk.UnpushedCommits)))
		}
	}
	if result.ContainerPath != "" {
		b.WriteString("\n" + ui.KeyValue("Location", result.ContainerPath))
	}
	if result.AgentDir != "" && result.Removed {
		b.WriteString("\n" + ui.KeyValue("Open your agent from", result.AgentDir))
	}
	b.WriteString("\n" + ui.KeyValue("Delete the branch", "(in "+result.BranchRepo+") "+result.BranchCommand))
	header := "Repository Removed"
	switch {
	case result.DryRun && result.RequiresForce:
		header = "Dry run: would be refused without --force"
	case result.DryRun:
		header = "Dry run: nothing was changed"
	case result.Partial:
		header = "Repository Removed (partial)"
	}
	fmt.Fprintln(w, header)
	fmt.Fprintln(w, ui.SuccessBox(b.String()))
	printLinkRefresh(w, result.LinkRefresh)
	for _, e := range result.Errors {
		fmt.Fprintf(w, "[error] %s: %s\n", e.Step, e.Message)
	}
	for _, warning := range result.Warnings {
		fmt.Fprintf(w, "[warning] %s\n", warning)
	}
}
