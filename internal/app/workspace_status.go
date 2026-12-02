package app

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/EndersonPro/flutree/internal/domain"
)

// InspectService answers the read-only questions an agent asks before and
// after creating a workspace: which repositories exist, what a repository
// looks like, which branches it offers, and how a workspace is doing. It never
// writes anything.
type InspectService struct {
	git      GitPort
	sdk      SDKPort
	registry RegistryPort
}

func NewInspectService(git GitPort, sdk SDKPort, registry RegistryPort) *InspectService {
	return &InspectService{git: git, sdk: sdk, registry: registry}
}

// DiscoverRepos lists the Flutter repositories under scope with their branch.
func (s *InspectService) DiscoverRepos(scope string) ([]domain.RepoSummary, error) {
	if strings.TrimSpace(scope) == "" {
		return nil, domain.NewError(domain.CategoryInput, 2,
			"Scope is required.", "Pass the folder that contains the Flutter repositories.", nil)
	}
	repos, err := s.git.DiscoverFlutterRepos(scope)
	if err != nil {
		return nil, err
	}
	out := make([]domain.RepoSummary, 0, len(repos))
	for _, repo := range repos {
		branch, _ := s.git.CurrentBranch(repo.RepoRoot)
		summary := domain.RepoSummary{
			Name:          repo.Name,
			PackageName:   repo.PackageName,
			RepoRoot:      repo.RepoRoot,
			CurrentBranch: branch,
		}
		if repo.Subpath != "" {
			summary.Subpath, summary.Selector = repo.Subpath, repo.Selector()
		}
		out = append(out, summary)
	}
	return out, nil
}

// InspectRepo describes the repository at path. A directory that is not a
// Flutter repository is a valid answer (is_flutter=false); a path that does
// not exist is an input error.
func (s *InspectService) InspectRepo(path string) (domain.RepoInspection, error) {
	if strings.TrimSpace(path) == "" {
		return domain.RepoInspection{}, domain.NewError(domain.CategoryInput, 2,
			"Path is required.", "Pass the path of the repository to inspect.", nil)
	}
	root := domain.NormalizePath(path)
	info, err := os.Stat(root)
	if err != nil || !info.IsDir() {
		return domain.RepoInspection{}, domain.NewError(domain.CategoryInput, 2,
			"Path does not exist or is not a directory.", root, err)
	}
	repo, ok, err := s.git.InspectFlutterRepo(root)
	if err != nil {
		return domain.RepoInspection{}, err
	}
	result := domain.RepoInspection{Path: root, PathDependencies: map[string]string{}}
	if !ok {
		result.Reason = "Not a Flutter repository: it needs a .git entry and a pubspec.yaml with a name at the folder root."
		if inspector, can := s.git.(RepoPackagePort); can {
			if found, err := inspector.DetectRepoPackages(root); err == nil && len(found) > 0 {
				result.RepoRoot = root
				for _, pkg := range found {
					result.Packages = append(result.Packages, domain.RepoPackage{Name: pkg.PackageName, Subpath: pkg.Subpath})
				}
				result.Reason = "This repository has no pubspec.yaml at its root, but it has packages exactly one level below it. Select them as <repo>:<subpath> (for example " + found[0].Selector() + ") when you create a workspace or add a repository."
			}
		}
		return result, nil
	}
	result.IsFlutter = true
	result.Name = repo.Name
	result.PackageName = repo.PackageName
	result.RepoRoot = repo.RepoRoot

	if result.CurrentBranch, err = s.git.CurrentBranch(repo.RepoRoot); err != nil {
		return domain.RepoInspection{}, err
	}
	if result.LocalBranches, _, err = s.git.ListBranches(repo.RepoRoot); err != nil {
		return domain.RepoInspection{}, err
	}
	if s.sdk != nil {
		if pins, err := s.sdk.Pins(repo.RepoRoot, repo.RepoRoot); err == nil {
			result.SDK = domain.RepoSDKPins{FVMVersion: pins.FVMVersion, PuroEnv: pins.PuroEnv}
		}
	}
	pubspec := filepath.Join(repo.RepoRoot, "pubspec.yaml")
	for _, section := range []string{"dependencies", "dev_dependencies"} {
		set, err := readPubspecSection(pubspec, section)
		if err != nil {
			return domain.RepoInspection{}, domain.NewError(domain.CategoryInput, 2,
				"pubspec.yaml could not be parsed.", err.Error(), err)
		}
		for name, spec := range set {
			if dir, isPath := pathSpec(spec); isPath {
				result.PathDependencies[name] = dir
			}
		}
	}
	return result, nil
}

