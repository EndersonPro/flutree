package app

import (
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/EndersonPro/flutree/internal/domain"
)

// RemoveRepoService takes one package repository out of a workspace: its
// worktree, its registry entry and its place in the pubspec overrides, the
// .code-workspace file and (when the workspace is linked) the managed blocks.
// The branch is never deleted.
type RemoveRepoService struct {
	git      GitPort
	registry RegistryPort
	prompt   PromptPort
	// links refreshes the managed blocks of a linked workspace; nil disables it.
	links LinkRefresher
}

func NewRemoveRepoService(git GitPort, registry RegistryPort, prompt PromptPort) *RemoveRepoService {
	return &RemoveRepoService{git: git, registry: registry, prompt: prompt}
}

// WithLinkRefresh makes remove-repo re-run link-remote when the workspace is
// linked, so the managed blocks stop naming the removed package.
func (s *RemoveRepoService) WithLinkRefresh(links LinkRefresher) *RemoveRepoService {
	s.links = links
	return s
}

func (s *RemoveRepoService) Run(input domain.RemoveRepoInput) (domain.RemoveRepoResult, error) {
	workspace := strings.TrimSpace(input.WorkspaceName)
	selector := strings.TrimSpace(input.Repo)
	if workspace == "" {
		return domain.RemoveRepoResult{}, domain.NewError(domain.CategoryInput, 2, "Missing workspace name.", "Usage: flutree remove-repo <workspace> --repo <selector>", nil)
	}
	if _, isPackage := splitPackageRecordName(workspace); isPackage {
		return domain.RemoveRepoResult{}, domain.NewError(domain.CategoryInput, 2, "Remove-repo requires root workspace name.", "Use root workspace name shown by `flutree list`.", nil)
	}
	if selector == "" {
		return domain.RemoveRepoResult{}, domain.NewError(domain.CategoryInput, 2, "Missing repository selector.", "Pass --repo <folder name, package name or path of a package repository of the workspace>.", nil)
	}

	records, err := s.registry.ListRecords()
	if err != nil {
		return domain.RemoveRepoResult{}, err
	}
	root, ok := findRecordByName(records, workspace)
	if !ok {
		return domain.RemoveRepoResult{}, domain.NewError(domain.CategoryPrecondition, 3, "Managed workspace '"+workspace+"' was not found in registry.", "Run `flutree list` to inspect managed entries.", nil)
	}
	container, hasContainer, err := completionContainerPath(root)
	if err != nil {
		return domain.RemoveRepoResult{}, err
	}
	if !hasContainer {
		return domain.RemoveRepoResult{}, domain.NewError(domain.CategoryPrecondition, 3, "Unable to determine workspace container path.", "Expected root worktree path in '<container>/root/<repository>'.", nil)
	}
	packages := workspacePackageRecords(root.Name, records)

	target, err := resolveRemoval(root, packages, selector)
	if err != nil {
		return domain.RemoveRepoResult{}, err
	}

	names := removedPackageNames(target)
	result := domain.RemoveRepoResult{
		Schema:        domain.RemoveRepoSchema,
		WorkspaceName: root.Name,
		Repo:          filepath.Base(target.RepoRoot),
		Name:          target.Name,
		Path:          target.Path,
		Branch:        target.Branch,
		Packages:      names,
		DryRun:        input.DryRun,
		BranchKept:    true,
		BranchCommand: "git branch -d " + target.Branch,
		BranchRepo:    target.RepoRoot,
		ContainerPath: container,
	}
	remaining := make([]domain.RegistryRecord, 0, len(packages))
	for _, pkg := range packages {
		if pkg.Name != target.Name {
			remaining = append(remaining, pkg)
		}
	}
	result.AgentDir, result.AgentDirReason = domain.AgentDirFor(container, root.Path, len(remaining) > 0)
	result.Warnings = append(result.Warnings, dependentWarnings(root, remaining, names)...)

	linked := s.links != nil && workspaceIsLinked(root, packages)
	report, risky := s.removalRisk(root.Name, target)
	if risky {
		result.AtRisk = []domain.WorktreeAtRisk{report}
	}

	if input.DryRun {
		result.RequiresForce = risky && !input.Force
		if linked {
			if input.NoRelink {
				result.Warnings = append(result.Warnings, "The workspace is linked and --no-relink is set: the managed blocks keep naming "+result.Repo+" until `flutree link-remote "+root.Name+"` runs again.")
			} else {
				result.Warnings = append(result.Warnings, "The workspace is linked: link-remote runs again after the removal to refresh the managed blocks.")
			}
		}
		return result, nil
	}

	if risky && !input.Force {
		err := domain.RemoveRepoRefusal(result.Repo, result.AtRisk)
		err.Hint += describeAtRisk(result.AtRisk)
		return domain.RemoveRepoResult{}, err
	}

	message := "Remove repository '" + result.Repo + "' (branch " + target.Branch + ") from workspace '" + root.Name + "'? Its worktree " + target.Path + " is deleted; the branch is kept."
	confirmed, err := s.prompt.Confirm(message, input.NonInteractive, input.Yes)
	if err != nil {
		return domain.RemoveRepoResult{}, err
	}
	if !confirmed {
		return domain.RemoveRepoResult{}, domain.NewError(domain.CategoryInput, 2, "Removal cancelled by user.", "", nil)
	}

	// The worktree goes first: when git refuses, nothing else was touched.
	if folderExists(target.Path) {
		// The risk was checked above, so what is left (a managed block, or work the
		// user chose to lose with --force) may be deleted.
		if err := s.git.RemoveWorktree(target.RepoRoot, target.Path, true); err != nil {
			return domain.RemoveRepoResult{}, err
		}
	} else if outcome, why := (goneRecordRemover{git: s.git, registry: s.registry}).RemoveMetadata(target); outcome == fixFailed {
		result.Warnings = append(result.Warnings, "git still lists the worktree of "+result.Repo+": "+why)
	}
	result.Removed = true
	if packagesDir := filepath.Join(container, "packages"); filepath.Dir(target.Path) == packagesDir {
		_ = os.Remove(packagesDir) // only succeeds when empty
	}

	if _, err := s.registry.Remove(target.Name); err != nil {
		result.Errors = append(result.Errors, domain.RemoveRepoStepError{Step: "registry", Message: errorDetail(err)})
	}
	// Override files keep what they hold, so the removed package is forgotten first.
	forgetErr := forgetRemovedOverrides(root, remaining, target.Path)
	if forgetErr != nil {
		result.Errors = append(result.Errors, domain.RemoveRepoStepError{Step: "overrides", Message: errorDetail(forgetErr)})
	}
	// link-remote runs before the overrides are regenerated: they carry over the
	// entries of the managed blocks, which must stop naming the removed package first.
	if linked {
		if input.NoRelink {
			result.LinkRefresh = skippedLinkRefresh(root.Name, "the managed blocks still name "+result.Repo+" ")
		} else {
			result.LinkRefresh = refreshManagedBlocks(s.links, root.Name, len(remaining))
		}
		if result.LinkRefresh.Error != "" {
			result.Errors = append(result.Errors, domain.RemoveRepoStepError{Step: "link", Message: result.LinkRefresh.Error})
		}
	}
	if forgetErr == nil {
		if overrides, err := regenerateWorkspaceOverrides(s.git, root, remaining, container); err != nil {
			result.Errors = append(result.Errors, domain.RemoveRepoStepError{Step: "overrides", Message: errorDetail(err)})
		} else {
			result.OverridePath = filepath.Join(root.Path, overrideFileName)
			result.PackageOverrides = overrides
			// A root with no packages left needs no override file: drop the
			// empty one the regeneration wrote. A file with entries (the
			// user's own) is kept.
			if current, err := os.ReadFile(result.OverridePath); err == nil && string(current) == emptyOverrideContent {
				if err := os.Remove(result.OverridePath); err != nil && !os.IsNotExist(err) {
					result.Errors = append(result.Errors, domain.RemoveRepoStepError{Step: "overrides", Message: errorDetail(err)})
				} else {
					result.OverridePath = ""
				}
			}
		}
	}
	result.Partial = len(result.Errors) > 0
	return result, nil
}

