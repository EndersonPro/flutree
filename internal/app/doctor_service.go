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
		s.checkRegistry(records, states, &fixes),
		s.checkHealth(records, states),
		s.checkPrunable(records, validator, &fixes),
		s.checkSources(records, validator),
		s.checkMerged(records, states),
		s.checkDirty(records, states),
		s.checkDisk(records),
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

// checkRegistry compares the registry with the disk: entries without a folder
// (fixable) and worktree folders under the worktrees root that no entry owns.
func (s *DoctorService) checkRegistry(records []domain.RegistryRecord, states map[string]worktreeState, fixes *[]domain.DoctorFix) domain.DoctorCheck {
	var items []domain.DoctorItem
	known := map[string]struct{}{}
	for _, rec := range records {
		known[canonicalPath(rec.Path)] = struct{}{}
		if states[rec.Name].Status != domain.StatusMissing {
			continue
		}
		items = append(items, domain.DoctorItem{
			Status: domain.DoctorErr, Subject: rec.Name, Path: rec.Path,
			Message: "registry entry points to a folder that does not exist",
		})
		*fixes = append(*fixes, domain.DoctorFix{
			Action: domain.DoctorFixRemoveEntry, Subject: rec.Name,
			Description: "remove registry entry '" + rec.Name + "' (folder " + rec.Path + " is gone)",
		})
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
// although their folder is gone (git worktree list --porcelain).
func (s *DoctorService) checkPrunable(records []domain.RegistryRecord, v *worktreeValidator, fixes *[]domain.DoctorFix) domain.DoctorCheck {
	var items []domain.DoctorItem
	for _, root := range uniqueRepoRoots(records) {
		src := v.source(root)
		if !src.usable {
			continue
		}
		pruneNeeded := false
		for i, e := range src.entries {
			if i == 0 || e.IsLocked || e.IsBare {
				continue // the first entry is the main worktree
			}
			if !e.Prunable && folderExists(e.Path) {
				continue
			}
			pruneNeeded = true
			items = append(items, domain.DoctorItem{
				Status: domain.DoctorWarn, Subject: root, Path: e.Path,
				Message: "git still lists a worktree whose folder is gone (prunable)",
			})
		}
		if pruneNeeded {
			*fixes = append(*fixes, domain.DoctorFix{
				Action: domain.DoctorFixPrune, Subject: root,
				Description: "run 'git worktree prune' in " + root + " (drops git metadata of worktrees whose folder is gone)",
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
		checked++
		if dirty, err := s.git.IsDirty(rec.Path); err == nil && dirty {
			items = append(items, domain.DoctorItem{
				Status: domain.DoctorWarn, Subject: rec.Name, Path: rec.Path,
				Message: "worktree has uncommitted changes",
			})
		}
	}
	return finishCheck(domain.DoctorCheckDirty, "Dirty worktrees", items, fmt.Sprintf("%d worktrees checked, all clean", checked))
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

func humanBytes(n int64) string {
	const unit = 1024
	if n < unit {
		return fmt.Sprintf("%d B", n)
	}
	div, exp := int64(unit), 0
	for m := n / unit; m >= unit; m /= unit {
		div *= unit
		exp++
	}
	return fmt.Sprintf("%.1f %ciB", float64(n)/float64(div), "KMGTPE"[exp])
}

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

// ApplyFixes performs the given safe actions: removing registry entries whose
// folder is gone and running `git worktree prune`. Each action re-checks its
// precondition right before acting. It never deletes a folder or a branch.
func (s *DoctorService) ApplyFixes(fixes []domain.DoctorFix) []domain.DoctorFixResult {
	ordered := append([]domain.DoctorFix{}, fixes...)
	sort.SliceStable(ordered, func(i, j int) bool {
		return ordered[i].Action == domain.DoctorFixRemoveEntry && ordered[j].Action != domain.DoctorFixRemoveEntry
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
		case domain.DoctorFixPrune:
			if !folderExists(fix.Subject) {
				res.Status, res.Message = "skipped", "source repository folder is gone"
			} else if err := s.git.PruneWorktrees(fix.Subject); err != nil {
				res.Status, res.Message = "failed", err.Error()
			} else {
				res.Status, res.Message = "applied", "git worktree prune completed"
			}
		default:
			res.Status, res.Message = "skipped", "unknown action"
		}
		results = append(results, res)
	}
	return results
}
