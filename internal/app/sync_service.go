package app

import (
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"strings"

	"github.com/EndersonPro/flutree/internal/domain"
)

// syncLinker refreshes the link-remote managed blocks of a linked workspace.
type syncLinker interface {
	Run(input domain.LinkRemoteInput) (domain.LinkRemoteResult, error)
}

// SyncService brings origin/<base> into every repository of a workspace:
// fetch, then fast-forward, merge (the default) or rebase, one repository at a
// time. A repository that cannot be synced safely is skipped with a reason, a
// conflict is aborted and reported, and the others carry on. A local base
// branch is never moved.
type SyncService struct {
	registry RegistryPort
	git      GitPort
	linker   syncLinker
}

func NewSyncService(registry RegistryPort, git GitPort) *SyncService {
	return &SyncService{registry: registry, git: git}
}

// WithLinkRefresh makes sync re-run link-remote (idempotent) when a linked
// workspace's pubspec.yaml files changed.
func (s *SyncService) WithLinkRefresh(linker syncLinker) *SyncService {
	s.linker = linker
	return s
}

type syncMember struct {
	rec      domain.RegistryRecord
	role     string
	repoName string
}

// Run syncs the workspace. With input.DryRun it fetches origin/<base> (unless
// Offline) and reports what would happen without changing any worktree.
func (s *SyncService) Run(input domain.SyncInput) (domain.SyncResult, error) {
	sp, ok := s.git.(SyncPort)
	if !ok {
		return domain.SyncResult{}, domain.NewError(domain.CategoryUnexpected, 1, "This git adapter cannot sync.", "", nil)
	}
	strategy := strings.TrimSpace(input.Strategy)
	if strategy == "" {
		strategy = domain.SyncStrategyMerge
	}
	if strategy != domain.SyncStrategyMerge && strategy != domain.SyncStrategyFFOnly && strategy != domain.SyncStrategyRebase {
		return domain.SyncResult{}, domain.NewError(domain.CategoryInput, 2, "Invalid sync strategy: '"+strategy+"'.", "Use merge (default), ff-only or rebase.", nil)
	}
	name := strings.TrimSpace(input.Name)
	if name == "" {
		return domain.SyncResult{}, domain.NewError(domain.CategoryInput, 2, "Missing workspace name.", "Usage: flutree sync <workspace> [--dry-run] [--yes]", nil)
	}
	records, err := s.registry.ListRecords()
	if err != nil {
		return domain.SyncResult{}, err
	}
	root, packages, err := resolveWorkspaceRecords(name, records)
	if err != nil {
		return domain.SyncResult{}, err
	}
	members := []syncMember{{rec: root, role: "root", repoName: filepath.Base(root.RepoRoot)}}
	for _, pkg := range packages {
		members = append(members, syncMember{rec: pkg, role: "package", repoName: filepath.Base(pkg.RepoRoot)})
	}
	selected := members
	if repo := strings.TrimSpace(input.Repo); repo != "" {
		selected = nil
		names := make([]string, 0, len(members))
		for _, m := range members {
			names = append(names, m.repoName)
			if m.repoName == repo {
				selected = append(selected, m)
			}
		}
		if len(selected) == 0 {
			return domain.SyncResult{}, domain.NewError(domain.CategoryInput, 2, "Unknown repository '"+repo+"' in workspace '"+root.Name+"'.", "Use one of: "+strings.Join(names, ", ")+".", nil)
		}
	}

	result := domain.SyncResult{
		Schema: domain.SyncSchema, Workspace: root.Name, DryRun: input.DryRun, Offline: input.Offline,
		Strategy: strategy, Repos: []domain.SyncRepo{},
	}
	pubspecChanged := false
	var pending []asideBlock
	for _, m := range selected {
		repo, changed := s.syncRepo(sp, root.Name, m, input, strategy, &pending)
		pubspecChanged = pubspecChanged || changed
		result.Repos = append(result.Repos, repo)
	}
	for _, repo := range result.Repos {
		result.Summary.Repos++
		switch repo.Action {
		case domain.SyncActionUpToDate:
			result.Summary.UpToDate++
		case domain.SyncActionSkipped:
			result.Summary.Skipped++
		case domain.SyncActionConflict:
			result.Summary.Conflicts++
		case domain.SyncActionFailed:
			result.Summary.Failed++
		default:
			result.Summary.Updated++
		}
	}

	if pubspecChanged {
		s.refreshAfterPubspecChange(&result, root, packages, members, len(pending) > 0)
	}
	s.warnUnrestored(&result, pending)
	return result, nil
}

