package app

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/EndersonPro/flutree/internal/domain"
)

// DoctorService diagnoses the flutree state: registry vs disk, source
// repositories, prunable worktrees, merged branches, dirty worktrees, disk
// usage and the MCP installation. Diagnose is read-only; ApplyFixes performs
// only the safe repairs and never deletes a folder or a branch.
type DoctorService struct {
	git           GitPort
	registry      RegistryPort
	worktreesRoot string
	mcpCheck      func() []domain.DoctorItem
}

func NewDoctorService(git GitPort, registry RegistryPort) *DoctorService {
	return &DoctorService{git: git, registry: registry}
}

// WithWorktreesRoot sets the folder that holds the managed workspaces
// (<root>/<workspace>/root and <root>/<workspace>/packages), which is scanned
// for worktree folders that are not in the registry.
func (s *DoctorService) WithWorktreesRoot(dir string) *DoctorService {
	s.worktreesRoot = dir
	return s
}

// WithMCPCheck registers the MCP binary check. It is injected because the MCP
// installation lives outside the application layer.
func (s *DoctorService) WithMCPCheck(check func() []domain.DoctorItem) *DoctorService {
	s.mcpCheck = check
	return s
}

func (s *DoctorService) Diagnose() (domain.DoctorReport, error) {
	records, err := s.registry.ListRecords()
	if err != nil {
		return domain.DoctorReport{}, err
	}
	sort.Slice(records, func(i, j int) bool { return records[i].Name < records[j].Name })
	validator := newWorktreeValidator(s.git)
	states := make(map[string]worktreeState, len(records))
	for _, rec := range records {
		states[rec.Name] = validator.Validate(rec)
	}

	var fixes []domain.DoctorFix
	checks := []domain.DoctorCheck{
		s.checkRegistry(records, states, validator, &fixes),
		s.checkHealth(records, states),
		s.checkPrunable(records, validator),
		s.checkSources(records, validator),
		s.checkMerged(records, states),
		s.checkDirty(records, states),
		s.checkDisk(records),
	}
	// Only reported when something is linked, so an unlinked state keeps the
	// exact report it always had.
	if linked := s.checkLinked(records); len(linked.Items) > 0 {
		checks = append(checks, linked)
	}
	if s.mcpCheck != nil {
		checks = append(checks, finishCheck(domain.DoctorCheckMCP, "MCP binary", s.mcpCheck(), "MCP binary check produced no result"))
	}

	report := domain.DoctorReport{Schema: domain.DoctorSchema, Checks: checks, Fixes: fixes}
	if report.Fixes == nil {
		report.Fixes = []domain.DoctorFix{}
	}
	for _, c := range checks {
		for _, it := range c.Items {
			switch it.Status {
			case domain.DoctorErr:
				report.Summary.Err++
			case domain.DoctorWarn:
				report.Summary.Warn++
			default:
				report.Summary.OK++
			}
		}
	}
	report.OK = report.Summary.Err == 0
	return report, nil
}

// finishCheck sets the check status to the worst item status, adding an OK
// item with okMessage when there is nothing to report.
func finishCheck(id, title string, items []domain.DoctorItem, okMessage string) domain.DoctorCheck {
	if len(items) == 0 {
		items = []domain.DoctorItem{{Status: domain.DoctorOK, Message: okMessage}}
	}
	status := domain.DoctorOK
	for _, it := range items {
		switch {
		case it.Status == domain.DoctorErr:
			status = domain.DoctorErr
		case it.Status == domain.DoctorWarn && status != domain.DoctorErr:
			status = domain.DoctorWarn
		}
	}
	return domain.DoctorCheck{ID: id, Title: title, Status: status, Items: items}
}

func folderExists(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.IsDir()
}

// domain.DoctorFixRemoveWorktreeMetadata removes the git metadata of one specific,
// flutree-managed worktree whose folder is gone. Its Subject is the worktree
// path; the repository is resolved from the registry when the fix is applied.

