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

// pruneCompleter is the complete flow prune reuses to remove healthy worktrees.
type pruneCompleter interface {
	Run(input domain.CompleteInput) (domain.CompleteResult, error)
}

// PruneService finds the workspaces that are safe to clean up (merged, broken,
// missing or stale) and removes them. Dirty or unmerged workspaces are only
// removed when the caller names them, and the report always lists what that
// would lose. Branches are never deleted.
type PruneService struct {
	git           GitPort
	registry      RegistryPort
	complete      pruneCompleter
	staleDays     func() (int, error)
	profiles      ProfileMatcher
	defaultBase   DefaultBaseSource
	worktreesRoot string
	now           func() time.Time
}

func NewPruneService(git GitPort, registry RegistryPort, complete pruneCompleter) *PruneService {
	return &PruneService{git: git, registry: registry, complete: complete, worktreesRoot: destinationRoot()}
}

// WithStaleDays sets where cleanup.stale_days is read from (default 60).
func (s *PruneService) WithStaleDays(source func() (int, error)) *PruneService {
	s.staleDays = source
	return s
}

// WithProfiles lets the team profile of a workspace's root repository decide
// its cleanup.stale_days when --stale-days is not given. A workspace whose
// root repository cannot be matched keeps the global value.
func (s *PruneService) WithProfiles(matcher ProfileMatcher) *PruneService {
	s.profiles = matcher
	return s
}

// WithDefaultBase sets where the configured default base of a repository is read
// from when a record has no base_branch (see baseResolver).
func (s *PruneService) WithDefaultBase(source DefaultBaseSource) *PruneService {
	s.defaultBase = source
	return s
}

// WithWorktreesRoot sets the folder every deletion must stay inside.
func (s *PruneService) WithWorktreesRoot(dir string) *PruneService {
	s.worktreesRoot = dir
	return s
}

// workspaceMembers is a workspace root record with its package records.
type workspaceMembers struct {
	root     domain.RegistryRecord
	packages []domain.RegistryRecord
}

func (m workspaceMembers) records() []domain.RegistryRecord {
	return append([]domain.RegistryRecord{m.root}, m.packages...)
}

// Run builds the report and, when input.Apply is set, removes the workspaces
// that are eligible: the safe candidates plus the ones named in input.Select,
// restricted to input.Only when it is not empty.
func (s *PruneService) Run(input domain.PruneInput) (domain.PruneReport, error) {
	staleDays := input.StaleDays
	if staleDays < 0 || (staleDays == 0 && !input.StaleDaysSet) {
		staleDays = resolveStaleDays(s.staleDays)
	}
	records, err := s.registry.ListRecords()
	if err != nil {
		return domain.PruneReport{}, err
	}
	workspaces := groupWorkspaces(records)
	bases := baseResolver{git: s.git, forced: input.Base, defaultBase: s.defaultBase}

	unregistered := newUnregisteredScanner(s.git, s.worktreesRoot, records, bases).scan()
	selected, selectedUnregistered, err := resolveSelection(input.Select, workspaces, unregistered, input.IncludeUnregistered)
	if err != nil {
		return domain.PruneReport{}, err
	}
	if input.All {
		for _, ws := range workspaces {
			selected[ws.root.Name] = true
		}
	}
	for i := range unregistered {
		e := &unregistered[i]
		e.Selected = e.Removable && (selectedUnregistered[e.Name] || (input.All && input.IncludeUnregistered))
	}

	now := time.Now()
	if s.now != nil {
		now = s.now()
	}

	// Validation shares one `git worktree list` per source repository and is
	// not concurrency-safe, so it runs first; the git and disk probes that
	// follow are independent per workspace and run in parallel.
	validator := newWorktreeValidator(s.git)
	states := map[string]worktreeState{}
	for _, ws := range workspaces {
		for _, rec := range ws.records() {
			states[rec.Name] = validator.Validate(rec)
		}
	}

	// Profile matching reads the config and runs git: do it once per
	// workspace, before the parallel probes.
	explicitStale := input.StaleDaysSet && input.StaleDays >= 0
	staleFor := make([]int, len(workspaces))
	staleProfile := make([]string, len(workspaces))
	for i, ws := range workspaces {
		staleFor[i] = staleDays
		if explicitStale || s.profiles == nil {
			continue
		}
		if applied, err := s.profiles.MatchProfile(ws.root.RepoRoot); err == nil && applied != nil && applied.StaleDays() > 0 {
			staleFor[i], staleProfile[i] = applied.StaleDays(), applied.Name
		}
	}

	inspected := make([]*domain.PruneCandidate, len(workspaces))
	parallelEach(len(workspaces), func(i int) {
		inspected[i] = s.inspect(workspaces[i], states, selected, staleFor[i], now, bases)
		if inspected[i] != nil && staleProfile[i] != "" {
			inspected[i].StaleProfile = staleProfile[i]
		}
	})

	report := domain.PruneReport{
		Schema:       domain.PruneSchema,
		DryRun:       !input.Apply,
		StaleDays:    staleDays,
		Candidates:   []domain.PruneCandidate{},
		Removed:      []domain.PruneRemoval{},
		Unregistered: unregistered,
	}
	if report.Unregistered == nil {
		report.Unregistered = []domain.UnregisteredEntry{}
	}
	report.Summary.Unregistered = len(report.Unregistered)
	byName := map[string]workspaceMembers{}
	for i, c := range inspected {
		if c == nil {
			continue
		}
		report.Candidates = append(report.Candidates, *c)
		byName[workspaces[i].root.Name] = workspaces[i]
		report.Summary.Candidates++
		report.Summary.TotalSizeBytes += c.SizeBytes
		if c.Safe {
			report.Summary.Safe++
		}
	}

	if input.Apply {
		only := toSet(input.Only)
		for _, c := range report.Candidates {
			if !c.WillRemove() {
				continue
			}
			if _, ok := only[c.Name]; len(only) > 0 && !ok {
				continue
			}
			report.Removed = append(report.Removed, s.remove(c, byName[c.Name], states))
		}
		if input.IncludeUnregistered {
			for _, e := range report.Unregistered {
				if !e.WillRemove() {
					continue
				}
				if _, ok := only[e.Name]; len(only) > 0 && !ok {
					continue
				}
				report.Removed = append(report.Removed, s.removeUnregistered(e, records))
			}
		}
	}
	return report, nil
}

