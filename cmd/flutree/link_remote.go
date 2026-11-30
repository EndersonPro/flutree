package main

import (
	"fmt"
	"io"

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
	var onConflict, onUnpushed, hub, packageOverrides string
	var viaHub, dryRun, nonInteractive, yes, rootOnlyGraph, offline bool
	cmd := &cobra.Command{
		Use:   "link-remote <workspace>",
		Short: "Write temporary git overrides into every pubspec.yaml so CI resolves the ticket branches",
		Long: `Opt-in: edit the pubspec.yaml of every repository of a workspace so CI, which never sees pubspec_overrides.yaml, resolves the sibling packages from the ticket branches.

This is the one flutree command that edits pubspec.yaml. It writes, into dependency_overrides, git overrides: git: {url: <origin URL of that package's repository>, ref: <the branch checked out in that worktree>, path: <subfolder, when the package is not at the repository root>}. The real branch of each worktree is read from git; the spelling and case can differ per repository.

Which overrides each repository gets:
  - The ROOT gets one for EVERY workspace package (a package is in the workspace because the root consumes it, and the root's overrides apply to the whole graph, so they win over whatever a hub pins). --root-only-graph (or the profile's link_remote.root_only_graph) falls back to the strict graph: only what the root's pubspec.yaml reaches.
  - Each PACKAGE repository gets one for every sibling workspace package in its own resolved graph, because pub ignores the overrides of a package's dependencies and the CI of a package resolves that package alone. The graph is detected from the package's pubspec.lock (tracked, or the local one pub get left), else from the pubspec.yaml of its dependencies in the pub cache or in a local clone with the same origin URL; when neither is available link-remote stops and says so, never assuming "no dependency". --package-overrides graph (default) does that; all gives every package an override for every sibling (an override for a package outside the graph has no effect, it only adds lines, never for the root application); none links only the root. A sibling of the same repository declared by git URL also gets an override to the ticket branch; one declared by relative path: is left alone.
  - A package that lives inside a repository (a nested package) gets its own block in its own pubspec.yaml.
Each entry says why it is there (direct, lockfile, hub or all) in the text report and in --json.

Everything flutree writes sits between '# flutree:managed-begin <workspace>' and '# flutree:managed-end' with the note 'Temporary: remove before merging into <base>'. Comments, order, blank lines and every entry outside the block stay as they are. If dependency_overrides does not exist it is created inside the block. 'flutree unlink-remote' takes the block out again and leaves the file byte-identical.

If a package already has a manual entry outside the block you choose take-over (flutree replaces it while linked and gives it back on unlink), keep (leave the manual entry) or abort, with --on-conflict; in a terminal you are asked, without one the default is to abort with an error.

Before anything is decided or written, each referenced branch is looked up on origin with 'git ls-remote --heads'. If origin cannot be queried (authentication, HTTP 403, DNS, timeout) link-remote stops with "could not check branches on origin: <reason>" and --on-unpushed continue does not hide it; --offline plans without that check (warning in the text, remote_checked: false in --json). A branch that is not pushed yet is a warning and you choose continue or abort (--on-unpushed; abort without a terminal). The report ends with the push order: leaf packages first, packages that depend on them next, the root last; packages that override each other (a cycle) are reported, and all of them must be pushed before any of their CI can pass. When the root reaches workspace packages through a hub (a workspace member, or a git dependency of the root that is not a member), the delivery section also prints the full release order, each step with the command that does it or "manual": (1) merge the package PRs; (2) tag the packages, if the team does so; (3) update the hub on a ticket branch to the merged or tagged refs, then merge and tag it; (4) pin the hub tag in the root and remove the overrides it covers ('flutree unlink-remote <workspace> --pin-dependency <hub>=<tag> --drop-covered'); (5) merge the root. --json has the same steps in release_plan[{step, description, command, manual}] (absent without a hub); push --dry-run and status print it too. It also prints what that means for delivery: every repository with a block, packages included, must run unlink-remote (or --pin to the released tag) before merging into its base, and check-unlinked belongs in the CI of every repository. A workspace with packages where nothing would be linked is an error (non-zero), never a silent empty plan. Repositories that track pubspec.lock are reported: it must be refreshed against the remote refs with pub get in a clean checkout of the pushed branch, without pubspec_overrides.yaml (verify-remote only checks the root and never changes pubspec.lock).

pubspec_overrides.yaml of the root and of every package is regenerated so a local 'pub get' keeps resolving to the worktrees.

--via-hub links an aggregator package (a hub) instead of every package behind it: the other repositories override the hub, and the hub's own pubspec links its packages. The hub is detected from the dependency graph (a package repository that depends on two or more other workspace packages and that another repository depends on); name it with --hub when there are several. A matching team profile ('flutree profile') names it too, and supplies defaults for --via-hub, --on-unpushed and --on-conflict that a flag always overrides; the report says which profile was applied.

flutree never commits, pushes or creates files inside the repositories except these edits (and the git-excluded pubspec_overrides.yaml). Guard against merging them with 'flutree check-unlinked'. --dry-run writes nothing. --json prints the flutree.link_remote/v1 document.`,
		Example: `  flutree link-remote feature-login --dry-run
  flutree link-remote feature-login --on-conflict take-over --on-unpushed continue
  flutree link-remote feature-login --via-hub --json
  flutree link-remote feature-login --package-overrides all --root-only-graph --offline`,
		Args: requireName("Missing workspace name.", "Usage: flutree link-remote <workspace> [flags]"),
		RunE: func(cmd *cobra.Command, args []string) error {
			stopAfterPlan := planOnlyRequested(nonInteractive, yes, dryRun)
			result, err := newLinkRemoteService().Run(domain.LinkRemoteInput{
				Name:           args[0],
				OnConflict:     onConflict,
				OnUnpushed:     onUnpushed,
				ViaHub:         viaHub,
				ViaHubSet:      cmd.Flags().Changed("via-hub"),
				Hub:            hub,
				DryRun:         dryRun || stopAfterPlan,
				NonInteractive: nonInteractive || jsonOutput(cmd) || !ui.SupportsInteractiveWizard(),

				RootOnlyGraph:    rootOnlyGraph,
				RootOnlyGraphSet: cmd.Flags().Changed("root-only-graph"),
				PackageOverrides: packageOverrides,
				Offline:          offline,
			})
			if err != nil {
				return err
			}
			if stopAfterPlan {
				return planOnly(cmd, "link-remote", result, func(w io.Writer) {
					ui.RenderLinkRemote(w, result)
					renderLinkRemoteDelivery(w, result)
				})
			}
			if jsonOutput(cmd) {
				printJSON(cmd.OutOrStdout(), result)
				return nil
			}
			ui.RenderLinkRemote(cmd.OutOrStdout(), result)
			renderLinkRemoteDelivery(cmd.OutOrStdout(), result)
			return nil
		},
	}
	f := cmd.Flags()
	f.StringVar(&onConflict, "on-conflict", "", "What to do with a manual override of the same package: take-over, keep or abort (default: ask in a terminal, abort otherwise)")
	f.StringVar(&onUnpushed, "on-unpushed", "", "What to do with a branch that is not on origin: continue or abort (default: ask in a terminal, abort otherwise)")
	f.BoolVar(&viaHub, "via-hub", false, "Link the hub (aggregator package) instead of every package behind it")
	f.StringVar(&hub, "hub", "", "Package name of the hub for --via-hub (default: detected from the dependency graph)")
	f.BoolVar(&dryRun, "dry-run", false, "Report what would be written (and check origin) without changing any file")
	f.BoolVar(&nonInteractive, "non-interactive", false, "Disable prompts (without --yes it only prints the plan and exits 4; preview with --dry-run)")
	addNonInteractiveFlags(cmd, &nonInteractive, &yes)
	f.BoolVar(&rootOnlyGraph, "root-only-graph", false, "The root overrides only the packages its dependency graph reaches, not every workspace package")
	f.StringVar(&packageOverrides, "package-overrides", "", "Which siblings each package repository overrides: graph (its resolved graph, default), all (every sibling) or none (only the root is linked)")
	f.BoolVar(&offline, "offline", false, "Plan without asking origin which branches exist (the report warns and says remote_checked: false)")
	return cmd
}

