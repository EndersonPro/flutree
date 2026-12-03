package main

import (
	"fmt"
	"strings"

	"github.com/EndersonPro/flutree/internal/app"
	"github.com/EndersonPro/flutree/internal/domain"
	infraConfig "github.com/EndersonPro/flutree/internal/infra/config"
	infraGit "github.com/EndersonPro/flutree/internal/infra/git"
	infraMCP "github.com/EndersonPro/flutree/internal/infra/mcp"
	"github.com/EndersonPro/flutree/internal/infra/prompt"
	"github.com/EndersonPro/flutree/internal/infra/registry"
	infraSDK "github.com/EndersonPro/flutree/internal/infra/sdk"
	"github.com/EndersonPro/flutree/internal/ui"
	"github.com/spf13/cobra"
)

type createOptions struct {
	branch              string
	branchTemplate      string
	ticket              string
	desc                string
	baseBranch          string
	scope               string
	rootRepo            string
	workspace           bool
	noWorkspace         bool
	yes                 bool
	nonInteractive      bool
	dryRun              bool
	reuseExistingBranch bool
	syncWithRemote      bool
	fromExisting        bool
	offline             bool
	noPackage           bool
	packages            []string
	repos               []string
	packageBase         []string
	copyRootFiles       []string
	branchFor           []string
}

