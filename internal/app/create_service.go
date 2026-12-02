package app

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/EndersonPro/flutree/internal/domain"
)

type CreateService struct {
	git      GitPort
	registry RegistryPort
	prompt   PromptPort
	sdk      SDKPort
	sdkPref  func() (domain.SDKManager, error)
	// localBasePolicy reads sync.update_local_base; nil disables the update.
	localBasePolicy func() (string, error)
	// baseStart reads create.base_source; nil means local.
	baseStart func() (string, error)
	// resolver layers the project section of the local config between the flags and the global config;
	// nil means "no project config" (the previous behavior).
	resolver *ConfigResolver
}

// WithProjectConfig makes the service read the root repository's
// project section of the local config. The resolver owns the precedence rules.
func (s *CreateService) WithProjectConfig(resolver *ConfigResolver) *CreateService {
	s.resolver = resolver
	return s
}

// WithLocalBasePolicy enables the offer to fast-forward the local base branch
// after a sync with origin. policy is read on every run.
func (s *CreateService) WithLocalBasePolicy(policy func() (string, error)) *CreateService {
	s.localBasePolicy = policy
	return s
}

// WithBaseSource makes the service read create.base_source (local | origin) on
// every plan.
func (s *CreateService) WithBaseSource(read func() (string, error)) *CreateService {
	s.baseStart = read
	return s
}

// WithSDK enables SDK manager setup (fvm/puro) for created worktrees.
// preference is read on every run so a changed sdk.manager applies at once.
func (s *CreateService) WithSDK(sdk SDKPort, preference func() (domain.SDKManager, error)) *CreateService {
	s.sdk = sdk
	s.sdkPref = preference
	return s
}

func NewCreateService(git GitPort, registry RegistryPort, prompt PromptPort) *CreateService {
	return &CreateService{git: git, registry: registry, prompt: prompt}
}