// ListBranches returns the local and origin/* branches of a repository.
func (s *InspectService) ListBranches(repoPath string) (domain.BranchList, error) {
	if strings.TrimSpace(repoPath) == "" {
		return domain.BranchList{}, domain.NewError(domain.CategoryInput, 2,
			"repo_path is required.", "Pass the path of the repository.", nil)
	}
	root := domain.NormalizePath(repoPath)
	if info, err := os.Stat(root); err != nil || !info.IsDir() {
		return domain.BranchList{}, domain.NewError(domain.CategoryInput, 2,
			"Path does not exist or is not a directory.", root, err)
	}
	local, remote, err := s.git.ListBranches(root)
	if err != nil {
		return domain.BranchList{}, err
	}
	current, err := s.git.CurrentBranch(root)
	if err != nil {
		return domain.BranchList{}, err
	}
	return domain.BranchList{RepoPath: root, Current: current, Local: local, Remote: remote}, nil
}

// WorkspaceStatus reports the worktrees of a managed workspace with their git
// dirtiness and the generated pubspec_overrides.yaml.
//
// Ahead/behind versus the base each worktree was created from is reported
// when the registry stores that base and it still resolves; otherwise the
// counts are omitted and ahead_behind_note says why. It never fails the status.
func (s *InspectService) WorkspaceStatus(name string) (domain.WorkspaceStatus, error) {
	return s.WorkspaceStatusWithRemote(name, false)
}

