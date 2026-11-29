package main

import (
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
	reuseExistingBranch bool
	repos               []string
	packageBranchSource []string
	packageBase         []string
	copyRootFiles       []string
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
folder, which now holds packages); --json adds container_path, agent_dir and agent_dir_reason.`,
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
	f.BoolVar(&opts.nonInteractive, "non-interactive", false, "Disable interactive wizard/prompts and require deterministic selectors")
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
	service := app.NewAddRepoService(&infraGit.Gateway{}, registry.NewDefault(), prompt.New()).
		WithSDK(&infraSDK.Gateway{}, configService.SDKManager).
		WithLocalBasePolicy(configService.UpdateLocalBase).
		WithProjectConfig(app.NewConfigResolver(newProjectLoader(configRepo), configService))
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
		return nil
	}
	ui.RenderAddRepoSuccess(result)
	return nil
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
