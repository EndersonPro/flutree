package app

import "github.com/EndersonPro/flutree/internal/domain"

type GitPort interface {
	EnsureRepo() (string, error)
	ListWorktrees(repoRoot string) ([]domain.GitWorktreeEntry, error)
	CreateWorktree(repoRoot, path, branch, baseBranch string) error
	CreateWorktreeNew(repoRoot, path, branch, startPoint string) error
	CreateWorktreeExisting(repoRoot, path, branch string) error
	BranchExists(repoRoot, branch string) (bool, error)
	RemoteBranchExists(repoRoot, branch string) (bool, error)
	SyncBranchWithRemote(repoRoot, branch string) error
	SyncBaseBranch(repoRoot, baseBranch string) (string, error)
	RemoveWorktree(repoRoot, path string, force bool) error
	// RemoveWorktreeMetadata drops git's metadata of ONE linked worktree
	// whose folder is gone. It refuses when the folder exists and never
	// touches other worktrees (unlike a repository-wide prune).
	RemoveWorktreeMetadata(repoRoot, worktreePath string) error
	IsDirty(path string) (bool, error)
	// EnsureLocalExclude adds pattern to the repository's local, never
	// committed ignore file (.git/info/exclude) when it is not there yet.
	EnsureLocalExclude(worktreePath, pattern string) error
	DiscoverFlutterRepos(scope string) ([]domain.DiscoveredFlutterRepo, error)
	// InspectFlutterRepo reports whether path itself is a Flutter repository,
	// using the same rules and fields as DiscoverFlutterRepos.
	InspectFlutterRepo(path string) (domain.DiscoveredFlutterRepo, bool, error)
	// BaseBranchExists reports whether base resolves to a commit locally
	// (branch, tag, SHA) or as origin/<base>, without network access.
	BaseBranchExists(repoRoot, branch string) (bool, error)
	// DeleteBranch force-deletes a local branch (never a checked-out one).
	DeleteBranch(repoRoot, branch string) error
	// DeleteMergedBranch deletes a local branch with `git branch -d`, which
	// refuses a branch that is not fully merged or that is checked out. It
	// never uses -D.
	DeleteMergedBranch(repoRoot, branch string) error
	// DirtyFileCount counts the entries of `git status --porcelain` in path.
	DirtyFileCount(path string) (int, error)
	// CurrentBranch returns the checked-out branch ("" when HEAD is detached).
	CurrentBranch(repoRoot string) (string, error)
	// ListBranches returns local branches and origin/* remote-tracking branches
	// without touching the network.
	ListBranches(repoRoot string) (local, remote []string, err error)
	// AheadBehind counts the commits of the worktree HEAD missing from base
	// (ahead) and the commits of base missing from HEAD (behind). base is
	// resolved like a worktree start point: a local commit-ish, else
	// origin/<base>. It returns an error when base cannot be resolved.
	AheadBehind(worktreePath, base string) (ahead, behind int, err error)
	// CompareBase is AheadBehind for status reporting: it measures against
	// origin/<base> when that remote-tracking ref exists (else the local base),
	// names the ref used, and reports how far the local <base> is behind
	// origin/<base>. It never fetches.
	CompareBase(worktreePath, base string) (domain.BaseComparison, error)
	// BranchMergedInto reports whether branch is merged into origin/<base> (or
	// the local base when there is no origin ref) and the ref compared to.
	BranchMergedInto(repoRoot, branch, base string) (merged bool, comparedTo string, err error)
	// RevParseGitDir succeeds when path is a usable git repository or worktree
	// (git -C <path> rev-parse --git-dir).
	RevParseGitDir(path string) error
}

// RepoPackagePort is the optional git capability behind packages that live in
// subfolders of a repository that has no pubspec.yaml at its root. A git adapter
// without it only knows repositories with a root package.
type RepoPackagePort interface {
	// InspectRepoPackage reports whether <repoRoot>/<subpath> is a package of
	// the git repository at repoRoot (a pubspec.yaml with a name).
	InspectRepoPackage(repoRoot, subpath string) (domain.DiscoveredFlutterRepo, bool, error)
	// DetectRepoPackages lists the packages exactly one level below repoRoot
	// when it has no pubspec.yaml of its own; each carries its Subpath.
	DetectRepoPackages(repoRoot string) ([]domain.DiscoveredFlutterRepo, error)
}

