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
	if staleDays <= 0 {
		staleDays = resolveStaleDays(s.staleDays)
	}
	records, err := s.registry.ListRecords()
	if err != nil {
		return domain.PruneReport{}, err
	}
	workspaces := groupWorkspaces(records)

	selected, err := resolveSelection(input.Select, workspaces)
	if err != nil {
		return domain.PruneReport{}, err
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

	inspected := make([]*domain.PruneCandidate, len(workspaces))
	parallelEach(len(workspaces), func(i int) {
		inspected[i] = s.inspect(workspaces[i], states, selected, staleDays, now)
	})

	report := domain.PruneReport{
		Schema:     domain.PruneSchema,
		DryRun:     !input.Apply,
		StaleDays:  staleDays,
		Candidates: []domain.PruneCandidate{},
		Removed:    []domain.PruneRemoval{},
	}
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
// anything is inspected or removed.
func resolveSelection(names []string, workspaces []workspaceMembers) (map[string]bool, error) {
	known := map[string]bool{}
	for _, ws := range workspaces {
		known[ws.root.Name] = true
	}
	selected := map[string]bool{}
	for _, raw := range names {
		name := strings.TrimSpace(raw)
		if name == "" {
			continue
		}
		if !known[name] {
			return nil, domain.NewError(domain.CategoryInput, 2,
				"Unknown workspace '"+name+"' in --select.",
				"Run 'flutree list' to see the registered workspaces.", nil)
		}
		selected[name] = true
	}
	return selected, nil
}

// inspect measures one workspace and decides whether it is a candidate. It
// returns nil when the workspace is neither a candidate nor selected.
func (s *PruneService) inspect(ws workspaceMembers, states map[string]worktreeState, selected map[string]bool, staleDays int, now time.Time) *domain.PruneCandidate {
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
			s.probe(&wt, rec)
			if wt.Dirty {
				c.Dirty = true
				dirtyFiles += wt.DirtyFiles
			}
			if wt.UnmergedCommits < 0 {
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
		}
		c.Worktrees = append(c.Worktrees, wt)
	}

	c.SizeBytes = workspaceSize(ws.records())
	c.AgeDays = workspaceAgeDays(ws.root, now)
	c.Stale = c.AgeDays > staleDays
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

// probe fills the git facts of a healthy worktree. Anything it cannot verify
// makes the worktree dirty or unverified, which keeps it out of the safe set.
func (s *PruneService) probe(wt *domain.PruneWorktree, rec domain.RegistryRecord) {
	n, err := s.git.DirtyFileCount(rec.Path)
	if err != nil {
		wt.Dirty = true
		wt.UnmergedCommits = -1
		return
	}
	wt.DirtyFiles = n
	wt.Dirty = n > 0

	if strings.TrimSpace(rec.BaseBranch) == "" || strings.TrimSpace(rec.Branch) == "" {
		wt.UnmergedCommits = -1
		return
	}
	cmp, err := s.git.CompareBase(rec.Path, rec.BaseBranch)
	if err != nil {
		wt.UnmergedCommits = -1
		return
	}
	wt.UnmergedCommits = cmp.Ahead
	wt.ComparedTo = cmp.ComparedTo
	if merged, _, err := s.git.BranchMergedInto(rec.RepoRoot, rec.Branch, rec.BaseBranch); err == nil {
		wt.Merged = merged
	}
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