// WorkspaceStatusWithRemote is WorkspaceStatus; with remote it also asks origin
// (git ls-remote, no fetch) whether each workspace branch exists, so
// ready_to_push.repos[].on_origin is answered by origin instead of by local refs.
// An origin that cannot be queried never fails the status: that repository
// reports on_origin null, remote_checked false and a typed remote_error, and is
// left out of missing_on_origin.
func (s *InspectService) WorkspaceStatusWithRemote(name string, remote bool) (domain.WorkspaceStatus, error) {
	records, err := s.registry.ListRecords()
	if err != nil {
		return domain.WorkspaceStatus{}, err
	}
	lookup := strings.TrimSpace(name)
	var root *domain.RegistryRecord
	for i := range records {
		if records[i].Name == lookup || records[i].Name == normalizeWorktreeName(lookup) {
			if _, isPkg := splitPackageRecordName(records[i].Name); !isPkg {
				root = &records[i]
				break
			}
		}
	}
	if root == nil {
		return domain.WorkspaceStatus{}, domain.NewError(domain.CategoryPrecondition, 3,
			"Workspace '"+lookup+"' is not registered.",
			"Call list_worktrees to see the registered workspaces.", nil)
	}

	validator := newWorktreeValidator(s.git)
	status := domain.WorkspaceStatus{
		Name:          root.Name,
		Branch:        root.Branch,
		ContainerPath: filepath.Dir(filepath.Dir(root.Path)),
		Root:          s.worktreeStatus(validator, *root, "root"),
		Packages:      []domain.WorktreeStatus{},
	}
	prefix := root.Name + "__pkg__"
	for _, rec := range records {
		if strings.HasPrefix(rec.Name, prefix) {
			status.Packages = append(status.Packages, s.worktreeStatus(validator, rec, "package"))
		}
	}
	sort.Slice(status.Packages, func(i, j int) bool { return status.Packages[i].Name < status.Packages[j].Name })

	// The workspace status rolls up from its worktrees (broken, missing,
	// active); a completed workspace stays completed.
	states := []worktreeState{{Status: status.Root.Status, Reason: status.Root.Reason}}
	for _, pkg := range status.Packages {
		states = append(states, worktreeState{Status: pkg.Status, Reason: pkg.Reason})
	}
	if root.Status == domain.StatusCompleted {
		status.Status = domain.StatusCompleted
	} else {
		rolled := rollupStates(states)
		status.Status, status.Reason = rolled.Status, rolled.Reason
	}

	workspaceFile := filepath.Join(status.ContainerPath, root.Name+".code-workspace")
	if _, err := os.Stat(workspaceFile); err == nil {
		status.WorkspaceFile = workspaceFile
	}

	status.Overrides = readOverridesInfo(filepath.Join(root.Path, overrideFileName))
	for i := range status.Packages {
		if len(status.Packages[i].Members) > 0 {
			continue // each member has its own file, see Members
		}
		info := readOverridesInfo(filepath.Join(status.Packages[i].Path, overrideFileName))
		status.Packages[i].Overrides = &info
	}
	worktrees := []string{root.Path}
	for _, pkg := range status.Packages {
		worktrees = append(worktrees, pkg.Path)
	}
	status.LinkedFiles = linkedPubspecs("", worktrees...)
	status.Linked = len(status.LinkedFiles) > 0
	status.StaleOverrides = staleOverrides(s.git, root.Name, status.LinkedFiles, worktrees)

	members := []readyMember{{rec: *root, role: "root", status: status.Root}}
	for i, rec := range records {
		if strings.HasPrefix(rec.Name, prefix) {
			for _, pkg := range status.Packages {
				if pkg.Path == records[i].Path {
					members = append(members, readyMember{rec: rec, role: "package", status: pkg})
				}
			}
		}
	}
	ready, err := s.readyToPush(members, remote)
	if err != nil {
		return domain.WorkspaceStatus{}, err
	}
	status.ReadyToPush = &ready
	// The release order, only when the root reaches packages through a hub. It
	// never fails the status; without --remote nothing is asked from origin.
	if port, ok := s.git.(LinkRemoteGitPort); ok {
		if plan, err := NewLinkRemoteService(s.registry, port, nil).WorkspaceReleasePlan(root.Name, !remote); err == nil {
			status.ReleasePlan = plan
		}
	}
	return status, nil
}

type readyMember struct {
	rec    domain.RegistryRecord
	role   string
	status domain.WorktreeStatus
}

