package main

import (
	"strconv"

	"github.com/EndersonPro/flutree/internal/domain"
	"github.com/EndersonPro/flutree/internal/ui"
	"github.com/spf13/cobra"
)

func newCheckUnlinkedCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "check-unlinked [path]",
		Short: "Exit non-zero when a pubspec.yaml still holds a flutree managed block (for hooks and CI)",
		Long: `Look for '# flutree:managed-begin' blocks in the pubspec.yaml files under path (default: the current directory; a pubspec.yaml file is accepted too) and exit 1 when any is found, so a pre-push hook or a CI job on pull requests to protected branches stops a temporary link-remote from being merged. It only reads files, needs no workspace registry and never modifies anything; .git, .dart_tool, build and node_modules are skipped and symlinks are not followed.

Exit codes: 0 no block, 1 at least one block, 2 invalid path. --json prints the flutree.check_unlinked/v1 document ({ok, checked, linked: [{file, workspace, line}]}).

flutree never installs hooks or files in your repositories; see docs/usage.md for a copy-paste CI step and a user-level global hook (core.hooksPath).`,
		Example: `  flutree check-unlinked
  flutree check-unlinked ~/code/my-app --json`,
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			path := "."
			if len(args) == 1 {
				path = args[0]
			}
			result, err := newLinkRemoteService().CheckUnlinked(path)
			if err != nil {
				return err
			}
			if jsonOutput(cmd) {
				printJSON(cmd.OutOrStdout(), result)
			} else {
				ui.RenderCheckUnlinked(cmd.OutOrStdout(), result)
			}
			if !result.OK {
				return domain.NewError(domain.CategoryPrecondition, 1,
					strconv.Itoa(len(result.Linked))+" pubspec.yaml block(s) written by flutree link-remote are still there.",
					"Run 'flutree unlink-remote <workspace>' (or --pin for a merged package) before merging or pushing.", nil)
			}
			return nil
		},
	}
}
