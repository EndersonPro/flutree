package app

import (
	"errors"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/EndersonPro/flutree/internal/domain"
)

type AddRepoService struct {
	git      GitPort
	registry RegistryPort
	prompt   PromptPort
	sdk      SDKPort
	sdkPref  func() (domain.SDKManager, error)
	// localBasePolicy reads sync.update_local_base; nil disables the update.
	localBasePolicy func() (string, error)
	// resolver layers the project section of the local config between the flags
	// and the global config.
	resolver *ConfigResolver
	// links refreshes the managed blocks of a linked workspace; nil disables it.
	links LinkRefresher
}

// LinkRefresher is the part of link-remote that add-repo and remove-repo use to
// keep the managed blocks of a linked workspace in step with its members.
type LinkRefresher interface {
	Run(input domain.LinkRemoteInput) (domain.LinkRemoteResult, error)
	Unlink(input domain.UnlinkRemoteInput) (domain.UnlinkRemoteResult, error)
}

// WithLinkRefresh makes add-repo re-run link-remote when the workspace is
// linked (managed blocks present), so the new repositories are covered.
func (s *AddRepoService) WithLinkRefresh(links LinkRefresher) *AddRepoService {
	s.links = links
	return s
}

// WithProjectConfig makes the service read the root repository's project
// section of the local config (package_base, copy_root_files, sdk.manager and
// sync.update_local_base apply to add-repo).
func (s *AddRepoService) WithProjectConfig(resolver *ConfigResolver) *AddRepoService {
	s.resolver = resolver
	return s
}

// WithLocalBasePolicy enables the offer to fast-forward the local base branch
// after a sync with origin. policy is read on every run.
func (s *AddRepoService) WithLocalBasePolicy(policy func() (string, error)) *AddRepoService {
	s.localBasePolicy = policy
	return s
}

// WithSDK enables SDK manager setup (fvm/puro) for attached worktrees.
// preference is read on every run so a changed sdk.manager applies at once.
func (s *AddRepoService) WithSDK(sdk SDKPort, preference func() (domain.SDKManager, error)) *AddRepoService {
	s.sdk = sdk
	s.sdkPref = preference
	return s
}

type AddRepoSelectionContextInput struct {
	WorkspaceName  string
	ExecutionScope string
	// AllowNoCandidates keeps an empty in-scope candidate list from failing, for
	// selectors that are paths to repositories outside the scope.
	AllowNoCandidates bool
}

type AddRepoSelectionContext struct {
	WorkspaceName string
	RootBranch    string
	Candidates    []domain.DiscoveredFlutterRepo
}

type addRepoRuntimeContext struct {
	rootRecord       domain.RegistryRecord
	containerPath    string
	existingPackages []domain.RegistryRecord
	candidates       []domain.DiscoveredFlutterRepo
}

func NewAddRepoService(git GitPort, registry RegistryPort, prompt PromptPort) *AddRepoService {
	return &AddRepoService{git: git, registry: registry, prompt: prompt}
}

func (s *AddRepoService) BuildSelectionContext(input AddRepoSelectionContextInput) (AddRepoSelectionContext, error) {
	ctx, err := s.buildRuntimeContext(input)
	if err != nil {
		return AddRepoSelectionContext{}, err
	}

	return AddRepoSelectionContext{
		WorkspaceName: ctx.rootRecord.Name,
		RootBranch:    ctx.rootRecord.Branch,
		Candidates:    append([]domain.DiscoveredFlutterRepo(nil), ctx.candidates...),
	}, nil
}

