package main

import (
	"fmt"
	"io"

	"github.com/EndersonPro/flutree/internal/domain"
	"github.com/EndersonPro/flutree/internal/ui"
	"github.com/spf13/cobra"
)

func newUnlinkRemoteCmd() *cobra.Command {
	var pins, pinDeps []string
	var force, offline, dropCovered, nonInteractive, yes bool
	cmd := &cobra.Command{
		Use:   "unlink-remote <workspace>",
		Short: "Remove the managed git overrides link-remote wrote and regenerate pubspec_overrides.yaml",
		Long: `Remove exactly the managed blocks ('# flutree:managed-begin <workspace>' ... '# flutree:managed-end') that 'flutree link-remote' wrote into the pubspec.yaml files of the workspace, give back the manual entries a take-over kept, and regenerate pubspec_overrides.yaml. If nothing else changed, every file ends up byte-identical to its content before link-remote. Running it on a workspace that is not linked is a no-op.

--pin <package>=<ref> (repeatable) replaces that package's managed override with a pinned git override outside the block (same url and path, ref set to the tag or ref you give), for the "merge the package, tag it, pin it" step. The pin stays in pubspec.yaml; a package that is not linked cannot be pinned. Before anything is written, each pinned ref is looked up on the origin of that package (git ls-remote over tags and branches, nothing is fetched): a tag or a branch of origin is accepted; a full 40-character commit sha cannot be looked up, so it is accepted with a warning and reported as not checked; any other ref fails and writes nothing, and an origin that cannot be asked ("could not check ref ... on origin: <reason>") stops the command too. --offline skips the check with a warning. --json reports each pin in pins (package, ref, kind tag|branch|sha|ref, checked); remote_checked is true only when origin was asked about at least one pin (false without --pin, with --offline, or when every pin is a sha).

--pin-dependency <package>=<ref> (repeatable, root only, opt-in) is the hub release step: it edits, as text, the 'ref:' of a regular git dependency under 'dependencies:' of the root pubspec.yaml (for example the hub: pin its tag after the hub was merged and tagged). Only that line changes: every other byte stays, 'version:' is never touched and no tag is ever created or moved. The diff is shown before anything is written (in a terminal you confirm it; --json has it in pinned_dependencies[{package, from_ref, to_ref, diff, checked}]). The ref must exist on the origin of that dependency (git ls-remote over tags and branches; a missing ref fails with exit 2 and nothing is written, an origin that cannot be asked is the typed "could not check ref ... on origin: <reason>", exit 1, a full commit sha is accepted unchecked with a warning); --offline skips the check with a warning. It does not unlink: the managed block stays. After pinning it reports which managed overrides of the root the pinned ref now covers (covered[{package, status: covered|unverified|not_covered, reason}]): covered means the pubspec.yaml of the pinned dependency, read at that ref from its origin, declares the same package (same repository and folder) at a ref that contains the ticket branch; what cannot be proven, for example after a squash merge, with --offline or when the hub only reaches the package transitively, is "unverified". In a terminal it offers to remove the covered overrides; --drop-covered removes exactly the covered entries from the block (dropped[] in --json) and leaves the rest; without it and without a terminal it only reports. Run 'flutree unlink-remote <workspace>' afterwards to remove what is left. It cannot be combined with --pin.

If somebody edited a managed block by hand (a line changed, added or removed), unlink-remote lists the changed lines per file, fails with a precondition error (exit 1) and changes nothing in any repository; --force removes the block anyway and the edits are lost. Blocks written by older flutree versions carry no fingerprint and are never checked.

flutree never commits. --json prints the flutree.unlink_remote/v1 document.`,
		Example: `  flutree unlink-remote feature-login
  flutree unlink-remote feature-login --pin core=v1.4.0 --pin ui=v2.0.1
  flutree unlink-remote feature-login --pin core=v1.4.0 --offline
  flutree unlink-remote feature-login --force
  flutree unlink-remote feature-login --pin-dependency hub_pkg=v2.1.0
  flutree unlink-remote feature-login --pin-dependency hub_pkg=v2.1.0 --drop-covered`,
		Args: requireName("Missing workspace name.", "Usage: flutree unlink-remote <workspace> [--pin <package>=<ref>] [--pin-dependency <package>=<ref>] [--drop-covered] [--offline] [--force] [--json]"),
		RunE: func(cmd *cobra.Command, args []string) error {
			pin, err := parseAssignments(pins, "pin")
			if err != nil {
				return err
			}
			pinDep, err := parseAssignments(pinDeps, "pin-dependency")
			if err != nil {
				return err
			}
			if planOnlyRequested(nonInteractive, yes, false) {
				options := map[string]any{"pin": pin, "pin_dependency": pinDep, "drop_covered": dropCovered, "force": force}
				if len(pinDep) > 0 {
					// Only what --pin-dependency does, with the exact diff.
					return pinDependencyPlan(cmd, args[0], pinDep, dropCovered, force, offline, options)
				}
				actions := []string{"remove the flutree managed block from the pubspec.yaml of every repository of the workspace and regenerate pubspec_overrides.yaml"}
				if len(pin) > 0 {
					actions = append(actions, fmt.Sprintf("pin %d package(s) outside the block (--pin)", len(pin)))
				}
				if force {
					actions = append(actions, "--force: blocks edited by hand are removed and the edits are lost")
				}
				plan, err := buildWorkspacePlan("unlink-remote", args[0], actions, options)
				if err != nil {
					return err
				}
				return planOnly(cmd, "unlink-remote", plan, func(w io.Writer) { renderGenericPlan(w, plan) })
			}
			result, err := newLinkRemoteService().Unlink(domain.UnlinkRemoteInput{Name: args[0], Pin: pin, Force: force, Offline: offline,
				PinDependency: pinDep, DropCovered: dropCovered, NonInteractive: nonInteractive || jsonOutput(cmd) || !ui.SupportsInteractiveWizard()})
			if err != nil {
				return err
			}
			if jsonOutput(cmd) {
				printJSON(cmd.OutOrStdout(), result)
				return nil
			}
			if len(pinDep) > 0 {
				renderPinDependency(cmd.OutOrStdout(), result)
				return nil
			}
			ui.RenderUnlinkRemote(cmd.OutOrStdout(), result)
			return nil
		},
	}
	cmd.Flags().StringArrayVar(&pins, "pin", nil, "Replace a managed override with a pinned ref outside the block: <package>=<tag|branch|sha> (repeatable)")
	cmd.Flags().StringArrayVar(&pinDeps, "pin-dependency", nil, "Edit the ref of a regular git dependency of the root pubspec.yaml: <package>=<tag|branch|sha> (repeatable; shows the diff, checks the ref on origin, never creates the tag, does not unlink)")
	cmd.Flags().BoolVar(&dropCovered, "drop-covered", false, "With --pin-dependency: remove from the managed block exactly the overrides the pinned ref covers")
	cmd.Flags().BoolVar(&offline, "offline", false, "Do not ask origin whether the pinned refs exist (warning; remote_checked is false in --json)")
	cmd.Flags().BoolVar(&force, "force", false, "Remove a managed block even when its content was edited by hand (the edits are lost)")
	addNonInteractiveFlags(cmd, &nonInteractive, &yes)
	return cmd
}

