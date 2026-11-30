package main

import (
	"fmt"
	"strconv"

	"github.com/EndersonPro/flutree/internal/domain"
	"github.com/EndersonPro/flutree/internal/ui"
	"github.com/spf13/cobra"
)

func newCheckUnlinkedCmd() *cobra.Command {
	var ciSnippet string
	cmd := &cobra.Command{
		Use:   "check-unlinked [path]",
		Short: "Exit non-zero when a pubspec.yaml still holds a flutree managed block (for hooks and CI)",
		Long: `Look for '# flutree:managed-begin' blocks in the pubspec.yaml files under path (default: the current directory; a pubspec.yaml file is accepted too) and exit 1 when any is found, so a pre-push hook or a CI job on pull requests to protected branches stops a temporary link-remote from being merged. It only reads files, needs no workspace registry and never modifies anything; .git, .dart_tool, build and node_modules are skipped and symlinks are not followed.

Exit codes: 0 no block, 1 at least one block, 2 invalid path. --json prints the flutree.check_unlinked/v1 document ({ok, checked, linked: [{file, workspace, line}]}).

No flutree binary on the CI runner? --print-ci-snippet <sh|pwsh|github-actions> prints a guard that needs only git (it checks tracked pubspec.yaml files for the same begin marker and gives the same pass/fail and the same files and lines as this command on tracked files; this command also reads untracked files). The value is required (no default): sh is POSIX shell, pwsh is PowerShell, github-actions is a workflow step that runs the sh guard. It prints only, writes nothing and exits 0.

flutree never installs hooks or files in your repositories; see docs/usage.md for a copy-paste CI step and a user-level global hook (core.hooksPath).`,
		Example: `  flutree check-unlinked
  flutree check-unlinked ~/code/my-app --json
  flutree check-unlinked --print-ci-snippet sh`,
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if cmd.Flags().Changed("print-ci-snippet") {
				snippet, err := domain.CISnippet(ciSnippet)
				if err != nil {
					return err
				}
				if jsonOutput(cmd) {
					printJSON(cmd.OutOrStdout(), domain.CISnippetResult{Schema: domain.CISnippetSchema, Kind: ciSnippet, Snippet: snippet})
				} else {
					fmt.Fprint(cmd.OutOrStdout(), snippet)
				}
				return nil
			}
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
	cmd.Flags().StringVar(&ciSnippet, "print-ci-snippet", "", "print a CI guard that needs no flutree binary: sh, pwsh or github-actions (value required)")
	return cmd
}