func (s *AddRepoService) Run(input domain.AddRepoInput) (domain.AddRepoResult, error) {
	workspaceName := strings.TrimSpace(input.WorkspaceName)
	if workspaceName == "" {
		return domain.AddRepoResult{}, domain.NewError(domain.CategoryInput, 2, "Missing workspace name.", "Usage: flutree add-repo <workspace> --repo <selector>", nil)
	}
	if _, isPackage := splitPackageRecordName(workspaceName); isPackage {
		return domain.AddRepoResult{}, domain.NewError(domain.CategoryInput, 2, "Add-repo requires root workspace name.", "Use root workspace name shown by `flutree list`.", nil)
	}

	hasPathSelector := false
	for _, selector := range input.RepoSelectors {
		if looksLikePath(selector) {
			hasPathSelector = true
		}
	}
	ctx, err := s.buildRuntimeContext(AddRepoSelectionContextInput{WorkspaceName: workspaceName, ExecutionScope: input.ExecutionScope, AllowNoCandidates: hasPathSelector})
	if err != nil {
		return domain.AddRepoResult{}, err
	}

	rootRecord := ctx.rootRecord
	containerPath := ctx.containerPath
	existingPackages := ctx.existingPackages
	candidates := ctx.candidates

	selectors := dedupStringsPreservingOrder(input.RepoSelectors)
	if hasPathSelector {
		// A path to a Flutter repo outside the scope joins the candidates, unless
		// it is the root or already attached.
		var added int
		var known []domain.DiscoveredFlutterRepo
		known = append(known, candidates...)
		known, selectors, added = withPathRepos(s.git, known, selectors)
		if added > 0 {
			candidates = candidates[:0:0]
			for _, repo := range known {
				if !isAttached(repo, rootRecord, existingPackages) {
					candidates = append(candidates, repo)
				}
			}
		}
		if len(candidates) == 0 {
			return domain.AddRepoResult{}, domain.NewError(domain.CategoryPrecondition, 3, "No additional repositories available to attach.", "All discoverable repositories are already attached.", nil)
		}
	}
	if len(selectors) == 0 {
		if input.NonInteractive {
			return domain.AddRepoResult{}, domain.NewError(domain.CategoryInput, 2, "Repository selection is required in non-interactive mode.", "Pass one or more --repo selectors.", nil)
		}
		choices := make([]string, 0, len(candidates))
		for _, candidate := range candidates {
			choices = append(choices, repoLabel(candidate))
		}
		selectedChoices, err := s.prompt.SelectPackages("Select repositories to attach", choices, false)
		if err != nil {
			return domain.AddRepoResult{}, err
		}
		for _, selected := range selectedChoices {
			for _, candidate := range candidates {
				if repoLabel(candidate) == selected {
					selectors = append(selectors, candidate.RepoRoot+selectorSuffix(candidate.Subpath))
				}
			}
		}
		selectors = dedupStringsPreservingOrder(selectors)
	}

	selectedRepos := make([]domain.DiscoveredFlutterRepo, 0, len(selectors))
	for _, selector := range selectors {
		repo, found := findRepoBySelector(candidates, selector)
		if !found {
			if member := attachedMember(existingPackages, selector); member != "" {
				return domain.AddRepoResult{}, domain.NewError(domain.CategoryInput, 2, "Package '"+member+"' is already attached to workspace '"+rootRecord.Name+"'.", "Attach another package of the repository, or pick a different repository.", nil)
			}
			return domain.AddRepoResult{}, selectorError(candidates, selector, "Unknown --repo selector: "+selector+".", "Use discoverable repository name/package/path.", "--repo")
		}
		selectedRepos = append(selectedRepos, repo)
	}
	selectedRepos = dedupRepos(selectedRepos)
	sort.Slice(selectedRepos, func(i, j int) bool {
		if selectedRepos[i].Name != selectedRepos[j].Name {
			return selectedRepos[i].Name < selectedRepos[j].Name
		}
		if selectedRepos[i].RepoRoot != selectedRepos[j].RepoRoot {
			return selectedRepos[i].RepoRoot < selectedRepos[j].RepoRoot
		}
		return selectedRepos[i].Subpath < selectedRepos[j].Subpath
	})
	// Packages of one repository share its worktree: one entry per repository.
	selectedRepos = groupRepoMembers(selectedRepos)

	if input.NonInteractive && strings.TrimSpace(rootRecord.Branch) == "" {
		return domain.AddRepoResult{}, domain.NewError(
			domain.CategoryInput,
			2,
			"Cannot resolve target branch for attached repositories in non-interactive mode.",
			"Root workspace branch is empty in registry. Provide --package-branch-source for each --repo or fix registry branch metadata.",
			nil,
		)
	}
	rootBranch := normalizeBranchName(rootRecord.Branch)

	syncWithRemote, err := s.resolveSyncPolicy(input)
	if err != nil {
		return domain.AddRepoResult{}, err
	}

	settings := ResolvedSettings{RootFiles: input.RootFiles}
	if s.resolver != nil {
		settings, err = s.resolver.ResolveAddRepo(rootRecord.RepoRoot, input)
		if err != nil {
			return domain.AddRepoResult{}, err
		}
	}
	filePackageBase := normalizeAssignmentKeys(s.git, selectedRepos, settings.PackageBase)
	profilePackageBase := normalizeAssignmentKeys(s.git, selectedRepos, settings.ProfilePackageBase)
	input.PackageBaseBranch = normalizeAssignmentKeys(s.git, selectedRepos, input.PackageBaseBranch)
	for _, repo := range selectedRepos {
		markPackageBaseSource(settings.Sources, repo, input.PackageBaseBranch, filePackageBase, profileBases{name: settings.Profile, bases: profilePackageBase})
	}
	input.PackageBranchSource = normalizeAssignmentKeys(s.git, selectedRepos, input.PackageBranchSource)

	createSvc := NewCreateService(s.git, s.registry, s.prompt)
	newPlans := []domain.PlannedWorktree{}
	// Packages of a repository that already has a worktree in the workspace join
	// that worktree: no new branch, no new worktree.
	extensions := []repoExtension{}
	hasExplicitPackageBase := len(input.PackageBaseBranch) > 0
	for _, repo := range selectedRepos {
		if rec, ok := existingMemberRecord(existingPackages, repo); ok {
			extensions = append(extensions, repoExtension{record: rec, members: repo.Members})
			continue
		}
		branch, base, resolveErr := s.resolvePackageBranching(input, repo, rootBranch, hasExplicitPackageBase, filePackageBase, profilePackageBase)
		if resolveErr != nil {
			return domain.AddRepoResult{}, resolveErr
		}
		if input.NonInteractive && (strings.TrimSpace(branch) == "" || strings.TrimSpace(base) == "") {
			return domain.AddRepoResult{}, domain.NewError(
				domain.CategoryInput,
				2,
				"Non-interactive add-repo requires deterministic branch source and base values.",
				"Provide --package-branch-source and --package-base explicitly for every selected repository.",
				nil,
			)
		}
		if err := domain.CheckBranchPattern(settings.BranchPattern, settings.BranchPatternSource, normalizeBranchName(branch)); err != nil {
			return domain.AddRepoResult{}, err
		}
		newPlans = append(newPlans, domain.PlannedWorktree{
			Repo:       repo,
			Role:       "package",
			Path:       filepath.Join(containerPath, "packages", repo.Name),
			Branch:     normalizeBranchName(branch),
			BaseBranch: normalizeBranchName(base),
		})
	}

	created := []domain.PlannedWorktree{}
	persistedNames := []string{}
	var restored []domain.RegistryRecord
	rollback := func() {
		for _, rec := range restored {
			_ = s.registry.Upsert(rec)
		}
		for i := len(persistedNames) - 1; i >= 0; i-- {
			_, _ = s.registry.Remove(persistedNames[i])
		}
		for i := len(created) - 1; i >= 0; i-- {
			_ = s.git.RemoveWorktree(created[i].Repo.RepoRoot, created[i].Path, true)
		}
	}

	rootFilePatterns := mergeRootFilePatterns(settings.RootFiles)
	// Bases fetched during this run, kept per call.
	var syncedBases []syncedBase
	for _, plan := range newPlans {
		if err := os.MkdirAll(filepath.Dir(plan.Path), 0o755); err != nil {
			rollback()
			return domain.AddRepoResult{}, domain.NewError(domain.CategoryPersistence, 5, "Failed to create package worktree directory.", plan.Path, err)
		}
		if _, err := createSvc.createPlannedWorktree(plan, domain.CreateApplyOptions{
			NonInteractive:      input.NonInteractive,
			ReuseExistingBranch: input.ReuseExistingBranch,
			SyncWithRemote:      syncWithRemote,
		}, &syncedBases); err != nil {
			rollback()
			if errors.Is(err, domain.ErrFetchFailed) {
				// Surface the typed fetch error as is: it already names the
				// repository and the remote and carries git's output.
				return domain.AddRepoResult{}, err
			}
			message := "Failed to create attached worktree for repository '" + plan.Repo.Name + "'."
			if strings.Contains(strings.ToLower(err.Error()), "sync") {
				message = "Failed to sync repository '" + plan.Repo.Name + "' before attached worktree creation."
			}
			return domain.AddRepoResult{}, domain.NewError(
				domain.CategoryGit,
				1,
				message,
				"Branch: "+plan.Branch+" | Base: "+plan.BaseBranch,
				err,
			)
		}
		created = append(created, plan)
		if err := missingMembers(plan.Path, plan.Repo.Members); err != nil {
			rollback()
			return domain.AddRepoResult{}, err
		}
		if err := copyRootFiles(plan.Repo.RepoRoot, plan.Path, rootFilePatterns); err != nil {
			rollback()
			return domain.AddRepoResult{}, domain.NewError(domain.CategoryPersistence, 5, "Failed to copy root files into attached worktree.", plan.Path, err)
		}

		record := domain.RegistryRecord{
			Name:       rootRecord.Name + "__pkg__" + plan.Repo.Name,
			Branch:     plan.Branch,
			Path:       plan.Path,
			RepoRoot:   plan.Repo.RepoRoot,
			Status:     "active",
			CreatedAt:  newCreatedAt(),
			BaseBranch: plan.BaseBranch,
			Subpaths:   memberSubpaths(plan.Repo),
		}
		if err := s.registry.Upsert(record); err != nil {
			rollback()
			return domain.AddRepoResult{}, err
		}
		persistedNames = append(persistedNames, record.Name)
	}

	var addedPackages []string
	// Attach the new members to the worktrees that already hold the repository.
	for _, ext := range extensions {
		updated, err := ext.apply()
		if err != nil {
			rollback()
			return domain.AddRepoResult{}, err
		}
		restored = append(restored, ext.record)
		if err := s.registry.Upsert(updated); err != nil {
			rollback()
			return domain.AddRepoResult{}, err
		}
		for _, m := range ext.members {
			addedPackages = append(addedPackages, filepath.Base(updated.Path)+":"+m.Subpath)
		}
		for i := range existingPackages {
			if existingPackages[i].Name == updated.Name {
				existingPackages[i] = updated
			}
		}
	}

	allPackages := append([]domain.RegistryRecord{}, existingPackages...)
	for _, plan := range newPlans {
		allPackages = append(allPackages, domain.RegistryRecord{
			Name:       rootRecord.Name + "__pkg__" + plan.Repo.Name,
			Branch:     plan.Branch,
			Path:       plan.Path,
			RepoRoot:   plan.Repo.RepoRoot,
			Status:     "active",
			BaseBranch: plan.BaseBranch,
			Subpaths:   memberSubpaths(plan.Repo),
		})
	}

	overridePath := filepath.Join(rootRecord.Path, overrideFileName)
	packageOverrideResults, err := regenerateWorkspaceOverrides(s.git, rootRecord, allPackages, containerPath)
	if err != nil {
		rollback()
		return domain.AddRepoResult{}, err
	}

	added := make([]string, 0, len(newPlans))
	targets := make([]sdkTarget, 0, len(newPlans))
	for _, plan := range newPlans {
		added = append(added, plan.Repo.Name)
		for _, m := range plan.Repo.Members {
			addedPackages = append(addedPackages, plan.Repo.Name+":"+m.Subpath)
		}
		targets = append(targets, sdkTarget{repo: plan.Repo.Name, path: plan.Path, sourceRoot: plan.Repo.RepoRoot, owned: ownedFiles(plan.Repo.RepoRoot, rootFilePatterns)})
	}
	sdkPref, basePolicy := s.sdkPref, s.localBasePolicy
	if settings.SDKManager != "" {
		manager := settings.SDKManager
		sdkPref = func() (domain.SDKManager, error) { return manager, nil }
	}
	if settings.UpdateLocalBase != "" {
		policy := settings.UpdateLocalBase
		basePolicy = func() (string, error) { return policy, nil }
	}
	sdkResults := setupSDKs(s.sdk, s.git, sdkPref, targets)
	// Moving a local branch is the last step, once the worktrees exist: a
	// failed add-repo never touches it.
	localBase := updateLocalBases(s.git, basePolicy, input.ConfirmLocalBaseUpdate, syncedBases)
	linkRefresh := s.refreshLinks(input, rootRecord, allPackages, added)
	agentDir, agentDirReason := domain.AgentDirFor(containerPath, rootRecord.Path, true)
	return domain.AddRepoResult{
		WorkspaceName:  rootRecord.Name,
		AddedRepos:     added,
		AddedPackages:  addedPackages,
		OverridePath:   overridePath,
		SelectedBranch: rootRecord.Branch,
		ContainerPath:  containerPath,
		AgentDir:       agentDir,
		AgentDirReason: agentDirReason,
		SDKSetup:       sdkResults,

		PackageOverrides: packageOverrideResults,
		PostCreateDirty:  postCreateDirty(s.git, targets),
		LocalBaseUpdates: localBase,
		ConfigSources:    settings.Sources,
		Profile:          settings.Profile,
		LinkRefresh:      linkRefresh,
	}, nil
}

