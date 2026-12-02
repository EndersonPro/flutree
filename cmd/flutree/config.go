package main

import (
	"fmt"
	"strings"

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
  profile.source       File path or https URL that 'flutree profile sync' refreshes the team
                       profile from (the FLUTREE_PROFILE_SOURCE variable wins; never fetched
                       automatically)
  sync.update_local_base
                       After a sync with origin (create with sync, add-repo --sync-policy,
                       MCP sync_with_remote), fast-forward the local base branch when that is
                       safe: ask|always|never (default ask; never rebases, resets or forces)
  create.base_source   Where 'create' starts each worktree: local (default, the local <base>;
                       the plan warns when it is behind origin/<base>) or origin
                       (refs/remotes/origin/<base> from local refs; the source repositories
                       are never moved)

Per-project keys (--project <root>; stored in this local config, never in the repo):
  packages             Default packages for create (comma-separated selectors)
  base_branch          Base branch of the root repository
  package_base.<selector>
                       Base branch of one package (selector: folder name, package name or path)
  sdk.manager          Overrides the global sdk.manager for this project
  sync.update_local_base
                       Overrides the global sync.update_local_base for this project
  branch_template      Branch name template; placeholders {name} (slug of the workspace name),
                       {ticket} (create --ticket, verbatim, keeps its case) and {desc} (slug of
                       create --desc), at least one required, e.g. feature/{ticket}/{desc}
  branch_pattern       Regular expression every branch must match; create, create --from-existing
                       and add-repo refuse a branch that does not (default: no pattern)
  copy_root_files      Extra root file patterns to copy (comma-separated)

Precedence: CLI flags > project section > matching team profile > global config > defaults.
'flutree config show --project <root> --origin' prints every effective value with its source:
flag, project (the user's section), profile:<name> (see 'flutree profile'), global or default.
Team profiles ('flutree profile') are matched to the root repository by its origin URL.`,
		Example: `  flutree config set scope.root <path>
  flutree config get scope.root
  flutree config set workspace.generate false
  flutree config set sdk.manager fvm
  flutree config set cleanup.stale_days 30
  flutree config set sync.update_local_base always
  flutree config set --project ~/code/my-app branch_template task/{name}
  flutree config set --project ~/code/my-app packages core,ui
  flutree config set --project ~/code/my-app package_base.core develop
  flutree config get sdk.manager --project <root>   # value and which layer decided it
  flutree config unset --project ~/code/my-app package_base.core
  flutree config list --project ~/code/my-app --json
  flutree config show --project ~/code/my-app --origin`,
		Args: noUnknownSubcommand,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return cmd.Help()
		},
	}
	cmd.AddCommand(newConfigSetCmd(), newConfigGetCmd(), newConfigUnsetCmd(), newConfigListCmd(), newConfigShowCmd())
	return cmd
}

func newConfigSetCmd() *cobra.Command {
	var project string
	cmd := &cobra.Command{
		Use:   "set <key> <value>",
		Short: "Set a configuration value",
		Long: `Set a configuration value.

With --project <root> the value is stored in the per-project section of this
local config for that root repository (an existing directory) and applies only
to it. List values (packages, copy_root_files) are comma-separated; a package
base uses the key package_base.<selector>.`,
		Args: exactConfigArgs(2, "Invalid config set arguments.", "Usage: flutree config set <key> <value> [--project <root>]"),
		RunE: func(cmd *cobra.Command, args []string) error {
			configService := app.NewConfigService(infraConfig.NewDefault())
			if !cmd.Flags().Changed("project") {
				stored, err := configService.Set(args[0], args[1])
				if err != nil {
					return err
				}
				return printConfigValue(cmd, args[0], stored)
			}
			stored, err := configService.SetProject(project, args[0], args[1])
			if err != nil {
				return err
			}
			if jsonOutput(cmd) {
				printJSON(cmd.OutOrStdout(), map[string]string{"project": domain.CanonicalProjectRoot(project), "key": args[0], "value": stored})
				return nil
			}
			fmt.Fprintln(cmd.OutOrStdout(), stored)
			return nil
		},
	}
	cmd.Flags().StringVar(&project, "project", "", "Root repository the value applies to (stored in the local config)")
	return cmd
}

func newConfigUnsetCmd() *cobra.Command {
	var project string
	cmd := &cobra.Command{
		Use:   "unset [<key>]",
		Short: "Remove a per-project value (or the whole project section)",
		Long: `Remove a per-project value from the local config. Without <key> the whole
project section of the root is removed. Removing something that is not set
succeeds. Only per-project values can be unset; --project is required.`,
		Example: `  flutree config unset --project ~/code/my-app branch_template
  flutree config unset --project ~/code/my-app`,
		Args: func(_ *cobra.Command, args []string) error {
			if len(args) > 1 {
				return domain.NewError(domain.CategoryInput, 2, "Invalid config unset arguments.", "Usage: flutree config unset --project <root> [<key>]", nil)
			}
			return nil
		},
		RunE: func(cmd *cobra.Command, args []string) error {
			if !cmd.Flags().Changed("project") {
				return domain.NewError(domain.CategoryInput, 2, "config unset needs --project.", "Usage: flutree config unset --project <root> [<key>]", nil)
			}
			key := ""
			if len(args) == 1 {
				key = args[0]
			}
			if err := app.NewConfigService(infraConfig.NewDefault()).UnsetProject(project, key); err != nil {
				return err
			}
			root := domain.CanonicalProjectRoot(project)
			if jsonOutput(cmd) {
				printJSON(cmd.OutOrStdout(), map[string]string{"project": root, "key": key})
				return nil
			}
			if key == "" {
				fmt.Fprintf(cmd.OutOrStdout(), "Removed the project config of %s\n", root)
			} else {
				fmt.Fprintf(cmd.OutOrStdout(), "Removed %s from the project config of %s\n", key, root)
			}
			return nil
		},
	}
	cmd.Flags().StringVar(&project, "project", "", "Root repository whose project config to change")
	return cmd
}

func newConfigListCmd() *cobra.Command {
	var project string
	cmd := &cobra.Command{
		Use:   "list",
		Short: "List configuration values",
		Long: `List configuration values.

Without --project it lists every global key with its value and source, plus the
root repositories that have a project section. With --project <root> it lists
the values that project section sets (lists comma-separated, one
package_base.<selector> line per package).`,
		Example: `  flutree config list
  flutree config list --project ~/code/my-app --json`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			configService := app.NewConfigService(infraConfig.NewDefault())
			out := cmd.OutOrStdout()
			if cmd.Flags().Changed("project") {
				entries, err := configService.ProjectSettings(project)
				if err != nil {
					return err
				}
				root := domain.CanonicalProjectRoot(project)
				if jsonOutput(cmd) {
					printJSON(out, map[string]any{"project": root, "settings": entries})
					return nil
				}
				for _, e := range entries {
					fmt.Fprintf(out, "%s=%s\n", e.Key, e.Value)
				}
				return nil
			}
			entries, err := configService.GlobalSettings()
			if err != nil {
				return err
			}
			roots, err := configService.ProjectRoots()
			if err != nil {
				return err
			}
			if jsonOutput(cmd) {
				printJSON(out, map[string]any{"settings": entries, "projects": roots})
				return nil
			}
			for _, e := range entries {
				fmt.Fprintf(out, "%s=%s (%s)\n", e.Key, e.Value, e.Source)
			}
			for _, root := range roots {
				fmt.Fprintf(out, "project: %s\n", root)
			}
			return nil
		},
	}
	cmd.Flags().StringVar(&project, "project", "", "List the project section of this root repository")
	return cmd
}

func newConfigGetCmd() *cobra.Command {
	var project string
	cmd := &cobra.Command{
		Use:   "get <key>",
		Short: "Print a configuration value",
		Long: `Print a configuration value.

With --project <root> the project section of the local config takes part and
the output names the layer that decided the value (project, global or
default). Without a section the global config applies. Besides the supported
keys, --project also reads the project-only keys packages, base_branch,
package_base (all) or package_base.<selector>, branch_template,
branch_pattern and copy_root_files.`,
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
			if strings.TrimSpace(project) == "" {
				return domain.NewError(domain.CategoryInput, 2, "Invalid --project path.", "Pass the root repository with --project <root>.", nil)
			}
			root := domain.CanonicalProjectRoot(project)
			value, source, err := app.NewConfigResolver(newProjectLoader(infraConfig.NewDefault()), configService).Get(args[0], root)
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
	cmd.Flags().StringVar(&project, "project", "", "Root repository whose project section takes part in the lookup")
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

func newConfigShowCmd() *cobra.Command {
	var project string
	var origin bool
	cmd := &cobra.Command{
		Use:   "show",
		Short: "Show every effective configuration value, optionally with the layer that decided it",
		Long: `Shows every effective value. Without --project it shows the global keys. With --project <root>
the project section of the local config and the team profile that matches the root repository take
part (precedence: project section > profile > global config > default).

--origin adds the source of each value: project (the user's own section, config set --project),
profile:<name> (a team profile, see 'flutree profile'), global (config set) or default. The "user"
layer is project and global. CLI flags are not part of a show, so flag never appears here.
--json always includes the source and prints the flutree.config_show/v1 document, including the
applied profile.`,
		Example: `  flutree config show
  flutree config show --project ~/code/my-app --origin
  flutree config show --project ~/code/my-app --json`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if cmd.Flags().Changed("project") && strings.TrimSpace(project) == "" {
				return domain.NewError(domain.CategoryInput, 2, "Invalid --project path.", "Pass the root repository with --project <root>.", nil)
			}
			repo := infraConfig.NewDefault()
			service := app.NewConfigService(repo)
			resolver := app.NewConfigResolver(newProjectLoader(repo), service)
			result, err := app.NewProjectConfigService(service, resolver).Show(project)
			if err != nil {
				return err
			}
			out := cmd.OutOrStdout()
			if jsonOutput(cmd) {
				printJSON(out, result)
				return nil
			}
			if result.Profile != "" {
				fmt.Fprintf(out, "# profile applied: %s\n", result.Profile)
			}
			for _, e := range result.Settings {
				if origin {
					fmt.Fprintf(out, "%s=%s (%s)\n", e.Key, e.Value, e.Source)
				} else {
					fmt.Fprintf(out, "%s=%s\n", e.Key, e.Value)
				}
			}
			return nil
		},
	}
	cmd.Flags().StringVar(&project, "project", "", "Root repository whose project section and matching profile take part")
	cmd.Flags().BoolVar(&origin, "origin", false, "Print the source of every value")
	return cmd
}
