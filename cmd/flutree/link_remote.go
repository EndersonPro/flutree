package main

import (
	"github.com/EndersonPro/flutree/internal/app"
	"github.com/EndersonPro/flutree/internal/domain"
	infraConfig "github.com/EndersonPro/flutree/internal/infra/config"
	infraGit "github.com/EndersonPro/flutree/internal/infra/git"
	"github.com/EndersonPro/flutree/internal/infra/prompt"
	"github.com/EndersonPro/flutree/internal/infra/registry"
	"github.com/EndersonPro/flutree/internal/ui"
	"github.com/spf13/cobra"
)

// newLinkRemoteService wires link-remote with the real git and registry. The CLI
// and the MCP tools share it.
func newLinkRemoteService() *app.LinkRemoteService {
	return app.NewLinkRemoteService(registry.NewDefault(), &infraGit.Gateway{}, prompt.New()).
		WithProfiles(newProfileService(infraConfig.NewDefault()))
}

func newLinkRemoteCmd() *cobra.Command {
	var onConflict, onUnpushed, hub string
	var viaHub, dryRun, nonInteractive bool
	cmd := &cobra.Command{
		Use:   "link-remote <workspace>",
		Short: "Write temporary git overrides into every pubspec.yaml so CI resolves the ticket branches",
		Long: `Opt-in: edit the pubspec.yaml of every repository of a workspace so CI, which never sees pubspec_overrides.yaml, resolves the sibling packages from the ticket branches.

This is the one flutree command that edits pubspec.yaml. For every repository (root and packages) it writes, into dependency_overrides, a git override for every OTHER workspace package it depends on, directly or transitively (through other git or path dependencies and through a hub): git: {url: <origin URL of that package's repository>, ref: <the branch checked out in that worktree>, path: <subfolder, when the package is not at the repository root>}. The real branch of each worktree is read from git; the spelling and case can differ per repository.

Everything flutree writes sits between '# flutree:managed-begin <workspace>' and '# flutree:managed-end' with the note 'Temporary: remove before merging into <base>'. Comments, order, blank lines and every entry outside the block stay as they are. If dependency_overrides does not exist it is created inside the block. 'flutree unlink-remote' takes the block out again and leaves the file byte-identical.

If a package already has a manual entry outside the block you choose take-over (flutree replaces it while linked and gives it back on unlink), keep (leave the manual entry) or abort, with --on-conflict; in a terminal you are asked, without one the default is to abort with an error.

Before writing, each referenced branch is looked up on origin with 'git ls-remote --heads'. An unreachable origin is an error ("fetch failed"); a branch that is not pushed yet is a warning and you choose continue or abort (--on-unpushed; abort without a terminal). The report ends with the push order: leaf packages first, packages that depend on them next, the root last. Repositories that track pubspec.lock are reported: it must be refreshed against the remote refs with pub get in a clean checkout of the pushed branch, without pubspec_overrides.yaml (verify-remote only checks the root and never changes pubspec.lock).

pubspec_overrides.yaml of the root and of every package is regenerated so a local 'pub get' keeps resolving to the worktrees.

--via-hub links an aggregator package (a hub) instead of every package behind it: the other repositories override the hub, and the hub's own pubspec links its packages. The hub is detected from the dependency graph (a package repository that depends on two or more other workspace packages and that another repository depends on); name it with --hub when there are several. A matching team profile ('flutree profile') names it too, and supplies defaults for --via-hub, --on-unpushed and --on-conflict that a flag always overrides; the report says which profile was applied.

flutree never commits, pushes or creates files inside the repositories except these edits (and the git-excluded pubspec_overrides.yaml). Guard against merging them with 'flutree check-unlinked'. --dry-run writes nothing. --json prints the flutree.link_remote/v1 document.`,
		Example: `  flutree link-remote feature-login --dry-run
  flutree link-remote feature-login --on-conflict take-over --on-unpushed continue
  flutree link-remote feature-login --via-hub --json`,
		Args: requireName("Missing workspace name.", "Usage: flutree link-remote <workspace> [flags]"),
		RunE: func(cmd *cobra.Command, args []string) error {
			result, err := newLinkRemoteService().Run(domain.LinkRemoteInput{
				Name:           args[0],
				OnConflict:     onConflict,
				OnUnpushed:     onUnpushed,
				ViaHub:         viaHub,
				ViaHubSet:      cmd.Flags().Changed("via-hub"),
				Hub:            hub,
				DryRun:         dryRun,
				NonInteractive: nonInteractive || jsonOutput(cmd) || !ui.SupportsInteractiveWizard(),
			})
			if err != nil {
				return err
			}
			if jsonOutput(cmd) {
				printJSON(cmd.OutOrStdout(), result)
				return nil
			}
			ui.RenderLinkRemote(cmd.OutOrStdout(), result)
			return nil
		},
	}
	f := cmd.Flags()
	f.StringVar(&onConflict, "on-conflict", "", "What to do with a manual override of the same package: take-over, keep or abort (default: ask in a terminal, abort otherwise)")
	f.StringVar(&onUnpushed, "on-unpushed", "", "What to do with a branch that is not on origin: continue or abort (default: ask in a terminal, abort otherwise)")
	f.BoolVar(&viaHub, "via-hub", false, "Link the hub (aggregator package) instead of every package behind it")
	f.StringVar(&hub, "hub", "", "Package name of the hub for --via-hub (default: detected from the dependency graph)")
	f.BoolVar(&dryRun, "dry-run", false, "Report what would be written (and check origin) without changing any file")
	f.BoolVar(&nonInteractive, "non-interactive", false, "Disable prompts")
	return cmd
}
