package app

import (
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/EndersonPro/flutree/internal/domain"
)

// unregisteredScanner finds the folders under the workspaces root that the
// registry does not know and classifies them:
//
//   - live_worktree: a git worktree of a known source repository;
//   - dead_git: a checkout whose git metadata is gone;
//   - empty_or_non_git: an empty or plain folder (or a symlink, which is only
//     ever listed and removed as a link, never followed);
//   - foreign_git: a healthy checkout whose owning repository cannot be
//     resolved at all.
//
// A live worktree of a repository the registry does not know is still a
// live_worktree: its owner is resolved from the gitdir its `.git` file points
// to (owner_from_gitdir=true) and git itself confirms it lists the folder.
//
// It looks at <root>/<workspace>/root/*, <root>/<workspace>/packages/* and at a
// workspace folder that has neither (a legacy layout or an empty folder).
type unregisteredScanner struct {
	git     GitPort
	root    string
	records []domain.RegistryRecord
	bases   baseResolver

	owners map[string][]domain.GitWorktreeEntry
}

func newUnregisteredScanner(git GitPort, root string, records []domain.RegistryRecord, bases baseResolver) *unregisteredScanner {
	return &unregisteredScanner{git: git, root: filepath.Clean(root), records: records, bases: bases, owners: map[string][]domain.GitWorktreeEntry{}}
}

// maxFilesCounted bounds the walk that counts the files of a plain folder.
const maxFilesCounted = 10000

func (sc *unregisteredScanner) scan() []domain.UnregisteredEntry {
	if sc.root == "" || sc.root == "." {
		return nil
	}
	known := map[string]bool{}
	for _, rec := range sc.records {
		known[canonicalLoose(rec.Path)] = true
	}
	containsKnown := func(dir string) bool {
		prefix := canonicalLoose(dir) + string(filepath.Separator)
		for path := range known {
			if strings.HasPrefix(path, prefix) {
				return true
			}
		}
		return false
	}

	top, err := os.ReadDir(sc.root)
	if err != nil {
		return nil
	}
	var paths []string
	for _, ws := range top {
		if strings.HasPrefix(ws.Name(), ".") {
			continue
		}
		container := filepath.Join(sc.root, ws.Name())
		info, err := os.Lstat(container)
		if err != nil {
			continue
		}
		if info.Mode()&os.ModeSymlink != 0 {
			if !known[canonicalLoose(container)] {
				paths = append(paths, container)
			}
			continue
		}
		if !info.IsDir() {
			continue
		}
		found := 0
		for _, sub := range []string{"root", "packages"} {
			subDir := filepath.Join(container, sub)
			subInfo, err := os.Lstat(subDir)
			if err != nil {
				continue
			}
			if subInfo.Mode()&os.ModeSymlink != 0 {
				found++
				if !known[canonicalLoose(subDir)] {
					paths = append(paths, subDir)
				}
				continue
			}
			if !subInfo.IsDir() {
				continue
			}
			children, err := os.ReadDir(subDir)
			if err != nil {
				continue
			}
			for _, child := range children {
				childPath := filepath.Join(subDir, child.Name())
				if !child.IsDir() && child.Type()&fs.ModeSymlink == 0 {
					continue
				}
				found++
				if !known[canonicalLoose(childPath)] {
					paths = append(paths, childPath)
				}
			}
		}
		if found == 0 && !containsKnown(container) && !known[canonicalLoose(container)] {
			paths = append(paths, container)
		}
	}
	sort.Strings(paths)
	out := make([]domain.UnregisteredEntry, 0, len(paths))
	for _, p := range paths {
		out = append(out, sc.classify(p))
	}
	return out
}

// knownRepoRoots are the source repositories of the registry, sorted.
func (sc *unregisteredScanner) knownRepoRoots() []string {
	return uniqueRepoRoots(sc.records)
}

// ownerOf returns the known source repository whose `git worktree list` has a
// linked worktree at path, or "".
func (sc *unregisteredScanner) ownerOf(path string) string {
	want := canonicalLoose(path)
	for _, repo := range sc.knownRepoRoots() {
		entries, cached := sc.owners[repo]
		if !cached {
			if folderExists(repo) {
				entries, _ = sc.git.ListWorktrees(repo)
			}
			sc.owners[repo] = entries
		}
		for i, e := range entries {
			if i > 0 && !e.IsBare && canonicalLoose(e.Path) == want {
				return repo
			}
		}
	}
	return ""
}