func (s *CreateService) BuildDryPlan(input domain.CreateInput) (domain.CreateDryPlan, error) {
	// Without a name, --ticket/--desc decide it (slug of "<ticket>-<desc>").
	if strings.TrimSpace(input.Name) == "" {
		input.Name = domain.DeriveWorkspaceName(input.Ticket, input.Desc)
		if input.Name == "" {
			return domain.CreateDryPlan{}, domain.NewError(domain.CategoryInput, 2, "Missing worktree name.",
				"Pass a name, or --ticket / --desc to derive it (MCP: name, ticket or desc).", nil)
		}
	}
	normalizedName := normalizeWorktreeName(input.Name)

	// An explicit candidate set (chosen in the wizard) replaces discovery.
	repos := dedupRepos(input.Repos)
	var discoverErr error
	if len(repos) == 0 {
		repos, discoverErr = s.git.DiscoverFlutterRepos(input.ExecutionScope)
		if discoverErr != nil {
			repos = nil
		}
	}
	// A selector that is a path to a Flutter repo outside the scope joins the
	// candidates; selectors are rewritten to the repo's absolute path.
	selectors := append([]string{input.RootSelector}, input.PackageSelectors...)
	repos, selectors, extra := withPathRepos(s.git, repos, selectors)
	if discoverErr != nil && extra == 0 {
		return domain.CreateDryPlan{}, discoverErr
	}
	rootSelector, packageSelectors := selectors[0], selectors[1:]
	packageBase := normalizeAssignmentKeys(s.git, repos, input.PackageBaseBranch)

	rootRepo, err := s.resolveRootRepo(repos, rootSelector, input.NonInteractive)
	if err != nil {
		return domain.CreateDryPlan{}, err
	}

	// Flags > project section > global config > defaults, decided in one place.
	settings := ResolvedSettings{Branch: strings.TrimSpace(input.Branch), BaseBranch: input.BaseBranch, RootFiles: input.RootFiles}
	if s.resolver != nil {
		settings, err = s.resolver.ResolveCreate(rootRepo, input)
		if err != nil {
			return domain.CreateDryPlan{}, err
		}
	}
	rootBranchInput := settings.Branch
	if rootBranchInput == "" {
		rootBranchInput = defaultBranchFor(normalizedName)
	}
	rootBranch := normalizeBranchName(rootBranchInput)
	if err := domain.CheckBranchPattern(settings.BranchPattern, settings.BranchPatternSource, rootBranch); err != nil {
		return domain.CreateDryPlan{}, err
	}
	for _, ref := range input.BranchFor {
		if err := domain.CheckBranchPattern(settings.BranchPattern, settings.BranchPatternSource, ref); err != nil {
			return domain.CreateDryPlan{}, err
		}
	}
	// Root base: flag or config, else detected like the package bases; a base
	// that does not exist is refused here, never at `git worktree add`.
	baseBranch, baseSource := strings.TrimSpace(settings.BaseBranch), string(settings.Sources[domain.SettingBaseBranch])
	if baseBranch != "" && (baseSource == "" || baseSource == string(domain.ConfigSourceDefault)) {
		baseSource = string(domain.ConfigSourceFlag)
	}
	if baseBranch == "" {
		detected, source, branches, ok := s.detectBase(rootRepo.RepoRoot)
		if !ok {
			return domain.CreateDryPlan{}, missingBaseError("the root repository", rootRepo.Name, "--base-branch <branch> (MCP: base_branch)", branches)
		}
		baseBranch, baseSource = detected, source
	}
	if ok, err := s.git.BaseBranchExists(rootRepo.RepoRoot, baseBranch); err != nil {
		return domain.CreateDryPlan{}, err
	} else if !ok {
		local, _, _ := s.git.ListBranches(rootRepo.RepoRoot)
		return domain.CreateDryPlan{}, domain.NewError(domain.CategoryInput, 2,
			"Base branch '"+baseBranch+"' does not exist in "+rootRepo.Name+".",
			"Pass --base-branch <branch> (MCP: base_branch). "+existingBranchesHint(local), nil)
	}

	// The project's default packages apply only without an explicit selection.
	if len(packageSelectors) == 0 && !input.NoPackage && len(settings.PackageSelectors) > 0 {
		var fileSelectors []string
		repos, fileSelectors, _ = withPathRepos(s.git, repos, settings.PackageSelectors)
		for i, sel := range fileSelectors {
			if _, ok := findRepoBySelector(repos, sel); !ok {
				return domain.CreateDryPlan{}, domain.NewError(domain.CategoryInput, 2,
					"Unknown package '"+settings.PackageSelectors[i]+"' in the project config of "+rootRepo.RepoRoot+" (key 'packages').",
					"Use a discovered repository name, package name or path, or fix it with `flutree config set --project <root> packages ...`.", nil)
			}
		}
		packageSelectors = fileSelectors
	}
	filePackageBase := normalizeAssignmentKeys(s.git, repos, settings.PackageBase)
	profilePackageBase := normalizeAssignmentKeys(s.git, repos, settings.ProfilePackageBase)

	packages := []domain.DiscoveredFlutterRepo{}
	if !input.NoPackage {
		packages, err = s.resolvePackageRepos(repos, rootRepo, packageSelectors, input.NonInteractive)
		if err != nil {
			return domain.CreateDryPlan{}, err
		}
		// Packages of one repository share its worktree: one plan per repository.
		packages = groupRepoMembers(packages)
	}

	container := filepath.Join(destinationRoot(), normalizedName)
	if _, err := os.Stat(container); err == nil {
		return domain.CreateDryPlan{}, domain.NewError(
			domain.CategoryPrecondition, 3,
			"Target worktree container already exists.",
			container,
			nil,
		)
	}

	rootPlan := domain.PlannedWorktree{
		Repo:       rootRepo,
		Role:       "root",
		Path:       filepath.Join(container, "root", rootRepo.Name),
		Branch:     rootBranch,
		BaseBranch: baseBranch,
		BaseSource: baseSource,
	}

	packagePlans := make([]domain.PlannedWorktree, 0, len(packages))
	for _, pkg := range packages {
		branch := rootBranch
		pkgSource := string(domain.ConfigSourceFlag)
		pkgBase, ok := packageBase[pkg.Name]
		if !ok {
			pkgBase, ok = packageBase[pkg.RepoRoot]
		}
		if !ok {
			pkgBase, ok = lookupPackageBase(filePackageBase, pkg)
			pkgSource = string(domain.ConfigSourceProject)
		}
		if !ok {
			pkgBase, ok = lookupPackageBase(profilePackageBase, pkg)
			pkgSource = domain.ConfigSourceProfilePrefix + settings.Profile
		}
		if !ok && input.RequirePackageBase {
			return domain.CreateDryPlan{}, domain.NewError(domain.CategoryInput, 2,
				"Missing base branch for package '"+pkg.Name+"'.",
				"Ask the user for the base branch of '"+pkg.Name+"' and pass it in package_base as {\""+pkg.Name+"\": \"<branch>\"}.", nil)
		}
		if !ok {
			// Detected like the root base; asked only in an interactive run.
			detected, source, branches, found := s.detectBase(pkg.RepoRoot)
			switch {
			case input.NonInteractive && !found:
				return domain.CreateDryPlan{}, missingBaseError("package", pkg.Name, "--package-base "+pkg.Name+"=<branch> (MCP: package_base)", branches)
			case input.NonInteractive:
				pkgBase, pkgSource = detected, source
			default:
				if !found {
					detected = "develop"
				}
				pkgBase, err = s.prompt.AskText("Base branch for package '"+pkg.Name+"'", detected, false)
				if err != nil {
					return domain.CreateDryPlan{}, err
				}
				pkgSource = CreateBaseSourcePrompt
			}
		}
		packagePlans = append(packagePlans, domain.PlannedWorktree{
			Repo:       pkg,
			Role:       "package",
			Path:       filepath.Join(container, "packages", pkg.Name),
			Branch:     branch,
			BaseBranch: normalizeBranchName(pkgBase),
			BaseSource: pkgSource,
		})
	}
	sort.Slice(packagePlans, func(i, j int) bool { return packagePlans[i].Repo.Name < packagePlans[j].Repo.Name })
	for _, pkg := range packages {
		markPackageBaseSource(settings.Sources, pkg, packageBase, filePackageBase, profileBases{name: settings.Profile, bases: profilePackageBase})
	}

	// Fail before any side effect when a package base branch is missing.
	for _, plan := range packagePlans {
		ok, err := s.git.BaseBranchExists(plan.Repo.RepoRoot, plan.BaseBranch)
		if err != nil {
			return domain.CreateDryPlan{}, err
		}
		if !ok {
			return domain.CreateDryPlan{}, domain.NewError(
				domain.CategoryInput, 2,
				"Base branch '"+plan.BaseBranch+"' does not exist in "+plan.Repo.Name+".",
				"Pass --package-base "+plan.Repo.Name+"=<branch>.",
				nil,
			)
		}
	}

	// create --from-existing decides the branch of every repository now, before
	// any side effect: a diverged branch refuses the whole plan.
	var branchPlan []domain.BranchPlanEntry
	var warnings []string
	if !input.FromExisting && len(input.BranchFor) > 0 {
		return domain.CreateDryPlan{}, domain.NewError(domain.CategoryInput, 2, "--branch-for (branch_for) requires --from-existing (from_existing=true).", "Add --from-existing, or drop --branch-for.", nil)
	}
	if input.FromExisting {
		joiner, ok := s.git.(JoinGitPort)
		if !ok {
			return domain.CreateDryPlan{}, domain.NewError(domain.CategoryUnexpected, 1, "This git adapter cannot join existing branches.", "", nil)
		}
		branchFor := normalizeAssignmentKeys(s.git, repos, input.BranchFor)
		if err := checkBranchForKeys(branchFor, rootPlan, packagePlans); err != nil {
			return domain.CreateDryPlan{}, err
		}
		branchPlan, warnings, err = s.planExistingBranches(joiner, &rootPlan, packagePlans, input.Offline, branchFor)
		if err != nil {
			return domain.CreateDryPlan{}, err
		}
		// The real spelling of an existing branch may differ in case from the
		// requested one: the pattern must hold for what will be used.
		for _, target := range append([]domain.PlannedWorktree{rootPlan}, packagePlans...) {
			if err := domain.CheckBranchPattern(settings.BranchPattern, settings.BranchPatternSource, target.Branch); err != nil {
				return domain.CreateDryPlan{}, err
			}
		}
	}

	baseWarnings, err := s.planBaseStart(&rootPlan, packagePlans, input, normalizedName, branchPlan)
	if err != nil {
		return domain.CreateDryPlan{}, err
	}
	warnings = append(warnings, baseWarnings...)
	caseWarnings, err := s.checkRefCaseCollisions(append([]domain.PlannedWorktree{rootPlan}, packagePlans...), input.Ticket)
	if err != nil {
		return domain.CreateDryPlan{}, err
	}
	warnings = append(warnings, caseWarnings...)
	warnings = append(warnings, s.strayOriginWarnings(append([]domain.PlannedWorktree{rootPlan}, packagePlans...))...)

	// Without packages there is nothing to override: the root pubspec's own
	// dependency_overrides already apply, so no pubspec_overrides.yaml is written.
	overridePath, overrideContent := "", ""
	if len(packagePlans) > 0 {
		overridePath = filepath.Join(rootPlan.Path, overrideFileName)
		overrideContent = buildOverrideContent(rootPlan, packagePlans)
	}

	var packageOverridePlans []domain.PackageOverridePlan
	if len(packagePlans) > 0 {
		packageOverridePlans = buildPackageOverridePlans(packagePlans)
	}

	workspacePath := ""
	workspaceFolders := []string{}
	if input.GenerateWorkspace {
		workspacePath = filepath.Join(container, normalizedName+".code-workspace")
		workspaceFolders = buildWorkspaceFolders(rootPlan, packagePlans, container)
	}

	return domain.CreateDryPlan{
		NormalizedName:   normalizedName,
		ContainerPath:    container,
		Root:             rootPlan,
		Packages:         packagePlans,
		RootFiles:        mergeRootFilePatterns(settings.RootFiles),
		OverridePath:     overridePath,
		OverrideContent:  overrideContent,
		PackageOverrides: packageOverridePlans,
		WorkspacePath:    workspacePath,
		WorkspaceFolders: workspaceFolders,
		ConfigFile:       settings.ConfigFile(),
		ConfigSources:    settings.Sources,
		Profile:          settings.Profile,
		SDKManager:       settings.SDKManager,
		UpdateLocalBase:  settings.UpdateLocalBase,
		FromExisting:     input.FromExisting,
		Offline:          input.FromExisting && input.Offline,
		BranchPlan:       branchPlan,
		Warnings:         warnings,
	}, nil
}

