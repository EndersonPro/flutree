package main

import (
	"fmt"
	"path/filepath"

	"github.com/EndersonPro/flutree/internal/app"
	"github.com/EndersonPro/flutree/internal/domain"
	infraConfig "github.com/EndersonPro/flutree/internal/infra/config"
	"github.com/spf13/cobra"
)

func newConfigCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "config",
		Short: "Manage persisted CLI configuration",
		Long: `Manage persisted CLI configuration values.

Supported keys:
  scope.root           Default discovery root for create/add-repo when --scope is omitted
  workspace.generate   Whether create writes a VSCode .code-workspace when neither
                       --workspace nor --no-workspace is passed (true|false, default true)
  sdk.manager          Flutter SDK manager run in every new worktree: auto|fvm|puro|none
                       (default auto: fvm when the repo pins a version, else puro)
  cleanup.stale_days   Age in days after which a workspace is stale, for list and prune
                       (positive whole number, default 60)
  sync.update_local_base
                       After a sync with origin (create with sync, add-repo --sync-policy,
                       MCP sync_with_remote), fast-forward the local base branch when that is
                       safe: ask|always|never (default ask; never rebases, resets or forces)`,
		Example: `  flutree config set scope.root <path>
  flutree config get scope.root
  flutree config set workspace.generate false
  flutree config set sdk.manager fvm
  flutree config set cleanup.stale_days 30
  flutree config set sync.update_local_base always
  flutree config get sdk.manager --project <root>   # value and which layer decided it`,
		Args: noUnknownSubcommand,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return cmd.Help()
		},
	}
	cmd.AddCommand(newConfigSetCmd(), newConfigGetCmd())
	return cmd
}

func newConfigSetCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "set <key> <value>",
		Short: "Set a configuration value",
		Args:  exactConfigArgs(2, "Invalid config set arguments.", "Usage: flutree config set <key> <value>"),
		RunE: func(cmd *cobra.Command, args []string) error {
			stored, err := app.NewConfigService(infraConfig.NewDefault()).Set(args[0], args[1])
			if err != nil {
				return err
			}
			return printConfigValue(cmd, args[0], stored)
		},
	}
}

func newConfigGetCmd() *cobra.Command {
	var project string
	cmd := &cobra.Command{
		Use:   "get <key>",
		Short: "Print a configuration value",
		Long: `Print a configuration value.

With --project <root> the repository's .flutree.yaml takes part and the output
names the layer that decided the value (project, global or default). Without
the file the global config applies. Besides the supported keys, --project also
reads the project-only keys packages, base_branch, package_base,
branch_template and copy_root_files.`,
		Example: `  flutree config get sdk.manager
  flutree config get sdk.manager --project ~/code/my-app`,
		Args: exactConfigArgs(1, "Invalid config get arguments.", "Usage: flutree config get <key> [--project <root>]"),
		RunE: func(cmd *cobra.Command, args []string) error {
			configService := app.NewConfigService(infraConfig.NewDefault())
			if !cmd.Flags().Changed("project") {
				value, err := configService.Get(args[0])
				if err != nil {
					return err
				}
				return printConfigValue(cmd, args[0], value)
			}
			root, err := filepath.Abs(project)
			if err != nil {
				return domain.NewError(domain.CategoryInput, 2, "Invalid --project path.", project, err)
			}
			value, source, err := app.NewConfigResolver(infraConfig.ProjectLoader{}, configService).Get(args[0], root)
			if err != nil {
				return err
			}
			if jsonOutput(cmd) {
				printJSON(cmd.OutOrStdout(), map[string]string{"key": args[0], "value": value, "source": string(source)})
				return nil
			}
			fmt.Fprintf(cmd.OutOrStdout(), "%s (%s)\n", value, source)
			return nil
		},
	}
	cmd.Flags().StringVar(&project, "project", "", "Root repository whose .flutree.yaml takes part in the lookup")
	return cmd
}

func exactConfigArgs(n int, message, hint string) cobra.PositionalArgs {
	return func(_ *cobra.Command, args []string) error {
		if len(args) != n {
			return domain.NewError(domain.CategoryInput, 2, message, hint, nil)
		}
		return nil
	}
}

func printConfigValue(cmd *cobra.Command, key, value string) error {
	if jsonOutput(cmd) {
		printJSON(cmd.OutOrStdout(), map[string]string{"key": key, "value": value})
		return nil
	}
	fmt.Fprintln(cmd.OutOrStdout(), value)
	return nil
}
