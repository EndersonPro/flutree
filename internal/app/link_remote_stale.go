package app

import (
	"os"
	"sort"

	"github.com/EndersonPro/flutree/internal/domain"
)

// originURLPort is the optional git capability that matches a block override to
// the worktree it points to. Without it nothing can be matched and nothing is
// reported stale.
type originURLPort interface {
	OriginURL(repoRoot string) (string, error)
}

// branchPort reads the real branch checked out in a worktree.
type branchPort interface {
	CurrentBranch(repoRoot string) (string, error)
}

// staleOverrides compares the ref of every override of the managed blocks of
// workspace ws, in the given pubspec.yaml files, with the branch actually
// checked out in the worktree whose origin the override points to (matched by
// origin URL among worktrees). An override whose worktree cannot be found, or
// whose HEAD is detached, is not reported: it cannot be judged. Read-only.
func staleOverrides(git any, ws string, pubspecs, worktrees []string) []domain.StaleOverride {
	origins, ok := git.(originURLPort)
	branches, ok2 := git.(branchPort)
	if !ok || !ok2 {
		return []domain.StaleOverride{}
	}
	byURL := map[string]string{} // normalized origin URL -> worktree path
	for _, dir := range worktrees {
		url, err := origins.OriginURL(dir)
		if err != nil {
			continue
		}
		if _, seen := byURL[normalizeRemote(url)]; !seen {
			byURL[normalizeRemote(url)] = dir
		}
	}
	current := map[string]string{}
	stale := []domain.StaleOverride{}
	for _, file := range pubspecs {
		raw, err := os.ReadFile(file)
		if err != nil {
			continue
		}
		for _, e := range blockEntries(string(raw), ws) {
			dir, found := byURL[normalizeRemote(e.URL)]
			if !found {
				continue
			}
			branch, seen := current[dir]
			if !seen {
				if branch, err = branches.CurrentBranch(dir); err != nil {
					continue
				}
				current[dir] = branch
			}
			if branch == "" || branch == e.Ref {
				continue
			}
			stale = append(stale, domain.StaleOverride{File: file, Package: e.Package, Ref: e.Ref, Branch: branch})
		}
	}
	sort.SliceStable(stale, func(i, j int) bool {
		if stale[i].File != stale[j].File {
			return stale[i].File < stale[j].File
		}
		return stale[i].Package < stale[j].Package
	})
	return stale
}