func (s *CreateService) Apply(plan domain.CreateDryPlan, options domain.CreateApplyOptions) (domain.CreateResult, error) {
	// Bases fetched during this Apply; kept per call so concurrent Apply
	// calls on a shared service (the MCP server) never mix them.
	var synced []syncedBase
	if plan.FromExisting {
		options.FromExisting, options.Offline = true, plan.Offline
	}
	records, err := s.registry.ListRecords()
	if err != nil {
		return domain.CreateResult{}, err
	}
	for _, rec := range records {
		if rec.Name == plan.NormalizedName {
			return domain.CreateResult{}, domain.NewError(
				domain.CategoryPrecondition, 3,
				"Managed worktree name already exists in registry.",
				"Choose another name or complete/remove the existing one.",
				nil,
			)
		}
	}

	created := []domain.PlannedWorktree{}
	persisted := []string{}
	// Branches this run created; a branch that already existed is never listed.
	type branchRef struct{ repoRoot, branch string }
	createdBranches := []branchRef{}
	// Only a container this run creates is removed on failure; one that
	// already existed holds someone else's work.
	_, statErr := os.Stat(plan.ContainerPath)
	containerPreExisted := statErr == nil
	rollback := func() {
		defer func() {
			if !containerPreExisted && plan.ContainerPath != "" {
				_ = os.RemoveAll(plan.ContainerPath)
			}
		}()
		for i := len(persisted) - 1; i >= 0; i-- {
			_, _ = s.registry.Remove(persisted[i])
		}
		for i := len(created) - 1; i >= 0; i-- {
			_ = s.git.RemoveWorktree(created[i].Repo.RepoRoot, created[i].Path, true)
		}
		// Branches go after their worktrees: git refuses a checked-out branch.
		for i := len(createdBranches) - 1; i >= 0; i-- {
			_ = s.git.DeleteBranch(createdBranches[i].repoRoot, createdBranches[i].branch)
		}
	}

	// Nothing is created when a branch is checked out in another worktree.
	if err := s.ensureBranchesFree(plan); err != nil {
		return domain.CreateResult{}, err
	}

	if err := os.MkdirAll(filepath.Dir(plan.Root.Path), 0o755); err != nil {
		rollback()
		return domain.CreateResult{}, domain.NewError(domain.CategoryPersistence, 5, "Failed to create root worktree directory.", plan.Root.Path, err)
	}
	madeBranch, err := s.createPlannedWorktree(plan.Root, options, &synced)
	if madeBranch {
		createdBranches = append(createdBranches, branchRef{plan.Root.Repo.RepoRoot, plan.Root.Branch})
	}
	if err != nil {
		rollback()
		return domain.CreateResult{}, err
	}
	created = append(created, plan.Root)
	if err := s.verifyHead(plan.Root); err != nil {
		rollback()
		return domain.CreateResult{}, err
	}
	if err := copyRootFiles(plan.Root.Repo.RepoRoot, plan.Root.Path, plan.RootFiles); err != nil {
		rollback()
		return domain.CreateResult{}, domain.NewError(domain.CategoryPersistence, 5, "Failed to copy root files into root worktree.", plan.Root.Path, err)
	}

	for _, pkg := range plan.Packages {
		if err := os.MkdirAll(filepath.Dir(pkg.Path), 0o755); err != nil {
			rollback()
			return domain.CreateResult{}, domain.NewError(domain.CategoryPersistence, 5, "Failed to create package worktree directory.", pkg.Path, err)
		}
		madeBranch, err := s.createPlannedWorktree(pkg, options, &synced)
		if madeBranch {
			createdBranches = append(createdBranches, branchRef{pkg.Repo.RepoRoot, pkg.Branch})
		}
		if err != nil {
			rollback()
			return domain.CreateResult{}, err
		}
		created = append(created, pkg)
		if err := s.verifyHead(pkg); err != nil {
			rollback()
			return domain.CreateResult{}, err
		}
		if err := missingMembers(pkg.Path, pkg.Repo.Members); err != nil {
			rollback()
			return domain.CreateResult{}, err
		}
		if err := copyRootFiles(pkg.Repo.RepoRoot, pkg.Path, plan.RootFiles); err != nil {
			rollback()
			return domain.CreateResult{}, domain.NewError(domain.CategoryPersistence, 5, "Failed to copy root files into package worktree.", pkg.Path, err)
		}
	}

	var packageOverrideResults []domain.PackageOverrideResult
	if plan.OverridePath != "" {
		results, err := regenerateOverrideFiles(s.git, plan.Root.Path, plan.Root.Repo.RepoRoot, plan.Packages, nil)
		if err != nil {
			rollback()
			return domain.CreateResult{}, err
		}
		packageOverrideResults = results
	}

	if plan.WorkspacePath != "" {
		if err := writeWorkspace(plan.WorkspacePath, plan.WorkspaceFolders); err != nil {
			rollback()
			return domain.CreateResult{}, err
		}
	}

	rootRecord := domain.RegistryRecord{
		Name:       plan.NormalizedName,
		Branch:     plan.Root.Branch,
		Path:       plan.Root.Path,
		RepoRoot:   plan.Root.Repo.RepoRoot,
		Status:     "active",
		CreatedAt:  newCreatedAt(),
		BaseBranch: plan.Root.BaseBranch,
	}
	if err := s.registry.Upsert(rootRecord); err != nil {
		rollback()
		return domain.CreateResult{}, err
	}
	persisted = append(persisted, rootRecord.Name)

	for _, pkg := range plan.Packages {
		record := domain.RegistryRecord{
			Name:       fmt.Sprintf("%s__pkg__%s", plan.NormalizedName, pkg.Repo.Name),
			Branch:     pkg.Branch,
			Path:       pkg.Path,
			RepoRoot:   pkg.Repo.RepoRoot,
			Status:     "active",
			CreatedAt:  newCreatedAt(),
			BaseBranch: pkg.BaseBranch,
			Subpaths:   memberSubpaths(pkg.Repo),
		}
		if err := s.registry.Upsert(record); err != nil {
			rollback()
			return domain.CreateResult{}, err
		}
		persisted = append(persisted, record.Name)
	}

	selected := make([]string, 0, len(plan.Packages))
	targets := []sdkTarget{{repo: plan.Root.Repo.Name, path: plan.Root.Path, sourceRoot: plan.Root.Repo.RepoRoot, owned: ownedFiles(plan.Root.Repo.RepoRoot, plan.RootFiles)}}
	for _, pkg := range plan.Packages {
		selected = append(selected, pkg.Repo.PackageNames()...)
		targets = append(targets, sdkTarget{repo: pkg.Repo.Name, path: pkg.Path, sourceRoot: pkg.Repo.RepoRoot, owned: ownedFiles(pkg.Repo.RepoRoot, plan.RootFiles)})
	}
	sdkPref, basePolicy := s.sdkPref, s.localBasePolicy
	if plan.SDKManager != "" {
		manager := plan.SDKManager
		sdkPref = func() (domain.SDKManager, error) { return manager, nil }
	}
	if plan.UpdateLocalBase != "" {
		policy := plan.UpdateLocalBase
		basePolicy = func() (string, error) { return policy, nil }
	}
	sdkResults := setupSDKs(s.sdk, s.git, sdkPref, targets)
	// Moving a local branch is the last step, once the workspace exists: a
	// failed create never touches it.
	localBase := updateLocalBases(s.git, basePolicy, options.ConfirmLocalBaseUpdate, synced)
	agentDir, agentDirReason := domain.AgentDirFor(plan.ContainerPath, plan.Root.Path, len(plan.Packages) > 0)
	result := domain.CreateResult{
		Record:           rootRecord,
		NextStep:         "cd " + plan.Root.Path,
		SelectedPackages: selected,
		WorkspacePath:    plan.WorkspacePath,
		ContainerPath:    plan.ContainerPath,
		AgentDir:         agentDir,
		AgentDirReason:   agentDirReason,
		SDKSetup:         sdkResults,
		PackageOverrides: packageOverrideResults,
		PostCreateDirty:  postCreateDirty(s.git, targets),
		LocalBaseUpdates: localBase,
		ConfigSources:    plan.ConfigSources,
		Profile:          plan.Profile,
	}
	if plan.FromExisting {
		result.BranchPlan = plan.BranchPlan
		result.Warnings = plan.Warnings
		result.Linked, result.LinkedFiles, result.LinkedAs = detectLinkedWorkspace(plan)
	}
	return result, nil
}