// resolveRemoval picks the package record the selector names. The root is
// refused (use complete), and so is one package of a repository that holds
// several: the repository is the unit that is removed.
func resolveRemoval(root domain.RegistryRecord, packages []domain.RegistryRecord, selector string) (domain.RegistryRecord, error) {
	if selectorNamesRoot(root, selector) {
		return domain.RegistryRecord{}, domain.NewError(domain.CategoryInput, 2,
			"'"+selector+"' is the root repository of workspace '"+root.Name+"'.",
			"The root cannot be removed on its own. To remove the whole workspace use `flutree complete "+root.Name+"`.", nil)
	}

	base, rawSub := domain.SplitRepoSelector(selector)
	var matches []domain.RegistryRecord
	var memberOf []domain.RegistryRecord
	for _, pkg := range packages {
		if rawSub != "" {
			// "<repo>:<subpath>": a member of a repository that holds several packages.
			if len(pkg.Subpaths) > 0 && recordNamed(pkg, base) {
				memberOf = append(memberOf, pkg)
			}
			continue
		}
		if recordNamed(pkg, selector) {
			matches = append(matches, pkg)
			continue
		}
		for _, sub := range pkg.Subpaths {
			if readPackageNameFromWorktree(filepath.Join(pkg.Path, filepath.FromSlash(sub))) == selector {
				memberOf = append(memberOf, pkg)
			}
		}
	}
	if len(matches) == 0 && len(memberOf) > 0 {
		repo := filepath.Base(memberOf[0].RepoRoot)
		return domain.RegistryRecord{}, domain.NewError(domain.CategoryInput, 2,
			"'"+selector+"' is one package of repository '"+repo+"', which has one worktree for all its packages.",
			"Removing a single package of a repository is not supported. Remove the whole repository with --repo "+repo+" (every package of it leaves the workspace).", nil)
	}
	switch len(matches) {
	case 1:
		return matches[0], nil
	case 0:
		return domain.RegistryRecord{}, domain.NewError(domain.CategoryInput, 2,
			"Unknown --repo selector: "+selector+".",
			"Packages of workspace '"+root.Name+"': "+strings.Join(removalCandidates(packages), ", ")+". Use a folder name, package name or path.", nil)
	default:
		var labels []string
		for _, m := range matches {
			labels = append(labels, m.RepoRoot)
		}
		return domain.RegistryRecord{}, domain.NewError(domain.CategoryInput, 2,
			"--repo selector '"+selector+"' matches more than one package: "+strings.Join(labels, ", ")+".", "Use the path of the repository.", nil)
	}
}