// groupWorkspaces groups the registry into workspaces sorted by name. Package
// records whose root is not registered are left to `flutree doctor`.
func groupWorkspaces(records []domain.RegistryRecord) []workspaceMembers {
	byRoot := map[string]*workspaceMembers{}
	for _, rec := range records {
		if _, isPkg := splitPackageRecordName(rec.Name); !isPkg {
			byRoot[rec.Name] = &workspaceMembers{root: rec}
		}
	}
	for _, rec := range records {
		if rootName, isPkg := splitPackageRecordName(rec.Name); isPkg {
			if ws, ok := byRoot[rootName]; ok {
				ws.packages = append(ws.packages, rec)
			}
		}
	}
	out := make([]workspaceMembers, 0, len(byRoot))
	for _, ws := range byRoot {
		sort.Slice(ws.packages, func(i, j int) bool { return ws.packages[i].Name < ws.packages[j].Name })
		out = append(out, *ws)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].root.Name < out[j].root.Name })
	return out
}

// resolveSelection validates the --select names against the registry before
// anything is inspected or removed. A name may also be an unregistered folder
// (its path relative to the workspaces root, or its absolute path) when
// includeUnregistered is set; it is returned in the second map.
func resolveSelection(names []string, workspaces []workspaceMembers, unregistered []domain.UnregisteredEntry, includeUnregistered bool) (map[string]bool, map[string]bool, error) {
	known := map[string]bool{}
	for _, ws := range workspaces {
		known[ws.root.Name] = true
	}
	folders := map[string]string{}
	for _, e := range unregistered {
		folders[e.Name] = e.Name
		folders[filepath.ToSlash(e.Path)] = e.Name
	}
	selected := map[string]bool{}
	selectedUnregistered := map[string]bool{}
	for _, raw := range names {
		name := strings.TrimSpace(raw)
		if name == "" {
			continue
		}
		if known[name] {
			selected[name] = true
			continue
		}
		if folder, ok := folders[filepath.ToSlash(name)]; ok {
			if !includeUnregistered {
				return nil, nil, domain.NewError(domain.CategoryInput, 2,
					"'"+name+"' in --select is an unregistered folder.",
					"Add --include-unregistered to let prune remove unregistered folders.", nil)
			}
			selectedUnregistered[folder] = true
			continue
		}
		return nil, nil, domain.NewError(domain.CategoryInput, 2,
			"Unknown workspace '"+name+"' in --select.",
			"Run 'flutree list' to see the registered workspaces; unregistered folders are listed by 'flutree prune' and 'flutree doctor'.", nil)
	}
	return selected, selectedUnregistered, nil
}