// createPlannedWorktree creates the worktree for target. The boolean reports
// that this call created the local branch (so a rollback may delete it); it is
// true even when a later step of the call failed.
func (s *CreateService) createPlannedWorktree(target domain.PlannedWorktree, options domain.CreateApplyOptions, synced *[]syncedBase) (bool, error) {
	if options.FromExisting {
		return s.joinPlannedWorktree(target, options, synced)
	}
	exists, err := s.git.BranchExists(target.Repo.RepoRoot, target.Branch)
	if err != nil {
		return false, err
	}

	if exists {
		if options.NonInteractive {
			if !options.ReuseExistingBranch {
				return false, domain.NewError(
					domain.CategoryInput,
					2,
					"Existing branch reuse requires explicit --reuse-existing-branch in non-interactive mode.",
					"Branch '"+target.Branch+"' already exists. Re-run with --reuse-existing-branch to reuse it safely.",
					nil,
				)
			}
		} else {
			confirmMessage := "Branch '" + target.Branch + "' already exists for repo '" + target.Repo.Name + "'. Reuse it for this worktree?"
			confirmed, confirmErr := s.prompt.Confirm(confirmMessage, false, false)
			if confirmErr != nil {
				return false, confirmErr
			}
			if !confirmed {
				return false, domain.NewError(
					domain.CategoryInput,
					2,
					"Create cancelled by user while confirming branch reuse.",
					"Choose another branch or confirm reuse to continue.",
					nil,
				)
			}
		}

		if options.SyncWithRemote {
			if err := s.git.SyncBranchWithRemote(target.Repo.RepoRoot, target.Branch); err != nil {
				return false, err
			}
		}

		return false, s.git.CreateWorktreeExisting(target.Repo.RepoRoot, target.Path, target.Branch)
	}

	// Branch doesn't exist locally — check if it exists on origin
	if options.SyncWithRemote {
		remoteExists, err := s.git.RemoteBranchExists(target.Repo.RepoRoot, target.Branch)
		if err != nil {
			return false, err
		}
		if remoteExists {
			// Fetch and set up local branch from remote. The branch did not
			// exist locally before, so if sync created it and then failed it
			// is still ours to delete on rollback.
			if err := s.git.SyncBranchWithRemote(target.Repo.RepoRoot, target.Branch); err != nil {
				created, _ := s.git.BranchExists(target.Repo.RepoRoot, target.Branch)
				return created, err
			}
			// Create worktree from the now-existing local branch; the local
			// branch is ours from here on.
			return true, s.git.CreateWorktreeExisting(target.Repo.RepoRoot, target.Path, target.Branch)
		}
	}

	return s.createWorktreeFromBase(target, options.SyncWithRemote, synced)
}

