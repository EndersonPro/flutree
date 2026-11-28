package main

import (
	"fmt"
	"io"
	"sort"
	"strings"

	"github.com/EndersonPro/flutree/internal/app"
	"github.com/EndersonPro/flutree/internal/domain"
	infraConfig "github.com/EndersonPro/flutree/internal/infra/config"
	infraGit "github.com/EndersonPro/flutree/internal/infra/git"
	infraProfile "github.com/EndersonPro/flutree/internal/infra/profile"
	"github.com/EndersonPro/flutree/internal/infra/prompt"
	"github.com/EndersonPro/flutree/internal/ui"
	"github.com/spf13/cobra"
)

// newProfileService wires the team profile service with the real config, git
// (to read the origin URL of a root repository) and file/https source.
func newProfileService(repo *infraConfig.Repository) *app.ProfileService {
	git := &infraGit.Gateway{}
	return app.NewProfileService(repo, git.OriginURL, infraProfile.NewSource())
}

// newProjectLoader reads the project section and the matching team profile of a
// root repository from the user's local config.
func newProjectLoader(repo *infraConfig.Repository) infraConfig.ProjectLoader {
	return infraConfig.NewProjectLoader(repo).WithProfiles(newProfileService(repo))
}

func newProfileCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "profile",
		Short: "Share team settings as a profile, without any file in the product repositories",
		Long: `Team profiles hold the defaults a team shares for one root repository: default
packages, base branch per repository, hub package name, branch template,
sdk.manager, sync.update_local_base, copy_root_files, link_remote defaults
(via_hub, on_unpushed, on_conflict) and cleanup.stale_days.

A profile lives in your local flutree config (never in a repository) and is
matched to a root repository by its normalized origin URL (credentials, scheme
and a trailing .git are ignored; the host is case-insensitive), falling back to
the root package name. create, add-repo and link-remote pick the matching
profile automatically and say which one was applied.

Precedence: CLI flags > project section (config set --project) > matching
profile > global config > built-in defaults. 'flutree config show --origin'
prints every value with its source: flag, project, profile:<name>, global or
default (project and global are the "user" layer).

Share a profile with 'profile export' and keep the file wherever your team
already shares things (wiki, gist, tooling repo), never in the product
repositories. Import it with 'profile import <file|https-url>': the file is
validated (schema flutree.profile/v1, unknown keys and wrong types are
rejected), the diff against the current profile is shown and you are asked
before anything is written. flutree never fetches a profile on its own and
never executes anything from it. flutree never adds, requires or reads a file
committed in your repositories: a .flutree.yaml or profile file inside a repo is ignored.`,
		Example: `  flutree profile list
  flutree profile export acme --out acme.flutree-profile.yaml
  flutree profile import https://example.com/team/acme.flutree-profile.yaml
  flutree profile import ./acme.flutree-profile.yaml --yes
  flutree profile sync            # FLUTREE_PROFILE_SOURCE or profile.source
  flutree config show --project ~/code/my-app --origin`,
		Args: noUnknownSubcommand,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return cmd.Help()
		},
	}
	cmd.AddCommand(newProfileListCmd(), newProfileShowCmd(), newProfileExportCmd(), newProfileImportCmd(), newProfileSyncCmd(), newProfileRemoveCmd())
	return cmd
}

func profileSvc() *app.ProfileService { return newProfileService(infraConfig.NewDefault()) }

func newProfileListCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "list",
		Short: "List the stored team profiles",
		Long:  "Lists the team profiles of the local config with the root repository each one matches. --json prints the flutree.profile_list/v1 document.",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			entries, err := profileSvc().List()
			if err != nil {
				return err
			}
			if jsonOutput(cmd) {
				printJSON(cmd.OutOrStdout(), domain.NewProfileListResult(entries))
				return nil
			}
			w := cmd.OutOrStdout()
			if len(entries) == 0 {
				fmt.Fprintln(w, "No profiles. Import one with 'flutree profile import <file|https-url>'.")
				return nil
			}
			for _, e := range entries {
				fmt.Fprintf(w, "%s\t%s\n", e.Name, describeMatch(e.Match))
			}
			return nil
		},
	}
}