// inspect measures one workspace and decides whether it is a candidate. It
// returns nil when the workspace is neither a candidate nor selected.
func (s *PruneService) inspect(ws workspaceMembers, states map[string]worktreeState, selected map[string]bool, staleDays int, now time.Time, bases baseResolver) *domain.PruneCandidate {
	memberStates := make([]worktreeState, 0, 1+len(ws.packages))
	for _, rec := range ws.records() {
		memberStates = append(memberStates, states[rec.Name])
	}
	overall := rollupStates(memberStates)
	if overall.Status == domain.StatusCompleted {
		return nil
	}

	c := &domain.PruneCandidate{
		Name:          ws.root.Name,
		Branch:        ws.root.Branch,
		Path:          ws.root.Path,
		ContainerPath: containerOf(ws.root),
		Status:        overall.Status,
		Reason:        overall.Reason,
		Reasons:       []string{},
		Worktrees:     []domain.PruneWorktree{},
		Selected:      selected[ws.root.Name],
	}

	var dirtyFiles, unmerged, unverified, activeCount int
	anyMerged := false
	for i, rec := range ws.records() {
		role := "root"
		if i > 0 {
			role = "package"
		}
		st := states[rec.Name]
		wt := domain.PruneWorktree{
			Name: rec.Name, Role: role, Path: rec.Path, RepoRoot: rec.RepoRoot,
			Branch: rec.Branch, Status: st.Status, Reason: st.Reason,
		}
		if st.Status == domain.StatusActive {
			activeCount++
			probeWorktree(s.git, bases, &wt, rec)
			if wt.Dirty {
				c.Dirty = true
				dirtyFiles += wt.DirtyFiles
			}
			if worktreeUnverified(wt) {
				unverified++
			} else {
				unmerged += wt.UnmergedCommits
			}
			anyMerged = anyMerged || wt.Merged
		}
		// A broken worktree whose folder is still on disk cannot be inspected
		// (git fails there), so it may hold the only copy of uncommitted or
		// unpushed work: count it as unverified, never as safe. A missing
		// worktree has no folder, so there is nothing left to lose.
		if st.Status == domain.StatusBroken && pathExists(rec.Path) {
			unverified++
			if st.Reason == domain.ReasonGitdirMissing {
				wt.Warning = branchLossWarning(s.git, rec.RepoRoot, rec.Branch)
			}
		}
		c.Worktrees = append(c.Worktrees, wt)
	}

	c.SizeBytes = workspaceSize(ws.records())
	c.AgeDays = workspaceAgeDays(ws.root, now)
	c.Stale = staleDays <= 0 || c.AgeDays > staleDays
	c.Merged = overall.Status == domain.StatusActive && activeCount > 0 && unverified == 0 && unmerged == 0 && anyMerged

	switch overall.Status {
	case domain.StatusMissing:
		c.Reasons = append(c.Reasons, domain.PruneReasonMissing)
	case domain.StatusBroken:
		c.Reasons = append(c.Reasons, domain.PruneReasonBroken)
	}
	if c.Merged {
		c.Reasons = append(c.Reasons, domain.PruneReasonMerged)
	}
	if c.Stale {
		c.Reasons = append(c.Reasons, domain.PruneReasonStale)
	}
	if len(c.Reasons) == 0 && !c.Selected {
		return nil
	}
	if len(c.Reasons) == 0 {
		c.Reasons = append(c.Reasons, domain.PruneReasonSelected)
	}

	// A workspace is safe when removing it loses nothing: no uncommitted
	// changes and no commit that is not in origin/<base>. A worktree whose base
	// cannot be compared counts as unverified, never as safe; so does a broken
	// worktree whose folder still exists. Missing worktrees are safe.
	c.Safe = !c.Dirty && unmerged == 0 && unverified == 0
	if !c.Safe {
		c.WouldLose = &domain.PruneLoss{UncommittedFiles: dirtyFiles, UnmergedCommits: unmerged, Unverified: unverified}
	}
	return c
}