// LinkRemoteGitPort is the git capability behind link-remote.
type LinkRemoteGitPort interface {
	// CurrentBranch returns the branch checked out in the worktree ("" when
	// HEAD is detached): the real branch name, never a derived one.
	CurrentBranch(repoRoot string) (string, error)
	// OriginURL returns the URL of the origin remote.
	OriginURL(repoRoot string) (string, error)
	// RemoteHeadExists asks origin with `git ls-remote --heads` whether the
	// branch exists, without fetching. An unreachable origin is a typed fetch
	// error (domain.ErrFetchFailed).
	RemoteHeadExists(repoRoot, branch string) (bool, error)
	// RemoteTagExists asks origin with `git ls-remote --tags` whether the tag
	// exists, without fetching. Errors are typed like RemoteHeadExists.
	RemoteTagExists(repoRoot, tag string) (bool, error)
	// RemoteRefKind asks origin (ls-remote over refs/tags and refs/heads, no
	// fetch) what ref is: RemoteRefTag, RemoteRefBranch or "" when origin has
	// neither. A tag wins over a branch of the same name. Errors are typed like
	// RemoteHeadExists.
	RemoteRefKind(repoRoot, ref string) (string, error)
	// TracksFile reports whether file (relative to the worktree root) is tracked.
	TracksFile(worktreePath, file string) (bool, error)
	// EnsureLocalExclude adds pattern to the repository's local ignore file.
	EnsureLocalExclude(worktreePath, pattern string) error
}

// UnpushedPort is the optional git capability behind the unpushed-work report of
// complete. A git adapter without it reports nothing and blocks nothing.
type UnpushedPort interface {
	// UnpushedCommits lists, newest first, the commits of branch that are
	// reachable from no origin ref. known is false when the repository has no
	// origin remote-tracking ref (nothing can be said about what is pushed).
	UnpushedCommits(repoRoot, branch string) (commits []domain.CommitRef, known bool, err error)
}

// WorktreeStatusPort is the optional git capability behind the SDK file
// restore and the post-create check. A git adapter without it simply skips both.
type WorktreeStatusPort interface {
	// StatusEntries parses `git status --porcelain` in path.
	StatusEntries(path string) ([]domain.StatusEntry, error)
	// HeadFile returns file (relative to the worktree root) as committed at HEAD.
	HeadFile(path, file string) (content string, found bool, err error)
	// RestoreFile runs `git checkout -- file` in path.
	RestoreFile(path, file string) error
	// HeadFilesNamed lists, relative to the worktree root and slash-separated,
	// every file named base that is committed at HEAD, whether or not it exists
	// in the working tree.
	HeadFilesNamed(path, base string) ([]string, error)
}

// LocalBasePort is the optional git capability behind sync.update_local_base.
// A git adapter without it never moves a local branch.
type LocalBasePort interface {
	// LocalBaseState compares local <base> with origin/<base> (no network) and
	// names the worktree that has <base> checked out.
	LocalBaseState(repoRoot, base string) (domain.LocalBaseState, error)
	// FastForwardLocalBase fast-forwards local <base> to origin/<base>: with
	// `git merge --ff-only` in checkoutPath when a worktree has it checked
	// out, else with `git fetch origin <base>:<base>`. Never rebases, resets
	// or forces.
	FastForwardLocalBase(repoRoot, base, checkoutPath string) error
}

// WorktreePrunePort is the optional git capability behind
// `doctor --fix --prune-worktrees`.
type WorktreePrunePort interface {
	// PruneWorktrees prunes the worktree metadata whose folder is gone in repoRoot.
	PruneWorktrees(repoRoot string) error
}

// SDKStatePort is the optional SDK capability behind "skipped: already pinned".
type SDKStatePort interface {
	// AlreadyConfigured reports whether the worktree itself already pins
	// version for manager and the manager's local link exists, so running it
	// again would change nothing.
	AlreadyConfigured(worktreePath string, manager domain.SDKManager, version string) bool
}

// SDKPort reads Flutter SDK pins and runs the SDK manager in a worktree.
type SDKPort interface {
	// Pins reads the pins declared in the worktree, falling back to the source
	// repository for files that are not committed (puro gitignores its own).
	Pins(worktreePath, sourceRepoRoot string) (domain.SDKPins, error)
	Use(worktreePath string, manager domain.SDKManager, version string) error
}

type RegistryPort interface {
	ListRecords() ([]domain.RegistryRecord, error)
	Get(name string) (domain.RegistryRecord, error)
	Upsert(record domain.RegistryRecord) error
	Remove(name string) (domain.RegistryRecord, error)
	MarkCompleted(name string) (domain.RegistryRecord, error)
}

type ConfigPort interface {
	Load() (domain.UserConfigDocument, error)
	Save(domain.UserConfigDocument) error
}

type PromptPort interface {
	Confirm(message string, nonInteractive, assumeYes bool) (bool, error)
	ConfirmWithToken(message, token string, nonInteractive, assumeYes bool) (bool, error)
	SelectOne(message string, choices []string, nonInteractive bool) (string, error)
	SelectPackages(message string, choices []string, nonInteractive bool) ([]string, error)
	AskText(message, defaultValue string, nonInteractive bool) (string, error)
}

type PubPort interface {
	DetectTool(repoPath string) (domain.PubTool, error)
	Clean(repoPath string, tool domain.PubTool) error
	RemoveLock(repoPath string) error
	Get(repoPath string, tool domain.PubTool) error
}

type UpdatePort interface {
	CheckBrewInstalled() error
	CheckOutdated(packageName string) (bool, string, string, error)
	Upgrade(packageName string) (string, error)
}

