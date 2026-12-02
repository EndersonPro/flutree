package git

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/EndersonPro/flutree/internal/domain"
)

type Gateway struct{}

func (g *Gateway) EnsureRepo() (string, error) {
	out, err := g.run("", "rev-parse", "--show-toplevel")
	if err != nil {
		return "", err
	}
	repo := strings.TrimSpace(out)
	if _, statErr := os.Stat(repo); statErr != nil {
		return "", domain.NewError(domain.CategoryPrecondition, 3, "Git reported a repository root that does not exist.", repo, statErr)
	}
	return repo, nil
}

func (g *Gateway) ListWorktrees(repoRoot string) ([]domain.GitWorktreeEntry, error) {
	out, err := g.run(repoRoot, "worktree", "list", "--porcelain")
	if err != nil {
		return nil, err
	}
	return parseWorktrees(out), nil
}

func (g *Gateway) CreateWorktree(repoRoot, path, branch, baseBranch string) error {
	baseBranch, _ = g.resolveStartPoint(repoRoot, baseBranch)
	_, err := g.run(repoRoot, "worktree", "add", "-b", branch, path, baseBranch)
	return err
}

func (g *Gateway) CreateWorktreeNew(repoRoot, path, branch, startPoint string) error {
	startPoint, _ = g.resolveStartPoint(repoRoot, startPoint)
	if _, err := g.run(repoRoot, "worktree", "add", "--detach", path, startPoint); err != nil {
		return err
	}
	if _, err := g.run(path, "switch", "-c", branch); err != nil {
		_ = g.RemoveWorktree(repoRoot, path, true)
		return err
	}
	return nil
}

func (g *Gateway) CreateWorktreeExisting(repoRoot, path, branch string) error {
	_, err := g.run(repoRoot, "worktree", "add", path, branch)
	return err
}

func (g *Gateway) BranchExists(repoRoot, branch string) (bool, error) {
	branch = strings.TrimSpace(branch)
	if branch == "" {
		return false, domain.NewError(domain.CategoryInput, 2, "Target branch cannot be empty.", "Pass --branch or rely on the default branch contract.", nil)
	}

	cmd := exec.Command("git", "show-ref", "--verify", "--quiet", "refs/heads/"+branch)
	cmd.Dir = repoRoot
	err := cmd.Run()
	if err == nil {
		return true, nil
	}

	if exitErr, ok := err.(*exec.ExitError); ok && exitErr.ExitCode() == 1 {
		return false, nil
	}
	return false, domain.NewError(domain.CategoryGit, 1, "Failed to check local branch existence.", "Branch: "+branch, err)
}

// RemoteBranchExists reports whether branch exists on origin, fetching it when
// it does. It distinguishes three outcomes:
//
//   - the branch is on origin: true, nil (and refs/remotes/origin/<branch> is fresh);
//   - the remote answered and the branch is absent: false, nil;
//   - the remote could not be reached or refused the request (network, auth,
//     unknown host, a path that is not a repository): false and a typed
//     domain.AppError (errors.Is(err, domain.ErrFetchFailed)).
//
// A repository with no "origin" remote at all is not a network error: it keeps
// returning false, nil, as before.
func (g *Gateway) RemoteBranchExists(repoRoot, branch string) (bool, error) {
	branch = strings.TrimSpace(branch)
	if branch == "" {
		return false, domain.NewError(domain.CategoryInput, 2, "Target branch cannot be empty.", "Pass --branch or rely on the default branch contract.", nil)
	}

	found, err := g.fetchOrigin(repoRoot, branch)
	if errors.Is(err, errNoOrigin) {
		return false, nil
	}
	if err != nil || !found {
		return false, err
	}
	_, err = g.run(repoRoot, "rev-parse", "--verify", "--quiet", "refs/remotes/origin/"+branch)
	return err == nil, nil
}

// errNoOrigin reports that the repository has no remote named origin.
var errNoOrigin = errors.New("repository has no origin remote")

// fetchOrigin asks origin whether branch exists (git ls-remote --exit-code:
// exit 2 means "no such ref", any other failure means the remote could not be
// queried) and, when it does, fetches it with --prune.
//
// It returns found=false and a nil error when origin answered and the branch is
// absent, a typed fetch error when the remote could not be reached, and
// errNoOrigin when there is no origin remote.
func (g *Gateway) fetchOrigin(repoRoot, branch string) (bool, error) {
	found, remoteURL, err := g.lsRemoteHead(repoRoot, branch)
	if err != nil || !found {
		return false, err
	}
	if out, code, runErr := g.runExit(repoRoot, "fetch", "--prune", "origin", branch); code != 0 {
		return false, domain.NewFetchError(filepath.Base(repoRoot), "origin", remoteURL, strings.TrimSpace(out), runErr)
	}
	return true, nil
}

// lsRemoteHead asks origin whether refs/heads/<branch> exists, without fetching
// anything: found=false with a nil error means origin answered and the branch is
// absent; a typed fetch error means origin could not be queried; errNoOrigin
// means there is no origin remote.
func (g *Gateway) lsRemoteHead(repoRoot, branch string) (found bool, remoteURL string, err error) {
	return g.lsRemoteRef(repoRoot, "heads", branch)
}

// lsRemoteRef is lsRemoteHead for refs/<kind>/<name>, kind being heads or tags.
func (g *Gateway) lsRemoteRef(repoRoot, kind, name string) (found bool, remoteURL string, err error) {
	remoteURL, err = g.run(repoRoot, "remote", "get-url", "origin")
	if err != nil {
		return false, "", errNoOrigin
	}
	remoteURL = strings.TrimSpace(remoteURL)
	out, code, runErr := g.runExit(repoRoot, "ls-remote", "--exit-code", "--"+kind, "origin", "refs/"+kind+"/"+name)
	switch code {
	case 0:
		return true, remoteURL, nil
	case 2:
		return false, remoteURL, nil
	default:
		return false, remoteURL, domain.NewFetchError(filepath.Base(repoRoot), "origin", remoteURL, strings.TrimSpace(out), runErr)
	}
}

// RemoteHeadExists reports whether branch is a head of origin using
// `git ls-remote --heads` only (nothing is fetched). A remote that cannot be
// queried is a typed fetch error (errors.Is(err, domain.ErrFetchFailed)); a
// repository without an origin remote is an input-category error because there
// is nothing to link to.
func (g *Gateway) RemoteHeadExists(repoRoot, branch string) (bool, error) {
	branch = strings.TrimSpace(branch)
	if branch == "" {
		return false, domain.NewError(domain.CategoryInput, 2, "Branch cannot be empty.", "", nil)
	}
	found, _, err := g.lsRemoteHead(repoRoot, branch)
	if errors.Is(err, errNoOrigin) {
		return false, domain.NewError(domain.CategoryPrecondition, 3,
			"Repository '"+filepath.Base(repoRoot)+"' has no 'origin' remote.",
			"link-remote writes the origin URL of every repository; add one with 'git remote add origin <url>'.", err)
	}
	return found, err
}

