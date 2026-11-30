package main

import (
	"fmt"
	"io"
	"strings"

	"github.com/EndersonPro/flutree/internal/app"
	"github.com/EndersonPro/flutree/internal/domain"
	infraConfig "github.com/EndersonPro/flutree/internal/infra/config"
	infraGit "github.com/EndersonPro/flutree/internal/infra/git"
	"github.com/EndersonPro/flutree/internal/infra/prompt"
	"github.com/EndersonPro/flutree/internal/infra/registry"
	infraSDK "github.com/EndersonPro/flutree/internal/infra/sdk"
	"github.com/EndersonPro/flutree/internal/ui"
	"github.com/spf13/cobra"
)

type addRepoOptions struct {
	scope               string
	syncPolicy          string
	nonInteractive      bool
	yes                 bool
	reuseExistingBranch bool
	repos               []string
	packageBranchSource []string
	packageBase         []string
	copyRootFiles       []string
	noRelink            bool
}

func newAddRepoCmd() *cobra.Command {
	opts := &addRepoOptions{}
	cmd := &cobra.Command{
		Use:   "add-repo <workspace>",
		Short: "Attach repositories to an existing worktree",
		Long: `Attach repositories to an existing worktree with interactive multiselect + final review when TTY is available.

--repo also accepts <repo>:<subpath> for a package of a repository with no
pubspec.yaml at its root (--repo hub:pkg_a): the first package creates the
repository's single worktree, later ones join that same worktree (no new
branch), and the overrides carry the subfolder. A bare repository name is an
input error that lists the candidates; --package-base takes one base per
repository (--package-base hub=main).

The output shows the workspace Location and "Open your agent from" (the workspace
folder, which now holds packages); --json adds container_path, agent_dir and agent_dir_reason.

When the workspace is linked (link-remote wrote managed blocks into its pubspec.yaml files), add-repo
re-runs link-remote for the new repositories so the blocks cover them (the branch of a new repository
is not on origin yet: link-remote warns about it). The report is link_refresh in --json
({applied, repos[{repo, status, entries}], warnings, error?}); a workspace that is not linked has none.
If the refresh fails the add is kept, the error is reported and the exit code is 1.
--no-relink leaves the blocks as they are (run link-remote yourself later).`,
		Example: `  flutree add-repo feature-login
  flutree add-repo feature-login --repo core --sync-policy never --non-interactive
  flutree add-repo feature-login --repo hub:pkg_a --repo hub:pkg_b --package-base hub=main --non-interactive`,
		Args: requireName("Missing workspace name.", "Usage: flutree add-repo <workspace> [flags]"),
		RunE: func(cmd *cobra.Command, args []string) error {
			return runAddRepo(cmd, strings.TrimSpace(args[0]), opts)
		},
	}
	f := cmd.Flags()
	f.StringVar(&opts.scope, "scope", ".", "Directory scope for Flutter repo discovery")
	f.StringArrayVar(&opts.repos, "repo", nil, "Repository selector to attach: name, package name or path to a Flutter repo, may be outside --scope, or <repo>:<subpath> for a package of a repository with no pubspec.yaml at its root (repeatable). Skips interactive wizard when provided")
	f.StringArrayVar(&opts.packageBranchSource, "package-branch-source", nil, "Override package target branch as <selector>=<branch> (repeatable)")
	f.StringArrayVar(&opts.packageBase, "package-base", nil, "Override package base branch as <selector>=<branch> (repeatable)")
	f.StringVar(&opts.syncPolicy, "sync-policy", string(domain.AddRepoSyncAuto), "Sync behavior before create: auto|always|never")
	f.BoolVar(&opts.reuseExistingBranch, "reuse-existing-branch", false, "Allow non-interactive reuse of existing branch")
	f.StringArrayVar(&opts.copyRootFiles, "copy-root-file", nil, "Extra root file/pattern to copy (repeatable)")
	f.BoolVar(&opts.nonInteractive, "non-interactive", false, "Disable interactive wizard/prompts and require deterministic selectors (without --yes it only prints the plan and exits 4)")
	addNonInteractiveFlags(cmd, &opts.nonInteractive, &opts.yes)
	f.BoolVar(&opts.noRelink, "no-relink", false, "On a linked workspace, do not re-run link-remote for the new repositories (the managed blocks stay as they are)")
	return cmd
}