func removalCandidates(packages []domain.RegistryRecord) []string {
	names := make([]string, 0, len(packages))
	for _, pkg := range packages {
		names = append(names, filepath.Base(pkg.RepoRoot))
	}
	sort.Strings(names)
	if len(names) == 0 {
		return []string{"(none)"}
	}
	return names
}

// selectorNamesRoot reports whether selector names the root repository of the
// workspace by folder name, package name, registry name or path.
func selectorNamesRoot(root domain.RegistryRecord, selector string) bool {
	if selector == root.Name || selector == filepath.Base(root.RepoRoot) {
		return true
	}
	clean := filepath.Clean(selector)
	if clean == filepath.Clean(root.RepoRoot) || clean == filepath.Clean(root.Path) {
		return true
	}
	return folderExists(root.Path) && readPackageNameFromWorktree(root.Path) == selector
}

// recordNamed reports whether selector names the package repository of rec: its
// folder name, package name, registry name or a path to the repository or its
// worktree.
func recordNamed(rec domain.RegistryRecord, selector string) bool {
	if selector == rec.Name || selector == filepath.Base(rec.RepoRoot) {
		return true
	}
	clean := filepath.Clean(selector)
	if clean == filepath.Clean(rec.RepoRoot) || clean == filepath.Clean(rec.Path) {
		return true
	}
	return len(rec.Subpaths) == 0 && folderExists(rec.Path) && readPackageNameFromWorktree(rec.Path) == selector
}