// checkRegistry compares the registry with the disk: entries without a folder
// (fixable) and worktree folders under the worktrees root that no entry owns.
//
// A root entry whose folder is gone is fixed together with its package entries
// only when every package folder is gone too; otherwise nothing is removed for
// that workspace, so no package entry is left orphaned.
func (s *DoctorService) checkRegistry(records []domain.RegistryRecord, states map[string]worktreeState, v *worktreeValidator, fixes *[]domain.DoctorFix) domain.DoctorCheck {
	var items []domain.DoctorItem
	known := map[string]struct{}{}
	byName := map[string]domain.RegistryRecord{}
	pkgsOf := map[string][]domain.RegistryRecord{}
	for _, rec := range records {
		byName[rec.Name] = rec
		if root, isPkg := splitPackageRecordName(rec.Name); isPkg {
			pkgsOf[root] = append(pkgsOf[root], rec)
		}
	}
	planned := map[string]bool{}
	addFix := func(rec domain.RegistryRecord) {
		if planned[rec.Name] {
			return
		}
		planned[rec.Name] = true
		*fixes = append(*fixes, domain.DoctorFix{
			Action: domain.DoctorFixRemoveEntry, Subject: rec.Name,
			Description: "remove registry entry '" + rec.Name + "' (folder " + rec.Path + " is gone)",
		})
		if s.gitListsMissingWorktree(v, rec) {
			*fixes = append(*fixes, domain.DoctorFix{
				Action: domain.DoctorFixRemoveWorktreeMetadata, Subject: rec.Path,
				Description: "remove git metadata of " + rec.Path + " in " + rec.RepoRoot,
			})
		}
	}
	for _, rec := range records {
		known[canonicalPath(rec.Path)] = struct{}{}
		if states[rec.Name].Status != domain.StatusMissing {
			continue
		}
		items = append(items, domain.DoctorItem{
			Status: domain.DoctorErr, Subject: rec.Name, Path: rec.Path,
			Message: "registry entry points to a folder that does not exist",
		})
		root, isPkg := splitPackageRecordName(rec.Name)
		if isPkg {
			if rootRec, ok := byName[root]; ok && states[rootRec.Name].Status == domain.StatusMissing {
				continue // planned (or blocked) together with its root entry
			}
			addFix(rec)
			continue
		}
		members := pkgsOf[rec.Name]
		var alive []string
		for _, m := range members {
			if folderExists(m.Path) {
				alive = append(alive, m.Name)
			}
		}
		if len(alive) > 0 {
			items = append(items, domain.DoctorItem{
				Status: domain.DoctorWarn, Subject: rec.Name,
				Message: "root folder is gone but package folders still exist (" + strings.Join(alive, ", ") +
					"); doctor --fix removes nothing for this workspace, run 'flutree complete " + rec.Name + " --force' instead",
			})
			continue
		}
		addFix(rec)
		for _, m := range members {
			addFix(m)
		}
	}
	for _, dir := range s.worktreeFolders() {
		if _, ok := known[canonicalPath(dir)]; ok {
			continue
		}
		items = append(items, domain.DoctorItem{
			Status: domain.DoctorWarn, Path: dir,
			Message: "worktree folder is not in the registry (orphan); flutree never deletes it, remove it yourself if it is leftover",
		})
	}
	return finishCheck(domain.DoctorCheckRegistry, "Registry vs disk", items,
		fmt.Sprintf("%d registry entries, every folder exists, no orphan worktree folders", len(records)))
}

