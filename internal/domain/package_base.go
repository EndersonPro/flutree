package domain

import (
	"path/filepath"
	"strings"
)

// LooksLikePath reports whether a selector is a path (starts with ~ or . or
// contains a path separator; "/" counts on every OS, Windows accepts it too) rather than a repository name.
func LooksLikePath(selector string) bool {
	sel := strings.TrimSpace(selector)
	return strings.HasPrefix(sel, "~") || strings.HasPrefix(sel, ".") || strings.ContainsRune(sel, filepath.Separator) || strings.ContainsRune(sel, '/')
}

// ProjectSelector resolves a selector stored in a project section: a relative path
// (./x, ../x, a/b) is relative to the root repository, "~" expands to the home
// directory and names stay as they are.
func ProjectSelector(rootRepoRoot, selector string) string {
	sel := strings.TrimSpace(selector)
	if !LooksLikePath(sel) || strings.HasPrefix(sel, "~") || filepath.IsAbs(sel) {
		return sel
	}
	return filepath.Clean(filepath.Join(rootRepoRoot, sel))
}

// ResolvedPackageBase returns the project's package bases with path-like keys made
// absolute (relative to the root repository).
func (p *ProjectConfig) ResolvedPackageBase(rootRepoRoot string) map[string]string {
	if p == nil || len(p.PackageBase) == 0 {
		return nil
	}
	out := make(map[string]string, len(p.PackageBase))
	for key, branch := range p.PackageBase {
		out[ProjectSelector(rootRepoRoot, key)] = branch
	}
	return out
}

// ResolvedProfilePackageBase is ResolvedPackageBase for the matching profile.
func (p *ProjectConfig) ResolvedProfilePackageBase(rootRepoRoot string) map[string]string {
	bases := p.ProfilePackageBase()
	if len(bases) == 0 {
		return nil
	}
	out := make(map[string]string, len(bases))
	for key, branch := range bases {
		out[ProjectSelector(rootRepoRoot, key)] = branch
	}
	return out
}

// LookupPackageBase finds repo's base branch in a selector-keyed map: by folder
// name, package name or repository root, with path keys compared cleaned.
func LookupPackageBase(bases map[string]string, repo DiscoveredFlutterRepo) (string, bool) {
	for _, key := range []string{repo.Name, repo.PackageName, repo.RepoRoot} {
		if key == "" {
			continue
		}
		if v, ok := bases[key]; ok && strings.TrimSpace(v) != "" {
			return v, true
		}
	}
	for key, v := range bases {
		if LooksLikePath(key) && filepath.Clean(key) == filepath.Clean(repo.RepoRoot) && strings.TrimSpace(v) != "" {
			return v, true
		}
	}
	return "", false
}