// RemoteTagExists reports whether tag is a tag of origin using
// `git ls-remote --tags` only (nothing is fetched). Errors are typed like
// RemoteHeadExists: an unreachable origin is domain.ErrFetchFailed.
func (g *Gateway) RemoteTagExists(repoRoot, tag string) (bool, error) {
	tag = strings.TrimSpace(tag)
	if tag == "" {
		return false, domain.NewError(domain.CategoryInput, 2, "Tag cannot be empty.", "", nil)
	}
	found, _, err := g.lsRemoteRef(repoRoot, "tags", tag)
	if errors.Is(err, errNoOrigin) {
		return false, domain.NewError(domain.CategoryPrecondition, 3,
			"Repository '"+filepath.Base(repoRoot)+"' has no 'origin' remote.",
			"Add one with 'git remote add origin <url>', or pass --offline to skip the check.", err)
	}
	return found, err
}

// RemoteRefKind reports whether ref is a tag ("tag"), a branch ("branch") or
// neither ("") of origin, using `git ls-remote` only (nothing is fetched).
func (g *Gateway) RemoteRefKind(repoRoot, ref string) (string, error) {
	ref = strings.TrimSpace(ref)
	if ref == "" {
		return "", domain.NewError(domain.CategoryInput, 2, "Ref cannot be empty.", "", nil)
	}
	for _, kind := range []struct{ dir, name string }{{"tags", "tag"}, {"heads", "branch"}} {
		found, _, err := g.lsRemoteRef(repoRoot, kind.dir, ref)
		if errors.Is(err, errNoOrigin) {
			return "", domain.NewError(domain.CategoryPrecondition, 3,
				"Repository '"+filepath.Base(repoRoot)+"' has no 'origin' remote.",
				"Add one with 'git remote add origin <url>', or pass --offline to skip the check.", err)
		}
		if err != nil {
			return "", err
		}
		if found {
			return kind.name, nil
		}
	}
	return "", nil
}

// OriginURL returns the URL of the origin remote of the repository or worktree.
func (g *Gateway) OriginURL(repoRoot string) (string, error) {
	out, err := g.run(repoRoot, "remote", "get-url", "origin")
	if err != nil {
		return "", domain.NewError(domain.CategoryPrecondition, 3,
			"Repository '"+filepath.Base(repoRoot)+"' has no 'origin' remote.",
			"link-remote writes the origin URL of every repository; add one with 'git remote add origin <url>'.", err)
	}
	return strings.TrimSpace(out), nil
}

// TracksFile reports whether file (relative to the worktree root) is tracked.
func (g *Gateway) TracksFile(worktreePath, file string) (bool, error) {
	_, code, runErr := g.runExit(worktreePath, "ls-files", "--error-unmatch", "--", file)
	switch code {
	case 0:
		return true, nil
	case 1:
		return false, nil
	default:
		return false, runErr
	}
}

// runExit runs git and returns its combined output and exit code instead of
// wrapping a failure, for commands whose exit code carries meaning. The code
// is -1 when git could not be started.
func (g *Gateway) runExit(cwd string, args ...string) (string, int, error) {
	cmd := exec.Command("git", args...)
	if cwd != "" {
		cmd.Dir = cwd
	}
	out, err := cmd.CombinedOutput()
	if err == nil {
		return string(out), 0, nil
	}
	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) {
		return string(out), exitErr.ExitCode(), err
	}
	return string(out), -1, err
}

func (g *Gateway) SyncBranchWithRemote(repoRoot, branch string) error {
	branch = strings.TrimSpace(branch)
	if branch == "" {
		return domain.NewError(domain.CategoryInput, 2, "Target branch cannot be empty.", "Pass --branch with a non-empty value.", nil)
	}

	found, err := g.fetchOrigin(repoRoot, branch)
	if err != nil {
		if errors.Is(err, errNoOrigin) {
			return domain.NewError(domain.CategoryGit, 1, "Failed to fetch branch from origin before creating worktree.", "Branch: "+branch+" | the repository has no 'origin' remote", err)
		}
		return err
	}
	if !found {
		return domain.NewError(domain.CategoryGit, 1, "Failed to fetch branch from origin before creating worktree.", "Branch: "+branch+" | the branch does not exist on origin", nil)
	}

	remoteRef := "refs/remotes/origin/" + branch
	if _, err := g.run(repoRoot, "rev-parse", "--verify", "--quiet", remoteRef); err != nil {
		return nil
	}

	rangeSpec := "refs/heads/" + branch + "...refs/remotes/origin/" + branch
	diff, err := g.run(repoRoot, "rev-list", "--left-right", "--count", rangeSpec)
	if err != nil {
		return domain.NewError(domain.CategoryGit, 1, "Failed to compare local branch against origin.", "Branch: "+branch, err)
	}

	parts := strings.Fields(strings.TrimSpace(diff))
	if len(parts) != 2 {
		return domain.NewError(domain.CategoryGit, 1, "Failed to parse branch divergence output.", "Branch: "+branch+" | Output: "+strings.TrimSpace(diff), nil)
	}

	ahead, err := strconv.Atoi(parts[0])
	if err != nil {
		return domain.NewError(domain.CategoryGit, 1, "Failed to parse local-ahead counter for branch sync.", "Branch: "+branch, err)
	}
	behind, err := strconv.Atoi(parts[1])
	if err != nil {
		return domain.NewError(domain.CategoryGit, 1, "Failed to parse local-behind counter for branch sync.", "Branch: "+branch, err)
	}

	if ahead > 0 && behind > 0 {
		return domain.NewError(
			domain.CategoryPrecondition,
			3,
			"Local branch '"+branch+"' diverged from origin.",
			"Rebase/merge the branch manually, or run create without remote sync.",
			nil,
		)
	}
	if ahead > 0 || behind == 0 {
		return nil
	}

	if _, err := g.run(repoRoot, "branch", "-f", branch, "refs/remotes/origin/"+branch); err != nil {
		return domain.NewError(domain.CategoryGit, 1, "Failed to fast-forward local branch from origin before creating worktree.", "Branch: "+branch, err)
	}
	return nil
}