func newCreateCmd() *cobra.Command {
	opts := &createOptions{}
	cmd := &cobra.Command{
		Use:   "create <name>",
		Short: "Create a new worktree with interactive wizard",
		Long: `Create a new worktree with interactive wizard.

The scope (--scope > scope.root > current directory) decides where Flutter
repositories are discovered. In the interactive wizard, if the scope has no
Flutter repositories a folder navigator opens so you can pick the scope folder;
press ctrl+o on the root step to change folder at any time. Navigator keys:
Up/Down (or j/k) move, Enter opens a folder (.. goes up), Tab selects the
current folder as scope, Esc goes up one folder (back or cancel at the folder
it opened at). Folders that are Flutter repos are marked [flutter]; Tab on one
selects it directly as the root repository. On the packages step press ctrl+o
to add packages from any folder: Tab on a Flutter repo adds it selected, Tab on
any other folder adds the repos found under it. Root and package lists filter
as you type. When the scope was chosen in the navigator and differs from
scope.root, the review step offers to save it as the default scope (press s to
toggle, on by default).

--root-repo and --package accept a name, a package name or a path (absolute,
~ or relative to the current directory) to a Flutter repository, even outside
--scope. Every package base branch must exist locally or on origin (default
develop); otherwise create fails before changing anything. If create fails, the
branches it created are deleted again; pre-existing branches are never touched.

A repository with no pubspec.yaml at its root but packages exactly one level
below it (a "hub" with pkg_a/ and pkg_b/) is selected one package at a time as
<repo>:<subpath> (--package hub:pkg_a --package hub:pkg_b; --repo is an alias of
--package). It gets ONE worktree and one branch; every selected package is a
workspace member with its own name, and the overrides that point at it carry
its subfolder. One --package-base per repository (--package-base hub=main).
In a terminal the wizard lists those packages for selection; with
--non-interactive or --json a bare repository name is an input error that lists
the candidates (hub:pkg_a, hub:pkg_b) instead of guessing. A root repository
needs its own pubspec.yaml.

When it succeeds the output shows the workspace Location and "Open your agent from":
the workspace folder when it has packages, the root worktree when it is root-only.
--json adds container_path, agent_dir and agent_dir_reason.

--from-existing joins or restores a ticket whose branches already exist (pushed by
a teammate, or kept after complete). For every repository it uses the branch that
exists, matched case-insensitively with its real name, locally or on origin, and
creates it from the base branch only when neither has it; it never creates a
branch that exists. Origin branches are fetched (fetch only: nothing is reset,
rebased or forced) and tracked; a local branch behind origin is fast-forwarded;
one with commits of its own is kept as it is. A local branch that diverged from
origin refuses the whole create before anything is made. The plan lists the
branch, its source (local, origin, both or new) and ahead/behind per repository;
--json adds branch_plan. When a pushed pubspec already holds a flutree managed
block the result reports linked, linked_files and, for another workspace name,
linked_as. --offline reads local refs instead of asking origin, with a warning.

Branches that differ only by case (feature/x locally, Feature/x on origin) are one
branch when they all point at the same commit: the local branch is reused, tracks
the remote-tracking ref with the remote's real spelling, and the plan reports
case_variants and resolution "same_commit". At different commits create refuses
and lists each ref with its commit and ahead/behind counts; pick one with
--branch-for <repo>=<exact ref> (repeatable; --branch keeps applying to every
other repository).

Branch naming. The branch is --branch, else --branch-template, else the project
or profile branch_template, else feature/<name>. A template mixes placeholders:
{name} (slug of the workspace name), {ticket} (--ticket, used verbatim: the case
is kept) and {desc} (slug of --desc). With feature/{ticket}/{desc}, --ticket
ABC-123 --desc "refactor taxes" gives feature/ABC-123/refactor-taxes in every
repository; the workspace folder stays lowercase and slugified. A template needs
at least one placeholder; a placeholder whose flag is missing is an input error
naming it. Without a <name>, --ticket and/or --desc decide the workspace name:
the slug of "<ticket>-<desc>" (abc-123-refactor-taxes). When the profile or
project config has a branch_pattern (a regular expression), create, create
--from-existing and add-repo refuse a branch that does not match it (exit 2,
nothing created).

A branch that is checked out in another worktree (inside or outside the flutree
registry) is refused with an error that names that worktree, for plain create
and --from-existing alike: flutree never makes a second checkout of the same
branch. When that worktree belongs to a registered workspace, the error names
that workspace: keep working in it (flutree status <workspace>; flutree add-repo
<workspace> --repo <repo> to grow it) or complete it first.

Plan and apply: --dry-run prints the plan (text, or the plan_create document with
--json) and exits 0; nothing is created. --dry-run never prompts: it implies
--non-interactive, uses detected defaults (marked "(detected)" in the plan) and
exits 2 naming the missing flag when a value cannot be detected.
--non-interactive without --yes prints
the same plan and exits 4 (category plan_only: nothing done); with --yes it
applies it. Every command that can write takes these two flags.

Base branches: without --base-branch / --package-base, a base comes from the
project config or profile, else it is detected (origin/HEAD, then the local
default branch: main, master or develop). A base that does not exist, or none
detected, is refused at plan time with the list of existing branches. A base is
always recorded as a branch name and resolved with full ref names, so a stray
local branch named origin/<x> (warned about, never deleted) cannot confuse it.

Stale local base: each worktree starts from the local <base>. When it is behind
origin/<base> (local refs, no fetch) the plan warns per repository; pass
--sync-with-remote to fetch and start from origin/<base>, or run
'flutree sync <workspace> --ff-only' right after creating. With
'flutree config set create.base_source origin' every worktree starts from
refs/remotes/origin/<base> instead, and the source repositories never move.

Case collisions: new branches are checked against local refs only (loose or
packed under refs/heads). An exact local directory spelling takes precedence;
remote-tracking refs never block the plan. On a case-insensitive repository
(core.ignorecase=true), feature/ABC-1/x colliding with feature/abc-1/* is
refused with exit 2, up to five example refs, and a local spelling to use
(--ticket abc-1, or --branch feature/abc-1/x); on a case-sensitive one it only
warns. After each worktree is created flutree
checks that its HEAD resolves; when it does not, the whole create is rolled
back (worktrees and only the branches this run created).`,
		Example: `  flutree create feature-login
  flutree create feature-login --scope ~/code --root-repo app --no-package --dry-run
  flutree create feature-login --scope ~/code --root-repo app --package core --non-interactive --yes
  flutree create feature-login --scope ~/code --root-repo app --package hub:pkg_a --package hub:pkg_b --package-base hub=main --non-interactive --yes
  flutree create --ticket ABC-123 --desc "refactor taxes" --branch-template "feature/{ticket}/{desc}" --root-repo app --non-interactive --yes
  flutree create feature-login --scope ~/code --root-repo app --package core --package-base core=main --from-existing
  flutree create feature-login --scope ~/code --root-repo app --package core --package-base core=main --from-existing --branch feature/x --branch-for core=Feature/x`,
		Args: func(cmd *cobra.Command, args []string) error {
			// The name is optional when --ticket or --desc can decide it.
			if len(args) == 0 && opts.ticket == "" && opts.desc == "" {
				return requireName("Missing worktree name.", "Usage: flutree create <name> [flags] (or pass --ticket / --desc)")(cmd, args)
			}
			if len(args) > 1 {
				return usageError(cmd, fmt.Sprintf("accepts 1 arg(s), received %d", len(args)))
			}
			return nil
		},
		RunE: func(cmd *cobra.Command, args []string) error {
			name := ""
			if len(args) > 0 {
				name = args[0]
			}
			return runCreate(cmd, name, opts)
		},
	}
	f := cmd.Flags()
	f.StringVar(&opts.branch, "branch", "", "Target branch name (default: feature/<name>)")
	f.StringVar(&opts.branchTemplate, "branch-template", "", "Branch name template for this run, e.g. feature/{ticket}/{desc}; placeholders {name} (slug of the name), {ticket} (verbatim, case kept) and {desc} (slug of --desc); wins over the project and profile branch_template, --branch wins over it")
	f.StringVar(&opts.ticket, "ticket", "", "Ticket id for the {ticket} placeholder, used verbatim (case kept), e.g. ABC-123; without <name> it also names the workspace")
	f.StringVar(&opts.desc, "desc", "", "Description for the {desc} placeholder (slugified), e.g. \"refactor taxes\"; without <name> it also names the workspace")
	f.StringVar(&opts.baseBranch, "base-branch", "", "Base branch of the root worktree (default: config or profile base_branch, else detected: origin/HEAD, then the local default branch main, master or develop; the plan shows where it came from)")
	f.StringVar(&opts.scope, "scope", ".", "Directory scope for Flutter repo discovery")
	f.StringVar(&opts.rootRepo, "root-repo", "", "Root repository selector: name, package name or path to a Flutter repo (may be outside --scope)")
	f.BoolVar(&opts.workspace, "workspace", true, "Generate VSCode workspace file (default from config workspace.generate)")
	f.BoolVar(&opts.noWorkspace, "no-workspace", false, "Disable VSCode workspace generation")
	addNonInteractiveFlags(cmd, &opts.nonInteractive, &opts.yes)
	f.BoolVar(&opts.dryRun, "dry-run", false, "Print the plan (text, or the plan_create document with --json) and exit 0; nothing is created")
	f.BoolVar(&opts.reuseExistingBranch, "reuse-existing-branch", false, "Allow non-interactive reuse of existing branch")
	f.BoolVar(&opts.syncWithRemote, "sync-with-remote", false, "Fetch each base branch from origin and start every worktree from origin/<base> (needs network); without it the local base is used and the plan warns when it is behind origin/<base>")
	f.BoolVar(&opts.fromExisting, "from-existing", false, "Join or restore a ticket whose branches already exist: use each repository's existing local or origin branch (real name, case-insensitive), create it only when missing, track origin, refuse a diverged branch")
	f.BoolVar(&opts.offline, "offline", false, "With --from-existing: read local refs instead of asking origin (warns that they may be stale)")
	f.StringArrayVar(&opts.branchFor, "branch-for", nil, "With --from-existing: the exact ref to use for one repository, <repo>=<exact ref> (repeatable); --branch applies to every other repository. Use it when branches differ only by case at different commits")
	f.BoolVar(&opts.noPackage, "no-package", false, "Create root-only worktree without package selection")
	f.StringArrayVar(&opts.copyRootFiles, "copy-root-file", nil, "Extra root file/pattern to copy (repeatable)")
	f.StringArrayVar(&opts.packages, "package", nil, "Package repository selector: name, package name or path to a Flutter repo, or <repo>:<subpath> for a package of a repository with no pubspec.yaml at its root (repeatable)")
	f.StringArrayVar(&opts.repos, "repo", nil, "Alias of --package: <repo>:<subpath> selects a package of a repository with no pubspec.yaml at its root (repeatable)")
	f.StringArrayVar(&opts.packageBase, "package-base", nil, "Override package base branch as <selector>=<branch> (repeatable; default: config or profile, else detected like --base-branch)")
	return cmd
}