// refreshLinks re-runs link-remote (on_unpushed=continue: the branch of a new
// repository is not on origin yet, which link-remote warns about) when the
// workspace is linked. It returns nil for a workspace that is not linked. A
// failure never undoes the add: it is reported in LinkRefresh.Error.
func (s *AddRepoService) refreshLinks(input domain.AddRepoInput, root domain.RegistryRecord, packages []domain.RegistryRecord, added []string) *domain.LinkRefresh {
	if s.links == nil || !workspaceIsLinked(root, packages) {
		return nil
	}
	if input.NoRelink {
		return skippedLinkRefresh(root.Name, "the managed blocks do not cover "+strings.Join(added, ", ")+" ")
	}
	return refreshManagedBlocks(s.links, root.Name, len(packages))
}

// workspaceIsLinked reports whether a worktree of the workspace holds a managed
// block written by link-remote for it.
func workspaceIsLinked(root domain.RegistryRecord, packages []domain.RegistryRecord) bool {
	paths := []string{root.Path}
	for _, pkg := range packages {
		paths = append(paths, pkg.Path)
	}
	return len(linkedPubspecs(root.Name, paths...)) > 0
}

// skippedLinkRefresh is the report of a refresh that --no-relink (relink=false) turned off.
func skippedLinkRefresh(workspace, what string) *domain.LinkRefresh {
	return &domain.LinkRefresh{
		Repos: []domain.LinkRefreshRepo{},
		Warnings: []string{"Relink skipped (--no-relink): " + what + "until `flutree link-remote " + workspace + "` runs again; " +
			"CI resolves the siblings from the managed blocks as they were."},
	}
}