// pinDependencyPlan is the plan-only form of --pin-dependency: it lists only
// what will happen (edit the ref, report coverage, optionally drop the covered
// overrides) with the exact one-line diff and checked state of every pin.
func pinDependencyPlan(cmd *cobra.Command, workspace string, pinDep map[string]string, dropCovered, force, offline bool, options map[string]any) error {
	preview, err := newLinkRemoteService().Unlink(domain.UnlinkRemoteInput{Name: workspace, PinDependency: pinDep, DropCovered: dropCovered,
		Force: force, Offline: offline, NonInteractive: true, DryRun: true})
	if err != nil {
		return err
	}
	actions := []string{}
	for _, p := range preview.PinnedDependencies {
		from := p.FromRef
		if from == "" {
			from = "(no ref)"
		}
		actions = append(actions, fmt.Sprintf("edit the ref of %s in the root pubspec.yaml: %s -> %s (only that line changes)", p.Package, from, p.ToRef))
	}
	actions = append(actions, "report which managed overrides of the root the pinned ref covers")
	if dropCovered {
		actions = append(actions, "remove exactly the covered overrides from the managed block (--drop-covered)")
	}
	plan, err := buildWorkspacePlan("unlink-remote", workspace, actions, options)
	if err != nil {
		return err
	}
	plan.PinnedDependencies, plan.Covered, plan.Warnings = preview.PinnedDependencies, preview.Covered, preview.Warnings
	return planOnly(cmd, "unlink-remote", plan, func(w io.Writer) { renderGenericPlan(w, plan) })
}

// renderPinDependency prints the report of `unlink-remote --pin-dependency`:
// the diff of each pinned dependency, what the pinned refs cover and what was
// dropped. The managed block stays, so the unlink summary does not apply.
func renderPinDependency(w io.Writer, result domain.UnlinkRemoteResult) {
	fmt.Fprintf(w, "unlink-remote %s --pin-dependency\n", result.Workspace)
	for _, pin := range result.PinnedDependencies {
		from := pin.FromRef
		if from == "" {
			from = "(no ref)"
		}
		fmt.Fprintf(w, "Pinned %s: %s -> %s\n%s", pin.Package, from, pin.ToRef, pin.Diff)
	}
	for _, warning := range result.Warnings {
		fmt.Fprintf(w, "[WARN] %s\n", warning)
	}
	for _, c := range result.Covered {
		fmt.Fprintf(w, "[%s] %s: %s\n", c.Status, c.Package, c.Reason)
	}
	for _, name := range result.Dropped {
		fmt.Fprintf(w, "Removed the covered override of %s from the managed block.\n", name)
	}
	fmt.Fprintf(w, "The managed block was not unlinked: run 'flutree unlink-remote %s' to remove what is left before merging.\n", result.Workspace)
}
