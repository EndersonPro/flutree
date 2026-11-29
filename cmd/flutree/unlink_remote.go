package main

import (
	"github.com/EndersonPro/flutree/internal/domain"
	"github.com/EndersonPro/flutree/internal/ui"
	"github.com/spf13/cobra"
)

func newUnlinkRemoteCmd() *cobra.Command {
	var pins []string
	var force, offline bool
	cmd := &cobra.Command{
		Use:   "unlink-remote <workspace>",
		Short: "Remove the managed git overrides link-remote wrote and regenerate pubspec_overrides.yaml",
		Long: `Remove exactly the managed blocks ('# flutree:managed-begin <workspace>' ... '# flutree:managed-end') that 'flutree link-remote' wrote into the pubspec.yaml files of the workspace, give back the manual entries a take-over kept, and regenerate pubspec_overrides.yaml. If nothing else changed, every file ends up byte-identical to its content before link-remote. Running it on a workspace that is not linked is a no-op.

--pin <package>=<ref> (repeatable) replaces that package's managed override with a pinned git override outside the block (same url and path, ref set to the tag or ref you give), for the "merge the package, tag it, pin it" step. The pin stays in pubspec.yaml; a package that is not linked cannot be pinned. Before anything is written, each pinned tag is looked up on the origin of that package (git ls-remote --tags, nothing is fetched): a tag origin does not have fails and writes nothing, and an origin that cannot be asked ("could not check tag ... on origin: <reason>") stops the command too. --offline skips the check with a warning and reports remote_checked false in --json.

If somebody edited a managed block by hand (a line changed, added or removed), unlink-remote lists the changed lines per file, exits non-zero and changes nothing in any repository; --force removes the block anyway and the edits are lost. Blocks written by older flutree versions carry no fingerprint and are never checked.

flutree never commits. --json prints the flutree.unlink_remote/v1 document.`,
		Example: `  flutree unlink-remote feature-login
  flutree unlink-remote feature-login --pin core=v1.4.0 --pin ui=v2.0.1
  flutree unlink-remote feature-login --pin core=v1.4.0 --offline
  flutree unlink-remote feature-login --force`,
		Args: requireName("Missing workspace name.", "Usage: flutree unlink-remote <workspace> [--pin <package>=<ref>] [--offline] [--force] [--json]"),
		RunE: func(cmd *cobra.Command, args []string) error {
			pin, err := parseAssignments(pins, "pin")
			if err != nil {
				return err
			}
			result, err := newLinkRemoteService().Unlink(domain.UnlinkRemoteInput{Name: args[0], Pin: pin, Force: force, Offline: offline})
			if err != nil {
				return err
			}
			if jsonOutput(cmd) {
				printJSON(cmd.OutOrStdout(), result)
				return nil
			}
			ui.RenderUnlinkRemote(cmd.OutOrStdout(), result)
			return nil
		},
	}
	cmd.Flags().StringArrayVar(&pins, "pin", nil, "Replace a managed override with a pinned ref outside the block: <package>=<tag-or-ref> (repeatable)")
	cmd.Flags().BoolVar(&offline, "offline", false, "Do not ask origin whether the pinned tags exist (warning; remote_checked is false in --json)")
	cmd.Flags().BoolVar(&force, "force", false, "Remove a managed block even when its content was edited by hand (the edits are lost)")
	return cmd
}