// createWorktreeFromBase creates target.Branch as a new branch from the base
// branch (fetched from origin first when syncBase). It reports that the branch
// is new, so a rollback may delete it.
func (s *CreateService) createWorktreeFromBase(target domain.PlannedWorktree, syncBase bool, synced *[]syncedBase) (bool, error) {
	startPoint := target.BaseBranch
	if target.StartRef != "" && !syncBase {
		startPoint = target.StartRef
	}
	if syncBase {
		var err error
		startPoint, err = s.git.SyncBaseBranch(target.Repo.RepoRoot, target.BaseBranch)
		if err != nil {
			return false, err
		}
		if synced != nil {
			*synced = append(*synced, syncedBase{repoRoot: target.Repo.RepoRoot, base: target.BaseBranch})
		}
	}
	if err := s.git.CreateWorktreeNew(target.Repo.RepoRoot, target.Path, target.Branch, startPoint); err != nil {
		return false, err
	}
	return true, nil
}

func (s *CreateService) resolveRootRepo(repos []domain.DiscoveredFlutterRepo, selector string, nonInteractive bool) (domain.DiscoveredFlutterRepo, error) {
	if selector != "" {
		if repo, ok := findRepoBySelector(repos, selector); ok {
			if repo.Subpath != "" {
				return domain.DiscoveredFlutterRepo{}, domain.NewError(domain.CategoryInput, 2, "The root repository needs a pubspec.yaml at its root: "+selector+" is a package of a repository without one.", "Use --root-repo with a repository that has a pubspec.yaml at its root; select "+selector+" as a package (--package "+repo.Selector()+") instead.", nil)
			}
			return repo, nil
		}
		return domain.DiscoveredFlutterRepo{}, selectorError(repos, selector, "Unknown root repository selector: "+selector+".", "Use --root-repo with a discovered repository name or path.", "--package")
	}

	choices := make([]string, 0, len(repos))
	for _, repo := range repos {
		if repo.Subpath != "" {
			continue // a root needs its own pubspec.yaml
		}
		choices = append(choices, repoLabel(repo))
	}
	choice, err := s.prompt.SelectOne("Select root repository", choices, nonInteractive)
	if err != nil {
		return domain.DiscoveredFlutterRepo{}, err
	}
	for _, repo := range repos {
		if repo.Subpath == "" && repoLabel(repo) == choice {
			return repo, nil
		}
	}
	return domain.DiscoveredFlutterRepo{}, domain.NewError(domain.CategoryInput, 2, "Unknown root repository selection: "+choice+".", "Select a repository from the provided choices.", nil)
}

func (s *CreateService) resolvePackageRepos(repos []domain.DiscoveredFlutterRepo, root domain.DiscoveredFlutterRepo, selectors []string, nonInteractive bool) ([]domain.DiscoveredFlutterRepo, error) {
	candidates := []domain.DiscoveredFlutterRepo{}
	for _, repo := range repos {
		if filepath.Clean(repo.RepoRoot) == filepath.Clean(root.RepoRoot) {
			continue
		}
		candidates = append(candidates, repo)
	}
	if len(candidates) == 0 {
		return []domain.DiscoveredFlutterRepo{}, nil
	}

	if len(selectors) == 0 {
		if nonInteractive {
			return []domain.DiscoveredFlutterRepo{}, nil
		}
		choices := []string{}
		for _, c := range candidates {
			choices = append(choices, repoLabel(c))
		}
		selectedChoices, err := s.prompt.SelectPackages("Select package repositories", choices, false)
		if err != nil {
			return nil, err
		}
		selected := []domain.DiscoveredFlutterRepo{}
		for _, ch := range selectedChoices {
			for _, c := range candidates {
				if repoLabel(c) == ch {
					selected = append(selected, c)
					break
				}
			}
		}
		return dedupRepos(selected), nil
	}

	selected := []domain.DiscoveredFlutterRepo{}
	for _, selector := range selectors {
		repo, ok := findRepoBySelector(candidates, selector)
		if !ok {
			return nil, selectorError(candidates, selector, "Unknown package selector: "+selector+".", "Use --package with discovered repository name or path.", "--package")
		}
		selected = append(selected, repo)
	}
	return dedupRepos(selected), nil
}

func dedupRepos(repos []domain.DiscoveredFlutterRepo) []domain.DiscoveredFlutterRepo {
	seen := map[string]struct{}{}
	out := []domain.DiscoveredFlutterRepo{}
	for _, repo := range repos {
		key := filepath.Clean(repo.RepoRoot) + "|" + repo.Subpath
		if _, ok := seen[key]; ok {
			continue
		}
		seen[key] = struct{}{}
		out = append(out, repo)
	}
	return out
}

// findRepoBySelector resolves a name, package name or path to a repository.
//
// A repository without a pubspec.yaml at its root is only known by the packages
// below it (entries with a Subpath): "<repo>:<subpath>" picks one, a package name
// picks the package that has it, and the bare repository name or path picks
// nothing, because choosing for the user would be a guess.
func findRepoBySelector(repos []domain.DiscoveredFlutterRepo, selector string) (domain.DiscoveredFlutterRepo, bool) {
	sel := strings.TrimSpace(selector)
	for _, repo := range repos {
		if repo.Subpath == "" && (repo.Name == sel || repo.PackageName == sel || filepath.Clean(repo.RepoRoot) == filepath.Clean(sel)) {
			return repo, true
		}
	}
	if base, rawSub := domain.SplitRepoSelector(sel); rawSub != "" {
		sub, ok := domain.CleanSubpath(rawSub)
		if !ok {
			return domain.DiscoveredFlutterRepo{}, false
		}
		for _, repo := range repos {
			if repo.Subpath == sub && repoNamed(repo, base) {
				return repo, true
			}
		}
		return domain.DiscoveredFlutterRepo{}, false
	}
	for _, repo := range repos {
		if repo.Subpath != "" && repo.PackageName == sel {
			return repo, true
		}
	}
	return domain.DiscoveredFlutterRepo{}, false
}

// repoNamed reports whether base (a folder name or a path) names the repository.
func repoNamed(repo domain.DiscoveredFlutterRepo, base string) bool {
	return repo.Name == base || filepath.Clean(repo.RepoRoot) == filepath.Clean(base)
}

