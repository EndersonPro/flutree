package app

import (
	"path/filepath"
	"strings"

	"github.com/EndersonPro/flutree/internal/domain"
)

// ownedFiles lists the files flutree itself writes into a new worktree and
// therefore never reports as dirty: the generated pubspec_overrides.yaml (also
// excluded through .git/info/exclude) and the root files it copies over.
func ownedFiles(sourceRoot string, rootFiles []string) []string {
	owned := []string{overrideFileName}
	for _, f := range resolveRootFilesToCopy(sourceRoot, rootFiles) {
		owned = append(owned, filepath.Base(f))
	}
	return owned
}

// postCreateDirty runs `git status --porcelain` in every new worktree and
// returns the worktrees that still show something besides the files flutree
// owns. A failed status check is not a finding: it is skipped.
func postCreateDirty(git GitPort, targets []sdkTarget) []domain.PostCreateDirty {
	port, ok := git.(WorktreeStatusPort)
	if !ok {
		return nil
	}
	var out []domain.PostCreateDirty
	for _, target := range targets {
		entries, err := port.StatusEntries(target.path)
		if err != nil {
			continue
		}
		owned := map[string]bool{}
		for _, f := range target.owned {
			owned[f] = true
		}
		files := []string{}
		for _, e := range entries {
			path := strings.TrimSuffix(e.Path, "/")
			if owned[path] {
				continue
			}
			files = append(files, e.Path)
		}
		if len(files) > 0 {
			out = append(out, domain.PostCreateDirty{Repo: target.repo, Path: target.path, Files: files})
		}
	}
	return out
}