// renderLinkRemoteDelivery prints, after the report of ui.RenderLinkRemote, why
// each override is there, which repositories override each other and what the
// plan means for package CI and for merging.
func renderLinkRemoteDelivery(w io.Writer, result domain.LinkRemoteResult) {
	fmt.Fprintf(w, "Root rule: %s. Package overrides: %s.\n", result.RootRule, result.PackageOverrides)
	for _, repo := range result.Repos {
		if len(repo.Entries) == 0 {
			continue
		}
		fmt.Fprintf(w, "Siblings linked in %s (%s):", repo.Repo, repo.Package)
		for i, entry := range repo.Entries {
			sep := ", "
			if i == 0 {
				sep = " "
			}
			fmt.Fprintf(w, "%s%s [%s]", sep, entry.Package, entry.Reason)
		}
		fmt.Fprintln(w)
	}
	for _, cycle := range result.Cycles {
		fmt.Fprintf(w, "Cycle: %v override each other; push all of them before either CI can pass.\n", cycle)
	}
	if len(result.Delivery) > 0 {
		fmt.Fprintln(w, "Delivery:")
		for _, note := range result.Delivery {
			fmt.Fprintf(w, "  - %s\n", note)
		}
	}
	renderReleasePlan(w, result.ReleasePlan)
}

// renderReleasePlan prints the release order a hub adds (link-remote, push and
// status share it): each step with the command that does it, or "(manual)".
// Nothing is printed without a plan.
func renderReleasePlan(w io.Writer, steps []domain.ReleaseStep) {
	if len(steps) == 0 {
		return
	}
	fmt.Fprintln(w, "Release order (the root reaches workspace packages through a hub):")
	for _, step := range steps {
		if step.Command != nil {
			fmt.Fprintf(w, "  %d. %s\n     command: %s\n", step.Step, step.Description, *step.Command)
		} else {
			fmt.Fprintf(w, "  %d. %s (manual)\n", step.Step, step.Description)
		}
	}
}