// selectorError explains a selector that matched nothing. When it names a
// repository that has no pubspec.yaml at its root it lists the packages found
// below it, as the exact "<repo>:<subpath>" selectors to pass.
func selectorError(repos []domain.DiscoveredFlutterRepo, selector, message, hint, flag string) error {
	base, rawSub := domain.SplitRepoSelector(selector)
	var candidates []string
	for _, repo := range repos {
		if repo.Subpath != "" && repoNamed(repo, base) {
			candidates = append(candidates, repo.Selector())
		}
	}
	if len(candidates) == 0 {
		return domain.NewError(domain.CategoryInput, 2, message, hint, nil)
	}
	list := strings.Join(candidates, ", ")
	if rawSub == "" {
		return domain.NewError(domain.CategoryInput, 2,
			"Repository '"+base+"' has no pubspec.yaml at its root, so choose its packages explicitly.",
			"Pass one or more packages as <repo>:<subpath> with "+flag+" (for example "+flag+" "+candidates[0]+"). Packages found one level below the root: "+list+".", nil)
	}
	return domain.NewError(domain.CategoryInput, 2,
		"Repository '"+base+"' has no package at '"+rawSub+"'.",
		"Pass one of the packages found one level below its root: "+list+". A package deeper than that is named by its full subpath, and it needs a pubspec.yaml with a name.", nil)
}

// groupRepoMembers folds the packages of one repository (entries with a Subpath)
// into a single repository-level entry whose Members list them by subpath, so
// the repository gets one worktree. Ordinary repositories pass through.
func groupRepoMembers(entries []domain.DiscoveredFlutterRepo) []domain.DiscoveredFlutterRepo {
	out := make([]domain.DiscoveredFlutterRepo, 0, len(entries))
	index := map[string]int{}
	for _, entry := range entries {
		if entry.Subpath == "" {
			out = append(out, entry)
			continue
		}
		key := filepath.Clean(entry.RepoRoot)
		i, ok := index[key]
		if !ok {
			out = append(out, domain.DiscoveredFlutterRepo{Name: entry.Name, RepoRoot: entry.RepoRoot})
			i = len(out) - 1
			index[key] = i
		}
		out[i].Members = append(out[i].Members, domain.RepoPackage{Name: entry.PackageName, Subpath: entry.Subpath})
	}
	for i := range out {
		domain.SortRepoPackages(out[i].Members)
	}
	return out
}

// memberSubpaths lists the subpaths a registry record remembers; nil for an
// ordinary repository so its record keeps the shape it always had.
func memberSubpaths(repo domain.DiscoveredFlutterRepo) []string {
	if len(repo.Members) == 0 {
		return nil
	}
	out := make([]string, 0, len(repo.Members))
	for _, m := range repo.Members {
		out = append(out, m.Subpath)
	}
	return out
}

func repoLabel(repo domain.DiscoveredFlutterRepo) string {
	if repo.Subpath != "" {
		return fmt.Sprintf("%s [%s] (%s)", repo.Selector(), repo.PackageName, repo.RepoRoot)
	}
	return fmt.Sprintf("%s [%s] (%s)", repo.Name, repo.PackageName, repo.RepoRoot)
}

func buildWorkspaceFolders(root domain.PlannedWorktree, packages []domain.PlannedWorktree, container string) []string {
	folders := []string{workspaceFolderPath(container, root.Path)}
	for _, pkg := range packages {
		folders = append(folders, workspaceFolderPath(container, pkg.Path))
	}
	folders = dedupStringsPreservingOrder(folders)
	if len(folders) > 1 {
		sort.Strings(folders[1:])
	}
	return folders
}

func workspaceFolderPath(container, target string) string {
	rel, err := filepath.Rel(container, target)
	if err == nil && rel != "." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) && rel != ".." {
		return filepath.ToSlash(rel)
	}
	return filepath.ToSlash(target)
}

func dedupStringsPreservingOrder(values []string) []string {
	seen := make(map[string]struct{}, len(values))
	out := make([]string, 0, len(values))
	for _, value := range values {
		if _, exists := seen[value]; exists {
			continue
		}
		seen[value] = struct{}{}
		out = append(out, value)
	}
	return out
}

func writeWorkspace(path string, folders []string) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return domain.NewError(domain.CategoryPersistence, 5, "Failed to create workspace directory.", path, err)
	}
	type folder struct {
		Path string `json:"path"`
	}
	payload := struct {
		Folders []folder `json:"folders"`
	}{Folders: []folder{}}
	for _, f := range folders {
		payload.Folders = append(payload.Folders, folder{Path: f})
	}
	b, err := json.MarshalIndent(payload, "", "  ")
	if err != nil {
		return domain.NewError(domain.CategoryPersistence, 5, "Failed to serialize VSCode workspace file.", path, err)
	}
	if err := os.WriteFile(path, append(b, '\n'), 0o644); err != nil {
		return domain.NewError(domain.CategoryPersistence, 5, "Failed to write VSCode workspace file.", path, err)
	}
	return nil
}

// looksLikePath tells a path selector (./x, ../x, /x, ~/x, a/b) from a repo name.
func looksLikePath(selector string) bool {
	return domain.LooksLikePath(selector)
}

// resolvePathSelector expands "~" and makes the path absolute (relative paths
// resolve from the current directory).
func resolvePathSelector(selector string) string {
	sel := strings.TrimSpace(selector)
	if sel == "~" || strings.HasPrefix(sel, "~/") {
		if home, err := os.UserHomeDir(); err == nil {
			sel = filepath.Join(home, strings.TrimPrefix(sel, "~"))
		}
	}
	return domain.NormalizePath(sel)
}

// withPathRepos adds to repos every selector that is a path to a Flutter repo
// not already known (for example one outside the discovery scope). Matching
// selectors are rewritten to the repo's absolute path so the usual selector
// matching applies; it returns how many repos were added.
func withPathRepos(git GitPort, repos []domain.DiscoveredFlutterRepo, selectors []string) ([]domain.DiscoveredFlutterRepo, []string, int) {
	out := append([]string(nil), selectors...)
	added := 0
	for i, selector := range out {
		if strings.TrimSpace(selector) == "" || !looksLikePath(selector) {
			continue
		}
		if _, ok := findRepoBySelector(repos, selector); ok {
			continue
		}
		if repo, ok, err := git.InspectFlutterRepo(resolvePathSelector(selector)); err == nil && ok {
			out[i] = repo.RepoRoot
			if _, known := findRepoBySelector(repos, repo.RepoRoot); !known {
				repos = append(repos, repo)
				added++
			}
			continue
		}
		// A path to a repository without a root pubspec.yaml: "<path>:<subpath>"
		// names one package; the bare path leaves the packages found below it as
		// candidates so the error can list them.
		inspector, canInspect := git.(RepoPackagePort)
		if !canInspect {
			continue
		}
		base, rawSub := domain.SplitRepoSelector(selector)
		resolved := resolvePathSelector(base)
		if rawSub != "" {
			if repo, ok, err := inspector.InspectRepoPackage(resolved, rawSub); err == nil && ok {
				out[i] = repo.RepoRoot + ":" + repo.Subpath
				if _, known := findRepoBySelector(repos, out[i]); !known {
					repos = append(repos, repo)
					added++
				}
				continue
			}
		}
		found, err := inspector.DetectRepoPackages(resolved)
		if err != nil {
			continue
		}
		for _, repo := range found {
			if _, known := findRepoBySelector(repos, repo.RepoRoot+":"+repo.Subpath); !known {
				repos = append(repos, repo)
				added++
			}
		}
		if len(found) > 0 {
			out[i] = found[0].RepoRoot + selectorSuffix(rawSub)
		}
	}
	return repos, out, added
}