func (g *Gateway) SyncBaseBranch(repoRoot, baseBranch string) (string, error) {
	baseBranch = strings.TrimSpace(baseBranch)
	if baseBranch == "" {
		baseBranch = "main"
	}
	found, err := g.fetchOrigin(repoRoot, baseBranch)
	if err != nil {
		if errors.Is(err, errNoOrigin) {
			return "", domain.NewError(domain.CategoryGit, 1, "Failed to sync base branch from origin before creating worktree.", "Base branch: "+baseBranch+" | the repository has no 'origin' remote", err)
		}
		return "", err
	}
	if !found {
		return "", domain.NewError(domain.CategoryGit, 1, "Failed to sync base branch from origin before creating worktree.", "Base branch: "+baseBranch+" | the branch does not exist on origin", nil)
	}
	// A full ref: a local branch literally named origin/<base> would make the
	// short name ambiguous.
	startPoint := "refs/remotes/origin/" + baseBranch
	if _, err := g.run(repoRoot, "rev-parse", "--verify", "--quiet", startPoint); err != nil {
		return "", domain.NewError(domain.CategoryGit, 1, "Synced base branch reference was not found after fetch.", "Expected remote ref: "+startPoint, err)
	}
	return startPoint, nil
}

func (g *Gateway) RemoveWorktree(repoRoot, path string, force bool) error {
	args := []string{"worktree", "remove", path}
	if force {
		args = append(args, "--force")
	}
	_, err := g.run(repoRoot, args...)
	return err
}

// RemoveWorktreeMetadata removes git's metadata of the single linked worktree
// at worktreePath, whose folder must be gone. `git worktree remove --force`
// accepts a registered worktree with a missing folder and touches no other
// entry; only its exit code is used, so it does not depend on the locale.
// The folder check keeps --force from ever deleting a worktree that exists.
func (g *Gateway) RemoveWorktreeMetadata(repoRoot, worktreePath string) error {
	if _, err := os.Lstat(worktreePath); err == nil {
		return domain.NewError(domain.CategoryGit, 1, "Refusing to remove git metadata of a worktree whose folder exists.", worktreePath, nil)
	}
	// git lists linked worktrees by their resolved path, so a path that goes
	// through a symlink (/tmp -> /private/tmp) would never match its entry.
	_, err := g.run(repoRoot, "worktree", "remove", "--force", resolvePathLoose(worktreePath))
	return err
}

// resolvePathLoose resolves the symlinks of the deepest existing ancestor of a
// path that may no longer exist, and re-appends the rest.
func resolvePathLoose(path string) string {
	clean := filepath.Clean(path)
	rest := ""
	for cur := clean; ; {
		if resolved, err := filepath.EvalSymlinks(cur); err == nil {
			return filepath.Join(resolved, rest)
		}
		parent := filepath.Dir(cur)
		if parent == cur {
			return clean
		}
		rest = filepath.Join(filepath.Base(cur), rest)
		cur = parent
	}
}

// EnsureLocalExclude appends pattern to the repository's info/exclude. Linked
// worktrees resolve it to the shared exclude of the main repository, which Git
// applies to untracked files only and never commits.
func (g *Gateway) EnsureLocalExclude(worktreePath, pattern string) error {
	out, err := g.run("", "-C", worktreePath, "rev-parse", "--git-path", "info/exclude")
	if err != nil {
		return err
	}
	excludePath := strings.TrimSpace(out)
	if !filepath.IsAbs(excludePath) {
		excludePath = filepath.Join(worktreePath, excludePath)
	}
	content := ""
	if b, err := os.ReadFile(excludePath); err == nil {
		content = string(b)
		for _, line := range strings.Split(content, "\n") {
			if strings.TrimSpace(line) == pattern {
				return nil
			}
		}
	} else if !os.IsNotExist(err) {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(excludePath), 0o755); err != nil {
		return err
	}
	if content != "" && !strings.HasSuffix(content, "\n") {
		content += "\n"
	}
	return os.WriteFile(excludePath, []byte(content+pattern+"\n"), 0o644)
}

func (g *Gateway) IsDirty(path string) (bool, error) {
	out, err := g.run("", "-C", path, "status", "--porcelain")
	if err != nil {
		return false, err
	}
	return strings.TrimSpace(out) != "", nil
}

// DirtyFileCount counts the entries of `git status --porcelain` in path.
func (g *Gateway) DirtyFileCount(path string) (int, error) {
	out, err := g.run("", "-C", path, "status", "--porcelain")
	if err != nil {
		return 0, err
	}
	n := 0
	for _, line := range strings.Split(out, "\n") {
		if strings.TrimSpace(line) != "" {
			n++
		}
	}
	return n, nil
}

// StatusEntries parses `git status --porcelain -z` in path. Paths are relative
// to the worktree root and untracked directories are reported as one entry.
func (g *Gateway) StatusEntries(path string) ([]domain.StatusEntry, error) {
	out, err := g.run("", "-C", path, "status", "--porcelain", "-z")
	if err != nil {
		return nil, err
	}
	fields := strings.Split(out, "\x00")
	entries := []domain.StatusEntry{}
	for i := 0; i < len(fields); i++ {
		f := fields[i]
		if len(f) < 4 {
			continue
		}
		code, file := f[:2], f[3:]
		entries = append(entries, domain.StatusEntry{Code: code, Path: file})
		// A rename or copy carries its source path as the next field.
		if code[0] == 'R' || code[0] == 'C' || code[1] == 'R' || code[1] == 'C' {
			i++
		}
	}
	return entries, nil
}

// UnpushedCommits lists the commits of branch that no origin remote-tracking
// ref contains. known is false when there is no origin ref at all. It reads
// local refs only.
func (g *Gateway) UnpushedCommits(repoRoot, branch string) ([]domain.CommitRef, bool, error) {
	branch = strings.TrimSpace(branch)
	if branch == "" {
		return nil, false, nil
	}
	refs, err := g.run(repoRoot, "for-each-ref", "--count=1", "--format=%(refname)", "refs/remotes/origin/")
	if err != nil || strings.TrimSpace(refs) == "" {
		return nil, false, err
	}
	if !g.refExists(repoRoot, "refs/heads/"+branch+"^{commit}") {
		return nil, false, nil
	}
	out, err := g.run(repoRoot, "log", "--format=%h%x09%s", "refs/heads/"+branch, "--not", "--remotes=origin")
	if err != nil {
		return nil, false, err
	}
	commits := []domain.CommitRef{}
	for _, line := range strings.Split(strings.TrimSpace(out), "\n") {
		if sha, subject, ok := strings.Cut(line, "\t"); ok {
			commits = append(commits, domain.CommitRef{Sha: sha, Subject: subject})
		}
	}
	return commits, true, nil
}

// HeadFile returns the content of file (relative to the worktree root) at HEAD.
// found is false when HEAD has no such file.
func (g *Gateway) HeadFile(path, file string) (content string, found bool, err error) {
	out, code, runErr := g.runExit(path, "show", "HEAD:"+file)
	if code == 0 {
		return out, true, nil
	}
	if code > 0 {
		return "", false, nil
	}
	return "", false, runErr
}