// readyToPush builds the ready-to-push summary from local refs. With remote,
// origin answers on_origin through ls-remote. Worktrees that are missing or
// broken are left out: there is nothing to push from them.
func (s *InspectService) readyToPush(members []readyMember, remote bool) (domain.ReadyToPush, error) {
	out := domain.ReadyToPush{Repos: []domain.ReadyToPushRepo{}, MissingOnOrigin: []string{}}
	fetchedPort, _ := s.git.(LocalRefsFetchedPort)
	var oldest time.Time
	fetchUnknown := false
	answered, failed := 0, 0
	statusPort, _ := s.git.(PushStatusPort)
	unpushedPort, _ := s.git.(UnpushedPort)
	remotePort, _ := s.git.(RemoteHeadPort)
	for _, m := range members {
		if !m.status.Exists || m.status.Status == domain.StatusBroken {
			continue
		}
		repoName := filepath.Base(m.rec.RepoRoot)
		branch, err := s.git.CurrentBranch(m.rec.Path)
		if err != nil {
			branch = m.rec.Branch
		}
		entry := domain.ReadyToPushRepo{Repo: repoName, Role: m.role, Branch: branch, OnOrigin: domain.OnOriginUnknown, RemoteSource: domain.RemoteSourceLocalRefs}
		unpushedKnown := false
		if branch != "" {
			if unpushedPort != nil {
				if commits, known, err := unpushedPort.UnpushedCommits(m.rec.Path, branch); err == nil && known {
					entry.UnpushedCommits = len(commits)
					unpushedKnown = true
				}
			}
			if statusPort != nil {
				if tracked, known, err := statusPort.OriginBranchTracked(m.rec.Path, branch); err == nil && known {
					entry.OnOrigin = domain.OnOriginNo
					if tracked {
						entry.OnOrigin = domain.OnOriginYes
					}
				}
			}
			// An existing destination is compared with its own origin branch,
			// the same rule as push (the aggregate count above also excludes
			// commits other origin branches hold).
			if deltaPort, ok := s.git.(OriginBranchDeltaPort); ok && entry.OnOrigin == domain.OnOriginYes {
				if ahead, _, known, err := deltaPort.OriginBranchDelta(m.rec.Path, branch); err == nil && known {
					entry.UnpushedCommits = ahead
					unpushedKnown = true
				}
			}
			if remote && remotePort != nil {
				found, err := remotePort.RemoteHeadExists(m.rec.Path, branch)
				switch {
				case err != nil:
					entry.OnOrigin = domain.OnOriginNotChecked
					entry.RemoteError = remoteStatusError(err)
				case found:
					entry.OnOrigin = domain.OnOriginYes
					entry.RemoteChecked, entry.RemoteSource = true, domain.RemoteSourceOrigin
				default:
					entry.OnOrigin = domain.OnOriginNo
					entry.RemoteChecked, entry.RemoteSource = true, domain.RemoteSourceOrigin
				}
			}
		}
		if entry.RemoteSource == domain.RemoteSourceOrigin {
			answered++
		} else {
			if remote {
				failed++
			}
			// The counts (and, without --remote, on_origin) come from local refs.
			var at time.Time
			known := false
			if fetchedPort != nil {
				at, known = fetchedPort.LocalRefsFetchedAt(m.rec.Path)
			}
			if known {
				entry.LocalRefsFetchedAt = at.UTC().Format(time.RFC3339)
				if oldest.IsZero() || at.Before(oldest) {
					oldest = at
				}
			} else {
				fetchUnknown = true
			}
		}
		entry.NewBranch = entry.OnOrigin == domain.OnOriginNo
		out.TotalUnpushed += entry.UnpushedCommits
		// Same rule as push: a branch origin lacks but that has no commits of
		// its own has nothing to push, so it stays visible per repo
		// (new_branch) but is not "missing on origin". When the local refs
		// cannot count the commits, push sends the branch as it is.
		if entry.NewBranch && (entry.UnpushedCommits > 0 || !unpushedKnown) {
			out.MissingOnOrigin = append(out.MissingOnOrigin, repoName)
		}
		// Origin was not checked: on_origin stays null and the local refs'
		// answer moves to on_origin_local, never presented as origin's.
		if !entry.RemoteChecked {
			if entry.RemoteError == nil {
				local := entry.OnOrigin
				entry.OnOriginLocal = &local
			}
			entry.OnOrigin = domain.OnOriginNotChecked
			entry.RefsFetchedAt = entry.LocalRefsFetchedAt
		}
		out.Repos = append(out.Repos, entry)
	}
	switch {
	case remote && failed == 0:
		out.RemoteChecked, out.RemoteSource = true, domain.RemoteSourceOrigin
	case answered > 0:
		out.RemoteSource = domain.RemoteSourceMixed
	default:
		out.RemoteSource = domain.RemoteSourceLocalRefs
	}
	if !oldest.IsZero() && !fetchUnknown {
		out.LocalRefsFetchedAt = oldest.UTC().Format(time.RFC3339)
	}
	return out, nil
}

// LocalRefsFetchedPort is the optional git capability behind
// local_refs_fetched_at: when the remote-tracking refs were last updated.
type LocalRefsFetchedPort interface {
	LocalRefsFetchedAt(path string) (at time.Time, ok bool)
}

// readOverridesInfo reports whether a pubspec_overrides.yaml exists and its
// parsed entries.
func readOverridesInfo(overridePath string) domain.OverridesInfo {
	info := domain.OverridesInfo{Path: overridePath, Entries: map[string]any{}}
	if _, err := os.Stat(overridePath); err == nil {
		info.Exists = true
		if set, err := readOverridesSection(overridePath); err == nil {
			for pkg, node := range set {
				var spec any
				if node.Decode(&spec) == nil {
					info.Entries[pkg] = spec
				}
			}
		}
	}
	return info
}