// selectorSuffix re-attaches a subpath to a selector rewritten to a repo root.
func selectorSuffix(rawSub string) string {
	if rawSub == "" {
		return ""
	}
	return ":" + rawSub
}

// normalizeAssignmentKeys rewrites the path-selector keys of a per-package map
// (--package-base, --package-branch-source) to the repo's absolute root, the
// same identity withPathRepos gives to package selectors, so "../pkg-a=main"
// and "~/code/pkg-a=main" match the repo they name. Name keys stay as they are.
func normalizeAssignmentKeys(git GitPort, repos []domain.DiscoveredFlutterRepo, values map[string]string) map[string]string {
	if len(values) == 0 {
		return values
	}
	out := make(map[string]string, len(values))
	for key, value := range values {
		// A base belongs to a repository (one worktree): "hub:pkg_a=main" is
		// "hub=main".
		if base, sub := domain.SplitRepoSelector(key); sub != "" {
			if _, err := os.Stat(resolvePathSelector(key)); err != nil { // a folder whose name has a colon is a path, not a subpath
				key = base
			}
		}
		if looksLikePath(key) {
			resolved := resolvePathSelector(key)
			if repo, ok := findRepoBySelector(repos, resolved); ok {
				key = repo.RepoRoot
			} else if repo, ok, err := git.InspectFlutterRepo(resolved); err == nil && ok {
				key = repo.RepoRoot
			} else if root, ok := repoRootAt(repos, resolved); ok {
				key = root
			}
		}
		out[key] = value
	}
	return out
}

// repoRootAt returns the root of the known repository at path, whether it is an
// ordinary repository or one known only by the packages below its root.
func repoRootAt(repos []domain.DiscoveredFlutterRepo, path string) (string, bool) {
	for _, repo := range repos {
		if filepath.Clean(repo.RepoRoot) == filepath.Clean(path) {
			return repo.RepoRoot, true
		}
	}
	return "", false
}

// planExistingBranches resolves, for the root and every package repository,
// the branch create --from-existing will use: the real name (a
// case-insensitive match, or the exact ref of branchFor) and where it lives.
// The plans' Branch fields are rewritten to the real names. A diverged branch
// refuses the whole plan; so does a branch checked out in another worktree
// (flutree never makes a second checkout of a branch).
func (s *CreateService) planExistingBranches(git JoinGitPort, root *domain.PlannedWorktree, packages []domain.PlannedWorktree, offline bool, branchFor map[string]string) ([]domain.BranchPlanEntry, []string, error) {
	targets := []*domain.PlannedWorktree{root}
	for i := range packages {
		targets = append(targets, &packages[i])
	}
	entries := make([]domain.BranchPlanEntry, 0, len(targets))
	var diverged []domain.BranchPlanEntry
	for _, target := range targets {
		requested := target.Branch
		var state domain.BranchState
		var err error
		if ref, ok := lookupPackageBase(branchFor, target.Repo); ok {
			requested = ref
			state, err = git.InspectBranchExact(target.Repo.RepoRoot, ref, offline)
		} else {
			state, err = git.InspectBranch(target.Repo.RepoRoot, target.Branch, offline)
		}
		if err != nil {
			return nil, nil, err
		}
		entry := domain.BranchPlanEntry{
			Repo: target.Repo.Name, Branch: state.Name, Source: state.Source,
			Ahead: state.Ahead, Behind: state.Behind, Diverged: state.Diverged,
			CaseVariants: state.CaseVariants, Resolution: state.Resolution,
		}
		if state.Name != requested {
			entry.RequestedBranch = requested
		}
		if state.Remote != "" {
			entry.Upstream = "origin/" + state.Remote
		}
		target.Branch, target.Remote = state.Name, state.Remote
		if state.Source == domain.BranchSourceLocal || state.Source == domain.BranchSourceBoth {
			where, found, err := s.checkedOutElsewhere(target.Repo, state.Name)
			if err != nil {
				return nil, nil, err
			}
			if found {
				return nil, nil, checkedOutError(target.Repo, state.Name, where)
			}
		}
		entries = append(entries, entry)
		if state.Diverged {
			diverged = append(diverged, entry)
		}
	}
	if len(diverged) > 0 {
		first := diverged[0]
		err := domain.NewError(domain.CategoryPrecondition, 3,
			fmt.Sprintf("Local branch '%s' of '%s' diverged from origin (ahead %d, behind %d).", first.Branch, first.Repo, first.Ahead, first.Behind),
			"Nothing was created. Rebase or merge the branch yourself, or push/reset it deliberately, then run create --from-existing again.", nil)
		err.Details = map[string]any{"repo": first.Repo, "branch": first.Branch, "ahead": first.Ahead, "behind": first.Behind, "diverged": diverged}
		return nil, nil, err
	}
	var warnings []string
	if offline {
		warnings = append(warnings, "offline: origin was not contacted; branches were read from local refs and may be stale.")
	}
	return entries, warnings, nil
}

// checkBranchForKeys refuses a --branch-for entry that names no repository of
// the plan.
func checkBranchForKeys(branchFor map[string]string, root domain.PlannedWorktree, packages []domain.PlannedWorktree) error {
	repos := []domain.DiscoveredFlutterRepo{root.Repo}
	for _, pkg := range packages {
		repos = append(repos, pkg.Repo)
	}
	for _, key := range sortedKeys(branchFor) {
		known := false
		for _, repo := range repos {
			if _, ok := lookupPackageBase(map[string]string{key: branchFor[key]}, repo); ok {
				known = true
			}
		}
		if !known {
			names := make([]string, 0, len(repos))
			for _, repo := range repos {
				names = append(names, repo.Name)
			}
			return domain.NewError(domain.CategoryInput, 2,
				"--branch-for names '"+key+"', which is not a repository of this workspace.",
				"Use <repo>=<exact ref> with one of: "+strings.Join(names, ", ")+".", nil)
		}
	}
	return nil
}