func describeMatch(m domain.ProfileMatch) string {
	var parts []string
	if m.Origin != "" {
		parts = append(parts, "origin "+m.Origin)
	}
	if m.Package != "" {
		parts = append(parts, "package "+m.Package)
	}
	return strings.Join(parts, ", ")
}

func newProfileShowCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "show <name>",
		Short: "Show one team profile",
		Long:  "Prints the keys a profile sets. --json prints the flutree.profile_show/v1 document.",
		Args:  requireName("Missing profile name.", "Usage: flutree profile show <name>"),
		RunE: func(cmd *cobra.Command, args []string) error {
			name := strings.TrimSpace(args[0])
			profile, err := profileSvc().Get(name)
			if err != nil {
				return err
			}
			if jsonOutput(cmd) {
				printJSON(cmd.OutOrStdout(), domain.NewProfileShowResult(name, profile))
				return nil
			}
			printFlat(cmd.OutOrStdout(), profile.Flatten())
			return nil
		},
	}
}

func printFlat(w io.Writer, flat map[string]string) {
	keys := make([]string, 0, len(flat))
	for k := range flat {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		fmt.Fprintf(w, "%s=%s\n", k, flat[k])
	}
}

func newProfileExportCmd() *cobra.Command {
	var out string
	cmd := &cobra.Command{
		Use:   "export <name>",
		Short: "Write a profile as a standalone, versioned file (schema flutree.profile/v1)",
		Long: `Writes the profile as a standalone YAML document with 'schema: flutree.profile/v1'
that 'flutree profile import' reads. Without --out the document is printed to stdout.
Keep the file outside the product repositories. --json prints the flutree.profile_export/v1
result with the path (when --out was given) and the document content.`,
		Args: requireName("Missing profile name.", "Usage: flutree profile export <name> [--out <file>]"),
		RunE: func(cmd *cobra.Command, args []string) error {
			name := strings.TrimSpace(args[0])
			svc := profileSvc()
			result, err := svc.ExportResult(name, out)
			if err != nil {
				return err
			}
			if jsonOutput(cmd) {
				printJSON(cmd.OutOrStdout(), result)
				return nil
			}
			if result.Path != "" {
				fmt.Fprintf(cmd.OutOrStdout(), "Exported profile %s to %s\n", name, result.Path)
				return nil
			}
			fmt.Fprint(cmd.OutOrStdout(), result.Content)
			return nil
		},
	}
	cmd.Flags().StringVar(&out, "out", "", "Write the profile file here instead of stdout")
	return cmd
}

func newProfileImportCmd() *cobra.Command {
	var yes, dryRun bool
	cmd := &cobra.Command{
		Use:   "import <file|https-url>",
		Short: "Import a team profile from a file or an https URL, after showing the diff",
		Long: `Reads a profile file (YAML or JSON), validates it (schema flutree.profile/v1, unknown
keys, types and values), shows what would change against the profile of the same name and asks
before writing it into your local config. --yes skips the question; without a terminal and
without --yes (or with --json) the import is refused, so an unattended run never changes your
profiles. --dry-run shows the diff and changes nothing.

Only https URLs are accepted (never http), redirects to non-https are refused, the response is
limited to 1 MiB and the request times out after 15 seconds. A failed fetch is a typed error and
leaves the local profile unchanged. Nothing from the file is ever executed.`,
		Example: `  flutree profile import ./acme.flutree-profile.yaml
  flutree profile import https://example.com/team/acme.flutree-profile.yaml --yes
  flutree profile import ./acme.flutree-profile.yaml --dry-run --json`,
		Args: requireName("Missing profile source.", "Usage: flutree profile import <file|https-url> [--yes] [--dry-run]"),
		RunE: func(cmd *cobra.Command, args []string) error {
			svc := profileSvc()
			change, err := svc.PlanImport(args[0])
			if err != nil {
				return err
			}
			return finishProfileChange(cmd, svc, change, yes, dryRun)
		},
	}
	cmd.Flags().BoolVar(&yes, "yes", false, "Apply without asking (required without a terminal)")
	cmd.Flags().BoolVar(&dryRun, "dry-run", false, "Show the diff and change nothing")
	return cmd
}