// refreshManagedBlocks brings the managed blocks of a linked workspace up to
// date with its current members: link-remote runs again with its defaults (and
// the matching profile's), never asking, and continues past a branch that is
// not on origin yet. A workspace left without packages has nothing to link, so
// its root block is taken out instead. Any failure is returned in Error.
func refreshManagedBlocks(links LinkRefresher, workspace string, packages int) *domain.LinkRefresh {
	out := &domain.LinkRefresh{Repos: []domain.LinkRefreshRepo{}}
	if packages == 0 {
		res, err := links.Unlink(domain.UnlinkRemoteInput{Name: workspace, Offline: true})
		if err != nil {
			out.Error = linkErrorText(err)
			return out
		}
		out.Applied = res.Unlinked
		out.Warnings = res.Warnings
		for _, f := range res.Files {
			out.Repos = append(out.Repos, domain.LinkRefreshRepo{Repo: f.Repo, Status: f.Status, Entries: []domain.LinkRemoteEntry{}})
		}
		return out
	}
	res, err := links.Run(domain.LinkRemoteInput{Name: workspace, OnUnpushed: domain.UnpushedContinue, NonInteractive: true})
	if err != nil {
		out.Error = linkErrorText(err)
		return out
	}
	out.Applied = res.Applied
	out.Warnings = res.Warnings
	for _, r := range res.Repos {
		entries := r.Entries
		if entries == nil {
			entries = []domain.LinkRemoteEntry{}
		}
		out.Repos = append(out.Repos, domain.LinkRefreshRepo{Repo: r.Repo, Status: r.Status, Entries: entries})
	}
	return out
}