// probeWorktree fills the git facts of a healthy worktree. Anything it cannot
// verify makes the worktree dirty or unverified, which keeps it out of the safe
// set. A record without base_branch gets an inferred base (see baseResolver).
// A branch whose content is already in the base (squash merge) has nothing
// unmerged to lose; unknown merge state stays unmerged.
func probeWorktree(git GitPort, bases baseResolver, wt *domain.PruneWorktree, rec domain.RegistryRecord) {
	n, err := git.DirtyFileCount(rec.Path)
	if err != nil {
		wt.Dirty = true
		wt.UnmergedCommits = -1
		return
	}
	wt.DirtyFiles = n
	wt.Dirty = n > 0

	inferred := bases.resolve(rec)
	wt.BaseBranch, wt.BaseInferred, wt.BaseSource = inferred.Base, inferred.Inferred, inferred.Source
	if inferred.Base == "" || strings.TrimSpace(rec.Branch) == "" {
		wt.UnmergedCommits = -1
		return
	}
	cmp, err := git.CompareBase(rec.Path, inferred.Base)
	if err != nil {
		wt.UnmergedCommits = -1
		return
	}
	wt.UnmergedCommits = cmp.Ahead
	wt.ComparedTo = cmp.ComparedTo
	if verdict := detectMerge(git, rec.RepoRoot, rec.Branch, inferred.Base); verdict.Err == nil {
		wt.Merged = verdict.Merged
		wt.MergeMethod = verdict.Method
		if verdict.Merged && verdict.Method != MergeMethodAncestor {
			wt.UnmergedCommits = 0
		}
	}
	if inferred.Ambiguous {
		applyAmbiguousBase(git, rec, inferred, wt)
	}
}

// applyAmbiguousBase reports every tied base with its own merged state. A
// worktree merged into every candidate keeps its verdict; merged into only some
// of them it is unverified (never merged, never safe): which base it really
// belongs to is the user's call (--base). Not merged anywhere changes nothing
// but the report.
func applyAmbiguousBase(git GitPort, rec domain.RegistryRecord, inferred baseInference, wt *domain.PruneWorktree) {
	wt.BaseAmbiguous = true
	wt.BaseCandidates = evaluateBaseCandidates(git, rec.RepoRoot, rec.Branch, inferred.Candidates)
	merged := 0
	for _, c := range wt.BaseCandidates {
		if c.Merged {
			merged++
		}
	}
	wt.Warning = describeAmbiguousBase(wt.BaseCandidates, baseChoiceHint)
	if merged > 0 && merged < len(wt.BaseCandidates) {
		// unmerged_commits keeps the real count against the base that was
		// picked; worktreeUnverified reads the ambiguity from the candidates.
		wt.Merged, wt.MergeMethod = false, ""
	}
}

// ambiguousMerge reports a worktree merged into some of its tied bases but not
// all: which base it belongs to is the user's call.
func ambiguousMerge(wt domain.PruneWorktree) bool {
	if !wt.BaseAmbiguous {
		return false
	}
	merged := 0
	for _, c := range wt.BaseCandidates {
		if c.Merged {
			merged++
		}
	}
	return merged > 0 && merged < len(wt.BaseCandidates)
}

// worktreeUnverified is true when the loss of a worktree cannot be told: its
// base could not be compared (unmerged_commits -1) or the merge state depends
// on which of several tied bases it belongs to.
func worktreeUnverified(wt domain.PruneWorktree) bool {
	return wt.UnmergedCommits < 0 || ambiguousMerge(wt)
}

// containerOf is <root>/<workspace> for a root worktree at
// <root>/<workspace>/root/<repo>; empty for any other layout.
func containerOf(root domain.RegistryRecord) string {
	p := filepath.Clean(root.Path)
	if filepath.Base(filepath.Dir(p)) != "root" {
		return ""
	}
	return filepath.Dir(filepath.Dir(p))
}