// HeadFilesNamed lists the files named base committed at HEAD (git ls-tree),
// independent of the working tree. A repository without commits has none.
func (g *Gateway) HeadFilesNamed(path, base string) ([]string, error) {
	out, code, runErr := g.runExit(path, "ls-tree", "-r", "--name-only", "HEAD")
	if code > 0 {
		return nil, nil
	}
	if code != 0 {
		return nil, runErr
	}
	var files []string
	for _, line := range strings.Split(out, "\n") {
		line = strings.TrimSpace(line)
		if line != "" && (line == base || strings.HasSuffix(line, "/"+base)) {
			files = append(files, line)
		}
	}
	return files, nil
}

// RestoreFile puts a tracked file back to its HEAD content (git checkout -- file).
func (g *Gateway) RestoreFile(path, file string) error {
	_, err := g.run(path, "checkout", "--", file)
	return err
}

// LocalBaseState compares the local <base> branch with origin/<base> without
// touching the network, and finds the worktree that has <base> checked out.
func (g *Gateway) LocalBaseState(repoRoot, base string) (domain.LocalBaseState, error) {
	base = strings.TrimSpace(base)
	state := domain.LocalBaseState{}
	if _, code, _ := g.runExit(repoRoot, "rev-parse", "--verify", "--quiet", "refs/heads/"+base); code == 0 {
		state.LocalExists = true
	}
	if _, code, _ := g.runExit(repoRoot, "rev-parse", "--verify", "--quiet", "refs/remotes/origin/"+base); code == 0 {
		state.RemoteExists = true
	}
	if !state.LocalExists || !state.RemoteExists {
		return state, nil
	}
	diff, err := g.run(repoRoot, "rev-list", "--left-right", "--count", "refs/heads/"+base+"...refs/remotes/origin/"+base)
	if err != nil {
		return state, err
	}
	parts := strings.Fields(diff)
	if len(parts) != 2 {
		return state, domain.NewError(domain.CategoryGit, 1, "Failed to parse branch divergence output.", "Branch: "+base+" | Output: "+strings.TrimSpace(diff), nil)
	}
	if state.Ahead, err = strconv.Atoi(parts[0]); err != nil {
		return state, err
	}
	if state.Behind, err = strconv.Atoi(parts[1]); err != nil {
		return state, err
	}
	entries, err := g.ListWorktrees(repoRoot)
	if err != nil {
		return state, err
	}
	for _, e := range entries {
		if e.Branch == base {
			state.CheckedOutAt = e.Path
			break
		}
	}
	return state, nil
}

// FastForwardLocalBase moves the local <base> to origin/<base> and nothing
// else: `git merge --ff-only` inside the worktree that has it checked out, or
// `git fetch origin <base>:<base>` (which git itself restricts to fast-forwards)
// when no worktree has it. It never rebases, resets or forces.
func (g *Gateway) FastForwardLocalBase(repoRoot, base, checkoutPath string) error {
	base = strings.TrimSpace(base)
	if checkoutPath != "" {
		_, err := g.run(checkoutPath, "merge", "--ff-only", "refs/remotes/origin/"+base)
		return err
	}
	_, err := g.run(repoRoot, "fetch", "origin", base+":"+base)
	return err
}

func (g *Gateway) DiscoverFlutterRepos(scope string) ([]domain.DiscoveredFlutterRepo, error) {
	scope = domain.NormalizePath(scope)
	info, err := os.Stat(scope)
	if err != nil || !info.IsDir() {
		return nil, domain.NewError(domain.CategoryPrecondition, 3, "Execution scope does not exist or is not a directory.", scope, err)
	}

	candidates := map[string]struct{}{}
	if _, err := os.Stat(filepath.Join(scope, ".git")); err == nil {
		candidates[scope] = struct{}{}
	}

	_ = filepath.WalkDir(scope, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if !d.IsDir() || d.Name() != ".git" {
			return nil
		}
		candidates[filepath.Dir(path)] = struct{}{}
		return filepath.SkipDir
	})

	repos := make([]domain.DiscoveredFlutterRepo, 0)
	keys := make([]string, 0, len(candidates))
	for k := range candidates {
		keys = append(keys, k)
	}
	sort.Strings(keys)

	for _, root := range keys {
		if repo, ok := flutterRepoAt(root); ok {
			repos = append(repos, repo)
			continue
		}
		// No pubspec.yaml at the root: list the packages one level below it, each
		// selected as <repo>:<subpath>.
		repos = append(repos, packagesBelow(root)...)
	}

	if len(repos) == 0 {
		return nil, domain.NewError(domain.CategoryPrecondition, 3, "No Flutter repositories were discovered in execution scope.", "A repository is considered Flutter when it has pubspec.yaml at repo root, or, when it has none, packages exactly one level below it (select them as <repo>:<subpath>).", nil)
	}

	return repos, nil
}

// flutterRepoAt applies the single rule for "is a Flutter repository": the
// folder has a pubspec.yaml with a package name (the .git check is the caller's).
func flutterRepoAt(root string) (domain.DiscoveredFlutterRepo, bool) {
	pkgName, ok := readPubspecName(filepath.Join(root, "pubspec.yaml"))
	if !ok {
		return domain.DiscoveredFlutterRepo{}, false
	}
	return domain.DiscoveredFlutterRepo{Name: filepath.Base(root), RepoRoot: root, PackageName: pkgName}, true
}

// packagesBelow lists the packages exactly one level below root: the folders
// with a pubspec.yaml that has a name. It returns nothing when root has its own
// pubspec.yaml (an ordinary repository) or none of its subfolders is a package.
// Hidden folders and generated or third-party trees are not searched.
func packagesBelow(root string) []domain.DiscoveredFlutterRepo {
	if _, err := os.Stat(filepath.Join(root, "pubspec.yaml")); err == nil {
		return nil
	}
	entries, err := os.ReadDir(root)
	if err != nil {
		return nil
	}
	var out []domain.DiscoveredFlutterRepo
	for _, entry := range entries {
		name := entry.Name()
		if !entry.IsDir() || strings.HasPrefix(name, ".") || skippedPackageDirs[name] {
			continue
		}
		if pkgName, ok := readPubspecName(filepath.Join(root, name, "pubspec.yaml")); ok {
			out = append(out, domain.DiscoveredFlutterRepo{Name: filepath.Base(root), RepoRoot: root, PackageName: pkgName, Subpath: name})
		}
	}
	return out
}