// syncRepo syncs one repository and reports whether its pubspec.yaml changed.
// A managed block that the update changed underneath is added to pending: the
// link refresh regenerates it.
func (s *SyncService) syncRepo(sp SyncPort, ws string, m syncMember, input domain.SyncInput, strategy string, pending *[]asideBlock) (domain.SyncRepo, bool) {
	rec := m.rec
	repo := domain.SyncRepo{
		Repo: m.repoName, Role: m.role, Path: rec.Path, Branch: rec.Branch, Base: strings.TrimSpace(rec.BaseBranch),
		Action: domain.SyncActionSkipped, Conflicts: []string{}, OverridesRegenerated: []string{},
	}
	skip := func(reason string) (domain.SyncRepo, bool) {
		repo.Action, repo.Reason = domain.SyncActionSkipped, reason
		return repo, false
	}
	fail := func(err error) (domain.SyncRepo, bool) {
		repo.Action, repo.Reason = domain.SyncActionFailed, describeSyncError(err)
		return repo, false
	}

	if info, err := os.Stat(rec.Path); err != nil || !info.IsDir() {
		return skip("the worktree folder does not exist; run 'flutree doctor'")
	}
	if repo.Base == "" {
		return skip("no base branch is recorded for this repository")
	}
	state, err := sp.SyncWorktreeState(rec.Path)
	if err != nil {
		return fail(err)
	}
	if state.Operation != "" {
		return skip("a " + state.Operation + " is in progress; finish or abort it first")
	}
	if state.Detached {
		return skip("HEAD is detached (not on a branch)")
	}
	repo.Branch = state.Branch
	dirty, aside, err := s.dirtyFiles(rec.Path, ws)
	if err != nil {
		return fail(err)
	}
	if dirty > 0 {
		return skip(fmt.Sprintf("uncommitted changes (%d file(s)); commit or stash them first", dirty))
	}

	if !input.Offline {
		switch err := sp.FetchOriginBase(rec.Path, repo.Base); {
		case errors.Is(err, domain.ErrSyncNoOrigin):
			return skip("the repository has no origin remote")
		case errors.Is(err, domain.ErrOriginBaseMissing):
			return skip("origin has no branch '" + repo.Base + "'")
		case errors.Is(err, domain.ErrFetchFailed):
			repo.Action, repo.Reason = domain.SyncActionFailed, describeSyncFetchError(err)
			return repo, false
		case err != nil:
			return fail(err)
		}
	}
	if !sp.OriginBaseExists(rec.Path, repo.Base) {
		return skip("origin/" + repo.Base + " is not available locally; run without --offline to fetch it")
	}
	repo.Ahead, repo.Behind, err = sp.AheadBehindOrigin(rec.Path, repo.Base)
	if err != nil {
		return fail(err)
	}
	if repo.Behind == 0 {
		repo.Action = domain.SyncActionUpToDate
		return repo, false
	}

	switch {
	case repo.Ahead == 0:
		repo.Action = domain.SyncActionFastForward
	case strategy == domain.SyncStrategyFFOnly:
		return skip(fmt.Sprintf("diverged: %d own commit(s) and --ff-only cannot fast-forward; use the default merge or --rebase", repo.Ahead))
	case strategy == domain.SyncStrategyRebase:
		repo.Action = domain.SyncActionRebase
	default:
		repo.Action = domain.SyncActionMerge
	}

	if input.DryRun {
		if repo.Action != domain.SyncActionFastForward {
			if files, err := sp.PredictSyncConflicts(rec.Path, repo.Base); err == nil && len(files) > 0 {
				repo.Action, repo.Conflicts = domain.SyncActionConflict, files
			}
		}
		if files, err := sp.UpstreamChangedFiles(rec.Path, repo.Base); err == nil {
			repo.PubspecChanged = anyPubspec(files)
		}
		return repo, repo.PubspecChanged
	}

	before, err := sp.HeadSHA(rec.Path)
	if err != nil {
		return fail(err)
	}
	// The managed blocks are flutree's own temporary change: set them aside so
	// git sees a clean worktree, and put them back exactly as they were when
	// the update fails or conflicts.
	if len(aside) > 0 {
		if err := s.setAside(rec.Path, aside); err != nil {
			putBackExactly(aside)
			return fail(err)
		}
	}
	planned := repo.Action
	conflicts, err := sp.SyncUpdate(rec.Path, repo.Base, planned)
	if err != nil {
		putBackExactly(aside)
		return fail(err)
	}
	if len(conflicts) > 0 {
		putBackExactly(aside)
		repo.Action, repo.Conflicts = domain.SyncActionConflict, conflicts
		repo.Reason = "the " + planned + " conflicts and was aborted; the worktree is unchanged"
		return repo, false
	}
	*pending = append(*pending, s.putBack(aside)...)
	repo.Applied = true
	after, err := sp.HeadSHA(rec.Path)
	if err != nil {
		return repo, false
	}
	if files, err := sp.ChangedFiles(rec.Path, before, after); err == nil {
		repo.PubspecChanged = anyPubspec(files)
	}
	return repo, repo.PubspecChanged
}

