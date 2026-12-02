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
	mcpRepair     MCPRepairer
	defaultBase   DefaultBaseSource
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

// WithDefaultBase sets where the configured default base of a repository is read
// from when a record has no base_branch (see baseResolver).
func (s *DoctorService) WithDefaultBase(source DefaultBaseSource) *DoctorService {
	s.defaultBase = source
	return s
}

// WithMCPCheck registers the MCP binary check. It is injected because the MCP
// installation lives outside the application layer.
func (s *DoctorService) WithMCPCheck(check func() []domain.DoctorItem) *DoctorService {
	s.mcpCheck = check
	return s
}

// MCPRepairer plans and applies the repair of MCP client entries that point to
// a broken or version-pinned flutree path. It is injected because the MCP
// installation lives outside the application layer.
type MCPRepairer interface {
	// Plan lists the repair_mcp_entry fixes; it writes nothing.
	Plan() []domain.DoctorFix
	// Apply performs one planned fix and returns its status (applied, skipped,
	// failed), a message and the backup path of the rewritten file.
	Apply(fix domain.DoctorFix) (status, message, backup string)
}

// WithMCPRepair registers the MCP entry repair, offered as a doctor fix.
func (s *DoctorService) WithMCPRepair(r MCPRepairer) *DoctorService {
	s.mcpRepair = r
	return s
}

func (s *DoctorService) Diagnose() (domain.DoctorReport, error) {
	return s.DiagnoseWith(domain.DoctorOptions{})
}