// linkErrorText is the message of a failed refresh with its hint.
func linkErrorText(err error) string {
	var appErr *domain.AppError
	if errors.As(err, &appErr) && strings.TrimSpace(appErr.Hint) != "" {
		return appErr.Message + " " + strings.TrimSpace(appErr.Hint)
	}
	return err.Error()
}

func (s *AddRepoService) buildRuntimeContext(input AddRepoSelectionContextInput) (addRepoRuntimeContext, error) {
	workspaceName := strings.TrimSpace(input.WorkspaceName)
	if workspaceName == "" {
		return addRepoRuntimeContext{}, domain.NewError(domain.CategoryInput, 2, "Missing workspace name.", "Usage: flutree add-repo <workspace> --repo <selector>", nil)
	}

	records, err := s.registry.ListRecords()
	if err != nil {
		return addRepoRuntimeContext{}, err
	}

	rootRecord, ok := findRecordByName(records, workspaceName)
	if !ok {
		return addRepoRuntimeContext{}, domain.NewError(domain.CategoryPrecondition, 3, "Managed workspace '"+workspaceName+"' was not found in registry.", "Run `flutree list` to inspect managed entries.", nil)
	}
	if _, isPackage := splitPackageRecordName(rootRecord.Name); isPackage {
		return addRepoRuntimeContext{}, domain.NewError(domain.CategoryInput, 2, "Add-repo requires root workspace name.", "Use root workspace name shown by `flutree list`.", nil)
	}

	containerPath, removeContainer, err := completionContainerPath(rootRecord)
	if err != nil {
		return addRepoRuntimeContext{}, err
	}
	if !removeContainer {
		return addRepoRuntimeContext{}, domain.NewError(domain.CategoryPrecondition, 3, "Unable to determine workspace container path.", "Expected root worktree path in '<container>/root/<repository>'.", nil)
	}

	discovered, err := s.git.DiscoverFlutterRepos(input.ExecutionScope)
	if err != nil {
		return addRepoRuntimeContext{}, err
	}

	_, ok = findRepoBySelector(discovered, rootRecord.RepoRoot)
	if !ok {
		return addRepoRuntimeContext{}, domain.NewError(domain.CategoryPrecondition, 3, "Root repository is not discoverable in provided scope.", "Scope: "+input.ExecutionScope, nil)
	}

	existingPackages := workspacePackageRecords(rootRecord.Name, records)

	candidates := []domain.DiscoveredFlutterRepo{}
	for _, repo := range discovered {
		if isAttached(repo, rootRecord, existingPackages) {
			continue
		}
		candidates = append(candidates, repo)
	}
	if len(candidates) == 0 && !input.AllowNoCandidates {
		return addRepoRuntimeContext{}, domain.NewError(domain.CategoryPrecondition, 3, "No additional repositories available to attach.", "All discoverable repositories are already attached.", nil)
	}
	sort.Slice(candidates, func(i, j int) bool {
		if candidates[i].Name != candidates[j].Name {
			return candidates[i].Name < candidates[j].Name
		}
		if candidates[i].RepoRoot != candidates[j].RepoRoot {
			return candidates[i].RepoRoot < candidates[j].RepoRoot
		}
		return candidates[i].Subpath < candidates[j].Subpath
	})

	return addRepoRuntimeContext{
		rootRecord:       rootRecord,
		containerPath:    containerPath,
		existingPackages: existingPackages,
		candidates:       candidates,
	}, nil
}