func newProfileSyncCmd() *cobra.Command {
	var yes, dryRun bool
	cmd := &cobra.Command{
		Use:   "sync",
		Short: "Refresh the local profile from FLUTREE_PROFILE_SOURCE or profile.source",
		Long: `Refreshes the local profile on demand from the file or https URL named by the
FLUTREE_PROFILE_SOURCE environment variable (wins) or the profile.source config key
('flutree config set profile.source <file|https-url>'). It validates, shows the diff and asks
exactly like 'profile import'. flutree never syncs on its own: it only runs when you call it.
A failed fetch is a typed error and leaves the local profile unchanged.`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			svc := profileSvc()
			change, err := svc.PlanSync()
			if err != nil {
				return err
			}
			return finishProfileChange(cmd, svc, change, yes, dryRun)
		},
	}
	cmd.Flags().BoolVar(&yes, "yes", false, "Apply without asking (required without a terminal)")
	cmd.Flags().BoolVar(&dryRun, "dry-run", false, "Show the diff and change nothing")
	return cmd
}

// finishProfileChange shows the diff, asks (or refuses) and applies it.
func finishProfileChange(cmd *cobra.Command, svc *app.ProfileService, change domain.ProfileChange, yes, dryRun bool) error {
	out := cmd.OutOrStdout()
	asJSON := jsonOutput(cmd)
	if !asJSON {
		renderProfileChange(out, change)
	}
	if dryRun || !change.Changed {
		if asJSON {
			printJSON(out, change)
		} else if !change.Changed {
			fmt.Fprintln(out, "Already up to date.")
		}
		return nil
	}
	nonInteractive := asJSON || !ui.SupportsInteractiveWizard()
	confirmed, err := prompt.New().Confirm("Apply this profile to your local config?", nonInteractive, yes)
	if err != nil {
		return err
	}
	if !confirmed {
		return domain.NewError(domain.CategoryInput, 2, "Profile import cancelled.", "Nothing was changed.", nil)
	}
	applied, err := svc.ApplyImport(change)
	if err != nil {
		return err
	}
	if asJSON {
		printJSON(out, applied)
		return nil
	}
	fmt.Fprintf(out, "Profile %s applied.\n", applied.Name)
	return nil
}

func renderProfileChange(w io.Writer, change domain.ProfileChange) {
	if change.New {
		fmt.Fprintf(w, "Profile %s (new) from %s\n", change.Name, change.Source)
	} else {
		fmt.Fprintf(w, "Profile %s from %s\n", change.Name, change.Source)
	}
	for _, d := range change.Diff {
		switch {
		case d.Old == "":
			fmt.Fprintf(w, "  + %s = %s\n", d.Key, d.New)
		case d.New == "":
			fmt.Fprintf(w, "  - %s (was %s)\n", d.Key, d.Old)
		default:
			fmt.Fprintf(w, "  ~ %s: %s -> %s\n", d.Key, d.Old, d.New)
		}
	}
}

func newProfileRemoveCmd() *cobra.Command {
	var yes bool
	cmd := &cobra.Command{
		Use:   "remove <name>",
		Short: "Remove a stored team profile (asks first)",
		Long:  "Removes the profile from your local config after asking. --yes skips the question; without a terminal and without --yes it is refused.",
		Args:  requireName("Missing profile name.", "Usage: flutree profile remove <name> [--yes]"),
		RunE: func(cmd *cobra.Command, args []string) error {
			name := strings.TrimSpace(args[0])
			svc := profileSvc()
			if _, err := svc.Get(name); err != nil {
				return err
			}
			nonInteractive := jsonOutput(cmd) || !ui.SupportsInteractiveWizard()
			confirmed, err := prompt.New().Confirm("Remove profile '"+name+"' from your local config?", nonInteractive, yes)
			if err != nil {
				return err
			}
			if !confirmed {
				return domain.NewError(domain.CategoryInput, 2, "Profile removal cancelled.", "Nothing was changed.", nil)
			}
			if err := svc.Remove(name); err != nil {
				return err
			}
			if jsonOutput(cmd) {
				printJSON(cmd.OutOrStdout(), map[string]any{"schema": domain.ProfileChangeSchema, "name": name, "removed": true})
				return nil
			}
			fmt.Fprintf(cmd.OutOrStdout(), "Removed profile %s\n", name)
			return nil
		},
	}
	cmd.Flags().BoolVar(&yes, "yes", false, "Remove without asking (required without a terminal)")
	return cmd
}