// ownerFromGitdir resolves the repository that owns the linked worktree at path
// from the gitdir its `.git` file points to, for a worktree of a repository the
// registry does not know. It only answers when that repository exists, is a git
// repository and its own `git worktree list` has this folder as a linked
// worktree, so a stale or forged `.git` file never makes a folder removable.
func (sc *unregisteredScanner) ownerFromGitdir(path string) string {
	repo := linkedWorktreeOwner(path)
	if repo == "" || !folderExists(repo) || sc.git.RevParseGitDir(repo) != nil {
		return ""
	}
	entries, err := sc.git.ListWorktrees(repo)
	if err != nil {
		return ""
	}
	want := canonicalLoose(path)
	for i, e := range entries {
		if i > 0 && !e.IsBare && canonicalLoose(e.Path) == want {
			return repo
		}
	}
	return ""
}

// linkedWorktreeOwner reads the `.git` file of a linked worktree
// ("gitdir: <common>/worktrees/<id>") and returns the repository that owns it:
// <repo> for <repo>/.git/worktrees/<id>, the bare repository itself otherwise.
// It returns "" when the file is missing, a directory or has another shape.
func linkedWorktreeOwner(path string) string {
	raw, err := os.ReadFile(filepath.Join(path, ".git"))
	if err != nil {
		return ""
	}
	gitdir, ok := strings.CutPrefix(strings.TrimSpace(string(raw)), "gitdir:")
	if !ok {
		return ""
	}
	gitdir = strings.TrimSpace(gitdir)
	if !filepath.IsAbs(gitdir) {
		gitdir = filepath.Join(path, gitdir)
	}
	gitdir = filepath.Clean(gitdir)
	common := filepath.Dir(filepath.Dir(gitdir)) // <common>/worktrees/<id> -> <common>
	if filepath.Base(filepath.Dir(gitdir)) != "worktrees" {
		return ""
	}
	if filepath.Base(common) == ".git" {
		return filepath.Dir(common)
	}
	return common
}

func (sc *unregisteredScanner) classify(path string) domain.UnregisteredEntry {
	rel, _ := filepath.Rel(sc.root, path)
	e := domain.UnregisteredEntry{
		Name: filepath.ToSlash(rel), Path: path, UnmergedCommits: 0, Removable: true,
	}
	info, err := os.Lstat(path)
	if err != nil {
		e.Kind, e.Safe = domain.UnregisteredEmptyOrNonGit, true
		return e
	}
	if info.Mode()&os.ModeSymlink != 0 {
		e.Kind, e.Symlink, e.Safe = domain.UnregisteredEmptyOrNonGit, true, true
		e.Warning = "symlink: only the link is removed, its target is never followed"
		return e
	}
	e.SizeBytes = dirSize(path)

	if _, err := os.Lstat(filepath.Join(path, ".git")); err != nil {
		files := countFiles(path)
		e.Kind, e.DirtyFiles, e.Dirty = domain.UnregisteredEmptyOrNonGit, files, files > 0
		e.Safe = files == 0
		if files > 0 {
			e.WouldLose = &domain.PruneLoss{UncommittedFiles: files}
		}
		return e
	}

	if sc.git.RevParseGitDir(path) != nil {
		sc.classifyDead(&e)
		return e
	}
	owner := sc.ownerOf(path)
	if owner == "" {
		if resolved := sc.ownerFromGitdir(path); resolved != "" {
			e.OwnerFromGitdir = true
			sc.classifyLive(&e, resolved)
			return e
		}
		e.Kind, e.Removable = domain.UnregisteredForeignGit, false
		e.UnmergedCommits = -1
		e.Warning = "git checkout whose owning repository cannot be resolved from its .git file; flutree never removes it, use git in its own repository"
		return e
	}
	sc.classifyLive(&e, owner)
	return e
}

// classifyLive probes a worktree of a known source repository with the same
// facts prune uses for registered ones: uncommitted files and commits that are
// not in the base. A worktree whose base cannot be compared is never safe.
func (sc *unregisteredScanner) classifyLive(e *domain.UnregisteredEntry, owner string) {
	e.Kind, e.RepoRoot = domain.UnregisteredLiveWorktree, owner
	branch, _ := sc.git.CurrentBranch(e.Path)
	e.Branch = branch
	wt := domain.PruneWorktree{Name: e.Name, Role: "unregistered", Path: e.Path, RepoRoot: owner, Branch: branch}
	probeWorktree(sc.git, sc.bases, &wt, domain.RegistryRecord{Name: e.Name, Branch: branch, Path: e.Path, RepoRoot: owner})
	e.Dirty, e.DirtyFiles, e.UnmergedCommits = wt.Dirty, wt.DirtyFiles, wt.UnmergedCommits
	e.BaseBranch, e.BaseInferred, e.BaseSource = wt.BaseBranch, wt.BaseInferred, wt.BaseSource
	e.BaseAmbiguous, e.BaseCandidates = wt.BaseAmbiguous, wt.BaseCandidates
	unverified := worktreeUnverified(wt)
	e.Safe = !wt.Dirty && wt.UnmergedCommits == 0 && !unverified
	if unverified {
		e.Warning = "cannot verify unpushed work: no base branch could be compared"
		if wt.BaseAmbiguous {
			e.Warning = "cannot verify unpushed work: " + wt.Warning
		}
	} else if wt.BaseAmbiguous {
		e.Warning = wt.Warning
	}
	if !e.Safe {
		loss := &domain.PruneLoss{UncommittedFiles: e.DirtyFiles}
		if unverified {
			loss.Unverified = 1
		} else if e.UnmergedCommits > 0 {
			loss.UnmergedCommits = e.UnmergedCommits
		}
		e.WouldLose = loss
	}
}