// JoinGitPort is the optional git capability behind `create --from-existing`.
// A git adapter without it cannot join existing branches.
type JoinGitPort interface {
	// InspectBranch reads what the repository knows about branch (matched
	// case-insensitively, real name returned): where it exists and how far the
	// local branch and origin are from each other. Online it fetches the
	// matching origin branch (typed fetch error on failure); offline it uses
	// the local refs. It never moves a local branch.
	// Refs differing only by case at one commit resolve as one branch
	// (BranchState.Resolution); at different commits it is a precondition error
	// listing each ref with its commit and ahead/behind counts.
	InspectBranch(repoRoot, branch string, offline bool) (domain.BranchState, error)
	// InspectBranchExact is InspectBranch for one exact, case-sensitive ref
	// (--branch-for): its case variants are ignored.
	InspectBranchExact(repoRoot, ref string, offline bool) (domain.BranchState, error)
	// InspectBranchPair re-reads a decision already planned: the local branch
	// spelled exactly local and the origin branch spelled exactly remote.
	InspectBranchPair(repoRoot, local, remote string, offline bool) (domain.BranchState, error)
	// SetUpstream makes the local branch track origin/<remote>, the remote's
	// real spelling ("" means the same as branch).
	SetUpstream(repoRoot, branch, remote string) error
	// CreateBranchFromOrigin creates the local branch from origin/<branch>.
	CreateBranchFromOrigin(repoRoot, branch string) error
	// FastForwardBranch moves the local branch to origin/<branch> only when it
	// holds no commit of its own; never resets, rebases or forces.
	FastForwardBranch(repoRoot, branch string) error
}

// SyncPort is the optional git capability behind `flutree sync`. A git adapter
// without it cannot sync. No method moves a local branch other than the one
// checked out in the worktree it is given.
type SyncPort interface {
	// FetchOriginBase fetches origin/<base> into its remote-tracking ref only.
	// It returns domain.ErrSyncNoOrigin (no origin remote),
	// domain.ErrOriginBaseMissing (origin has no such branch) or a typed
	// domain.ErrFetchFailed error (origin unreachable).
	FetchOriginBase(path, base string) error
	// OriginBaseExists reports whether refs/remotes/origin/<base> exists locally.
	OriginBaseExists(path, base string) bool
	// SyncWorktreeState reports the branch and any merge/rebase in progress.
	SyncWorktreeState(path string) (domain.SyncWorktreeState, error)
	// AheadBehindOrigin counts HEAD against origin/<base> from local refs.
	AheadBehindOrigin(path, base string) (ahead, behind int, err error)
	// PredictSyncConflicts lists the files merging origin/<base> would conflict
	// in, without touching the worktree.
	PredictSyncConflicts(path, base string) ([]string, error)
	// UpstreamChangedFiles lists the files origin/<base> changed since it
	// diverged from HEAD.
	UpstreamChangedFiles(path, base string) ([]string, error)
	// HeadSHA returns the commit HEAD points to.
	HeadSHA(path string) (string, error)
	// ChangedFiles lists the files that differ between two commits.
	ChangedFiles(path, from, to string) ([]string, error)
	// SyncUpdate applies action (fast_forward, merge or rebase). On a conflict it
	// aborts, verifies the worktree is restored and returns the files.
	SyncUpdate(path, base, action string) (conflicts []string, err error)
}

// PushStatusPort is the optional git capability behind the ready-to-push
// summary of status and the push plan. A git adapter without it reports every
// branch as "unknown" and plans nothing. It reads local refs only.
type PushStatusPort interface {
	// OriginBranchTracked reports whether refs/remotes/origin/<branch> exists.
	// known is false when the repository has no origin remote-tracking ref at
	// all, so the missing ref proves nothing.
	OriginBranchTracked(repoRoot, branch string) (tracked, known bool, err error)
	// UpstreamIsOrigin reports whether branch already tracks origin/<branch>.
	UpstreamIsOrigin(repoRoot, branch string) bool
}

// OriginBranchDeltaPort compares a branch with its own remote-tracking ref
// (refs/remotes/origin/<branch>), not with every origin ref: UnpushedCommits
// excludes whatever any origin branch contains, so it cannot say whether the
// destination branch itself is current. Local refs only.
type OriginBranchDeltaPort interface {
	// OriginBranchDelta counts the commits of branch missing from
	// origin/<branch> (ahead) and the commits of origin/<branch> missing from
	// branch (behind). known is false when origin/<branch> does not exist locally.
	OriginBranchDelta(repoRoot, branch string) (ahead, behind int, known bool, err error)
}

// RemoteHeadPort is the optional git capability behind `status --remote`: it
// asks origin (ls-remote, no fetch) whether a branch exists. An unreachable
// origin is a typed fetch error (domain.ErrFetchFailed).
type RemoteHeadPort interface {
	RemoteHeadExists(repoRoot, branch string) (bool, error)
}

// PushPort is the git capability behind `flutree push`: it pushes one branch
// with `git push [-u] origin <branch>` and never forces.
type PushPort interface {
	// PushBranch returns git's combined output; a non-nil error means the push
	// did not happen and the output says why.
	PushBranch(repoRoot, branch string, setUpstream bool) (output string, err error)
}