func (s *AddRepoService) resolveSyncPolicy(input domain.AddRepoInput) (bool, error) {
	policy := input.SyncPolicy
	if policy == "" {
		policy = domain.AddRepoSyncAuto
	}
	switch policy {
	case domain.AddRepoSyncAlways:
		return true, nil
	case domain.AddRepoSyncNever:
		return false, nil
	case domain.AddRepoSyncAuto:
		if input.NonInteractive {
			return false, nil
		}
		confirmSync, err := s.prompt.Confirm(
			"Update local branches from origin before creating attached worktrees?",
			false,
			false,
		)
		if err != nil {
			return false, err
		}
		return confirmSync, nil
	default:
		return false, domain.NewError(domain.CategoryInput, 2, "Unknown add-repo sync policy.", "Use auto|always|never.", nil)
	}
}

func (s *AddRepoService) resolvePackageBranching(input domain.AddRepoInput, repo domain.DiscoveredFlutterRepo, rootBranch string, hasExplicitPackageBase bool, filePackageBase map[string]string, profilePackageBase ...map[string]string) (string, string, error) {
	branch := strings.TrimSpace(input.PackageBranchSource[repo.Name])
	if branch == "" {
		branch = strings.TrimSpace(input.PackageBranchSource[repo.RepoRoot])
	}
	if branch == "" {
		if !input.NonInteractive && !hasExplicitPackageBase {
			resolved, err := s.prompt.AskText("Target branch for package '"+repo.Name+"'", rootBranch, false)
			if err != nil {
				return "", "", err
			}
			branch = resolved
		} else {
			branch = rootBranch
		}
	}

	base := strings.TrimSpace(input.PackageBaseBranch[repo.Name])
	if base == "" {
		base = strings.TrimSpace(input.PackageBaseBranch[repo.RepoRoot])
	}
	if base == "" {
		// An explicit value wins; then the project's package_base.
		if fromFile, ok := lookupPackageBase(filePackageBase, repo); ok {
			base = strings.TrimSpace(fromFile)
		} else if len(profilePackageBase) > 0 {
			if fromProfile, ok := lookupPackageBase(profilePackageBase[0], repo); ok {
				base = strings.TrimSpace(fromProfile)
			}
		}
	}
	if base == "" {
		switch {
		case hasExplicitPackageBase:
			base = "main"
		case input.NonInteractive:
			base = "main"
		default:
			resolved, err := s.prompt.AskText("Base branch for package '"+repo.Name+"'", "main", false)
			if err != nil {
				return "", "", err
			}
			base = resolved
		}
	}

	return branch, base, nil
}