// classifyDead handles a checkout whose git metadata is gone. Its uncommitted
// and unpushed work cannot be inspected, so it is never safe; the warning says
// whether its branch can still be found.
func (sc *unregisteredScanner) classifyDead(e *domain.UnregisteredEntry) {
	e.Kind, e.UnmergedCommits = domain.UnregisteredDeadGit, -1
	files := countFiles(e.Path)
	e.Dirty, e.DirtyFiles = files > 0, files
	e.RepoRoot = deadCheckoutSourceRepo(e.Path)
	if e.RepoRoot != "" && (!folderExists(e.RepoRoot) || sc.git.RevParseGitDir(e.RepoRoot) != nil) {
		e.RepoRoot = ""
	}
	e.Branch = sc.branchRememberedFor(e.Path)
	e.Warning = branchLossWarning(sc.git, e.RepoRoot, e.Branch)
	e.WouldLose = &domain.PruneLoss{UncommittedFiles: files, Unverified: 1}
}

// branchRememberedFor is the branch the registry remembers for the workspace
// folder that contains path (the root entry's, else any entry's), or "".
func (sc *unregisteredScanner) branchRememberedFor(path string) string {
	rel, err := filepath.Rel(sc.root, path)
	if err != nil {
		return ""
	}
	container := filepath.Join(sc.root, strings.SplitN(filepath.ToSlash(rel), "/", 2)[0])
	prefix := canonicalLoose(container) + string(filepath.Separator)
	fallback := ""
	for _, rec := range sc.records {
		if !strings.HasPrefix(canonicalLoose(rec.Path), prefix) || strings.TrimSpace(rec.Branch) == "" {
			continue
		}
		if _, isPackage := splitPackageRecordName(rec.Name); !isPackage {
			return rec.Branch
		}
		if fallback == "" {
			fallback = rec.Branch
		}
	}
	return fallback
}

// deadCheckoutSourceRepo reads the `.git` file of a linked worktree
// ("gitdir: <repo>/.git/worktrees/<id>") and returns <repo>, or "" when it is
// a directory, unreadable or has another shape.
func deadCheckoutSourceRepo(path string) string {
	raw, err := os.ReadFile(filepath.Join(path, ".git"))
	if err != nil {
		return ""
	}
	line := strings.TrimSpace(string(raw))
	gitdir, ok := strings.CutPrefix(line, "gitdir:")
	if !ok {
		return ""
	}
	gitdir = filepath.Clean(strings.TrimSpace(gitdir))
	marker := string(filepath.Separator) + ".git" + string(filepath.Separator) + "worktrees"
	if i := strings.Index(gitdir, marker); i > 0 {
		return gitdir[:i]
	}
	return ""
}

// branchLossWarning says why the unpushed work of a checkout without usable git
// metadata cannot be verified. It uses local refs only (no network): the branch
// is looked up locally and among the origin/* remote-tracking branches.
func branchLossWarning(git GitPort, repoRoot, branch string) string {
	const prefix = "cannot verify unpushed work: "
	branch = strings.TrimSpace(branch)
	switch {
	case branch == "":
		return prefix + "branch unknown (its git metadata is gone)"
	case repoRoot == "":
		return prefix + "source repository of branch " + branch + " unknown (its git metadata is gone)"
	}
	local, remote, err := git.ListBranches(repoRoot)
	if err != nil {
		return prefix + "branch " + branch + " could not be looked up: " + err.Error()
	}
	for _, name := range local {
		if name == branch {
			return prefix + "its git metadata is gone (branch " + branch + " exists in " + repoRoot + ", but this folder's own commits and files cannot be compared)"
		}
	}
	for _, name := range remote {
		if name == "origin/"+branch {
			return prefix + "its git metadata is gone (branch " + branch + " exists on origin, but this folder's own commits and files cannot be compared)"
		}
	}
	return prefix + "branch " + branch + " not found locally or on origin"
}

// countFiles counts the entries under root that are not directories, never
// following symlinks (a symlink counts as one file). It stops at maxFilesCounted.
func countFiles(root string) int {
	n := 0
	_ = filepath.WalkDir(root, func(_ string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if !d.IsDir() {
			n++
			if n >= maxFilesCounted {
				return fs.SkipAll
			}
		}
		return nil
	})
	return n
}