// canonicalLoose is canonicalPath for a path that may not exist: it resolves
// symlinks in the deepest existing ancestor and re-appends the rest.
func canonicalLoose(path string) string {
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

// gitListsMissingWorktree reports whether the record's source repository still
// tracks the record's (gone) folder as an unlocked linked worktree.
func (s *DoctorService) gitListsMissingWorktree(v *worktreeValidator, rec domain.RegistryRecord) bool {
	src := v.source(rec.RepoRoot)
	if !src.usable || folderExists(rec.Path) {
		return false
	}
	want := canonicalLoose(rec.Path)
	for i, e := range src.entries {
		if i == 0 || e.IsLocked || e.IsBare {
			continue
		}
		if canonicalLoose(e.Path) == want {
			return true
		}
	}
	return false
}

// worktreeFolders lists <root>/<workspace>/root/* and <root>/<workspace>/packages/*.
func (s *DoctorService) worktreeFolders() []string {
	if s.worktreesRoot == "" {
		return nil
	}
	var out []string
	workspaces, err := os.ReadDir(s.worktreesRoot)
	if err != nil {
		return nil
	}
	for _, ws := range workspaces {
		if !ws.IsDir() || strings.HasPrefix(ws.Name(), ".") {
			continue
		}
		for _, sub := range []string{"root", "packages"} {
			entries, err := os.ReadDir(filepath.Join(s.worktreesRoot, ws.Name(), sub))
			if err != nil {
				continue
			}
			for _, e := range entries {
				if e.IsDir() {
					out = append(out, filepath.Join(s.worktreesRoot, ws.Name(), sub, e.Name()))
				}
			}
		}
	}
	sort.Strings(out)
	return out
}

// checkHealth reports worktrees whose folder exists but git no longer accepts
// them. A missing source clone has its own check.
func (s *DoctorService) checkHealth(records []domain.RegistryRecord, states map[string]worktreeState) domain.DoctorCheck {
	var items []domain.DoctorItem
	for _, rec := range records {
		st := states[rec.Name]
		if st.Status != domain.StatusBroken || st.Reason == domain.ReasonSourceRepoMissing {
			continue
		}
		items = append(items, domain.DoctorItem{
			Status: domain.DoctorErr, Subject: rec.Name, Path: rec.Path,
			Message: "worktree is broken: " + st.Reason,
		})
	}
	return finishCheck(domain.DoctorCheckHealth, "Worktree health", items, "every existing worktree folder is a registered git worktree")
}

// checkPrunable lists, per source repository, the worktrees git still tracks
// although their folder is gone (git worktree list --porcelain). Only the
// flutree-managed ones are ever fixed; the others are reported and left alone.
func (s *DoctorService) checkPrunable(records []domain.RegistryRecord, v *worktreeValidator) domain.DoctorCheck {
	managed := map[string]struct{}{}
	for _, rec := range records {
		managed[canonicalLoose(rec.Path)] = struct{}{}
	}
	var items []domain.DoctorItem
	for _, root := range uniqueRepoRoots(records) {
		src := v.source(root)
		if !src.usable {
			continue
		}
		for i, e := range src.entries {
			if i == 0 || e.IsLocked || e.IsBare {
				continue // the first entry is the main worktree
			}
			if !e.Prunable && folderExists(e.Path) {
				continue
			}
			msg := "git still lists a worktree whose folder is gone (prunable)"
			if _, ok := managed[canonicalLoose(e.Path)]; !ok {
				msg += "; it is not managed by flutree, so --fix leaves it untouched"
			}
			items = append(items, domain.DoctorItem{
				Status: domain.DoctorWarn, Subject: root, Path: e.Path, Message: msg,
			})
		}
	}
	return finishCheck(domain.DoctorCheckPrunable, "Prunable worktrees", items, "no prunable worktree entries in any source repository")
}

// checkSources reports workspaces whose source clone no longer exists.
func (s *DoctorService) checkSources(records []domain.RegistryRecord, v *worktreeValidator) domain.DoctorCheck {
	byRepo := map[string][]string{}
	for _, rec := range records {
		byRepo[filepath.Clean(rec.RepoRoot)] = append(byRepo[filepath.Clean(rec.RepoRoot)], rec.Name)
	}
	var items []domain.DoctorItem
	for _, root := range uniqueRepoRoots(records) {
		if v.source(root).usable {
			continue
		}
		items = append(items, domain.DoctorItem{
			Status: domain.DoctorErr, Subject: root, Path: root,
			Message: "source repository is missing or is not a usable git repository (used by: " + strings.Join(byRepo[root], ", ") + ")",
		})
	}
	return finishCheck(domain.DoctorCheckSources, "Source repositories", items, "every source repository exists")
}

// checkMerged reports branches already merged into origin/<base> (the local
// base when there is no origin ref), via git merge-base --is-ancestor.
func (s *DoctorService) checkMerged(records []domain.RegistryRecord, states map[string]worktreeState) domain.DoctorCheck {
	var items []domain.DoctorItem
	checked, skipped := 0, 0
	for _, rec := range records {
		st := states[rec.Name]
		if st.Status == domain.StatusCompleted || st.Status == domain.StatusMissing ||
			(st.Status == domain.StatusBroken && st.Reason == domain.ReasonSourceRepoMissing) {
			continue
		}
		if strings.TrimSpace(rec.BaseBranch) == "" || strings.TrimSpace(rec.Branch) == "" {
			skipped++
			continue
		}
		merged, comparedTo, err := s.git.BranchMergedInto(rec.RepoRoot, rec.Branch, rec.BaseBranch)
		checked++
		switch {
		case err != nil:
			items = append(items, domain.DoctorItem{
				Status: domain.DoctorWarn, Subject: rec.Name,
				Message: "could not check whether branch '" + rec.Branch + "' is merged: " + err.Error(),
			})
		case merged:
			items = append(items, domain.DoctorItem{
				Status: domain.DoctorWarn, Subject: rec.Name,
				Message: "branch '" + rec.Branch + "' is merged into " + comparedTo + "; the workspace can be completed",
			})
		}
	}
	msg := fmt.Sprintf("%d branches checked, none merged", checked)
	if skipped > 0 {
		msg += fmt.Sprintf(" (%d without a recorded base were skipped)", skipped)
	}
	return finishCheck(domain.DoctorCheckMerged, "Merged branches", items, msg)
}

// checkDirty reports valid worktrees with uncommitted changes.
func (s *DoctorService) checkDirty(records []domain.RegistryRecord, states map[string]worktreeState) domain.DoctorCheck {
	var items []domain.DoctorItem
	checked := 0
	for _, rec := range records {
		if states[rec.Name].Status != domain.StatusActive {
			continue
		}
		dirty, err := s.git.IsDirty(rec.Path)
		switch {
		case err != nil:
			items = append(items, domain.DoctorItem{
				Status: domain.DoctorWarn, Subject: rec.Name, Path: rec.Path,
				Message: "could not check for uncommitted changes: " + err.Error(),
			})
		case dirty:
			checked++
			items = append(items, domain.DoctorItem{
				Status: domain.DoctorWarn, Subject: rec.Name, Path: rec.Path,
				Message: "worktree has uncommitted changes",
			})
		default:
			checked++
		}
	}
	return finishCheck(domain.DoctorCheckDirty, "Dirty worktrees", items, fmt.Sprintf("%d worktrees checked, all clean", checked))
}

// checkLinked warns about workspaces whose pubspec.yaml files hold a flutree
// managed block (link-remote): those edits are temporary and must not be merged.
func (s *DoctorService) checkLinked(records []domain.RegistryRecord) domain.DoctorCheck {
	byWorkspace := map[string][]string{}
	var names []string
	for _, rec := range records {
		root, _ := splitPackageRecordName(rec.Name)
		for _, file := range linkedPubspecs("", rec.Path) {
			if _, seen := byWorkspace[root]; !seen {
				names = append(names, root)
			}
			byWorkspace[root] = append(byWorkspace[root], file)
		}
	}
	sort.Strings(names)
	var items []domain.DoctorItem
	for _, name := range names {
		files := byWorkspace[name]
		items = append(items, domain.DoctorItem{
			Status: domain.DoctorWarn, Subject: name, Path: files[0],
			Message: fmt.Sprintf("linked to remote refs: %d pubspec.yaml file(s) hold a flutree managed block; run 'flutree unlink-remote %s' before merging", len(files), name),
		})
	}
	return domain.DoctorCheck{ID: domain.DoctorCheckLinked, Title: "Linked workspaces (link-remote)", Status: domain.DoctorWarn, Items: items}
}

// checkDisk reports the disk size of each workspace (root plus packages).
func (s *DoctorService) checkDisk(records []domain.RegistryRecord) domain.DoctorCheck {
	sizes := map[string]int64{}
	var names []string
	for _, rec := range records {
		ws := rec.Name
		if root, isPkg := splitPackageRecordName(rec.Name); isPkg {
			ws = root
		}
		if _, ok := sizes[ws]; !ok {
			names = append(names, ws)
			sizes[ws] = 0
		}
		sizes[ws] += dirSize(rec.Path)
	}
	sort.Strings(names)
	var items []domain.DoctorItem
	for _, ws := range names {
		size := sizes[ws]
		items = append(items, domain.DoctorItem{
			Status: domain.DoctorOK, Subject: ws, SizeBytes: &size,
			Message: humanBytes(size),
		})
	}
	return finishCheck(domain.DoctorCheckDisk, "Disk usage", items, "no workspaces registered")
}

// dirSize sums the size of the regular files under root. Symlinks are skipped
// and unreadable entries are ignored.
func dirSize(root string) int64 {
	var total int64
	_ = filepath.WalkDir(root, func(_ string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.Type()&fs.ModeSymlink != 0 {
			return nil
		}
		if d.Type().IsRegular() {
			if info, err := d.Info(); err == nil {
				total += info.Size()
			}
		}
		return nil
	})
	return total
}

func humanBytes(n int64) string { return domain.FormatBytes(n) }

func uniqueRepoRoots(records []domain.RegistryRecord) []string {
	seen := map[string]struct{}{}
	var out []string
	for _, rec := range records {
		root := filepath.Clean(rec.RepoRoot)
		if _, ok := seen[root]; ok {
			continue
		}
		seen[root] = struct{}{}
		out = append(out, root)
	}
	sort.Strings(out)
	return out
}

// ApplyFixes performs the given safe actions: removing the git metadata of
// flutree-managed worktrees whose folder is gone, and removing registry
// entries whose folder is gone. Each action re-checks its precondition right
// before acting. It never deletes a folder or a branch, and it never touches
// git metadata of worktrees that are not in the registry.
func (s *DoctorService) ApplyFixes(fixes []domain.DoctorFix) []domain.DoctorFixResult {
	ordered := append([]domain.DoctorFix{}, fixes...)
	// Metadata is resolved through the registry entry, so it goes first.
	sort.SliceStable(ordered, func(i, j int) bool {
		return ordered[i].Action == domain.DoctorFixRemoveWorktreeMetadata && ordered[j].Action != domain.DoctorFixRemoveWorktreeMetadata
	})
	results := make([]domain.DoctorFixResult, 0, len(ordered))
	for _, fix := range ordered {
		res := domain.DoctorFixResult{Action: fix.Action, Subject: fix.Subject}
		switch fix.Action {
		case domain.DoctorFixRemoveEntry:
			rec, err := s.registry.Get(fix.Subject)
			switch {
			case err != nil:
				res.Status, res.Message = "skipped", "registry entry no longer exists"
			case folderExists(rec.Path):
				res.Status, res.Message = "skipped", "the folder exists again; the entry was kept"
			default:
				if _, err := s.registry.Remove(fix.Subject); err != nil {
					res.Status, res.Message = "failed", err.Error()
				} else {
					res.Status, res.Message = "applied", "registry entry removed"
				}
			}
		case domain.DoctorFixRemoveWorktreeMetadata:
			rec, ok := s.managedRecordAt(fix.Subject)
			switch {
			case !ok:
				res.Status, res.Message = "skipped", "not a worktree managed by flutree"
			case folderExists(rec.Path):
				res.Status, res.Message = "skipped", "the folder exists again; its git metadata was kept"
			case !folderExists(rec.RepoRoot):
				res.Status, res.Message = "skipped", "source repository folder is gone"
			default:
				if err := s.git.RemoveWorktreeMetadata(rec.RepoRoot, rec.Path); err != nil {
					res.Status, res.Message = "failed", err.Error()
				} else {
					res.Status, res.Message = "applied", "git metadata removed"
				}
			}
		default:
			res.Status, res.Message = "skipped", "unknown action"
		}
		results = append(results, res)
	}
	return results
}

// managedRecordAt finds the registry record whose worktree is at path.
func (s *DoctorService) managedRecordAt(path string) (domain.RegistryRecord, bool) {
	records, err := s.registry.ListRecords()
	if err != nil {
		return domain.RegistryRecord{}, false
	}
	want := canonicalLoose(path)
	for _, rec := range records {
		if canonicalLoose(rec.Path) == want {
			return rec, true
		}
	}
	return domain.RegistryRecord{}, false
}