// remove deletes one workspace. Broken worktrees (git cannot remove them) have
// their folder deleted under the guard of removeBrokenFolder; everything else,
// including the registry entries, git metadata and the container, goes through
// the complete flow.
func (s *PruneService) remove(c domain.PruneCandidate, ws workspaceMembers, states map[string]worktreeState) domain.PruneRemoval {
	res := domain.PruneRemoval{Name: c.Name}
	allMissing := true
	for _, rec := range ws.records() {
		allMissing = allMissing && states[rec.Name].Status == domain.StatusMissing
	}
	if allMissing {
		// Every folder is already gone: forget the entries and the git metadata
		// with the routine complete and doctor --fix share, whatever the layout.
		remover := goneRecordRemover{git: s.git, registry: s.registry}
		members := ws.records()
		var failed []string
		var kept []string
		for i := len(members) - 1; i >= 0; i-- { // packages first, the root last
			// The root entry is what groups a workspace: it stays while any
			// package entry stays, so the retry finds the whole workspace.
			done, err := remover.RemoveRecord(members[i], i == 0 && len(kept) > 0)
			if done.Metadata != "" {
				res.GitMetadata = append(res.GitMetadata, domain.PruneMetadataResult{
					Name: done.Name, Path: done.Path, Status: done.Metadata, Message: done.MetadataMessage, ManualFix: done.ManualFix,
				})
			}
			if done.Metadata == fixFailed {
				failed = append(failed, done.Name+": "+done.MetadataMessage)
			}
			if done.EntryKept {
				kept = append(kept, done.Name)
			}
			if err != nil {
				res.Status, res.Message = domain.PruneFailed, errorDetailWithMessage(err)
				return res
			}
		}
		if len(failed) > 0 {
			res.Status = domain.PruneFailed
			res.Message = "git metadata was NOT removed (" + strings.Join(failed, "; ") +
				"); git still lists the worktree, so the registry entry was kept (" + strings.Join(kept, ", ") +
				"): run the commands in git_metadata[].manual_fix, then `flutree prune --yes` again; branches kept"
			return res
		}
		res.Status = domain.PruneRemoved
		res.Message = "registry entry and git metadata removed (the folders were already gone); branches kept"
		if skipped := skippedMetadata(res.GitMetadata); len(skipped) > 0 {
			res.Message = "registry entry removed (the folders were already gone); git metadata not removed: " +
				strings.Join(skipped, "; ") + "; branches kept"
		}
		return res
	}
	for _, rec := range ws.records() {
		if states[rec.Name].Status != domain.StatusBroken {
			continue
		}
		if err := s.removeBrokenFolder(rec); err != nil {
			res.Status, res.Message = domain.PruneFailed, err.Error()
			return res
		}
	}
	_, err := s.complete.Run(domain.CompleteInput{
		Name:           c.Name,
		Yes:            true,
		Force:          c.Dirty,
		NonInteractive: true,
	})
	if err != nil {
		res.Status, res.Message = domain.PruneFailed, errorDetailWithMessage(err)
		return res
	}
	res.Status = domain.PruneRemoved
	res.Message = "worktrees and registry entry removed; branches kept"
	return res
}

// skippedMetadata lists the entries whose git metadata step was skipped.
func skippedMetadata(results []domain.PruneMetadataResult) []string {
	var out []string
	for _, m := range results {
		if m.Status == fixSkipped {
			out = append(out, m.Name+": "+m.Message)
		}
	}
	return out
}

// removeBrokenFolder deletes the folder of a registered worktree that git can
// no longer remove (its gitdir or its source repository is gone). It refuses
// unless every guard holds:
//
//   - the path is the one the registry holds for that record;
//   - it is inside the flutree worktrees root, at <workspace>/(root|packages)/<name>;
//   - its parent, with symlinks resolved, is still inside the worktrees root;
//   - it is not the source repository itself.
//
// A symlink at the path is removed as a link and never followed; RemoveAll
// does not follow symlinks inside the folder either.
func (s *PruneService) removeBrokenFolder(rec domain.RegistryRecord) error {
	refuse := func(why string) error {
		return fmt.Errorf("refusing to delete %s: %s", rec.Path, why)
	}
	current, err := s.registry.Get(rec.Name)
	if err != nil || filepath.Clean(current.Path) != filepath.Clean(rec.Path) {
		return refuse("it is not the path the registry manages for '" + rec.Name + "'")
	}
	root := filepath.Clean(s.worktreesRoot)
	path := filepath.Clean(rec.Path)
	rel, err := filepath.Rel(root, path)
	if err != nil || rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return refuse("it is outside the worktrees root " + root)
	}
	segs := strings.Split(rel, string(filepath.Separator))
	if len(segs) < 3 || (segs[1] != "root" && segs[1] != "packages") {
		return refuse("it is not at <workspace>/root|packages/<name> under " + root)
	}
	if !isPathWithinScope(canonicalLoose(filepath.Dir(path)), canonicalLoose(root)) {
		return refuse("a symlink leads out of the worktrees root " + root)
	}
	if rec.RepoRoot != "" && canonicalLoose(path) == canonicalLoose(rec.RepoRoot) {
		return refuse("it is the source repository")
	}
	info, err := os.Lstat(path)
	switch {
	case os.IsNotExist(err):
		return nil
	case err != nil:
		return err
	case info.IsDir():
		return os.RemoveAll(path)
	default: // a symlink or a plain file: remove the entry itself, never its target
		return os.Remove(path)
	}
}

