package main

import (
	"github.com/EndersonPro/flutree/internal/domain"
	"github.com/EndersonPro/flutree/internal/ui"
	"github.com/spf13/cobra"
)

func newUnlinkRemoteCmd() *cobra.Command {
	var pins []string
	cmd := &cobra.Command{
		Use:   "unlink-remote <workspace>",
		Short: "Remove the managed git overrides link-remote wrote and regenerate pubspec_overrides.yaml",
		Long: `Remove exactly the managed blocks ('# flutree:managed-begin <workspace>' ... '# flutree:managed-end') that 'flutree link-remote' wrote into the pubspec.yaml files of the workspace, give back the manual entries a take-over kept, and regenerate pubspec_overrides.yaml. If nothing else changed, every file ends up byte-identical to its content before link-remote. Running it on a workspace that is not linked is a no-op.

--pin <package>=<ref> (repeatable) replaces that package's managed override with a pinned git override outside the block (same url and path, ref set to the tag or ref you give), for the "merge the package, tag it, pin it" step. The pin stays in pubspec.yaml; a package that is not linked cannot be pinned.

flutree never commits. --json prints the flutree.unlink_remote/v1 document.`,
		Example: `  flutree unlink-remote feature-login
  flutree unlink-remote feature-login --pin core=v1.4.0 --pin ui=v2.0.1`,
		Args: requireName("Missing workspace name.", "Usage: flutree unlink-remote <workspace> [--pin <package>=<ref>] [--json]"),
		RunE: func(cmd *cobra.Command, args []string) error {
			pin, err := parseAssignments(pins, "pin")
			if err != nil {
				return err
			}
			result, err := newLinkRemoteService().Unlink(domain.UnlinkRemoteInput{Name: args[0], Pin: pin})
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
	return cmd
}