// worktreeHolder is the worktree that has a branch checked out.
type worktreeHolder struct {
	path       string
	registered bool
	workspace  string // registry name of the record at path, when registered
}

// checkedOutElsewhere finds the worktree (of the repository's own worktree
// list, so inside or outside the registry) that has branch checked out.
func (s *CreateService) checkedOutElsewhere(repo domain.DiscoveredFlutterRepo, branch string) (worktreeHolder, bool, error) {
	entries, err := s.git.ListWorktrees(repo.RepoRoot)
	if err != nil {
		return worktreeHolder{}, false, err
	}
	for _, entry := range entries {
		if entry.Branch != branch || entry.IsBare || entry.Prunable {
			continue
		}
		holder := worktreeHolder{path: entry.Path}
		if records, err := s.registry.ListRecords(); err == nil {
			for _, rec := range records {
				if sameFolder(rec.Path, entry.Path) {
					holder.registered, holder.workspace = true, rec.Name
					break
				}
			}
		}
		return holder, true, nil
	}
	return worktreeHolder{}, false, nil
}

// checkedOutError is the refusal for a branch another worktree has checked
// out: it names that worktree and, when it belongs to a registered workspace,
// that workspace and how to keep working in it.
func checkedOutError(repo domain.DiscoveredFlutterRepo, branch string, holder worktreeHolder) error {
	hint := "A branch can be checked out in only one worktree and flutree never makes a second checkout of it. " +
		"Check out another branch in " + holder.path + " (or remove that worktree), or pick another branch."
	if holder.registered {
		hint = "That worktree belongs to the flutree workspace '" + holder.workspace + "'. " +
			"Keep working in it (flutree status " + holder.workspace + "; flutree add-repo " + holder.workspace + " --repo <repo> to grow it), " +
			"or complete that workspace first, or pick another branch. flutree never makes a second checkout of the same branch."
	}
	err := domain.NewError(domain.CategoryPrecondition, 3,
		"Branch '"+branch+"' of '"+repo.Name+"' is already checked out in another worktree: "+holder.path+".", hint, nil)
	err.Details = map[string]any{"repo": repo.Name, "branch": branch, "worktree": holder.path, "registered": holder.registered, "workspace": holder.workspace}
	return err
}

// sameFolder compares two folder paths, resolving symlinks when possible.
func sameFolder(a, b string) bool {
	if filepath.Clean(a) == filepath.Clean(b) {
		return true
	}
	ra, errA := filepath.EvalSymlinks(a)
	rb, errB := filepath.EvalSymlinks(b)
	return errA == nil && errB == nil && ra == rb
}

// joinPlannedWorktree creates the worktree for target under --from-existing.
// The branch plan decided the real name; here the current state is read again
// (fetch only) and the worktree is made without ever creating a branch that
// exists, resetting, rebasing or forcing. The boolean is true when this call
// created the local branch.
func (s *CreateService) joinPlannedWorktree(target domain.PlannedWorktree, options domain.CreateApplyOptions, synced *[]syncedBase) (bool, error) {
	joiner, ok := s.git.(JoinGitPort)
	if !ok {
		return false, domain.NewError(domain.CategoryUnexpected, 1, "This git adapter cannot join existing branches.", "", nil)
	}
	repoRoot := target.Repo.RepoRoot
	state, err := joiner.InspectBranchPair(repoRoot, target.Branch, target.Remote, options.Offline)
	if err != nil {
		return false, err
	}
	if state.Diverged {
		return false, domain.NewError(domain.CategoryPrecondition, 3,
			fmt.Sprintf("Local branch '%s' of '%s' diverged from origin (ahead %d, behind %d).", state.Name, target.Repo.Name, state.Ahead, state.Behind),
			"Nothing more was created.", nil)
	}
	target.Branch = state.Name
	madeBranch := false
	switch state.Source {
	case domain.BranchSourceNew:
		return s.createWorktreeFromBase(target, !options.Offline, synced)
	case domain.BranchSourceOrigin:
		if err := joiner.CreateBranchFromOrigin(repoRoot, state.Name); err != nil {
			return false, err
		}
		madeBranch = true
	case domain.BranchSourceBoth:
		if state.Behind > 0 {
			if err := joiner.FastForwardBranch(repoRoot, state.Name); err != nil {
				return false, err
			}
		}
	}
	if state.Source != domain.BranchSourceLocal {
		if err := joiner.SetUpstream(repoRoot, state.Name, state.Remote); err != nil {
			return madeBranch, err
		}
	}
	return madeBranch, s.git.CreateWorktreeExisting(repoRoot, target.Path, state.Name)
}

// detectLinkedWorkspace scans the pubspec files of the new worktrees for a
// flutree managed block that came with the existing branches. linkedAs is the
// workspace the block names when it is not this one.
func detectLinkedWorkspace(plan domain.CreateDryPlan) (linked bool, files []domain.LinkedFile, linkedAs string) {
	dirs := []string{plan.Root.Path}
	for _, pkg := range plan.Packages {
		dirs = append(dirs, pkg.Path)
	}
	for _, file := range linkedPubspecs("", dirs...) {
		content, err := os.ReadFile(file)
		if err != nil {
			continue
		}
		for _, found := range findLinkedWorkspaces(string(content)) {
			found.File = file
			files = append(files, found)
			if found.Workspace != plan.NormalizedName && linkedAs == "" {
				linkedAs = found.Workspace
			}
		}
	}
	return len(files) > 0, files, linkedAs
}

// ensureBranchesFree refuses, before anything is created, a target whose
// existing local branch is checked out in another worktree (CRT-11): the error
// names that worktree.
func (s *CreateService) ensureBranchesFree(plan domain.CreateDryPlan) error {
	for _, target := range append([]domain.PlannedWorktree{plan.Root}, plan.Packages...) {
		exists, err := s.git.BranchExists(target.Repo.RepoRoot, target.Branch)
		if err != nil {
			return err
		}
		if !exists {
			continue
		}
		holder, found, err := s.checkedOutElsewhere(target.Repo, target.Branch)
		if err != nil {
			return err
		}
		if found && !sameFolder(holder.path, target.Path) {
			return checkedOutError(target.Repo, target.Branch, holder)
		}
	}
	return nil
}