// skippedPackageDirs are never taken for a package when detecting the packages
// of a repository: they hold generated or third-party code.
var skippedPackageDirs = map[string]bool{"build": true, "node_modules": true, "Pods": true, "vendor": true}

// DetectRepoPackages lists the packages exactly one level below the root of a
// repository that has no pubspec.yaml there. An ordinary repository, or a folder
// that is not a git repository, has none.
func (g *Gateway) DetectRepoPackages(repoRoot string) ([]domain.DiscoveredFlutterRepo, error) {
	root := domain.NormalizePath(repoRoot)
	if root == "" {
		return nil, nil
	}
	if _, err := os.Stat(filepath.Join(root, ".git")); err != nil {
		return nil, nil
	}
	return packagesBelow(root), nil
}

// InspectRepoPackage reports whether <repoRoot>/<subpath> is a package of the
// git repository at repoRoot: a folder with a pubspec.yaml that has a name. The
// subpath is relative to the repository root and may be nested deeper than one
// level when the user names it.
func (g *Gateway) InspectRepoPackage(repoRoot, subpath string) (domain.DiscoveredFlutterRepo, bool, error) {
	root := domain.NormalizePath(repoRoot)
	sub, ok := domain.CleanSubpath(subpath)
	if root == "" || !ok {
		return domain.DiscoveredFlutterRepo{}, false, nil
	}
	if _, err := os.Stat(filepath.Join(root, ".git")); err != nil {
		return domain.DiscoveredFlutterRepo{}, false, nil
	}
	name, found := readPubspecName(filepath.Join(root, filepath.FromSlash(sub), "pubspec.yaml"))
	if !found {
		return domain.DiscoveredFlutterRepo{}, false, nil
	}
	return domain.DiscoveredFlutterRepo{Name: filepath.Base(root), RepoRoot: root, PackageName: name, Subpath: sub}, true, nil
}

// InspectFlutterRepo reports whether path itself is a Flutter repository: a
// directory with .git and a pubspec.yaml, as DiscoverFlutterRepos requires.
func (g *Gateway) InspectFlutterRepo(path string) (domain.DiscoveredFlutterRepo, bool, error) {
	root := domain.NormalizePath(path)
	if root == "" {
		return domain.DiscoveredFlutterRepo{}, false, nil
	}
	if info, err := os.Stat(root); err != nil || !info.IsDir() {
		return domain.DiscoveredFlutterRepo{}, false, nil
	}
	if _, err := os.Stat(filepath.Join(root, ".git")); err != nil {
		return domain.DiscoveredFlutterRepo{}, false, nil
	}
	repo, ok := flutterRepoAt(root)
	return repo, ok, nil
}

// BaseBranchExists reports whether base can be used as a start point: any
// commit-ish git resolves locally (branch, tag, SHA) or origin/<base>. It never
// touches the network, so it cannot hang offline.
func (g *Gateway) BaseBranchExists(repoRoot, base string) (bool, error) {
	_, ok := g.resolveStartPoint(repoRoot, strings.TrimSpace(base))
	return ok, nil
}

// resolveStartPoint returns the full ref to start a worktree from: the local
// branch refs/heads/<base> when it exists, else refs/remotes/origin/<base>,
// else base itself when it resolves to a commit (a full ref, a tag or a
// commit). Full names keep a local branch literally named origin/<base> from
// making the choice ambiguous. BaseBranchExists and worktree creation share
// it, so a base that passes the up-front check is always usable as a start
// point.
func (g *Gateway) resolveStartPoint(repoRoot, base string) (string, bool) {
	if base == "" {
		return base, false
	}
	if !strings.HasPrefix(base, "refs/") {
		for _, ref := range []string{"refs/heads/" + base, "refs/remotes/origin/" + base} {
			if g.refExists(repoRoot, ref+"^{commit}") {
				return ref, true
			}
		}
	}
	if g.refExists(repoRoot, base+"^{commit}") {
		return base, true
	}
	return base, false
}

// shortRef is the display name of a full ref: develop for refs/heads/develop,
// origin/develop for refs/remotes/origin/develop.
func shortRef(ref string) string {
	if s, ok := strings.CutPrefix(ref, "refs/heads/"); ok {
		return s
	}
	if s, ok := strings.CutPrefix(ref, "refs/remotes/"); ok {
		return s
	}
	return ref
}

// AheadBehind counts how far the worktree HEAD is ahead of and behind base.
// base is resolved with resolveStartPoint, so it matches creation: a local
// commit-ish, else origin/<base>.
func (g *Gateway) AheadBehind(worktreePath, base string) (int, int, error) {
	ref, ok := g.resolveStartPoint(worktreePath, strings.TrimSpace(base))
	if !ok {
		return 0, 0, domain.NewError(domain.CategoryGit, 1, "Base branch '"+base+"' does not resolve.", worktreePath, nil)
	}
	return g.countAheadBehind(worktreePath, ref)
}

// countAheadBehind counts the commits of HEAD missing from ref (ahead) and the
// commits of ref missing from HEAD (behind).
func (g *Gateway) countAheadBehind(worktreePath, ref string) (int, int, error) {
	out, err := g.run(worktreePath, "rev-list", "--left-right", "--count", ref+"...HEAD")
	if err != nil {
		return 0, 0, err
	}
	parts := strings.Fields(out)
	if len(parts) != 2 {
		return 0, 0, domain.NewError(domain.CategoryGit, 1, "Unexpected rev-list output.", out, nil)
	}
	behind, err := strconv.Atoi(parts[0])
	if err != nil {
		return 0, 0, domain.NewError(domain.CategoryGit, 1, "Failed to parse behind counter.", out, err)
	}
	ahead, err := strconv.Atoi(parts[1])
	if err != nil {
		return 0, 0, domain.NewError(domain.CategoryGit, 1, "Failed to parse ahead counter.", out, err)
	}
	return ahead, behind, nil
}

// refExists reports whether ref resolves to an object. It reads local refs only.
func (g *Gateway) refExists(cwd, ref string) bool {
	_, err := g.run(cwd, "rev-parse", "--verify", "--quiet", ref)
	return err == nil
}