func workspacePackageRecords(rootName string, records []domain.RegistryRecord) []domain.RegistryRecord {
	prefix := rootName + "__pkg__"
	out := []domain.RegistryRecord{}
	for _, record := range records {
		if strings.HasPrefix(record.Name, prefix) {
			out = append(out, record)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

func readPackageNameFromWorktree(repoPath string) string {
	pubspecPath := filepath.Join(repoPath, "pubspec.yaml")
	content, err := os.ReadFile(pubspecPath)
	if err != nil {
		return filepath.Base(repoPath)
	}
	for _, rawLine := range strings.Split(string(content), "\n") {
		line := strings.TrimSpace(rawLine)
		if line == "" || strings.HasPrefix(line, "#") || !strings.HasPrefix(line, "name:") {
			continue
		}
		token := strings.TrimSpace(strings.TrimPrefix(line, "name:"))
		token = strings.Trim(token, "\"'")
		if token != "" {
			return token
		}
	}
	return filepath.Base(repoPath)
}

func updateWorkspaceIfExists(workspacePath, rootPath string, packages []domain.PlannedWorktree, containerPath string) error {
	if _, err := os.Stat(workspacePath); err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}

	rootPlan := domain.PlannedWorktree{Path: rootPath}
	folders := buildWorkspaceFolders(rootPlan, packages, containerPath)
	return writeWorkspace(workspacePath, folders)
}

// isAttached reports whether a discovered repository (or one of the packages of
// a repository without a root pubspec.yaml) is the root of the workspace or is
// already part of it. The packages of a repository that holds several are
// attached one by one, so one that is not yet a member stays a candidate.
func isAttached(repo domain.DiscoveredFlutterRepo, root domain.RegistryRecord, existing []domain.RegistryRecord) bool {
	key := filepath.Clean(repo.RepoRoot)
	if key == filepath.Clean(root.RepoRoot) {
		return true
	}
	for _, rec := range existing {
		if filepath.Clean(rec.RepoRoot) != key {
			continue
		}
		if repo.Subpath == "" || len(rec.Subpaths) == 0 {
			return true
		}
		for _, sub := range rec.Subpaths {
			if sub == repo.Subpath {
				return true
			}
		}
	}
	return false
}

// attachedMember returns "<repo>:<subpath>" when selector names a package that is
// already a member of the workspace ("" otherwise).
func attachedMember(existing []domain.RegistryRecord, selector string) string {
	base, rawSub := domain.SplitRepoSelector(selector)
	sub, ok := domain.CleanSubpath(rawSub)
	if rawSub == "" || !ok {
		return ""
	}
	for _, rec := range existing {
		if !repoNamed(domain.DiscoveredFlutterRepo{Name: filepath.Base(rec.RepoRoot), RepoRoot: rec.RepoRoot}, base) {
			continue
		}
		for _, have := range rec.Subpaths {
			if have == sub {
				return filepath.Base(rec.RepoRoot) + ":" + sub
			}
		}
	}
	return ""
}

// repoExtension adds packages to a repository that already has a worktree in the
// workspace.
type repoExtension struct {
	record  domain.RegistryRecord
	members []domain.RepoPackage
}

// existingMemberRecord finds the record of the worktree that already holds repo
// (a repository whose packages live in subfolders).
func existingMemberRecord(existing []domain.RegistryRecord, repo domain.DiscoveredFlutterRepo) (domain.RegistryRecord, bool) {
	if len(repo.Members) == 0 {
		return domain.RegistryRecord{}, false
	}
	for _, rec := range existing {
		if filepath.Clean(rec.RepoRoot) == filepath.Clean(repo.RepoRoot) && len(rec.Subpaths) > 0 {
			return rec, true
		}
	}
	return domain.RegistryRecord{}, false
}

// apply returns the record with the new members, after checking that each exists
// in the worktree (the branch may predate a package that is in the source folder).
func (e repoExtension) apply() (domain.RegistryRecord, error) {
	if err := missingMembers(e.record.Path, e.members); err != nil {
		return domain.RegistryRecord{}, err
	}
	updated := e.record
	updated.Subpaths = append([]string(nil), e.record.Subpaths...)
	for _, m := range e.members {
		updated.Subpaths = append(updated.Subpaths, m.Subpath)
	}
	sort.Strings(updated.Subpaths)
	return updated, nil
}

// missingMembers fails when a selected package has no pubspec.yaml in the
// worktree: the branch it was created from does not have it (it may exist only
// in the source folder, uncommitted).
func missingMembers(worktree string, members []domain.RepoPackage) error {
	for _, m := range members {
		if _, err := os.Stat(filepath.Join(worktree, filepath.FromSlash(m.Subpath), "pubspec.yaml")); err != nil {
			return domain.NewError(domain.CategoryPrecondition, 3,
				"Package '"+m.Subpath+"' is not in the worktree "+worktree+".",
				"The branch the worktree was created from has no "+m.Subpath+"/pubspec.yaml (it may exist only uncommitted in the source repository). Commit it, or pick another base branch.", err)
		}
	}
	return nil
}

// plannedFromRecord rebuilds the planned worktree of a registered package
// worktree: the package at its root, or the members it holds in subfolders.
func plannedFromRecord(rec domain.RegistryRecord) domain.PlannedWorktree {
	repo := domain.DiscoveredFlutterRepo{Name: filepath.Base(rec.Path), RepoRoot: rec.RepoRoot}
	if len(rec.Subpaths) == 0 {
		repo.PackageName = readPackageNameFromWorktree(rec.Path)
	}
	for _, sub := range rec.Subpaths {
		repo.Members = append(repo.Members, domain.RepoPackage{Name: readPackageNameFromWorktree(filepath.Join(rec.Path, filepath.FromSlash(sub))), Subpath: sub})
	}
	domain.SortRepoPackages(repo.Members)
	return domain.PlannedWorktree{Repo: repo, Role: "package", Path: rec.Path, Branch: rec.Branch, BaseBranch: rec.BaseBranch}
}