func runAddRepo(cmd *cobra.Command, workspaceName string, opts *addRepoOptions) error {
	parsedSyncPolicy, err := parseAddRepoSyncPolicy(opts.syncPolicy)
	if err != nil {
		return err
	}
	scopeResolver := app.NewScopeResolver(infraConfig.NewDefault())
	resolvedScope, err := scopeResolver.Resolve(opts.scope, cmd.Flags().Changed("scope"))
	if err != nil {
		return err
	}

	branchSourceMap, err := parseAssignments(opts.packageBranchSource, "package-branch-source")
	if err != nil {
		return err
	}
	baseMap, err := parseAssignments(opts.packageBase, "package-base")
	if err != nil {
		return err
	}

	repos := opts.repos
	nonInteractive := opts.nonInteractive
	configRepo := infraConfig.NewDefault()
	configService := app.NewConfigService(configRepo)
	service := newAddRepoService(configService, app.NewConfigResolver(newProjectLoader(configRepo), configService))
	// sync.update_local_base=ask can only be asked in a terminal run.
	askable := ui.SupportsInteractiveWizard() && !nonInteractive
	if ui.SupportsInteractiveWizard() && !nonInteractive && len(repos) == 0 {
		selectionContext, err := service.BuildSelectionContext(app.AddRepoSelectionContextInput{
			WorkspaceName:  workspaceName,
			ExecutionScope: resolvedScope,
		})
		if err != nil {
			return err
		}

		wizardResult, err := ui.RunAddRepoWizard(ui.AddRepoWizardInput{
			WorkspaceName:              workspaceName,
			RootBranch:                 selectionContext.RootBranch,
			InitialSelectors:           repos,
			InitialPackageBranchSource: branchSourceMap,
			InitialPackageBase:         baseMap,
			InitialSyncPolicy:          parsedSyncPolicy,
		}, selectionContext.Candidates)
		if err != nil {
			return err
		}
		if wizardResult.Cancelled || !wizardResult.Apply {
			return domain.NewError(domain.CategoryInput, 2, "Add-repo cancelled before execution.", "Re-run add-repo to open the interactive flow again.", nil)
		}

		repos = append([]string{}, wizardResult.RepoSelectors...)
		branchSourceMap = wizardResult.PackageBranchSource
		baseMap = wizardResult.PackageBaseBranch
		if !(cmd.Flags().Changed("sync-policy") && parsedSyncPolicy != domain.AddRepoSyncAuto) {
			parsedSyncPolicy = wizardResult.SyncPolicy
		}
		nonInteractive = true
	}

	if planOnlyRequested(opts.nonInteractive, opts.yes, false) && len(repos) > 0 {
		actions := []string{fmt.Sprintf("create a worktree for each of %d repositor(ies) in workspace '%s' on the workspace branch, update the overrides and the .code-workspace", len(repos), workspaceName)}
		actions = append(actions, "sync policy before creating: "+string(parsedSyncPolicy))
		if opts.noRelink {
			actions = append(actions, "--no-relink: the managed blocks of a linked workspace stay as they are")
		} else {
			actions = append(actions, "a linked workspace gets its managed blocks refreshed (link-remote)")
		}
		plan := genericPlan{Schema: PlanSchema, Command: "add-repo", Workspace: workspaceName, Actions: actions, Options: map[string]any{
			"repos": repos, "package_branch_source": branchSourceMap, "package_base": baseMap, "sync_policy": string(parsedSyncPolicy),
			"reuse_existing_branch": opts.reuseExistingBranch, "no_relink": opts.noRelink, "scope": resolvedScope,
		}}
		return planOnly(cmd, "add-repo", plan, func(w io.Writer) { renderGenericPlan(w, plan) })
	}

	input := domain.AddRepoInput{
		WorkspaceName:       workspaceName,
		ExecutionScope:      resolvedScope,
		RepoSelectors:       repos,
		PackageBranchSource: branchSourceMap,
		PackageBaseBranch:   baseMap,
		RootFiles:           opts.copyRootFiles,
		SyncPolicy:          parsedSyncPolicy,
		ReuseExistingBranch: opts.reuseExistingBranch,
		NonInteractive:      nonInteractive,
		NoRelink:            opts.noRelink,
	}
	if askable {
		promptAdapter := prompt.New()
		input.ConfirmLocalBaseUpdate = func(message string) (bool, error) {
			return promptAdapter.Confirm(message, false, false)
		}
	}
	result, err := service.Run(input)
	if err != nil {
		return err
	}
	if jsonOutput(cmd) {
		printJSON(cmd.OutOrStdout(), result)
	} else {
		ui.RenderAddRepoSuccess(result)
		printLinkRefresh(cmd.OutOrStdout(), result.LinkRefresh)
	}
	if result.LinkRefresh != nil && result.LinkRefresh.Error != "" {
		// The add is kept; a failed refresh of the managed blocks is partial.
		return domain.NewError(domain.CategoryUnexpected, 1, "The repositories were added, but the managed blocks could not be refreshed.", result.LinkRefresh.Error, nil)
	}
	return nil
}