// CompareBase compares the worktree HEAD with its base. When
// refs/remotes/origin/<base> exists, ahead/behind are measured against it and
// LocalBaseBehind reports how many commits the local <base> lacks versus
// origin/<base> (set only when the local branch exists too). Without an origin
// ref it keeps the previous behavior and measures against the local base. It
// never fetches: the refs are used as they are.
func (g *Gateway) CompareBase(worktreePath, base string) (domain.BaseComparison, error) {
	base = strings.TrimSpace(base)
	remote := "origin/" + base
	if base != "" && g.refExists(worktreePath, "refs/remotes/"+remote+"^{commit}") {
		ahead, behind, err := g.countAheadBehind(worktreePath, "refs/remotes/"+remote)
		if err != nil {
			return domain.BaseComparison{}, err
		}
		cmp := domain.BaseComparison{ComparedTo: remote, Ahead: ahead, Behind: behind}
		if g.refExists(worktreePath, "refs/heads/"+base+"^{commit}") {
			out, err := g.run(worktreePath, "rev-list", "--count", "refs/heads/"+base+"..refs/remotes/"+remote)
			if err != nil {
				return domain.BaseComparison{}, err
			}
			n, err := strconv.Atoi(strings.TrimSpace(out))
			if err != nil {
				return domain.BaseComparison{}, domain.NewError(domain.CategoryGit, 1, "Failed to parse local base divergence.", strings.TrimSpace(out), err)
			}
			cmp.LocalBaseBehind = &n
		}
		return cmp, nil
	}
	ref, ok := g.resolveStartPoint(worktreePath, base)
	if !ok {
		return domain.BaseComparison{}, domain.NewError(domain.CategoryGit, 1, "Base branch '"+base+"' does not resolve.", worktreePath, nil)
	}
	ahead, behind, err := g.countAheadBehind(worktreePath, ref)
	if err != nil {
		return domain.BaseComparison{}, err
	}
	return domain.BaseComparison{ComparedTo: shortRef(ref), Ahead: ahead, Behind: behind}, nil
}

// BranchMergedInto reports whether branch is merged into base, measured against
// origin/<base> when that remote-tracking ref exists and against the local base
// otherwise (git merge-base --is-ancestor). It returns the ref compared to. A
// branch that never received a commit of its own is not reported as merged,
// even though its tip is trivially an ancestor of the base; when the reflog
// that tells them apart is unavailable it returns domain.ErrMergeStateUnknown
// instead of guessing. It never fetches.
func (g *Gateway) BranchMergedInto(repoRoot, branch, base string) (bool, string, error) {
	branch, base = strings.TrimSpace(branch), strings.TrimSpace(base)
	if branch == "" || base == "" {
		return false, "", domain.NewError(domain.CategoryInput, 2, "Branch and base are required.", "", nil)
	}
	ref, compared := "", ""
	if g.refExists(repoRoot, "refs/remotes/origin/"+base+"^{commit}") {
		ref, compared = "refs/remotes/origin/"+base, "origin/"+base
	} else if resolved, ok := g.resolveStartPoint(repoRoot, base); ok {
		ref, compared = resolved, shortRef(resolved)
	} else {
		return false, "", domain.NewError(domain.CategoryGit, 1, "Base branch '"+base+"' does not resolve.", repoRoot, nil)
	}
	if !g.refExists(repoRoot, "refs/heads/"+branch+"^{commit}") {
		return false, compared, domain.NewError(domain.CategoryGit, 1, "Branch '"+branch+"' does not exist locally.", repoRoot, nil)
	}
	_, code, runErr := g.runExit(repoRoot, "merge-base", "--is-ancestor", "refs/heads/"+branch, ref)
	switch code {
	case 0:
		// An ancestor of the base. A branch that never got a commit is trivially
		// one, so require some history of its own (the reflog, since the tips
		// of a fast-forwarded branch and its base are equal).
		own, histErr := g.branchHasOwnHistory(repoRoot, branch)
		return own, compared, histErr
	case 1:
		return false, compared, nil
	default:
		return false, compared, domain.NewError(domain.CategoryGit, 1, "git merge-base failed.", "Branch: "+branch+" | Base: "+compared, runErr)
	}
}

// branchHasOwnHistory reports whether the reflog of a local branch records
// anything besides its creation (a commit, a merge, a reset...). A branch
// created and never touched has nothing but "branch:" entries. When there is
// no reflog at all (disabled or expired) the answer cannot be known and
// domain.ErrMergeStateUnknown is returned, so a caller never reads "no
// history" as "unmerged" or "merged".
func (g *Gateway) branchHasOwnHistory(repoRoot, branch string) (bool, error) {
	out, err := g.run(repoRoot, "reflog", "show", "--format=%gs", "refs/heads/"+branch)
	if err != nil {
		return false, domain.NewError(domain.CategoryGit, 1, "Could not read the reflog of branch '"+branch+"'.", repoRoot, errors.Join(domain.ErrMergeStateUnknown, err))
	}
	entries := 0
	for _, line := range strings.Split(strings.TrimSpace(out), "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		entries++
		if !strings.HasPrefix(line, "branch:") {
			return true, nil
		}
	}
	if entries == 0 {
		return false, domain.NewError(domain.CategoryGit, 1, "Branch '"+branch+"' is an ancestor of its base but has no reflog, so it cannot be told whether it ever received commits (merge state unknown: reflog unavailable).", repoRoot, domain.ErrMergeStateUnknown)
	}
	return false, nil
}

// RevParseGitDir succeeds when path is inside a usable git repository or
// worktree: git -C <path> rev-parse --git-dir.
func (g *Gateway) RevParseGitDir(path string) error {
	_, err := g.run("", "-C", path, "rev-parse", "--git-dir")
	return err
}

// DeleteBranch force-deletes a local branch. Git refuses a checked-out branch.
func (g *Gateway) DeleteBranch(repoRoot, branch string) error {
	_, err := g.run(repoRoot, "branch", "-D", strings.TrimSpace(branch))
	return err
}

// DeleteMergedBranch deletes a local branch with the safe `git branch -d`: git
// itself refuses a branch that is not fully merged or that is checked out in
// any worktree. It never uses -D.
func (g *Gateway) DeleteMergedBranch(repoRoot, branch string) error {
	_, err := g.run(repoRoot, "branch", "-d", strings.TrimSpace(branch))
	return err
}

// CurrentBranch returns the checked-out branch, or "" when HEAD is detached.
func (g *Gateway) CurrentBranch(repoRoot string) (string, error) {
	out, err := g.run(repoRoot, "symbolic-ref", "--short", "-q", "HEAD")
	if err != nil {
		// symbolic-ref exits 1 on a detached HEAD; any other failure surfaces
		// when the caller touches the repo again, so treat it as detached.
		var appErr *domain.AppError
		if errors.As(err, &appErr) && appErr.Category == domain.CategoryPrecondition {
			return "", err
		}
		return "", nil
	}
	return strings.TrimSpace(out), nil
}