// asideBlock is a pubspec.yaml whose only uncommitted change is a managed block
// of the workspace: original is the file as found, stripped the same file with
// the blocks removed, which is byte-identical to what HEAD holds.
type asideBlock struct {
	file, rel, original, stripped string
}

// dirtyFiles counts the uncommitted entries of a worktree. A pubspec.yaml whose
// only change is the managed block of link-remote is not counted: it is
// flutree's own temporary change, not work to protect. The block is verified,
// not assumed: removing it must give back exactly the committed file, otherwise
// the file counts as the user's change. The verified files are returned so sync
// can set them aside while it updates the branch.
func (s *SyncService) dirtyFiles(worktree, ws string) (int, []asideBlock, error) {
	status, ok := s.git.(WorktreeStatusPort)
	if !ok {
		n, err := s.git.DirtyFileCount(worktree)
		return n, nil, err
	}
	entries, err := status.StatusEntries(worktree)
	if err != nil {
		return 0, nil, err
	}
	managed := map[string]string{}
	for _, file := range linkedPubspecs(ws, worktree) {
		if rel, err := filepath.Rel(worktree, file); err == nil {
			managed[filepath.ToSlash(rel)] = file
		}
	}
	count := 0
	var aside []asideBlock
	for _, entry := range entries {
		if file, isManaged := managed[entry.Path]; isManaged && entry.Code == " M" {
			if block, ok := s.verifyBlockOnly(status, worktree, ws, entry.Path, file); ok {
				aside = append(aside, block)
				continue
			}
		}
		count++
	}
	return count, aside, nil
}

func (s *SyncService) verifyBlockOnly(status WorktreeStatusPort, worktree, ws, rel, file string) (asideBlock, bool) {
	raw, err := os.ReadFile(file)
	if err != nil {
		return asideBlock{}, false
	}
	stripped, _, err := stripManagedBlock(string(raw), ws, nil)
	if err != nil || stripped == string(raw) {
		return asideBlock{}, false
	}
	head, found, err := status.HeadFile(worktree, rel)
	if err != nil || !found || head != stripped {
		return asideBlock{}, false
	}
	return asideBlock{file: file, rel: rel, original: string(raw), stripped: stripped}, true
}

// setAside writes the committed content of every block file and checks that git
// agrees the worktree is clean.
func (s *SyncService) setAside(worktree string, aside []asideBlock) error {
	for _, a := range aside {
		if err := os.WriteFile(a.file, []byte(a.stripped), 0o644); err != nil {
			return err
		}
	}
	status, ok := s.git.(WorktreeStatusPort)
	if !ok {
		return nil
	}
	entries, err := status.StatusEntries(worktree)
	if err != nil {
		return err
	}
	if len(entries) > 0 {
		return domain.NewError(domain.CategoryGit, 1, "Could not set the link-remote managed block aside before syncing.",
			"The worktree is still not clean ("+entries[0].Path+"); nothing was synced and the block was put back.", nil)
	}
	return nil
}

// putBackExactly restores the original bytes of every set-aside file: the
// worktree ends exactly as it was before sync.
func putBackExactly(aside []asideBlock) {
	for _, a := range aside {
		_ = os.WriteFile(a.file, []byte(a.original), 0o644)
	}
}