// DiagnoseWith is Diagnose with options: a forced base for the merge check and
// the optional worktree prune fixes.
func (s *DoctorService) DiagnoseWith(opts domain.DoctorOptions) (domain.DoctorReport, error) {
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
	bases := baseResolver{git: s.git, forced: opts.Base, defaultBase: s.defaultBase}
	checks := []domain.DoctorCheck{
		s.checkRegistry(records, states, validator, bases, &fixes),
		s.checkHealth(records, states),
		s.checkPrunable(records, validator, opts, &fixes),
		s.checkSources(records, validator),
		s.checkMerged(records, states, bases),
		s.checkDirty(records, states),
		s.checkDisk(records),
	}
	// Only reported when something is linked, so an unlinked state keeps the
	// exact report it always had.
	if linked := s.checkLinked(records); len(linked.Items) > 0 {
		checks = append(checks, linked)
	}
	if items := s.refItems(records, states); len(items) > 0 {
		checks = append(checks, finishCheck(domain.DoctorCheckRefs, "Git refs", items, ""))
	}
	if s.mcpRepair != nil {
		fixes = append(fixes, s.mcpRepair.Plan()...)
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
func (s *DoctorService) checkRegistry(records []domain.RegistryRecord, states map[string]worktreeState, v *worktreeValidator, bases baseResolver, fixes *[]domain.DoctorFix) domain.DoctorCheck {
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
	for _, e := range newUnregisteredScanner(s.git, s.worktreesRoot, records, bases).scan() {
		items = append(items, domain.DoctorItem{
			Status: domain.DoctorWarn, Path: e.Path, Kind: e.Kind,
			Message: orphanMessage(e),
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

// orphanMessage describes an unregistered folder for the doctor report.
func orphanMessage(e domain.UnregisteredEntry) string {
	var b strings.Builder
	b.WriteString("worktree folder is not in the registry (orphan, " + e.Kind + ")")
	switch {
	case e.Kind == domain.UnregisteredForeignGit:
		b.WriteString("; its owning repository cannot be resolved, so flutree never removes it")
	case e.OwnerFromGitdir:
		b.WriteString("; it belongs to " + e.RepoRoot + ", which is not in the registry; `flutree prune --include-unregistered` removes it with `git worktree remove` in that repository after showing its uncommitted files and refusing unpushed commits unless selected; doctor --fix never deletes folders")
	case e.Symlink:
		b.WriteString("; `flutree prune --include-unregistered` removes the link only")
	default:
		b.WriteString("; `flutree prune --include-unregistered` lists what removing it would lose and removes it on request; doctor --fix never deletes folders")
	}
	if e.Warning != "" && !e.Symlink {
		b.WriteString("; " + e.Warning)
	}
	return b.String()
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
func (s *DoctorService) checkPrunable(records []domain.RegistryRecord, v *worktreeValidator, opts domain.DoctorOptions, fixes *[]domain.DoctorFix) domain.DoctorCheck {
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
		prunable := 0
		for i, e := range src.entries {
			if i == 0 || e.IsLocked || e.IsBare {
				continue // the first entry is the main worktree
			}
			if !e.Prunable && folderExists(e.Path) {
				continue
			}
			prunable++
			msg := "git still lists a worktree whose folder is gone (prunable)"
			if _, ok := managed[canonicalLoose(e.Path)]; !ok {
				msg += "; it is not managed by flutree, so --fix leaves it untouched"
			}
			items = append(items, domain.DoctorItem{
				Status: domain.DoctorWarn, Subject: root, Path: e.Path, Message: msg,
			})
		}
		if opts.PruneWorktrees && prunable > 0 {
			*fixes = append(*fixes, domain.DoctorFix{
				Action: domain.DoctorFixPruneWorktrees, Subject: root,
				Description: fmt.Sprintf("prune the git worktree metadata in %s (%d entr%s whose folder is gone)", root, prunable, pluralY(prunable)),
			})
		}
	}
	return finishCheck(domain.DoctorCheckPrunable, "Prunable worktrees", items, "no prunable worktree entries in any source repository")
}

func pluralY(n int) string {
	if n == 1 {
		return "y"
	}
	return "ies"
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

// checkMerged reports branches already merged into their base: an ancestor of
// origin/<base> (the local base without an origin ref), a squash or rebase merge
// whose content is already in the base, or a branch origin deleted whose pull
// request a forge CLI reports as merged. A record without base_branch gets an
// inferred base (marked base_inferred); a worktree whose base cannot be inferred
// is skipped. An unknown merge state is never reported as merged.
func (s *DoctorService) checkMerged(records []domain.RegistryRecord, states map[string]worktreeState, bases baseResolver) domain.DoctorCheck {
	var items []domain.DoctorItem
	checked, skipped, inferredCount := 0, 0, 0
	for _, rec := range records {
		st := states[rec.Name]
		if st.Status == domain.StatusCompleted || st.Status == domain.StatusMissing ||
			(st.Status == domain.StatusBroken && st.Reason == domain.ReasonSourceRepoMissing) {
			continue
		}
		inferred := bases.resolve(rec)
		if inferred.Base == "" || strings.TrimSpace(rec.Branch) == "" {
			skipped++
			continue
		}
		verdict := detectMerge(s.git, rec.RepoRoot, rec.Branch, inferred.Base)
		checked++
		if inferred.Inferred {
			inferredCount++
		}
		item := domain.DoctorItem{
			Status: domain.DoctorWarn, Subject: rec.Name,
			BaseBranch: inferred.Base, BaseInferred: inferred.Inferred, BaseSource: inferred.Source,
		}
		note := ""
		if inferred.Inferred {
			note = " [base '" + inferred.Base + "' inferred: " + describeBaseSource(inferred.Source) + "]"
		}
		if inferred.Ambiguous {
			item.BaseAmbiguous = true
			item.BaseCandidates = evaluateBaseCandidates(s.git, rec.RepoRoot, rec.Branch, inferred.Candidates)
			anyMerged := false
			for _, c := range item.BaseCandidates {
				anyMerged = anyMerged || c.Merged
			}
			if anyMerged {
				item.Message = "branch '" + rec.Branch + "': " + describeAmbiguousBase(item.BaseCandidates, baseChoiceHint) +
					"; flutree does not act on a guess"
				items = append(items, item)
			}
			continue
		}
		switch {
		case verdict.Err != nil:
			item.Message = "could not check whether branch '" + rec.Branch + "' is merged: " + verdict.Err.Error() + note
			items = append(items, item)
		case verdict.Merged:
			item.MergeMethod = verdict.Method
			item.Message = "branch '" + rec.Branch + "' is merged into " + verdict.ComparedTo + describeMergeMethod(verdict.Method) + "; the workspace can be completed" + note
			items = append(items, item)
		}
	}
	msg := fmt.Sprintf("%d branches checked, none merged", checked)
	if inferredCount > 0 {
		msg += fmt.Sprintf(" (%d with an inferred base)", inferredCount)
	}
	if skipped > 0 {
		msg += fmt.Sprintf(" (%d skipped: no base recorded and none could be inferred)", skipped)
	}
	return finishCheck(domain.DoctorCheckMerged, "Merged branches", items, msg)
}

func describeBaseSource(source string) string {
	switch source {
	case BaseSourceFlag:
		return "forced with --base"
	case BaseSourceConfig:
		return "the configured default base"
	case BaseSourceOriginHead:
		return "the default branch of origin"
	case BaseSourceClosest:
		return "the closest of develop, main and master"
	}
	return source
}

func describeMergeMethod(method string) string {
	switch method {
	case MergeMethodSquash:
		return " (squash or rebase merge: its content is already there)"
	case MergeMethodForgePR:
		return " (deleted on origin; the forge reports a merged pull request)"
	}
	return ""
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
	worktrees := map[string][]string{}
	var names []string
	for _, rec := range records {
		root, _ := splitPackageRecordName(rec.Name)
		worktrees[root] = append(worktrees[root], rec.Path)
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
		for _, st := range staleOverrides(s.git, name, files, worktrees[name]) {
			items = append(items, domain.DoctorItem{
				Status: domain.DoctorWarn, Subject: name, Path: st.File, StaleOverrides: []domain.StaleOverride{st},
				Message: fmt.Sprintf("stale override of %s: the managed block points at ref '%s' but the repository is on branch '%s'; run 'flutree link-remote %s' again to refresh it", st.Package, st.Ref, st.Branch, name),
			})
		}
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
// flutree-managed worktrees whose folder is gone, removing registry entries
// whose folder is gone (both through the routine prune and complete share), and,
// when planned, pruning the worktree metadata of a known source repository.
// Each action re-checks its precondition right before acting. It never deletes
// a folder or a branch, and it never touches git metadata of worktrees that are
// not in the registry except through that explicit repository-wide prune.
func (s *DoctorService) ApplyFixes(fixes []domain.DoctorFix) []domain.DoctorFixResult {
	ordered := append([]domain.DoctorFix{}, fixes...)
	// Metadata is resolved through the registry entry, so it goes first; the
	// repository-wide prune comes before the entries are dropped.
	rank := func(action string) int {
		switch action {
		case domain.DoctorFixRemoveWorktreeMetadata:
			return 0
		case domain.DoctorFixPruneWorktrees:
			return 1
		case domain.DoctorFixRepairMCP:
			return 3
		}
		return 2
	}
	sort.SliceStable(ordered, func(i, j int) bool { return rank(ordered[i].Action) < rank(ordered[j].Action) })
	remover := goneRecordRemover{git: s.git, registry: s.registry}
	results := make([]domain.DoctorFixResult, 0, len(ordered))
	// Registry entries that must stay because git refused to drop the metadata
	// of their worktree (or of a package of the workspace): name -> manual fix.
	kept := map[string][]string{}
	for _, fix := range ordered {
		res := domain.DoctorFixResult{Action: fix.Action, Subject: fix.Subject}
		switch fix.Action {
		case domain.DoctorFixRemoveEntry:
			rec, err := s.registry.Get(fix.Subject)
			if err != nil {
				res.Status, res.Message = fixSkipped, "registry entry no longer exists"
			} else if manual, keep := kept[rec.Name]; keep {
				res.Status = fixFailed
				res.Message = "registry entry kept: git still lists the worktree; run the manual fix, then flutree doctor --fix again"
				res.ManualFix = manual
			} else {
				res.Status, res.Message = remover.RemoveEntry(rec)
			}
		case domain.DoctorFixRemoveWorktreeMetadata:
			if rec, ok := s.managedRecordAt(fix.Subject); !ok {
				res.Status, res.Message = fixSkipped, "not a worktree managed by flutree"
			} else {
				res.Status, res.Message = remover.RemoveMetadata(rec)
				if res.Status == fixFailed {
					res.ManualFix = manualFix(rec)
					kept[rec.Name] = res.ManualFix
					if root, isPkg := splitPackageRecordName(rec.Name); isPkg {
						kept[root] = res.ManualFix // the root entry keeps the workspace whole
					}
				}
			}
		case domain.DoctorFixPruneWorktrees:
			res.Status, res.Message = s.pruneWorktrees(fix.Subject)
		case domain.DoctorFixRepairMCP:
			if s.mcpRepair == nil {
				res.Status, res.Message = fixSkipped, "MCP repair is not available"
			} else {
				res.Status, res.Message, res.Backup = s.mcpRepair.Apply(fix)
			}
		default:
			res.Status, res.Message = fixSkipped, "unknown action"
		}
		results = append(results, res)
	}
	return results
}

// pruneWorktrees prunes the worktree metadata of repoRoot when it is one of the
// source repositories of the registry.
func (s *DoctorService) pruneWorktrees(repoRoot string) (string, string) {
	known := false
	records, err := s.registry.ListRecords()
	if err == nil {
		for _, rec := range records {
			known = known || filepath.Clean(rec.RepoRoot) == filepath.Clean(repoRoot)
		}
	}
	port, ok := s.git.(WorktreePrunePort)
	switch {
	case !known:
		return fixSkipped, "not a source repository of the registry"
	case !folderExists(repoRoot):
		return fixSkipped, "source repository folder is gone"
	case !ok:
		return fixSkipped, "this git adapter cannot prune worktrees"
	}
	if err := port.PruneWorktrees(repoRoot); err != nil {
		return fixFailed, err.Error()
	}
	return fixApplied, "worktree metadata pruned"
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

// refItems reports worktrees whose HEAD does not resolve (an unborn HEAD,
// for example after a case collision in the ref path) and source repositories
// with a local branch literally named origin/<x>, which makes refs ambiguous.
// It never deletes anything.
func (s *DoctorService) refItems(records []domain.RegistryRecord, states map[string]worktreeState) []domain.DoctorItem {
	var items []domain.DoctorItem
	repos := map[string]bool{}
	for _, rec := range records {
		if states[rec.Name].Status == domain.StatusActive {
			if ok, ref := headResolves(s.git, rec.Path); !ok {
				items = append(items, domain.DoctorItem{
					Status: domain.DoctorErr, Subject: rec.Name, Path: rec.Path,
					Message: "HEAD does not resolve (" + ref + "). " + brokenHeadHint(rec.Path, rec.RepoRoot, ref),
				})
			}
		}
		if rec.RepoRoot == "" || repos[rec.RepoRoot] {
			continue
		}
		repos[rec.RepoRoot] = true
		local, _, err := s.git.ListBranches(rec.RepoRoot)
		if err != nil {
			continue
		}
		for _, b := range StrayOriginBranches(local) {
			items = append(items, domain.DoctorItem{
				Status: domain.DoctorWarn, Subject: filepath.Base(rec.RepoRoot), Path: rec.RepoRoot,
				Message: StrayOriginWarning(filepath.Base(rec.RepoRoot), b),
			})
		}
	}
	return items
}