// ListBranches lists local branches and remote-tracking branches (without the
// symbolic origin/HEAD). It reads local refs only: no fetch, no network.
func (g *Gateway) ListBranches(repoRoot string) ([]string, []string, error) {
	out, err := g.run(repoRoot, "for-each-ref", "--format=%(refname)", "refs/heads", "refs/remotes")
	if err != nil {
		return nil, nil, err
	}
	local, remote := []string{}, []string{}
	for _, ref := range strings.Split(strings.TrimSpace(out), "\n") {
		ref = strings.TrimSpace(ref)
		switch {
		case strings.HasPrefix(ref, "refs/heads/"):
			local = append(local, strings.TrimPrefix(ref, "refs/heads/"))
		case strings.HasPrefix(ref, "refs/remotes/"):
			name := strings.TrimPrefix(ref, "refs/remotes/")
			if strings.HasSuffix(name, "/HEAD") {
				continue
			}
			remote = append(remote, name)
		}
	}
	sort.Strings(local)
	sort.Strings(remote)
	return local, remote, nil
}

func (g *Gateway) run(cwd string, args ...string) (string, error) {
	cmd := exec.Command("git", args...)
	if cwd != "" {
		cmd.Dir = cwd
	}
	out, err := cmd.CombinedOutput()
	if err == nil {
		return string(out), nil
	}
	details := strings.TrimSpace(string(out))
	if strings.Contains(strings.ToLower(details), "not a git repository") {
		return "", domain.NewError(domain.CategoryPrecondition, 3, "Current directory is not inside a Git repository.", "Run the command from an existing repo root or child path.", err)
	}
	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) {
		return "", domain.NewError(domain.CategoryGit, 4, fmt.Sprintf("Git command failed: git %s", strings.Join(args, " ")), details, err)
	}
	return "", domain.NewError(domain.CategoryGit, 4, "Failed to execute git binary.", err.Error(), err)
}

func parseWorktrees(output string) []domain.GitWorktreeEntry {
	entries := make([]domain.GitWorktreeEntry, 0)
	current := domain.GitWorktreeEntry{}
	has := false

	flush := func() {
		if has && current.Path != "" {
			entries = append(entries, current)
		}
		current = domain.GitWorktreeEntry{}
		has = false
	}

	s := bufio.NewScanner(strings.NewReader(output))
	for s.Scan() {
		line := strings.TrimSpace(s.Text())
		if line == "" {
			flush()
			continue
		}
		if strings.HasPrefix(line, "worktree ") {
			flush()
			current.Path = strings.TrimPrefix(line, "worktree ")
			has = true
			continue
		}
		if strings.HasPrefix(line, "HEAD ") {
			current.Head = strings.TrimPrefix(line, "HEAD ")
			continue
		}
		if strings.HasPrefix(line, "branch refs/heads/") {
			current.Branch = strings.TrimPrefix(line, "branch refs/heads/")
			continue
		}
		if line == "bare" {
			current.IsBare = true
			continue
		}
		if strings.HasPrefix(line, "prunable") {
			current.Prunable = true
			continue
		}
		if line == "detached" {
			current.IsDetached = true
			continue
		}
		if strings.HasPrefix(line, "locked") {
			current.IsLocked = true
			if line != "locked" {
				current.PruneReason = strings.TrimSpace(strings.TrimPrefix(line, "locked"))
			}
		}
	}
	flush()
	return entries
}