// putBack restores a block file the update did not touch to its original
// bytes. A file the update changed (upstream edited the pubspec.yaml) cannot
// take the old block back; it is returned for the link refresh to regenerate.
func (s *SyncService) putBack(aside []asideBlock) []asideBlock {
	var changed []asideBlock
	for _, a := range aside {
		current, err := os.ReadFile(a.file)
		if err == nil && string(current) != a.stripped {
			changed = append(changed, a)
			continue
		}
		_ = os.WriteFile(a.file, []byte(a.original), 0o644)
	}
	return changed
}

// warnUnrestored reports a managed block that the update replaced and that the
// link refresh did not bring back.
func (s *SyncService) warnUnrestored(result *domain.SyncResult, pending []asideBlock) {
	for _, a := range pending {
		raw, err := os.ReadFile(a.file)
		if err == nil && len(findLinkedWorkspaces(string(raw))) > 0 {
			continue
		}
		result.Warnings = append(result.Warnings, "The link-remote managed block of "+a.rel+" in '"+filepath.Base(filepath.Dir(a.file))+"' could not be restored after the sync changed that file; run 'flutree link-remote "+result.Workspace+"' to add it again.")
	}
}

func anyPubspec(files []string) bool {
	for _, file := range files {
		if path.Base(file) == "pubspec.yaml" {
			return true
		}
	}
	return false
}

// refreshAfterPubspecChange rewrites the workspace overrides (and refreshes the
// link-remote blocks of a linked workspace) after a sync changed a pubspec.yaml.
// A dry run only reports it.
func (s *SyncService) refreshAfterPubspecChange(result *domain.SyncResult, root domain.RegistryRecord, packages []domain.RegistryRecord, members []syncMember, blocksSetAside bool) {
	paths := make([]string, 0, len(members))
	for _, m := range members {
		paths = append(paths, m.rec.Path)
	}
	linked := blocksSetAside || len(linkedPubspecs(root.Name, paths...)) > 0
	if result.DryRun {
		if linked {
			result.Warnings = append(result.Warnings, "The workspace is linked by link-remote: a real sync refreshes its managed blocks after the pubspec.yaml change.")
		}
		return
	}
	containerPath, _, err := completionContainerPath(root)
	if err == nil {
		_, err = regenerateWorkspaceOverrides(s.git, root, packages, containerPath)
	}
	if err != nil {
		result.OverridesError = describeSyncError(err)
		return
	}
	result.OverridesRegenerated = true
	for i := range result.Repos {
		if !result.Repos[i].PubspecChanged {
			continue
		}
		file := filepath.Join(result.Repos[i].Path, overrideFileName)
		if _, statErr := os.Stat(file); statErr == nil {
			result.Repos[i].OverridesRegenerated = append(result.Repos[i].OverridesRegenerated, file)
		}
	}
	if !linked || s.linker == nil {
		return
	}
	refresh := &domain.SyncLinkRefresh{Repos: []string{}}
	linkResult, err := s.linker.Run(domain.LinkRemoteInput{
		Name: root.Name, OnConflict: domain.ConflictKeep, OnUnpushed: domain.UnpushedContinue, NonInteractive: true, Offline: result.Offline,
	})
	if err != nil {
		refresh.Error = describeSyncError(err)
	} else {
		refresh.Applied = true
		for _, r := range linkResult.Repos {
			refresh.Repos = append(refresh.Repos, r.Repo)
		}
	}
	result.LinkRefresh = refresh
}

// describeSyncFetchError renders a failed fetch for the sync report. It keeps
// the typed error's message and git's own output, but replaces the closing
// advice (written for create) with what sync did: this repository was not
// synced and its worktree was left unchanged.
func describeSyncFetchError(err error) string {
	text := describeSyncError(err)
	if i := strings.Index(text, " Nothing was created from a stale ref"); i >= 0 {
		text = text[:i]
	}
	return strings.TrimRight(text, ". ") + ". This repository was not synced and its worktree was left unchanged; check the network and credentials and run sync again, or pass --offline to plan from the refs already fetched."
}

// describeSyncError renders an error for a report: message and hint.
func describeSyncError(err error) string {
	var appErr *domain.AppError
	if errors.As(err, &appErr) {
		if appErr.Hint != "" {
			return appErr.Message + " " + appErr.Hint
		}
		return appErr.Message
	}
	return err.Error()
}
