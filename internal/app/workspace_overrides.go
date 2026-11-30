package app

import (
	"os"
	"path/filepath"

	"github.com/EndersonPro/flutree/internal/domain"
)

// regenerateOverrideFiles is THE function that writes the pubspec overrides of
// a workspace: the root override file (and its local git exclude) and the file
// of every package worktree. create, add-repo, remove-repo, sync, link-remote
// and unlink-remote all call it, so the same workspace state always gives the
// same bytes, whether or not the workspace was ever linked (decision A2): a
// package's file carries path overrides to every sibling workspace package in
// its resolved graph from create on, plus the entries it already held (the
// package's own committed overrides stay, see mergeOverrides). extraFor, used
// only while a workspace is linked, supplies per worktree the swaps of packages
// that are not workspace members; it is nil otherwise.
func regenerateOverrideFiles(git interface{ EnsureLocalExclude(string, string) error }, rootPath, rootRepoRoot string, packages []domain.PlannedWorktree, extraFor func(dir string) overrideSet) ([]domain.PackageOverrideResult, error) {
	var rootExtra overrideSet
	if extraFor != nil {
		rootExtra = extraFor(rootPath)
	}
	if err := writeOverrideFile(filepath.Join(rootPath, overrideFileName), rootPath, rootRepoRoot, packages, rootExtra); err != nil {
		return nil, domain.NewError(domain.CategoryPersistence, 5, "Failed to update pubspec_overrides.yaml.", err.Error(), err)
	}
	if err := git.EnsureLocalExclude(rootPath, overrideExcludePattern); err != nil {
		return nil, domain.NewError(domain.CategoryPersistence, 5, "Failed to ignore pubspec_overrides.yaml in .git/info/exclude.", err.Error(), err)
	}
	results, err := writePackageOverridesWith(git, packages, extraFor)
	if err != nil {
		return nil, domain.NewError(domain.CategoryPersistence, 5, "Failed to update package pubspec_overrides.yaml.", err.Error(), err)
	}
	return results, nil
}

// regenerateWorkspaceOverrides rewrites the pubspec overrides of a workspace
// from its current members through regenerateOverrideFiles, and refreshes the
// .code-workspace file when one exists in containerPath. It returns the
// per-package results and wraps every failure in a persistence error, leaving
// any rollback to the caller.
func regenerateWorkspaceOverrides(git interface{ EnsureLocalExclude(string, string) error }, rootRecord domain.RegistryRecord, packages []domain.RegistryRecord, containerPath string) ([]domain.PackageOverrideResult, error) {
	overridePackages := make([]domain.PlannedWorktree, 0, len(packages))
	for _, pkg := range packages {
		overridePackages = append(overridePackages, plannedFromRecord(pkg))
	}
	results, err := regenerateOverrideFiles(git, rootRecord.Path, rootRecord.RepoRoot, overridePackages, nil)
	if err != nil {
		return nil, err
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

// forgetRemovedOverrides drops, from the pubspec_overrides.yaml of the root and
// of every remaining package, the path entries that point into removedPath (the
// worktree of a repository that leaves the workspace). regenerateWorkspaceOverrides
// keeps what an override file already holds, so without this the removed
// package would stay in it. An entry that points anywhere else is the user's and
// stays; a package file that ends up empty is deleted (a package that needs no
// entry has no file).
func forgetRemovedOverrides(root domain.RegistryRecord, remaining []domain.RegistryRecord, removedPath string) error {
	dirs := []string{root.Path}
	for _, rec := range remaining {
		if len(rec.Subpaths) == 0 {
			dirs = append(dirs, rec.Path)
			continue
		}
		for _, sub := range rec.Subpaths {
			dirs = append(dirs, filepath.Join(rec.Path, filepath.FromSlash(sub)))
		}
	}
	removedPath = filepath.Clean(removedPath)
	for i, dir := range dirs {
		file := filepath.Join(dir, overrideFileName)
		set, err := readOverridesSection(file)
		if err != nil {
			return domain.NewError(domain.CategoryPersistence, 5, "Failed to read pubspec_overrides.yaml.", file, err)
		}
		dropped := false
		for name, spec := range set {
			path, ok := pathSpec(spec)
			if !ok {
				continue
			}
			target := path
			if !filepath.IsAbs(target) {
				target = filepath.Join(dir, filepath.FromSlash(path))
			}
			if rel, err := filepath.Rel(removedPath, filepath.Clean(target)); err == nil && !isOutside(rel) {
				delete(set, name)
				dropped = true
			}
		}
		if !dropped {
			continue
		}
		if len(set) == 0 && i > 0 {
			if err := os.Remove(file); err != nil && !os.IsNotExist(err) {
				return domain.NewError(domain.CategoryPersistence, 5, "Failed to update pubspec_overrides.yaml.", file, err)
			}
			continue
		}
		content, err := formatOverrides(set)
		if err == nil {
			err = writeIfChanged(file, content)
		}
		if err != nil {
			return domain.NewError(domain.CategoryPersistence, 5, "Failed to update pubspec_overrides.yaml.", file, err)
		}
	}
	return nil
}