func (s *InspectService) worktreeStatus(v *worktreeValidator, rec domain.RegistryRecord, role string) domain.WorktreeStatus {
	name := rec.Name
	if pkg, isPkg := splitPackageRecordName(rec.Name); isPkg {
		name = strings.TrimPrefix(rec.Name, pkg+"__pkg__")
	}
	out := domain.WorktreeStatus{Name: name, Role: role, Path: rec.Path, RepoRoot: rec.RepoRoot, Branch: rec.Branch}
	for _, sub := range rec.Subpaths {
		dir := filepath.Join(rec.Path, filepath.FromSlash(sub))
		out.Members = append(out.Members, domain.MemberStatus{
			Package:   readPackageNameFromWorktree(dir),
			Subpath:   sub,
			Path:      dir,
			Overrides: readOverridesInfo(filepath.Join(dir, overrideFileName)),
		})
	}
	sort.Slice(out.Members, func(i, j int) bool { return out.Members[i].Subpath < out.Members[j].Subpath })
	state := v.Validate(rec)
	out.Status, out.Reason = state.Status, state.Reason
	headBroken := false
	if info, err := os.Stat(rec.Path); err == nil && info.IsDir() {
		out.Exists = true
		ok, ref := true, ""
		// A worktree the validator already found broken keeps its reason.
		if out.Status == domain.StatusActive {
			ok, ref = headResolves(s.git, rec.Path)
			out.HeadOK = &ok
		}
		if !ok {
			// An unborn HEAD: git status would list every tracked file as
			// added, so the worktree is never reported clean.
			headBroken = true
			out.HeadRef = ref
			out.Status, out.Reason = domain.StatusBroken, "HEAD does not resolve ("+ref+")"
			out.DirtyError = out.Reason
		} else {
			dirty, dirtyErr := s.git.IsDirty(rec.Path)
			out.Dirty = dirty
			if dirtyErr != nil {
				out.DirtyError = dirtyErr.Error()
			}
		}
	}
	base := strings.TrimSpace(rec.BaseBranch)
	switch {
	case headBroken:
		out.BaseBranch = base
		out.AheadBehindNote = "HEAD does not resolve (" + out.HeadRef + "), so ahead/behind is not available. " + brokenHeadHint(rec.Path, rec.RepoRoot, out.HeadRef)
	case base == "":
		out.AheadBehindNote = "No base branch is recorded for this worktree (created before flutree stored it), so ahead/behind is not available."
	case !out.Exists:
		out.BaseBranch = base
		out.AheadBehindNote = "The worktree folder no longer exists, so ahead/behind is not available."
	default:
		out.BaseBranch = base
		cmp, err := s.git.CompareBase(rec.Path, base)
		switch {
		case err != nil && out.Status == domain.StatusBroken:
			out.AheadBehindNote = "The worktree is broken (" + out.Reason + "), so ahead/behind is not available."
		case err != nil:
			out.AheadBehindNote = "Base '" + base + "' could not be resolved in this repository, so ahead/behind is not available."
		default:
			ahead, behind := cmp.Ahead, cmp.Behind
			out.Ahead, out.Behind = &ahead, &behind
			out.ComparedTo = cmp.ComparedTo
			if cmp.LocalBaseBehind != nil {
				n := *cmp.LocalBaseBehind
				out.LocalBaseBehind = &n
				if n > 0 {
					out.BaseWarning = localBaseWarning(base, n, cmp.ComparedTo)
				}
			}
		}
	}
	return out
}

// localBaseWarning explains that the local base branch is stale and that
// ahead/behind were measured against the remote-tracking ref instead.
func localBaseWarning(base string, behind int, comparedTo string) string {
	unit := "commits"
	if behind == 1 {
		unit = "commit"
	}
	return fmt.Sprintf("local %s is %d %s behind %s; ahead/behind is measured against %s", base, behind, unit, comparedTo, comparedTo)
}