// removedPackageNames lists the workspace packages that leave with rec: its
// package, or each member of a repository with packages in subfolders.
func removedPackageNames(rec domain.RegistryRecord) []string {
	if len(rec.Subpaths) == 0 {
		if folderExists(rec.Path) {
			return []string{readPackageNameFromWorktree(rec.Path)}
		}
		return []string{filepath.Base(rec.RepoRoot)}
	}
	names := make([]string, 0, len(rec.Subpaths))
	for _, sub := range rec.Subpaths {
		names = append(names, readPackageNameFromWorktree(filepath.Join(rec.Path, filepath.FromSlash(sub))))
	}
	sort.Strings(names)
	return names
}

// dependentWarnings names the packages of the workspace (root included) whose
// pubspec.yaml still declares a package that is being removed. It never blocks:
// the dependency stays and resolves from its declared source.
func dependentWarnings(root domain.RegistryRecord, remaining []domain.RegistryRecord, removed []string) []string {
	gone := map[string]bool{}
	for _, name := range removed {
		gone[name] = true
	}
	type holder struct{ label, dir string }
	holders := []holder{{label: filepath.Base(root.RepoRoot), dir: root.Path}}
	for _, pkg := range remaining {
		if len(pkg.Subpaths) == 0 {
			holders = append(holders, holder{label: filepath.Base(pkg.RepoRoot), dir: pkg.Path})
			continue
		}
		for _, sub := range pkg.Subpaths {
			holders = append(holders, holder{label: filepath.Base(pkg.RepoRoot) + ":" + sub, dir: filepath.Join(pkg.Path, filepath.FromSlash(sub))})
		}
	}
	var warnings []string
	for _, h := range holders {
		var uses []string
		for _, dep := range declaredDeps(filepath.Join(h.dir, "pubspec.yaml"), true) {
			if gone[dep.name] {
				uses = append(uses, dep.name)
			}
		}
		if len(uses) == 0 {
			continue
		}
		warnings = append(warnings, readPackageNameFromWorktree(h.dir)+" ("+h.label+") still depends on "+strings.Join(uses, ", ")+
			" in its pubspec.yaml: after the removal it resolves from the source it declares, not from this workspace.")
	}
	return warnings
}

// removalRisk reports what removing the worktree of target would lose: the
// uncommitted files (lost with the folder) and the commits on no origin ref
// (kept on the branch). A managed block that link-remote wrote is flutree's
// change, not the user's work: a worktree whose only change is that block is
// not at risk.
func (s *RemoveRepoService) removalRisk(workspace string, target domain.RegistryRecord) (domain.WorktreeAtRisk, bool) {
	if !folderExists(target.Path) {
		return domain.WorktreeAtRisk{}, false
	}
	dirty, err := s.git.IsDirty(target.Path)
	if err != nil {
		dirty = true // unknown: treat as at risk rather than lose work
	}
	report, risky := NewCompleteService(s.git, s.registry, s.prompt).worktreeAtRisk(target, dirty)
	if !risky || report.DirtyCount == 0 || report.DirtyCount != len(report.DirtyFiles) {
		return report, risky
	}
	kept := report.DirtyFiles[:0:0]
	for _, file := range report.DirtyFiles {
		if !s.onlyManagedBlock(workspace, target.Path, file) {
			kept = append(kept, file)
		}
	}
	report.DirtyFiles = kept
	report.DirtyCount = len(kept)
	return report, report.DirtyCount > 0 || report.UnpushedCommits > 0
}

// onlyManagedBlock reports whether file differs from HEAD only by the managed
// block link-remote wrote for workspace.
func (s *RemoveRepoService) onlyManagedBlock(workspace, worktree, file string) bool {
	if filepath.Base(file) != "pubspec.yaml" {
		return false
	}
	port, ok := s.git.(WorktreeStatusPort)
	if !ok {
		return false
	}
	head, found, err := port.HeadFile(worktree, file)
	if err != nil || !found {
		return false
	}
	current, err := os.ReadFile(filepath.Join(worktree, filepath.FromSlash(file)))
	if err != nil {
		return false
	}
	stripped, _, err := stripManagedBlock(string(current), workspace, nil)
	return err == nil && stripped != string(current) && stripped == head
}