// newAddRepoService wires add-repo with the real git, registry, prompt, SDK
// managers and link-remote. The CLI and the MCP tool share it.
func newAddRepoService(configService *app.ConfigService, resolver *app.ConfigResolver) *app.AddRepoService {
	return app.NewAddRepoService(&infraGit.Gateway{}, registry.NewDefault(), prompt.New()).
		WithSDK(&infraSDK.Gateway{}, configService.SDKManager).
		WithLocalBasePolicy(configService.UpdateLocalBase).
		WithProjectConfig(resolver).
		WithLinkRefresh(newLinkRemoteService())
}

func parseAddRepoSyncPolicy(value string) (domain.AddRepoSyncPolicy, error) {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "", string(domain.AddRepoSyncAuto):
		return domain.AddRepoSyncAuto, nil
	case string(domain.AddRepoSyncAlways):
		return domain.AddRepoSyncAlways, nil
	case string(domain.AddRepoSyncNever):
		return domain.AddRepoSyncNever, nil
	default:
		return "", domain.NewError(domain.CategoryInput, 2, "Invalid --sync-policy value.", "Use --sync-policy auto|always|never.", nil)
	}
}

// printLinkRefresh prints what add-repo and remove-repo did to the managed
// blocks of a linked workspace (nothing for a workspace that is not linked).
func printLinkRefresh(w io.Writer, lr *domain.LinkRefresh) {
	if lr == nil {
		return
	}
	switch {
	case lr.Error != "":
		fmt.Fprintf(w, "Managed blocks: NOT refreshed: %s\n", lr.Error)
	case lr.Applied:
		fmt.Fprintln(w, "Managed blocks (link-remote) refreshed:")
	default:
		fmt.Fprintln(w, "Managed blocks (link-remote) not refreshed.")
	}
	for _, repo := range lr.Repos {
		names := make([]string, 0, len(repo.Entries))
		for _, e := range repo.Entries {
			names = append(names, e.Package)
		}
		fmt.Fprintf(w, "  %s: %s (%s)\n", repo.Repo, repo.Status, strings.Join(names, ", "))
	}
	for _, warning := range lr.Warnings {
		fmt.Fprintf(w, "[warning] %s\n", warning)
	}
}
