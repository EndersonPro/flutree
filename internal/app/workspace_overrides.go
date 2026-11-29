package app

import (
	"path/filepath"

	"github.com/EndersonPro/flutree/internal/domain"
)

// regenerateWorkspaceOverrides rewrites the pubspec overrides of a workspace
// from its current members: the root override file (and its local git exclude),
// the override file of every package worktree, and the .code-workspace file when
// one exists in containerPath. add-repo uses it today; remove-repo and sync use
// it to refresh the overrides after the member set or a pubspec changes. It
// returns the per-package results and wraps every failure in a persistence
// error, leaving any rollback to the caller.
func regenerateWorkspaceOverrides(git interface{ EnsureLocalExclude(string, string) error }, rootRecord domain.RegistryRecord, packages []domain.RegistryRecord, containerPath string) ([]domain.PackageOverrideResult, error) {
	overridePackages := make([]domain.PlannedWorktree, 0, len(packages))
	for _, pkg := range packages {
		overridePackages = append(overridePackages, plannedFromRecord(pkg))
	}

	overridePath := filepath.Join(rootRecord.Path, overrideFileName)
	if err := writeOverrideFile(overridePath, rootRecord.Path, rootRecord.RepoRoot, overridePackages); err != nil {
		return nil, domain.NewError(domain.CategoryPersistence, 5, "Failed to update pubspec_overrides.yaml.", err.Error(), err)
	}
	if err := git.EnsureLocalExclude(rootRecord.Path, overrideExcludePattern); err != nil {
		return nil, domain.NewError(domain.CategoryPersistence, 5, "Failed to ignore pubspec_overrides.yaml in .git/info/exclude.", err.Error(), err)
	}

	results, err := writePackageOverrides(git, overridePackages)
	if err != nil {
		return nil, domain.NewError(domain.CategoryPersistence, 5, "Failed to update package pubspec_overrides.yaml.", err.Error(), err)
	}

	workspacePackages := make([]domain.PlannedWorktree, 0, len(packages))
	for _, pkg := range packages {
		workspacePackages = append(workspacePackages, domain.PlannedWorktree{Path: pkg.Path})
	}
	workspacePath := filepath.Join(containerPath, rootRecord.Name+".code-workspace")
	if err := updateWorkspaceIfExists(workspacePath, rootRecord.Path, workspacePackages, containerPath); err != nil {
		return nil, domain.NewError(domain.CategoryPersistence, 5, "Failed to update VSCode workspace file.", workspacePath, err)
	}
	return results, nil
}
