package domain

import (
	"errors"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

type ErrorCategory string

const (
	CategoryUnexpected   ErrorCategory = "unexpected"
	CategoryInput        ErrorCategory = "input"
	CategoryPrecondition ErrorCategory = "precondition"
	CategoryGit          ErrorCategory = "git"
	CategoryPersistence  ErrorCategory = "persistence"
)

type AppError struct {
	Category ErrorCategory `json:"category"`
	Message  string        `json:"message"`
	Hint     string        `json:"hint,omitempty"`
	Code     int           `json:"code"`
	// Details is optional structured data for agents (for example the
	// `at_risk` list of a refused complete). It is additive: absent when empty.
	Details any   `json:"details,omitempty"`
	Cause   error `json:"-"`
}

func (e *AppError) Error() string { return e.Message }
func (e *AppError) Unwrap() error { return e.Cause }

func NewError(category ErrorCategory, code int, message, hint string, cause error) *AppError {
	return &AppError{Category: category, Code: code, Message: message, Hint: hint, Cause: cause}
}

// ErrFetchFailed marks a fetch (or remote lookup) that could not complete:
// network, authentication, unknown host or a remote that is not a repository.
// It is distinct from "the branch does not exist on the remote". Use
// errors.Is(err, ErrFetchFailed) to detect it.
var ErrFetchFailed = errors.New("fetch from remote failed")

// ErrMergeStateUnknown marks a branch whose merged state cannot be proven
// because git has no reflog for it (reflogs are optional and expire), so
// "ancestor of the base" cannot be told apart from "never committed to".
// Callers must report it as unknown, never as merged or unmerged.
var ErrMergeStateUnknown = errors.New("merge state unknown: reflog unavailable")

// NewFetchError builds the typed error for a failed fetch. It names the
// repository and the remote and carries git's own output as the hint.
func NewFetchError(repoName, remote, remoteURL, gitOutput string, cause error) *AppError {
	// Remote URLs may embed credentials (https://user:token@host/...). Never
	// let them reach stderr, --json or an MCP agent.
	remoteURL = RedactURLCredentials(remoteURL)
	gitOutput = RedactURLCredentials(gitOutput)
	hint := "Remote '" + remote + "'"
	if remoteURL != "" {
		hint += " (" + remoteURL + ")"
	}
	if gitOutput != "" {
		hint += ". git said: " + gitOutput
	}
	hint += ". Nothing was created from a stale ref; check the network and credentials, or run without remote sync."
	wrapped := ErrFetchFailed
	if cause != nil {
		wrapped = errors.Join(ErrFetchFailed, cause)
	}
	// Same category as the previous fetch failures ("git"), so --json
	// consumers keep seeing the category they already handle.
	return NewError(CategoryGit, 1,
		"Failed to sync repository '"+repoName+"' with remote '"+remote+"': fetch failed.", hint, wrapped)
}

// urlUserinfo matches the userinfo part of a URL ("scheme://user:pass@").
var urlUserinfo = regexp.MustCompile(`([a-zA-Z][a-zA-Z0-9+.-]*://)[^/@\s'"]+@`)

// RedactURLCredentials replaces the userinfo of every URL in text with "***",
// so "https://user:token@host/repo" becomes "https://***@host/repo".
func RedactURLCredentials(text string) string {
	return urlUserinfo.ReplaceAllString(text, "${1}***@")
}

// DiscoveredFlutterRepo is a Flutter repository, or one package of a
// repository that has no pubspec.yaml at its root.
type DiscoveredFlutterRepo struct {
	Name        string
	RepoRoot    string
	PackageName string
	// Subpath is set when this entry is one package that lives in a subfolder of
	// RepoRoot (slash-separated, relative to it); the repository itself has no
	// pubspec.yaml at its root. PackageName is then the name of that package and
	// the entry is selected as "<repo>:<subpath>". Empty for an ordinary
	// repository.
	Subpath string
	// Members are the selected packages of such a repository, set on the
	// repository-level entry of a plan (Subpath and PackageName stay empty):
	// one worktree is created for the whole repository and each member is a
	// package of the workspace.
	Members []RepoPackage
}

// RepoPackage is one package that lives in a subfolder of a repository.
type RepoPackage struct {
	// Name is the package name declared by <subpath>/pubspec.yaml.
	Name string `json:"name"`
	// Subpath is the folder of the package, relative to the repository root and
	// slash-separated (the `path:` of its git overrides).
	Subpath string `json:"subpath"`
}

// Selector is how a package of a repository without a root pubspec.yaml is
// selected: "<repo>:<subpath>". An ordinary repository is selected by its name.
func (r DiscoveredFlutterRepo) Selector() string {
	if r.Subpath == "" {
		return r.Name
	}
	return r.Name + ":" + r.Subpath
}

// SplitRepoSelector splits "<repo>:<subpath>" at its last colon. The repo part
// is a name or a path; a Windows drive (C:\x) and a leading "/" after the
// colon never count as a subpath. It returns the selector unchanged and an empty
// subpath when there is none.
func SplitRepoSelector(selector string) (repo, subpath string) {
	sel := strings.TrimSpace(selector)
	i := strings.LastIndex(sel, ":")
	if i <= 0 || i == len(sel)-1 {
		return sel, ""
	}
	base, rest := sel[:i], sel[i+1:]
	if len(base) == 1 || strings.HasPrefix(rest, "/") || strings.HasPrefix(rest, `\`) {
		return sel, ""
	}
	return base, rest
}

// CleanSubpath validates and normalizes a subpath: relative, inside the
// repository, slash-separated and not the repository root itself.
func CleanSubpath(subpath string) (string, bool) {
	sub := path.Clean(strings.ReplaceAll(strings.TrimSpace(subpath), `\`, "/"))
	if sub == "." || sub == ".." || strings.HasPrefix(sub, "../") || strings.HasPrefix(sub, "/") {
		return "", false
	}
	return sub, true
}

// SortRepoPackages orders members by subpath.
func SortRepoPackages(members []RepoPackage) {
	sort.Slice(members, func(i, j int) bool { return members[i].Subpath < members[j].Subpath })
}

// PackageNames lists the package names of the repository: its members, or the
// package at its root.
func (r DiscoveredFlutterRepo) PackageNames() []string {
	if len(r.Members) == 0 {
		if r.PackageName == "" {
			return nil
		}
		return []string{r.PackageName}
	}
	names := make([]string, 0, len(r.Members))
	for _, m := range r.Members {
		names = append(names, m.Name)
	}
	return names
}

// RepoSummary is one Flutter repository found in a folder, as agents see it.
type RepoSummary struct {
	Name          string `json:"name"`
	PackageName   string `json:"package_name"`
	RepoRoot      string `json:"repo_root"`
	CurrentBranch string `json:"current_branch"`
	// Subpath and Selector are set for a package of a repository that has no
	// pubspec.yaml at its root: such a repository is listed once per package
	// found one level below its root, and only "<repo>:<subpath>" (Selector)
	// selects it. Omitted for an ordinary repository.
	Subpath  string `json:"subpath,omitempty"`
	Selector string `json:"selector,omitempty"`
}

// RepoSDKPins reports the Flutter SDK versions a repository pins per manager.
type RepoSDKPins struct {
	FVMVersion string `json:"fvm_version,omitempty"`
	PuroEnv    string `json:"puro_env,omitempty"`
}

// RepoInspection describes one repository for planning a workspace.
type RepoInspection struct {
	Path          string `json:"path"`
	IsFlutter     bool   `json:"is_flutter"`
	Reason        string `json:"reason,omitempty"`
	Name          string `json:"name,omitempty"`
	PackageName   string `json:"package_name,omitempty"`
	RepoRoot      string `json:"repo_root,omitempty"`
	CurrentBranch string `json:"current_branch,omitempty"`
	// LocalBranches are the local branch names.
	LocalBranches []string    `json:"local_branches,omitempty"`
	SDK           RepoSDKPins `json:"sdk_pin"`
	// PathDependencies maps a pubspec dependency (dependencies and
	// dev_dependencies) to the `path:` it declares, exactly as written.
	PathDependencies map[string]string `json:"path_dependencies"`
	// Packages lists the packages found one level below the root of a repository
	// that has no pubspec.yaml there; each is selected as "<repo>:<subpath>".
	Packages []RepoPackage `json:"packages,omitempty"`
}

// BranchList is the set of start points available in a repository.
type BranchList struct {
	RepoPath string   `json:"repo_path"`
	Current  string   `json:"current"`
	Local    []string `json:"local"`
	// Remote are remote-tracking branches such as origin/main (no network).
	Remote []string `json:"remote"`
}

// Worktree and workspace statuses reported by list, status and the MCP tools.
const (
	StatusActive    = "active"
	StatusMissing   = "missing"
	StatusBroken    = "broken"
	StatusCompleted = "completed"
)

// Reasons that explain a broken worktree (the "reason" JSON field).
const (
	ReasonSourceRepoMissing     = "source_repo_missing"
	ReasonGitdirMissing         = "gitdir_missing"
	ReasonNotRegisteredInSource = "not_registered_in_source"
)

// RollupStatus folds the statuses of the worktrees of a workspace into one,
// worst first: broken, then missing, then active. Completed worktrees do not
// take part; a workspace with no checked worktree rolls up to active only
// when it has at least one active worktree, otherwise to completed.
func RollupStatus(statuses []string) string {
	rank := map[string]int{StatusActive: 1, StatusMissing: 2, StatusBroken: 3}
	worst := ""
	for _, st := range statuses {
		if rank[st] > rank[worst] {
			worst = st
		}
	}
	if worst == "" {
		return StatusCompleted
	}
	return worst
}

// WorktreeStatus is the live state of one worktree of a workspace.
type WorktreeStatus struct {
	Name     string `json:"name"`
	Role     string `json:"role"`
	Path     string `json:"path"`
	RepoRoot string `json:"repo_root"`
	Branch   string `json:"branch"`
	Exists   bool   `json:"exists"`
	Dirty    bool   `json:"dirty"`
	// DirtyError is set when git could not inspect the worktree for changes
	// (for example a corrupt index); Dirty is then not a statement about it.
	DirtyError string `json:"dirty_error,omitempty"`
	// Status is active, missing or broken (see the Status* constants); Reason
	// says why a worktree is broken.
	Status string `json:"status"`
	Reason string `json:"reason,omitempty"`
	// Overrides describes the pubspec_overrides.yaml of a package worktree; it
	// is omitted for the root, whose file is WorkspaceStatus.Overrides.
	Overrides *OverridesInfo `json:"pubspec_overrides,omitempty"`
	// Members lists the packages of a repository whose packages live in
	// subfolders (one worktree, several members), each with its own
	// pubspec_overrides.yaml. Omitted for an ordinary repository.
	Members []MemberStatus `json:"members,omitempty"`
	// BaseBranch, Ahead and Behind compare the worktree HEAD with the base it
	// was created from. They are omitted when the registry has no base or the
	// base no longer resolves; AheadBehindNote then says why.
	BaseBranch      string `json:"base_branch,omitempty"`
	Ahead           *int   `json:"ahead,omitempty"`
	Behind          *int   `json:"behind,omitempty"`
	AheadBehindNote string `json:"ahead_behind_note,omitempty"`
	// ComparedTo names the ref ahead/behind were measured against: origin/<base>
	// when that remote-tracking ref exists, else the local base.
	ComparedTo string `json:"compared_to,omitempty"`
	// LocalBaseBehind is how many commits the local <base> lacks versus
	// origin/<base>; it is present only when both refs exist. BaseWarning
	// explains a non-zero value.
	LocalBaseBehind *int   `json:"local_base_behind,omitempty"`
	BaseWarning     string `json:"base_warning,omitempty"`
	// HeadOK is whether git rev-parse --verify HEAD succeeds in the worktree;
	// present for an existing active worktree, with HeadRef the ref HEAD
	// points to (empty when detached). false means an unborn or broken HEAD:
	// status is broken, dirty is not checked and ahead/behind are not computed.
	HeadOK  *bool  `json:"head_ok,omitempty"`
	HeadRef string `json:"head_ref,omitempty"`
}

// MemberStatus is one package of a worktree that holds several packages.
type MemberStatus struct {
	Package   string        `json:"package"`
	Subpath   string        `json:"subpath"`
	Path      string        `json:"path"`
	Overrides OverridesInfo `json:"pubspec_overrides"`
}

// BaseComparison is the result of comparing a worktree HEAD with its base.
type BaseComparison struct {
	// ComparedTo is the ref used: origin/<base> when it exists, else the local base.
	ComparedTo string
	Ahead      int
	Behind     int
	// LocalBaseBehind is set when origin/<base> and the local <base> both exist.
	LocalBaseBehind *int
}

// OverridesInfo describes the generated pubspec_overrides.yaml of a workspace.
type OverridesInfo struct {
	Path   string `json:"path"`
	Exists bool   `json:"exists"`
	// Entries maps an overridden package to its spec (a path string, a version
	// string, or the decoded mapping for git/hosted specs).
	Entries map[string]any `json:"entries"`
}

// WorkspaceStatus is the state of a managed workspace: its worktrees, git
// dirtiness and generated files.
type WorkspaceStatus struct {
	Name   string `json:"name"`
	Branch string `json:"branch"`
	// Status rolls up from the worktrees, worst first (broken, missing, active);
	// a completed workspace stays completed. Reason is the reason of the worst
	// broken worktree.
	Status        string           `json:"status"`
	Reason        string           `json:"reason,omitempty"`
	ContainerPath string           `json:"container_path"`
	WorkspaceFile string           `json:"workspace_file,omitempty"`
	Root          WorktreeStatus   `json:"root"`
	Packages      []WorktreeStatus `json:"packages"`
	Overrides     OverridesInfo    `json:"pubspec_overrides"`
	// Linked is true when a pubspec.yaml of the workspace holds a flutree
	// managed block (link-remote); LinkedFiles lists those files.
	Linked      bool     `json:"linked"`
	LinkedFiles []string `json:"linked_files"`
	// StaleOverrides lists the managed-block overrides whose ref no longer
	// matches the real current branch of the repository they point to; empty
	// when none is stale. Re-run link-remote to refresh them.
	StaleOverrides []StaleOverride `json:"stale_overrides"`
	// ReadyToPush summarizes the unpushed commits and the branches missing on
	// origin, from local refs (see ReadyToPush).
	ReadyToPush *ReadyToPush `json:"ready_to_push"`
	// ReleasePlan is the full release order, present only when the root
	// reaches workspace packages through a hub (a member or not).
	ReleasePlan []ReleaseStep `json:"release_plan,omitempty"`
}

type RegistryRecord struct {
	Name      string `json:"name"`
	Branch    string `json:"branch"`
	Path      string `json:"path"`
	RepoRoot  string `json:"repo_root"`
	CreatedAt string `json:"created_at,omitempty"`
	Status    string `json:"status"`
	// BaseBranch is the base the worktree's branch was created from, as the
	// user gave it. Optional: records written before it existed omit it.
	BaseBranch string `json:"base_branch,omitempty"`
	// Subpaths are the packages of a repository that has no pubspec.yaml at its
	// root: the worktree holds all of them and each subfolder is a workspace
	// member. Optional and additive: records written before it existed, and every
	// ordinary repository, omit it and keep the package at the repository root.
	Subpaths []string `json:"subpaths,omitempty"`
}

type RegistryDocument struct {
	Version int              `json:"version"`
	Records []RegistryRecord `json:"records"`
}

type UserScopeConfig struct {
	Root string `json:"root,omitempty"`
}

type UserConfigDocument struct {
	Version   int                 `json:"version"`
	Scope     UserScopeConfig     `json:"scope"`
	Workspace UserWorkspaceConfig `json:"workspace"`
	SDK       UserSDKConfig       `json:"sdk"`
	// Cleanup is omitted from the file until a cleanup key is set.
	Cleanup *UserCleanupConfig `json:"cleanup,omitempty"`
	// Sync is omitted from the file until a sync key is set.
	Sync *UserSyncConfig `json:"sync,omitempty"`
	// Create holds create.* settings; omitted until one is set.
	Create *UserCreateConfig `json:"create,omitempty"`
	// Projects holds the per-project sections, keyed by the canonical absolute
	// path of the root repository. Omitted from the file until one is set.
	Projects map[string]UserProjectConfig `json:"projects,omitempty"`
	// Profiles holds the named team profiles (see Profile). Omitted from the
	// file until one is imported.
	Profiles map[string]Profile `json:"profiles,omitempty"`
	// ProfileSettings holds the profile.source key. Omitted until it is set.
	ProfileSettings *UserProfileConfig `json:"profile,omitempty"`
}

// UserProfileConfig is the profile section of the user config: where
// `flutree profile sync` reads the team profile from (a file or an https URL).
type UserProfileConfig struct {
	Source string `json:"source,omitempty"`
}

// UserProjectConfig is the per-project section: defaults for one root
// repository. Every field is optional.
type UserProjectConfig struct {
	// Packages is the default package selection (names, package names or
	// paths; relative paths resolve from the root repository).
	Packages []string `json:"packages,omitempty"`
	// BaseBranch is the base branch of the root repository.
	BaseBranch string `json:"base_branch,omitempty"`
	// PackageBase maps a package selector to its base branch.
	PackageBase map[string]string `json:"package_base,omitempty"`
	// SDKManager is the project's sdk.manager.
	SDKManager SDKManager `json:"sdk_manager,omitempty"`
	// UpdateLocalBase is sync.update_local_base (ask | always | never).
	UpdateLocalBase string `json:"update_local_base,omitempty"`
	// BranchTemplate names the new branch, for example "feature/{name}".
	BranchTemplate string `json:"branch_template,omitempty"`
	// BranchPattern is a regular expression every branch must match.
	BranchPattern string `json:"branch_pattern,omitempty"`
	// CopyRootFiles are the extra root file patterns to copy.
	CopyRootFiles []string `json:"copy_root_files,omitempty"`
}

// UserSyncConfig holds the persisted sync settings.
// UserCreateConfig holds the create.* global settings.
type UserCreateConfig struct {
	// BaseSource is create.base_source: local (default) starts each worktree
	// from the local <base>, origin from refs/remotes/origin/<base>.
	BaseSource string `json:"base_source,omitempty"`
}

// create.base_source values.
const (
	CreateBaseStartLocal  = "local"
	CreateBaseStartOrigin = "origin"
)

type UserSyncConfig struct {
	// UpdateLocalBase is ask | always | never; empty means "not configured" (ask).
	UpdateLocalBase string `json:"update_local_base,omitempty"`
}

// UserCleanupConfig holds the persisted cleanup settings.
type UserCleanupConfig struct {
	// StaleDays is the age, in days, after which a workspace is stale.
	// Zero means "not configured" (DefaultStaleDays).
	StaleDays int `json:"stale_days,omitempty"`
}

// DefaultStaleDays is the cleanup.stale_days default.
const DefaultStaleDays = 60

// UserSDKConfig holds the preferred Flutter SDK manager. Empty means auto.
type UserSDKConfig struct {
	Manager SDKManager `json:"manager,omitempty"`
}

// SDKManager selects which Flutter SDK manager prepares new worktrees.
type SDKManager string

const (
	SDKManagerAuto SDKManager = "auto"
	SDKManagerFVM  SDKManager = "fvm"
	SDKManagerPuro SDKManager = "puro"
	SDKManagerNone SDKManager = "none"
)

// SDKPins are the SDK versions a repository declares for each manager.
type SDKPins struct {
	FVMVersion string
	PuroEnv    string
}

// SDKSetupResult reports how the SDK was prepared in one worktree.
type SDKSetupResult struct {
	Repo    string `json:"repo"`
	Path    string `json:"path"`
	Manager string `json:"manager"`
	Version string `json:"version"`
	Status  string `json:"status"` // configured | skipped | failed
	Message string `json:"message,omitempty"`
	// RestoredFiles lists the tracked files the manager rewrote that flutree
	// put back with `git checkout` because only their formatting changed or
	// they carry the same version.
	RestoredFiles []string `json:"restored_files,omitempty"`
	// Warnings lists tracked files the manager changed for real (another
	// version) and that were therefore left untouched.
	Warnings []string `json:"warnings,omitempty"`
}

// PostCreateDirty lists what `git status --porcelain` reports in a new
// worktree besides the files flutree owns.
type PostCreateDirty struct {
	Repo  string   `json:"repo"`
	Path  string   `json:"path"`
	Files []string `json:"files"`
}

// Outcomes of updating a local base branch (LocalBaseUpdate.Status).
const (
	LocalBaseUpdated    = "updated"
	LocalBaseUpToDate   = "up_to_date"
	LocalBaseSkipped    = "skipped"
	LocalBaseFailed     = "failed"
	LocalBasePolicyAsk  = "ask"
	LocalBasePolicyAll  = "always"
	LocalBasePolicyNone = "never"
)

// LocalBaseUpdate reports what happened to the local <base> branch of one
// repository after its origin/<base> was fetched.
type LocalBaseUpdate struct {
	Repo    string `json:"repo"`
	Base    string `json:"base"`
	Status  string `json:"status"` // updated | up_to_date | skipped | failed
	Commits int    `json:"commits,omitempty"`
	Reason  string `json:"reason,omitempty"`
}

// LocalBaseState is what the git adapter knows about a local base branch
// relative to origin/<base>.
type LocalBaseState struct {
	// LocalExists is false when there is no local <base> branch.
	LocalExists bool
	// RemoteExists is false when refs/remotes/origin/<base> is missing.
	RemoteExists bool
	// Ahead counts commits of the local base that origin/<base> lacks.
	Ahead int
	// Behind counts commits of origin/<base> that the local base lacks.
	Behind int
	// CheckedOutAt is the worktree that has the local base checked out ("" when none).
	CheckedOutAt string
}

// StatusEntry is one line of `git status --porcelain`.
type StatusEntry struct {
	Code string // two-letter XY status
	Path string
}

// UserWorkspaceConfig holds persisted defaults for the generated VSCode
// workspace. A nil Generate means "not configured" (defaults to true).
type UserWorkspaceConfig struct {
	Generate *bool `json:"generate,omitempty"`
}

type GitWorktreeEntry struct {
	Path        string
	Head        string
	Branch      string
	IsBare      bool
	IsDetached  bool
	IsLocked    bool
	PruneReason string
	// Prunable is set when git reports the entry as prunable (its folder is gone).
	Prunable bool
}

type ListRow struct {
	Name     string `json:"name"`
	Branch   string `json:"branch"`
	Path     string `json:"path"`
	RepoRoot string `json:"repo_root"`
	Status   string `json:"status"`
	// Reason explains a broken status (source_repo_missing, gitdir_missing,
	// not_registered_in_source); it is omitted otherwise.
	Reason string `json:"reason,omitempty"`
	// PackageCount is the number of package repositories of the workspace.
	PackageCount int `json:"package_count"`
	// MemberCount is the number of packages in them; present only when it differs
	// from PackageCount (a repository whose packages live in subfolders holds
	// several).
	MemberCount int `json:"member_count,omitempty"`
	// SizeBytes is the disk size of the workspace (root plus packages) and
	// AgeDays its age; both are omitted for unmanaged worktrees. Stale is true
	// when AgeDays exceeds cleanup.stale_days.
	SizeBytes *int64 `json:"size_bytes,omitempty"`
	AgeDays   *int   `json:"age_days,omitempty"`
	Stale     bool   `json:"stale"`
}

type ListInput struct {
	ShowAll     bool
	GlobalScope bool
}

type CompleteInput struct {
	Name           string
	Yes            bool
	Force          bool
	NonInteractive bool
	// DeleteMergedBranches also deletes, once the worktrees are removed, each
	// workspace branch that is merged into origin/<base> (git branch -d).
	DeleteMergedBranches bool
}

// CommitRef is one commit, by abbreviated sha and subject.
type CommitRef struct {
	Sha     string `json:"sha"`
	Subject string `json:"subject"`
}

// WorktreeAtRisk is what completing a worktree would lose or leave unpushed: its
// uncommitted files (lost with the folder) and the commits of its branch that
// are on no origin ref (they survive on the kept branch).
type WorktreeAtRisk struct {
	Name     string `json:"name"`
	RepoRoot string `json:"repo_root"`
	Branch   string `json:"branch"`
	// DirtyFiles lists up to 50 paths of `git status --porcelain`; DirtyCount
	// is the full number.
	DirtyFiles []string `json:"dirty_files,omitempty"`
	DirtyCount int      `json:"dirty_count"`
	// UnpushedCommits counts the commits reachable from the branch and from no
	// origin ref; Unpushed lists the newest 20.
	UnpushedCommits int         `json:"unpushed_commits"`
	Unpushed        []CommitRef `json:"unpushed,omitempty"`
}

// Branch outcomes reported by complete --delete-merged-branches.
const (
	BranchDeleted = "deleted"
	BranchKept    = "kept"
)

// BranchOutcome reports what happened to one workspace branch after complete.
type BranchOutcome struct {
	RepoRoot string `json:"repo_root"`
	Branch   string `json:"branch"`
	Status   string `json:"status"` // deleted | kept
	// Reason says why a branch was kept; ComparedTo names the ref a merged
	// branch was checked against.
	Reason     string `json:"reason,omitempty"`
	ComparedTo string `json:"compared_to,omitempty"`
	// MergeMethod says how the merge was proven: ancestor (deleted with
	// git branch -d) or squash (content already in origin/<base>, deleted with
	// -D only because of that proof).
	MergeMethod string `json:"merge_method,omitempty"`
	// UnpushedCommits is set when the branch holds commits that are on no
	// origin ref: such a branch is never deleted.
	UnpushedCommits int `json:"unpushed_commits,omitempty"`
	// BaseBranch, BaseInferred and BaseSource describe a base inferred for a
	// record without base_branch (a recorded base is not repeated);
	// BaseAmbiguous and BaseCandidates report a tie between bases.
	BaseBranch     string          `json:"base_branch,omitempty"`
	BaseInferred   bool            `json:"base_inferred,omitempty"`
	BaseSource     string          `json:"base_source,omitempty"`
	BaseAmbiguous  bool            `json:"base_ambiguous,omitempty"`
	BaseCandidates []BaseCandidate `json:"base_candidates,omitempty"`
}

type CompleteResult struct {
	Record        RegistryRecord `json:"record"`
	RemovedBranch bool           `json:"removed_branch"`
	NextStep      string         `json:"next_step"`
	StaleCleaned  bool           `json:"stale_cleaned"`
	// Branches is present only with DeleteMergedBranches.
	Branches []BranchOutcome `json:"branches,omitempty"`
	// AtRisk lists the worktrees that had uncommitted files (removed with
	// --force) or unpushed commits (kept on their branch). Absent when none.
	AtRisk []WorktreeAtRisk `json:"at_risk,omitempty"`
}

type PubTool string

const (
	PubToolFlutter PubTool = "flutter"
	PubToolDart    PubTool = "dart"
)

type PubGetInput struct {
	Name  string
	Force bool
}

type PubGetRepoResult struct {
	Name string  `json:"name"`
	Path string  `json:"path"`
	Tool PubTool `json:"tool"`
	Role string  `json:"role"`
	// Subpath is set when pub get ran in one package of a repository that holds
	// several (Path is then that package's folder).
	Subpath string `json:"subpath,omitempty"`
}

type PubGetResult struct {
	WorkspaceName string             `json:"workspace_name"`
	Root          PubGetRepoResult   `json:"root"`
	Packages      []PubGetRepoResult `json:"packages"`
	Force         bool               `json:"force"`
}

type CleanInput struct {
	Force bool
}

type CleanResult struct {
	Record      RegistryRecord `json:"record"`
	Tool        PubTool        `json:"tool"`
	Force       bool           `json:"force"`
	LockRemoved bool           `json:"lock_removed"`
}

type CreateInput struct {
	Name string
	// SyncWithRemote says the apply will fetch every base from origin
	// (--sync-with-remote): the plan does not warn about a stale local base.
	SyncWithRemote bool
	Branch         string
	// BranchTemplate is an explicit template (--branch-template); it ranks
	// below Branch and above the project section and the profile.
	BranchTemplate string
	// Ticket (used verbatim) and Desc (slugified) fill {ticket} and {desc};
	// without a Name they also decide the workspace name.
	Ticket         string
	Desc           string
	BaseBranch     string
	ExecutionScope string
	// Repos is an optional explicit candidate set. When non-empty it replaces
	// the discovery of ExecutionScope (repositories may live in unrelated folders).
	Repos             []DiscoveredFlutterRepo
	RootSelector      string
	NoPackage         bool
	PackageSelectors  []string
	PackageBaseBranch map[string]string
	RootFiles         []string
	// RootFilesGiven marks RootFiles as explicit even when empty: an empty list
	// then overrides the project's copy_root_files instead of being ignored.
	RootFilesGiven    bool
	GenerateWorkspace bool
	Yes               bool
	NonInteractive    bool
	// RequirePackageBase makes a package without a base branch (from
	// PackageBaseBranch or the project config) an input error instead of a prompt
	// or the default. Agents set it: they must ask the user, never guess.
	RequirePackageBase bool
	// FromExisting joins or restores a ticket whose branches already exist
	// (create --from-existing): every repository uses its existing local or
	// origin branch and creates it only when neither has it. Offline reads
	// local refs instead of asking origin; it only applies with FromExisting.
	FromExisting bool
	Offline      bool
	// BranchFor picks the exact ref (branch spelling) to use per repository
	// under FromExisting; keys are repository selectors (name or path). The
	// branch applies to every other repository.
	BranchFor map[string]string
}

type PlannedWorktree struct {
	Repo       DiscoveredFlutterRepo
	Role       string
	Path       string
	Branch     string
	BaseBranch string
	// BaseSource says where BaseBranch came from: flag, project, global,
	// profile:<name>, prompt, or a detected origin_head or
	// local_default ("" when unknown).
	BaseSource string
	// Remote is the real spelling of the origin branch the local Branch tracks
	// under --from-existing ("" when origin has none). It differs from Branch
	// only when case variants were resolved as one branch.
	Remote string
	// StartRef is the full ref a new branch starts from when it is not the
	// local base: refs/remotes/origin/<base> with create.base_source=origin.
	StartRef string
}

// PackageOverridePlan is the pubspec_overrides.yaml a package worktree will get.
// Content is empty when the package is skipped; Note says why.
type PackageOverridePlan struct {
	Repo    string `json:"repo"`
	Path    string `json:"path"`
	Content string `json:"content,omitempty"`
	Note    string `json:"note,omitempty"`
}

// PackageOverrideResult reports what happened to the pubspec_overrides.yaml of
// one package worktree: written, unchanged or skipped (with a note).
type PackageOverrideResult struct {
	Repo   string `json:"repo"`
	Path   string `json:"path"`
	Status string `json:"status"`
	Note   string `json:"note,omitempty"`
}

type CreateDryPlan struct {
	NormalizedName  string
	ContainerPath   string
	Root            PlannedWorktree
	Packages        []PlannedWorktree
	RootFiles       []string
	OverridePath    string
	OverrideContent string
	// PackageOverrides are the override files of the package worktrees.
	PackageOverrides []PackageOverridePlan
	WorkspacePath    string
	WorkspaceFolders []string
	// ConfigFile is the local flutree config file whose project section took
	// part in the plan ("" when the root repository has no project section).
	// ConfigSources says which layer decided each value and is empty without
	// a section.
	ConfigFile    string
	ConfigSources ConfigSources
	// Profile is the name of the team profile applied to the plan ("" without one).
	Profile string
	// SDKManager and UpdateLocalBase are the settings resolved for Apply
	// (project section over global config); empty means "read the global config".
	SDKManager      SDKManager
	UpdateLocalBase string
	// FromExisting, Offline, BranchPlan and Warnings are set by
	// create --from-existing: the per-repository branch decision made while planning.
	FromExisting bool
	Offline      bool
	BranchPlan   []BranchPlanEntry
	Warnings     []string
}

type CreateApplyOptions struct {
	NonInteractive      bool
	ReuseExistingBranch bool
	SyncWithRemote      bool
	// FromExisting and Offline: see CreateInput.
	FromExisting bool
	Offline      bool
	// ConfirmLocalBaseUpdate answers the sync.update_local_base=ask question.
	// Nil means there is nobody to ask: the update is skipped.
	ConfirmLocalBaseUpdate func(message string) (bool, error) `json:"-"`
}

type CreateResult struct {
	Record           RegistryRecord `json:"record"`
	NextStep         string         `json:"next_step"`
	SelectedPackages []string       `json:"selected_packages"`
	WorkspacePath    string         `json:"workspace_path"`
	// ContainerPath is the folder that holds the whole workspace: root/,
	// packages/ and the .code-workspace file.
	ContainerPath string `json:"container_path,omitempty"`
	// AgentDir is the directory to open or launch a coding agent from (see
	// AgentDirFor) and AgentDirReason says why, so the agent can tell the user.
	AgentDir       string           `json:"agent_dir,omitempty"`
	AgentDirReason string           `json:"agent_dir_reason,omitempty"`
	SDKSetup       []SDKSetupResult `json:"sdk_setup,omitempty"`
	// PackageOverrides reports the pubspec_overrides.yaml of each package worktree.
	PackageOverrides []PackageOverrideResult `json:"package_overrides,omitempty"`
	// PostCreateDirty lists new worktrees that are not clean after creation.
	PostCreateDirty []PostCreateDirty `json:"post_create_dirty,omitempty"`
	// LocalBaseUpdates reports the local base branches offered a fast-forward
	// after a sync with origin.
	LocalBaseUpdates []LocalBaseUpdate `json:"local_base_updates,omitempty"`
	// ConfigSources says which layer decided each value; present only when the
	// root repository has a project section or a matching profile.
	ConfigSources ConfigSources `json:"config_sources,omitempty"`
	// Profile names the team profile applied ("" and omitted without one).
	Profile string `json:"profile,omitempty"`
	// BranchPlan is the per-repository branch decision of create --from-existing.
	BranchPlan []BranchPlanEntry `json:"branch_plan,omitempty"`
	// Linked is true when a created worktree already holds a flutree managed
	// block (pushed by the ticket's previous workspace); LinkedFiles lists the
	// pubspec files and LinkedAs the workspace name the block names when it is
	// not this workspace. Nothing is changed in those files.
	Linked      bool         `json:"linked,omitempty"`
	LinkedFiles []LinkedFile `json:"linked_files,omitempty"`
	LinkedAs    string       `json:"linked_as,omitempty"`
	// Warnings are non-fatal notes, for example that --offline used local refs.
	Warnings []string `json:"warnings,omitempty"`
}

// AgentDirFor returns the directory a coding agent should be opened from and
// why. Layout: <container>/root/<repo> holds the root worktree and
// <container>/packages/<repo> the package worktrees. With packages the agent
// must see both, so it opens from the container; a root-only workspace has
// nothing outside the root worktree.
func AgentDirFor(containerPath, rootPath string, hasPackages bool) (dir, reason string) {
	if hasPackages && containerPath != "" {
		return containerPath, "The workspace has package worktrees next to the root worktree; open the agent from the workspace folder so it sees root/ and packages/."
	}
	return rootPath, "Root-only workspace: open the agent from the root worktree."
}

type AddRepoSyncPolicy string

const (
	AddRepoSyncAuto   AddRepoSyncPolicy = "auto"
	AddRepoSyncAlways AddRepoSyncPolicy = "always"
	AddRepoSyncNever  AddRepoSyncPolicy = "never"
)

type AddRepoInput struct {
	WorkspaceName       string
	ExecutionScope      string
	RepoSelectors       []string
	PackageBranchSource map[string]string
	PackageBaseBranch   map[string]string
	RootFiles           []string
	// RootFilesGiven marks RootFiles as explicit even when empty (see CreateInput).
	RootFilesGiven      bool
	SyncPolicy          AddRepoSyncPolicy
	ReuseExistingBranch bool
	NonInteractive      bool
	// NoRelink keeps the managed blocks of a linked workspace as they are
	// instead of re-running link-remote for the new repositories.
	NoRelink bool
	// ConfirmLocalBaseUpdate answers the sync.update_local_base=ask question.
	// Nil means there is nobody to ask: the update is skipped.
	ConfirmLocalBaseUpdate func(message string) (bool, error) `json:"-"`
}

type AddRepoResult struct {
	WorkspaceName string   `json:"workspace_name"`
	AddedRepos    []string `json:"added_repos"`
	// AddedPackages lists, as "<repo>:<subpath>", the packages attached from
	// repositories that have no pubspec.yaml at their root. Omitted otherwise.
	AddedPackages  []string `json:"added_packages,omitempty"`
	OverridePath   string   `json:"override_path"`
	SelectedBranch string   `json:"selected_branch"`
	// ContainerPath, AgentDir and AgentDirReason: see CreateResult. After
	// add-repo the workspace always has packages, so AgentDir is the container.
	ContainerPath  string           `json:"container_path,omitempty"`
	AgentDir       string           `json:"agent_dir,omitempty"`
	AgentDirReason string           `json:"agent_dir_reason,omitempty"`
	SDKSetup       []SDKSetupResult `json:"sdk_setup,omitempty"`
	// PackageOverrides reports the pubspec_overrides.yaml of each package worktree.
	PackageOverrides []PackageOverrideResult `json:"package_overrides,omitempty"`
	// PostCreateDirty lists new worktrees that are not clean after creation.
	PostCreateDirty []PostCreateDirty `json:"post_create_dirty,omitempty"`
	// LocalBaseUpdates reports the local base branches offered a fast-forward
	// after a sync with origin.
	LocalBaseUpdates []LocalBaseUpdate `json:"local_base_updates,omitempty"`
	// ConfigSources says which layer decided each value; present only when the
	// root repository has a project section or a matching profile.
	ConfigSources ConfigSources `json:"config_sources,omitempty"`
	// Profile names the team profile applied ("" and omitted without one).
	Profile string `json:"profile,omitempty"`
	// LinkRefresh reports the managed blocks re-written for the new
	// repositories; present only when the workspace is linked.
	LinkRefresh *LinkRefresh `json:"link_refresh,omitempty"`
}

type UpdateInput struct {
	Check bool
	Apply bool
}

type UpdateResult struct {
	Mode         string `json:"mode"`
	Outdated     bool   `json:"outdated"`
	Current      string `json:"current"`
	Latest       string `json:"latest"`
	UpgradeNotes string `json:"upgrade_notes,omitempty"`
}

func NormalizePath(path string) string {
	if path == "" {
		return ""
	}
	abs, err := filepath.Abs(path)
	if err != nil {
		return filepath.Clean(path)
	}
	return abs
}

// DoctorSchema is the stable identifier of the `flutree doctor --json` document.
const DoctorSchema = "flutree.doctor/v1"

// Doctor item statuses.
const (
	DoctorOK   = "ok"
	DoctorWarn = "warn"
	DoctorErr  = "err"
)

// Doctor check identifiers, in report order.
const (
	DoctorCheckRegistry = "registry_vs_disk"
	DoctorCheckHealth   = "worktree_health"
	DoctorCheckPrunable = "prunable_worktrees"
	DoctorCheckSources  = "source_repos"
	DoctorCheckMerged   = "merged_branches"
	DoctorCheckDirty    = "dirty_worktrees"
	// DoctorCheckLinked appears only when a workspace holds a link-remote block.
	DoctorCheckLinked = "linked_overrides"
	DoctorCheckDisk   = "disk_usage"
	DoctorCheckMCP    = "mcp_binary"
	// DoctorCheckRefs appears only when a worktree HEAD does not resolve or a
	// source repository has a local branch literally named origin/<x>.
	DoctorCheckRefs = "git_refs"
)

// Doctor fix actions.
const (
	DoctorFixRemoveEntry            = "remove_registry_entry"
	DoctorFixRemoveWorktreeMetadata = "remove_worktree_metadata"
	// DoctorFixPruneWorktrees runs `git worktree prune` in a known source
	// repository. It is planned only when asked for (doctor --prune-worktrees).
	DoctorFixPruneWorktrees = "prune_worktrees"
	// DoctorFixRepairMCP rewrites the command of a flutree MCP client entry that
	// is broken or version-pinned to the stable binary path. Subject is the
	// client name; the file is backed up first.
	DoctorFixRepairMCP = "repair_mcp_entry"
)

// DoctorOptions tunes one doctor run.
type DoctorOptions struct {
	// Base forces the base branch of the merged_branches check (it wins over the
	// recorded base).
	Base string
	// PruneWorktrees plans a worktree prune fix for every known source
	// repository that still lists worktrees whose folder is gone.
	PruneWorktrees bool
}

// DoctorItem is one finding of a doctor check.
type DoctorItem struct {
	Status  string `json:"status"`
	Subject string `json:"subject,omitempty"`
	Message string `json:"message"`
	Path    string `json:"path,omitempty"`
	// SizeBytes is set by the disk_usage check.
	SizeBytes *int64 `json:"size_bytes,omitempty"`
	// Kind classifies an unregistered folder (registry_vs_disk check).
	Kind string `json:"kind,omitempty"`
	// BaseBranch, BaseInferred, BaseSource and MergeMethod describe a
	// merged_branches item. BaseSource says where the base came from: recorded,
	// flag, config, origin_head or closest.
	BaseBranch   string `json:"base_branch,omitempty"`
	BaseInferred bool   `json:"base_inferred,omitempty"`
	BaseSource   string `json:"base_source,omitempty"`
	MergeMethod  string `json:"merge_method,omitempty"`
	// BaseAmbiguous and BaseCandidates are set when several bases were at the
	// same distance: every candidate is listed with its own merged state.
	BaseAmbiguous  bool            `json:"base_ambiguous,omitempty"`
	BaseCandidates []BaseCandidate `json:"base_candidates,omitempty"`
	// StaleOverrides is set on a linked_overrides item that reports a stale
	// managed-block override (its ref no longer matches the repository branch).
	StaleOverrides []StaleOverride `json:"stale_overrides,omitempty"`
}

// DoctorCheck groups the findings of one check; Status is the worst of its items.
type DoctorCheck struct {
	ID     string       `json:"id"`
	Title  string       `json:"title"`
	Status string       `json:"status"`
	Items  []DoctorItem `json:"items"`
}

// DoctorFix is one safe action `doctor --fix` can apply. Subject is the
// registry record name or the source repository root.
type DoctorFix struct {
	Action      string `json:"action"`
	Subject     string `json:"subject"`
	Description string `json:"description"`
	// Diff is the change a repair_mcp_entry fix makes to the client config.
	Diff string `json:"diff,omitempty"`
}

// DoctorFixResult reports what happened to one fix: applied, skipped or failed.
type DoctorFixResult struct {
	Action  string `json:"action"`
	Subject string `json:"subject"`
	Status  string `json:"status"`
	Message string `json:"message,omitempty"`
	// Backup is the copy of the config file taken before a repair_mcp_entry fix.
	Backup string `json:"backup,omitempty"`
	// ManualFix is present on a failed remove_worktree_metadata fix and on the
	// remove_registry_entry fix that was kept because of it: the shell commands
	// that drop git's metadata by hand before running `flutree doctor --fix` again.
	ManualFix []string `json:"manual_fix,omitempty"`
}

// DoctorReport is the versioned document printed by `flutree doctor --json`
// and returned by the MCP doctor tool.
type DoctorReport struct {
	Schema  string        `json:"schema"`
	OK      bool          `json:"ok"`
	Summary DoctorSummary `json:"summary"`
	Checks  []DoctorCheck `json:"checks"`
	// Fixes are the safe actions --fix would apply for this report.
	Fixes []DoctorFix `json:"fixes"`
	// Applied lists the fixes applied by this run; it is omitted for a read-only run.
	Applied []DoctorFixResult `json:"applied,omitempty"`
}

// DoctorSummary counts the items per status.
type DoctorSummary struct {
	OK   int `json:"ok"`
	Warn int `json:"warn"`
	Err  int `json:"err"`
}