func runCreate(cmd *cobra.Command, name string, opts *createOptions) error {
	opts.packages = append(append([]string(nil), opts.packages...), opts.repos...)
	if opts.noPackage && len(opts.packages) > 0 && len(opts.packageBase) > 0 {
		return domain.NewError(domain.CategoryInput, 2, "Flag --no-package cannot be combined with --package or --package-base.", "Remove --no-package or remove package flags.", nil)
	}
	if opts.noPackage && len(opts.packages) > 0 {
		return domain.NewError(domain.CategoryInput, 2, "Flag --no-package cannot be combined with --package.", "Remove --no-package or remove --package.", nil)
	}
	if opts.noPackage && len(opts.packageBase) > 0 {
		return domain.NewError(domain.CategoryInput, 2, "Flag --no-package cannot be combined with --package-base.", "Remove --no-package or remove --package-base.", nil)
	}
	if opts.offline && !opts.fromExisting {
		return domain.NewError(domain.CategoryInput, 2, "Flag --offline requires --from-existing.", "Add --from-existing, or remove --offline.", nil)
	}
	if len(opts.branchFor) > 0 && !opts.fromExisting {
		return domain.NewError(domain.CategoryInput, 2, "Flag --branch-for requires --from-existing.", "Add --from-existing, or remove --branch-for.", nil)
	}
	// --dry-run never asks: it implies --non-interactive for every question,
	// using detected defaults and failing with a typed input error otherwise.
	if opts.dryRun {
		opts.nonInteractive = true
	}
	if opts.nonInteractive && strings.TrimSpace(opts.rootRepo) == "" {
		return domain.NewError(domain.CategoryInput, 2, "Non-interactive mode requires explicit root repository selection.", "Pass --root-repo with a discovered repository name or path.", nil)
	}

	// Only what the user gave explicitly goes into the input: the resolver
	// layers the project section, the global config and the defaults underneath.
	explicitBranch := strings.TrimSpace(opts.branch)
	explicitBase := ""
	if cmd.Flags().Changed("base-branch") {
		explicitBase = strings.TrimSpace(opts.baseBranch)
	}
	if strings.TrimSpace(name) == "" {
		name = domain.DeriveWorkspaceName(opts.ticket, opts.desc)
		if name == "" {
			return domain.NewError(domain.CategoryInput, 2, "Missing worktree name.", "Pass a name, or a --ticket / --desc with at least one letter or digit.", nil)
		}
	}
	branchName := explicitBranch
	if branchName == "" {
		branchName = defaultBranchForName(name) // wizard prefill only
	}
	wizardBase := explicitBase
	if wizardBase == "" {
		wizardBase = "main"
	}

	baseMap, err := parseAssignments(opts.packageBase, "package-base")
	if err != nil {
		return err
	}

	branchForMap, err := parseAssignments(opts.branchFor, "branch-for")
	if err != nil {
		return err
	}

	configRepo := infraConfig.NewDefault()
	configService := app.NewConfigService(configRepo)
	resolver := app.NewConfigResolver(newProjectLoader(configRepo), configService)
	genWorkspace := opts.workspace && !opts.noWorkspace
	// Explicit flags win; otherwise use the persisted workspace.generate.
	if !cmd.Flags().Changed("workspace") && !cmd.Flags().Changed("no-workspace") {
		if genWorkspace, err = app.NewConfigService(configRepo).GenerateWorkspace(); err != nil {
			return err
		}
	}
	scopeResolver := app.NewScopeResolver(configRepo)
	resolvedScope, err := scopeResolver.Resolve(opts.scope, cmd.Flags().Changed("scope"))
	if err != nil {
		return err
	}

	gitGateway := &infraGit.Gateway{}
	promptAdapter := prompt.New()
	service := app.NewCreateService(gitGateway, registry.NewDefault(), promptAdapter).
		WithSDK(&infraSDK.Gateway{}, configService.SDKManager).
		WithLocalBasePolicy(configService.UpdateLocalBase).
		WithBaseSource(configService.CreateBaseSource).
		WithProjectConfig(resolver)

	createInput := domain.CreateInput{
		SyncWithRemote:    opts.syncWithRemote,
		Name:              name,
		Branch:            explicitBranch,
		BranchTemplate:    strings.TrimSpace(opts.branchTemplate),
		Ticket:            strings.TrimSpace(opts.ticket),
		Desc:              strings.TrimSpace(opts.desc),
		BaseBranch:        explicitBase,
		ExecutionScope:    resolvedScope,
		RootSelector:      opts.rootRepo,
		NoPackage:         opts.noPackage,
		PackageSelectors:  opts.packages,
		PackageBaseBranch: baseMap,
		RootFiles:         opts.copyRootFiles,
		GenerateWorkspace: genWorkspace,
		Yes:               opts.yes,
		NonInteractive:    opts.nonInteractive,
		FromExisting:      opts.fromExisting,
		Offline:           opts.offline,
		BranchFor:         branchForMap,
	}

	applyAfterDryRun := true
	wizardUsed := false
	saveScope := false
	scopeToSave := ""
	if !opts.nonInteractive && ui.SupportsInteractiveWizard() {
		// The wizard scans the scope itself (showing "Scanning ...") and opens
		// its folder navigator when nothing is found. The scope itself was
		// already validated by the resolver.
		persistedScope, err := app.NewConfigService(configRepo).Get("scope.root")
		if err != nil {
			return err
		}

		wizardResult, err := ui.RunCreateWizard(ui.CreateWizardInput{
			Name:              name,
			Branch:            branchName,
			BaseBranch:        wizardBase,
			GenerateWorkspace: genWorkspace,
			RootSelector:      opts.rootRepo,
			NoPackage:         opts.noPackage,
			PackageSelectors:  opts.packages,
			PackageBaseBranch: baseMap,
			Scope:             resolvedScope,
			Discover:          gitGateway.DiscoverFlutterRepos,
			PersistedScope:    persistedScope,
			ScanInitial:       true,
			ProjectDefaults: func(root domain.DiscoveredFlutterRepo, wizardName string) ui.WizardProjectDefaults {
				// Errors surface when the plan is built; here the wizard
				// just keeps its own defaults.
				settings, err := resolver.ResolveCreate(root, domain.CreateInput{
					Name: wizardName, Branch: explicitBranch, BaseBranch: explicitBase,
					BranchTemplate: strings.TrimSpace(opts.branchTemplate), Ticket: strings.TrimSpace(opts.ticket), Desc: strings.TrimSpace(opts.desc),
					NoPackage: opts.noPackage, PackageSelectors: opts.packages, RootFiles: opts.copyRootFiles,
				})
				if err != nil || settings.Project == nil {
					return ui.WizardProjectDefaults{}
				}
				out := ui.WizardProjectDefaults{Packages: settings.PackageSelectors, PackageBase: settings.PackageBase}
				if src := settings.Sources[domain.SettingBranch]; src == domain.ConfigSourceProject || src == domain.ConfigSourceFlag || strings.HasPrefix(string(src), domain.ConfigSourceProfilePrefix) {
					out.Branch = settings.Branch
				}
				if settings.Sources[domain.SettingBaseBranch] == domain.ConfigSourceProject {
					out.BaseBranch = settings.BaseBranch
				}
				return out
			},
			Inspect: func(path string) (domain.DiscoveredFlutterRepo, bool) {
				repo, ok, _ := gitGateway.InspectFlutterRepo(path)
				return repo, ok
			},
			BaseBranchExists: func(repoRoot, branch string) bool {
				ok, _ := gitGateway.BaseBranchExists(repoRoot, branch)
				return ok
			},
		}, nil)
		if err != nil {
			return err
		}
		if wizardResult.Cancelled {
			return domain.NewError(domain.CategoryInput, 2, "Create cancelled before execution.", "Re-run create to open the interactive flow again.", nil)
		}

		createInput.Name = wizardResult.Name
		createInput.Branch = wizardResult.Branch
		createInput.BaseBranch = wizardResult.BaseBranch
		createInput.RootSelector = wizardResult.RootSelector
		createInput.NoPackage = wizardResult.NoPackage
		createInput.PackageSelectors = wizardResult.PackageSelectors
		createInput.PackageBaseBranch = wizardResult.PackageBaseBranch
		createInput.GenerateWorkspace = wizardResult.GenerateWorkspace
		createInput.Repos = wizardResult.Repos
		if strings.TrimSpace(wizardResult.Scope) != "" {
			createInput.ExecutionScope = wizardResult.Scope
		}
		saveScope = wizardResult.SaveScope
		scopeToSave = wizardResult.Scope
		createInput.NonInteractive = true
		applyAfterDryRun = wizardResult.Apply
		wizardUsed = true
	}

	plan, err := service.BuildDryPlan(createInput)
	if err != nil {
		return err
	}

	// In --json mode stdout carries only the final JSON document.
	if !jsonOutput(cmd) {
		ui.RenderCreateDryPlan(plan)
	}

	if opts.dryRun {
		if jsonOutput(cmd) {
			printJSON(cmd.OutOrStdout(), infraMCP.CreatePlanDocument(plan))
		} else {
			fmt.Fprintln(cmd.OutOrStdout(), "Dry run: nothing was created. Re-run without --dry-run to create it.")
		}
		return nil
	}

	if planOnlyRequested(opts.nonInteractive, opts.yes, false) {
		// In text mode the plan table was already printed above.
		err := planOnlyAfterRendered(cmd, "create", infraMCP.CreatePlanDocument(plan)).(*domain.AppError)
		// Keeps the wording create printed before plan_only existed.
		err.Hint = "Final confirmation token required in non-interactive mode. Re-run interactively or pass --yes. " + err.Hint
		return err
	}

	if opts.nonInteractive {
		confirmed, err := promptAdapter.ConfirmWithToken("Dry plan ready.", "APPLY", true, opts.yes)
		if err != nil {
			return err
		}
		if !confirmed {
			return domain.NewError(domain.CategoryInput, 2, "Create cancelled before execution.", "Re-run and type APPLY at the final confirmation prompt.", nil)
		}
	} else if !wizardUsed {
		confirmed, err := promptAdapter.ConfirmWithToken("Dry plan ready.", "APPLY", false, false)
		if err != nil {
			return err
		}
		if !confirmed {
			return domain.NewError(domain.CategoryInput, 2, "Create cancelled before execution.", "Re-run and type APPLY at the final confirmation prompt.", nil)
		}
	} else if !applyAfterDryRun {
		ui.RenderDryRunOnly()
		return nil
	}

	syncWithRemote := opts.syncWithRemote
	// --from-existing already shows where every branch lives in the plan and
	// fetches by itself: no second question.
	if !syncWithRemote && !opts.nonInteractive && !opts.fromExisting {
		confirmSync, err := promptAdapter.Confirm("Update local branches from origin before creating worktrees?", false, false)
		if err != nil {
			return err
		}
		syncWithRemote = confirmSync
	}

	applyOptions := domain.CreateApplyOptions{
		NonInteractive:      createInput.NonInteractive,
		ReuseExistingBranch: opts.reuseExistingBranch,
		SyncWithRemote:      syncWithRemote,
	}
	// sync.update_local_base=ask can only be asked in a terminal run.
	if !opts.nonInteractive && ui.SupportsInteractiveWizard() {
		applyOptions.ConfirmLocalBaseUpdate = func(message string) (bool, error) {
			return promptAdapter.Confirm(message, false, false)
		}
	}
	result, err := service.Apply(plan, applyOptions)
	if err != nil {
		return err
	}
	// The workspace already exists: failing to remember the scope is only a
	// warning, never a failed create.
	if saveScope {
		if _, err := app.NewConfigService(configRepo).Set("scope.root", scopeToSave); err != nil {
			fmt.Fprintf(cmd.ErrOrStderr(), "[warning] Could not save %s as scope.root: %v\n", scopeToSave, err)
		}
	}
	if jsonOutput(cmd) {
		printJSON(cmd.OutOrStdout(), result)
		return nil
	}
	ui.RenderCreateSuccess(result)
	return nil
}