// removeUnregistered deletes one unregistered folder the report listed, under
// the same guards as removeBrokenFolder: it stays inside the workspaces root
// (also once symlinks in its parents are resolved), never owns a registered
// worktree, is never the source repository, and a symlink is removed as a link,
// never followed. A live worktree goes through `git worktree remove` in its
// owning repository (--force only when it holds uncommitted files, which the
// report showed); anything else is deleted with RemoveAll, which does not
// follow symlinks either.
func (s *PruneService) removeUnregistered(e domain.UnregisteredEntry, records []domain.RegistryRecord) domain.PruneRemoval {
	res := domain.PruneRemoval{Name: e.Name, Kind: "unregistered"}
	fail := func(message string) domain.PruneRemoval {
		res.Status, res.Message = domain.PruneFailed, message
		return res
	}
	refuse := func(why string) domain.PruneRemoval {
		return fail("refusing to delete " + e.Path + ": " + why)
	}
	root := filepath.Clean(s.worktreesRoot)
	path := filepath.Clean(e.Path)
	rel, err := filepath.Rel(root, path)
	if err != nil || rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return refuse("it is outside the worktrees root " + root)
	}
	// The parent may be the root itself (a top-level folder) or a folder below
	// it; either way, once symlinks are resolved it must still be inside.
	if parent, rootReal := canonicalLoose(filepath.Dir(path)), canonicalLoose(root); parent != rootReal && !isPathWithinScope(parent, rootReal) {
		return refuse("a symlink leads out of the worktrees root " + root)
	}
	prefix := canonicalLoose(path) + string(filepath.Separator)
	for _, rec := range records {
		owned := canonicalLoose(rec.Path)
		if owned+string(filepath.Separator) == prefix || strings.HasPrefix(owned+string(filepath.Separator), prefix) {
			return refuse("it holds the registered worktree '" + rec.Name + "'")
		}
		if rec.RepoRoot != "" && canonicalLoose(rec.RepoRoot) == canonicalLoose(path) {
			return refuse("it is a source repository")
		}
	}
	info, err := os.Lstat(path)
	switch {
	case os.IsNotExist(err):
		res.Status, res.Message = domain.PruneRemoved, "already gone"
		return res
	case err != nil:
		return fail(err.Error())
	case info.Mode()&os.ModeSymlink != 0:
		if err := os.Remove(path); err != nil {
			return fail(err.Error())
		}
		res.Message = "symlink removed; its target was not touched"
	case e.Kind == domain.UnregisteredLiveWorktree:
		if err := s.git.RemoveWorktree(e.RepoRoot, path, e.Dirty); err != nil {
			return fail(errorDetailWithMessage(err))
		}
		res.Message = "worktree removed with git worktree remove in " + e.RepoRoot + "; branch kept"
	case e.Kind == domain.UnregisteredForeignGit:
		return refuse("it is a git checkout that no known source repository owns")
	default:
		if err := os.RemoveAll(path); err != nil {
			return fail(err.Error())
		}
		res.Message = "folder removed"
	}
	removeEmptyParents(path, root)
	res.Status = domain.PruneRemoved
	return res
}

// removeEmptyParents removes the now-empty folders between path and root
// (root excluded). os.Remove fails on a folder with content, which stops it.
func removeEmptyParents(path, root string) {
	for dir := filepath.Dir(path); dir != root && isPathWithinScope(dir, root); dir = filepath.Dir(dir) {
		if err := os.Remove(dir); err != nil {
			return
		}
	}
}

func errorDetailWithMessage(err error) string {
	if detail := errorDetail(err); detail != err.Error() {
		return err.Error() + " (" + detail + ")"
	}
	return err.Error()
}

func toSet(values []string) map[string]struct{} {
	out := map[string]struct{}{}
	for _, v := range values {
		if v = strings.TrimSpace(v); v != "" {
			out[v] = struct{}{}
		}
	}
	return out
}

func pathExists(path string) bool {
	_, err := os.Lstat(path)
	return err == nil
}