func readPubspecName(path string) (string, bool) {
	file, err := os.Open(path)
	if err != nil {
		return "", false
	}
	defer file.Close()

	s := bufio.NewScanner(file)
	for s.Scan() {
		line := strings.TrimSpace(s.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		if !strings.HasPrefix(line, "name:") {
			continue
		}
		name := strings.TrimSpace(strings.TrimPrefix(line, "name:"))
		name = strings.Trim(name, "\"'")
		return name, name != ""
	}
	return "", false
}

// PruneWorktrees runs `git worktree prune` in repoRoot: it drops the metadata of
// every linked worktree whose folder is gone (locked ones are kept by git).
func (g *Gateway) PruneWorktrees(repoRoot string) error {
	_, err := g.run(repoRoot, "worktree", "prune")
	return err
}

// OriginDefaultBranch returns the default branch of the upstream as recorded in
// refs/remotes/origin/HEAD ("main" for origin/main). It reads local refs only.
func (g *Gateway) OriginDefaultBranch(repoRoot string) (string, bool) {
	// The full name: --short prints remotes/origin/<base> when a local branch
	// literally named origin/<base> makes origin/<base> ambiguous.
	out, err := g.run(repoRoot, "symbolic-ref", "--quiet", "refs/remotes/origin/HEAD")
	if err != nil {
		return "", false
	}
	name, ok := strings.CutPrefix(strings.TrimSpace(out), "refs/remotes/origin/")
	return name, ok && name != ""
}

// baseRef resolves base to the ref merge checks compare against: the
// remote-tracking origin/<base> when it exists, else the local base.
func (g *Gateway) baseRef(repoRoot, base string) (ref, compared string, ok bool) {
	if g.refExists(repoRoot, "refs/remotes/origin/"+base+"^{commit}") {
		return "refs/remotes/origin/" + base, "origin/" + base, true
	}
	if resolved, found := g.resolveStartPoint(repoRoot, base); found {
		return resolved, shortRef(resolved), true
	}
	return "", "", false
}

// ClosestBase is the first of ClosestBases.
func (g *Gateway) ClosestBase(repoRoot, branch string, candidates []string) (string, bool) {
	best, ok := g.ClosestBases(repoRoot, branch, candidates)
	if !ok {
		return "", false
	}
	return best[0], true
}

// ClosestBases picks, among candidates, every base at the smallest merge-base
// distance (commits only on either side) from branch, in candidate order. More
// than one entry means a tie: the closest base is ambiguous. Candidates that do
// not resolve, or that are the branch itself, are skipped.
func (g *Gateway) ClosestBases(repoRoot, branch string, candidates []string) ([]string, bool) {
	branch = strings.TrimSpace(branch)
	if branch == "" || !g.refExists(repoRoot, "refs/heads/"+branch+"^{commit}") {
		return nil, false
	}
	var best []string
	bestDistance := -1
	seen := map[string]bool{}
	for _, candidate := range candidates {
		ref, _, ok := g.baseRef(repoRoot, candidate)
		if !ok || candidate == branch {
			continue
		}
		// Two candidates on the same commit (a seed master next to main) are
		// the same base, not a tie.
		if sha, err := g.run(repoRoot, "rev-parse", "--verify", "--quiet", ref+"^{commit}"); err == nil {
			if sha = strings.TrimSpace(sha); seen[sha] {
				continue
			} else {
				seen[sha] = true
			}
		}
		out, err := g.run(repoRoot, "rev-list", "--left-right", "--count", ref+"...refs/heads/"+branch)
		if err != nil {
			continue
		}
		parts := strings.Fields(out)
		if len(parts) != 2 {
			continue
		}
		left, errL := strconv.Atoi(parts[0])
		right, errR := strconv.Atoi(parts[1])
		if errL != nil || errR != nil {
			continue
		}
		switch d := left + right; {
		case bestDistance < 0 || d < bestDistance:
			best, bestDistance = []string{candidate}, d
		case d == bestDistance:
			best = append(best, candidate)
		}
	}
	return best, len(best) > 0
}

// SquashMergedInto reports whether branch has commits of its own whose combined
// content is already contained in base (origin/<base> when it exists, else the
// local base): merging the branch into base would change nothing, which is what
// a squash or rebase merge leaves behind. It uses `git merge-tree --write-tree`
// (the merged tree equals the base tree) and falls back to `git cherry` on a
// git without it. A branch with no commit of its own is never squash-merged,
// and a conflicting merge is "not merged". It never fetches.
func (g *Gateway) SquashMergedInto(repoRoot, branch, base string) (bool, error) {
	branch, base = strings.TrimSpace(branch), strings.TrimSpace(base)
	if branch == "" || base == "" {
		return false, domain.NewError(domain.CategoryInput, 2, "Branch and base are required.", "", nil)
	}
	ref, _, ok := g.baseRef(repoRoot, base)
	if !ok {
		return false, domain.NewError(domain.CategoryGit, 1, "Base branch '"+base+"' does not resolve.", repoRoot, nil)
	}
	head := "refs/heads/" + branch
	if !g.refExists(repoRoot, head+"^{commit}") {
		return false, domain.NewError(domain.CategoryGit, 1, "Branch '"+branch+"' does not exist locally.", repoRoot, nil)
	}
	count, err := g.run(repoRoot, "rev-list", "--count", ref+".."+head)
	if err != nil {
		return false, err
	}
	if n, convErr := strconv.Atoi(strings.TrimSpace(count)); convErr != nil || n == 0 {
		return false, nil
	}
	out, code, runErr := g.runExit(repoRoot, "merge-tree", "--write-tree", "--no-messages", ref, head)
	switch code {
	case 0:
		merged := strings.TrimSpace(strings.SplitN(strings.TrimSpace(out), "\n", 2)[0])
		baseTree, err := g.run(repoRoot, "rev-parse", ref+"^{tree}")
		if err != nil {
			return false, err
		}
		return merged != "" && merged == strings.TrimSpace(baseTree), nil
	case 1:
		return false, nil // conflicts: the content is not in the base
	}
	// Old git without --write-tree: every commit of the branch has a
	// patch-equivalent in the base.
	cherry, err := g.run(repoRoot, "cherry", ref, head)
	if err != nil {
		return false, domain.NewError(domain.CategoryGit, 1, "git merge-tree failed.", "Branch: "+branch+" | Base: "+ref, errors.Join(domain.ErrMergeStateUnknown, runErr, err))
	}
	lines := 0
	for _, line := range strings.Split(strings.TrimSpace(cherry), "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		lines++
		if !strings.HasPrefix(line, "-") {
			return false, nil
		}
	}
	return lines > 0, nil
}

// BranchGoneFromOrigin reports whether branch was tracking an origin branch
// (branch.<name>.remote is set) whose remote-tracking ref no longer exists,
// which is what `git fetch --prune` leaves after the branch was deleted on
// origin. It is a hint, never proof of a merge. It reads local state only.
func (g *Gateway) BranchGoneFromOrigin(repoRoot, branch string) bool {
	branch = strings.TrimSpace(branch)
	if branch == "" {
		return false
	}
	remote, err := g.run(repoRoot, "config", "--get", "branch."+branch+".remote")
	if err != nil || strings.TrimSpace(remote) != "origin" {
		return false
	}
	return !g.refExists(repoRoot, "refs/remotes/origin/"+branch)
}

// BranchPRMerged asks the GitHub CLI whether a merged pull request covers the
// current tip of branch: its head commit must be the branch's tip, so commits
// made after the pull request merged keep the branch unmerged. known is false
// whenever the answer is not available (no gh, no auth, no network, not a
// GitHub remote, timeout, unknown tip): callers must treat that as "no
// evidence", never as an error.
func (g *Gateway) BranchPRMerged(repoRoot, branch string) (merged bool, known bool) {
	if strings.TrimSpace(branch) == "" {
		return false, false
	}
	tip, err := g.run(repoRoot, "rev-parse", "--verify", "--quiet", "refs/heads/"+branch)
	if err != nil || strings.TrimSpace(tip) == "" {
		return false, false
	}
	gh, err := exec.LookPath("gh")
	if err != nil {
		return false, false
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, gh, "pr", "list", "--head", branch, "--state", "merged", "--json", "number,headRefOid", "--limit", "20")
	cmd.Dir = repoRoot
	out, err := cmd.Output()
	if err != nil {
		return false, false
	}
	return mergedPRCoversTip(out, strings.TrimSpace(tip))
}

// mergedPRCoversTip reads `gh pr list --json number,headRefOid` output and
// reports whether one of the merged pull requests has tip as its head commit.
func mergedPRCoversTip(out []byte, tip string) (merged bool, known bool) {
	var prs []struct {
		Number     int    `json:"number"`
		HeadRefOid string `json:"headRefOid"`
	}
	if json.Unmarshal(out, &prs) != nil {
		return false, false
	}
	for _, pr := range prs {
		if pr.HeadRefOid != "" && pr.HeadRefOid == tip {
			return true, true
		}
	}
	return false, true
}

// HeadResolves runs rev-parse --verify HEAD in worktreePath. ref is the ref
// HEAD points to (empty when HEAD is detached or unreadable).
func (g *Gateway) HeadResolves(worktreePath string) (bool, string) {
	ref := ""
	if out, err := g.run(worktreePath, "symbolic-ref", "--quiet", "HEAD"); err == nil {
		ref = strings.TrimSpace(out)
	}
	return g.refExists(worktreePath, "HEAD"), ref
}

// BaseDrift counts the commits refs/heads/<base> lacks versus
// refs/remotes/origin/<base>, from local refs only (no fetch).
func (g *Gateway) BaseDrift(repoRoot, base string) (behind int, local, remote bool) {
	base = strings.TrimSpace(base)
	if base == "" {
		return 0, false, false
	}
	local = g.refExists(repoRoot, "refs/heads/"+base+"^{commit}")
	remote = g.refExists(repoRoot, "refs/remotes/origin/"+base+"^{commit}")
	if !local || !remote {
		return 0, local, remote
	}
	out, err := g.run(repoRoot, "rev-list", "--count", "refs/heads/"+base+"..refs/remotes/origin/"+base)
	if err != nil {
		return 0, local, remote
	}
	n, _ := strconv.Atoi(strings.TrimSpace(out))
	return n, local, remote
}
