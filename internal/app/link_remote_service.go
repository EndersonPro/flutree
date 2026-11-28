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

// LinkRemoteService is the explicit, opt-in exception to "pubspec.yaml is never
// edited": it writes a managed block of git overrides into the pubspec.yaml of
// every repository of a workspace, so CI resolves the sibling packages from the
// ticket branches, and takes it out again. It never commits anything.
type LinkRemoteService struct {
	registry RegistryPort
	git      LinkRemoteGitPort
	prompt   PromptPort
	// profiles supplies the team profile that matches the root repository; nil
	// means "no profiles" (the previous behavior).
	profiles ProfileMatcher
}

// WithProfiles makes link-remote pick the team profile that matches the root
// repository: its link_remote defaults (via_hub, on_unpushed, on_conflict) and
// its hub package name apply to whatever the caller did not give explicitly.
func (s *LinkRemoteService) WithProfiles(matcher ProfileMatcher) *LinkRemoteService {
	s.profiles = matcher
	return s
}

// applyProfile fills the options the caller left unset from the profile that
// matches the root repository and returns the profile name ("" without one).
// A flag or MCP argument always wins.
func (s *LinkRemoteService) applyProfile(input *domain.LinkRemoteInput, rootRepo string) (string, map[string]string, error) {
	if s.profiles == nil {
		return "", nil, nil
	}
	applied, err := s.profiles.MatchProfile(rootRepo)
	if err != nil || applied == nil {
		return "", nil, err
	}
	defaults := map[string]string{}
	if lr := applied.LinkRemote; lr != nil {
		if !input.ViaHubSet && !input.ViaHub && lr.ViaHub != nil {
			input.ViaHub = *lr.ViaHub
			defaults["via_hub"] = fmt.Sprint(*lr.ViaHub)
		}
		if input.OnUnpushed == "" && lr.OnUnpushed != "" {
			input.OnUnpushed = lr.OnUnpushed
			defaults["on_unpushed"] = lr.OnUnpushed
		}
		if input.OnConflict == "" && lr.OnConflict != "" {
			input.OnConflict = lr.OnConflict
			defaults["on_conflict"] = lr.OnConflict
		}
	}
	// The configured hub names the hub only when the hub is in use; it is
	// consulted before the dependency-graph heuristic.
	if input.ViaHub && strings.TrimSpace(input.Hub) == "" && applied.Hub != "" {
		input.Hub = applied.Hub
		defaults["hub"] = applied.Hub
	}
	if len(defaults) == 0 {
		defaults = nil
	}
	return applied.Name, defaults, nil
}

// NewLinkRemoteService wires the service. prompt may be nil: every decision then
// has to come from the input.
func NewLinkRemoteService(registry RegistryPort, git LinkRemoteGitPort, prompt PromptPort) *LinkRemoteService {
	return &LinkRemoteService{registry: registry, git: git, prompt: prompt}
}

// loadMembers returns the root (always first) and package repositories of a
// workspace. With remote it also reads the real branch and the origin URL.
func (s *LinkRemoteService) loadMembers(name string, remote bool) (string, []linkMember, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return "", nil, domain.NewError(domain.CategoryInput, 2, "Missing workspace name.",
			"Usage: flutree link-remote <workspace> | flutree unlink-remote <workspace>", nil)
	}
	records, err := s.registry.ListRecords()
	if err != nil {
		return "", nil, err
	}
	root, packages, err := resolveWorkspaceRecords(name, records)
	if err != nil {
		return "", nil, err
	}
	var members []linkMember
	for i, rec := range append([]domain.RegistryRecord{root}, packages...) {
		role := "package"
		if i == 0 {
			role = "root"
		}
		if info, statErr := os.Stat(rec.Path); statErr != nil || !info.IsDir() {
			return "", nil, domain.NewError(domain.CategoryPrecondition, 3,
				"The "+role+" worktree folder of '"+rec.Name+"' does not exist.",
				"Run 'flutree doctor' to see the state of the workspace. "+rec.Path, statErr)
		}
		m := linkMember{rec: rec, role: role, repoName: filepath.Base(rec.RepoRoot), path: rec.Path,
			pubspec: filepath.Join(rec.Path, "pubspec.yaml"), base: strings.TrimSpace(rec.BaseBranch)}
		if m.pkgName, err = readPubspecName(rec.Path); err != nil {
			return "", nil, err
		}
		if remote {
			if m.branch, err = s.git.CurrentBranch(rec.Path); err != nil {
				return "", nil, err
			}
			if m.branch == "" {
				return "", nil, domain.NewError(domain.CategoryPrecondition, 3,
					"The worktree of '"+m.repoName+"' has a detached HEAD.",
					"Check out the workspace branch in "+rec.Path+" before linking.", nil)
			}
			if m.url, err = s.git.OriginURL(rec.Path); err != nil {
				return "", nil, err
			}
			if domain.RedactURLCredentials(m.url) != m.url {
				return "", nil, domain.NewError(domain.CategoryPrecondition, 3,
					"The origin URL of '"+m.repoName+"' embeds credentials.",
					"link-remote would write it into a committed file. Change the remote to a URL without credentials (git remote set-url origin ...).", nil)
			}
		}
		members = append(members, m)
	}
	return root.Name, members, nil
}

type linkPlan struct {
	member    int
	original  string
	stripped  string
	entries   []blockEntry
	nodes     map[string]pkgNode
	conflicts map[string]string
	takeOver  map[string]bool
	kept      []string
}

// Run links the workspace (or, with DryRun, reports what it would do).
func (s *LinkRemoteService) Run(input domain.LinkRemoteInput) (domain.LinkRemoteResult, error) {
	for _, v := range []struct {
		value, flag string
		ok          []string
	}{
		{input.OnConflict, "--on-conflict", []string{domain.ConflictTakeOver, domain.ConflictKeep, domain.ConflictAbort}},
		{input.OnUnpushed, "--on-unpushed", []string{domain.UnpushedContinue, domain.UnpushedAbort}},
	} {
		if v.value != "" && !containsString(v.ok, v.value) {
			return domain.LinkRemoteResult{}, domain.NewError(domain.CategoryInput, 2,
				"Invalid value for "+v.flag+": '"+v.value+"'.", "Use one of: "+strings.Join(v.ok, ", ")+".", nil)
		}
	}
	ws, members, err := s.loadMembers(input.Name, true)
	if err != nil {
		return domain.LinkRemoteResult{}, err
	}
	profileName, profileDefaults, err := s.applyProfile(&input, members[0].rec.RepoRoot)
	if err != nil {
		return domain.LinkRemoteResult{}, err
	}
	result := domain.LinkRemoteResult{
		Schema: domain.LinkRemoteSchema, Workspace: ws, DryRun: input.DryRun, Profile: profileName, ProfileDefaults: profileDefaults,
		Repos: []domain.LinkRemoteRepo{}, Conflicts: []domain.LinkRemoteConflict{}, Branches: []domain.LinkRemoteBranch{},
		Unpushed: []string{}, PushOrder: []domain.LinkRemotePushStep{}, TrackedLockfiles: []string{}, Overrides: []string{},
	}
	if len(members) < 2 {
		result.Warnings = append(result.Warnings, "The workspace has no package repositories, so there is nothing to link.")
		return result, nil
	}
	graph, err := buildLinkGraph(members)
	if err != nil {
		return result, err
	}
	hub := -1
	if input.ViaHub || strings.TrimSpace(input.Hub) != "" {
		if hub, err = graph.hubMember(input.Hub); err != nil {
			return result, err
		}
		result.Hub = members[hub].pkgName
	}

	plans, err := s.planLinks(ws, graph, hub)
	if err != nil {
		return result, err
	}
	for _, p := range plans {
		m := members[p.member]
		for _, name := range sortedPlanConflicts(p.conflicts) {
			result.Conflicts = append(result.Conflicts, domain.LinkRemoteConflict{
				Repo: m.repoName, Package: name, Pubspec: m.pubspec, Existing: p.conflicts[name]})
		}
	}
	if len(result.Conflicts) > 0 && !input.DryRun {
		policy, err := s.settleConflicts(input, result.Conflicts)
		if err != nil {
			return result, err
		}
		for i := range result.Conflicts {
			result.Conflicts[i].Resolution = policy
		}
		for _, p := range plans {
			applyConflictPolicy(p, policy)
		}
	}

	if err := s.checkBranches(&result, members, plans); err != nil {
		return result, err
	}
	if len(result.Unpushed) > 0 && !input.DryRun {
		if err := s.settleUnpushed(input, result.Unpushed); err != nil {
			return result, err
		}
	}

	deps := map[int]map[int]bool{}
	include := map[int]bool{0: true}
	contents := map[int]string{}
	for _, p := range plans {
		m := members[p.member]
		repo := domain.LinkRemoteRepo{Repo: m.repoName, Role: m.role, Package: m.pkgName, Pubspec: m.pubspec,
			Branch: m.branch, Base: m.base, Status: "planned", Entries: []domain.LinkRemoteEntry{}, Kept: p.kept}
		if len(p.entries) > 0 {
			include[p.member] = true
			deps[p.member] = map[int]bool{}
		}
		for _, e := range p.entries {
			node := p.nodes[e.Package]
			include[node.member], deps[p.member][node.member] = true, true
			repo.Entries = append(repo.Entries, domain.LinkRemoteEntry{Package: e.Package, URL: e.URL, Ref: e.Ref,
				Path: e.Path, Repo: members[node.member].repoName, TookOver: p.takeOver[e.Package]})
		}
		if len(p.entries) > 0 {
			next, err := applyManagedBlock(p.stripped, ws, m.base, p.entries, p.takeOver)
			if err != nil {
				return result, fmt.Errorf("%s: %w", m.repoName, err)
			}
			contents[p.member] = next
			if !input.DryRun {
				repo.Status = "linked"
				if next == p.original {
					repo.Status = "unchanged"
				}
			}
			result.Repos = append(result.Repos, repo)
		} else if p.stripped != p.original {
			// Nothing to link here any more, but an earlier block of this
			// workspace must still go (for example keep after a take-over gives
			// the manual entries back).
			contents[p.member] = p.stripped
			if !input.DryRun {
				repo.Status = "unlinked"
			}
			result.Repos = append(result.Repos, repo)
		}
	}
	for n, i := range pushOrder(members, deps, include) {
		m := members[i]
		result.PushOrder = append(result.PushOrder, domain.LinkRemotePushStep{Order: n + 1, Repo: m.repoName, Role: m.role, Branch: m.branch, Path: m.path})
	}
	for _, p := range plans {
		if len(p.entries) == 0 {
			continue
		}
		m := members[p.member]
		if tracked, err := s.git.TracksFile(m.path, "pubspec.lock"); err == nil && tracked {
			result.TrackedLockfiles = append(result.TrackedLockfiles, m.repoName)
			result.Warnings = append(result.Warnings, m.repoName+" tracks pubspec.lock: it must be refreshed against the remote refs. Run pub get in a clean checkout of the pushed branch (without pubspec_overrides.yaml) and commit it; flutree verify-remote "+ws+" only checks the root and never changes pubspec.lock. flutree never commits.")
		}
	}
	for _, name := range result.Unpushed {
		result.Warnings = append(result.Warnings, "Branch of '"+name+"' is not on origin yet: push it before CI can resolve the link.")
	}
	if input.DryRun {
		return result, nil
	}

	for _, p := range plans {
		next, ok := contents[p.member]
		if !ok || next == p.original {
			continue
		}
		if err := writeKeepingMode(members[p.member].pubspec, next); err != nil {
			return result, fmt.Errorf("%s: %w", members[p.member].repoName, err)
		}
	}
	extras := map[int]overrideSet{}
	for i := range members {
		extras[i] = swapOverrides(members[i], graph, graph.closure(i, -1))
	}
	if result.Overrides, err = s.regenerate(members, extras, nil); err != nil {
		return result, err
	}
	result.Applied = len(result.Repos) > 0
	return result, nil
}

// planLinks computes, for every repository, the entries to write and the manual
// overrides they collide with. Nothing is written.
func (s *LinkRemoteService) planLinks(ws string, graph *linkGraph, hub int) ([]*linkPlan, error) {
	var plans []*linkPlan
	for i, m := range graph.members {
		raw, err := os.ReadFile(m.pubspec)
		if err != nil {
			return nil, err
		}
		stripped, removal, err := stripManagedBlock(string(raw), ws, nil)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", m.repoName, err)
		}
		if len(removal.Foreign) > 0 {
			return nil, domain.NewError(domain.CategoryPrecondition, 3,
				"The pubspec.yaml of '"+m.repoName+"' is already linked by workspace '"+removal.Foreign[0]+"'.",
				"Run 'flutree unlink-remote "+removal.Foreign[0]+"' first: a pubspec can hold one managed block.", nil)
		}
		plan := &linkPlan{member: i, original: string(raw), stripped: stripped, nodes: map[string]pkgNode{}, takeOver: map[string]bool{}}
		for _, node := range graph.closure(i, hub) {
			owner := graph.members[node.member]
			plan.entries = append(plan.entries, blockEntry{Package: node.name, URL: owner.url, Ref: owner.branch, Path: node.sub})
			plan.nodes[node.name] = node
		}
		if plan.conflicts, err = manualConflicts(stripped, plan.entries); err != nil {
			return nil, fmt.Errorf("%s: %w", m.repoName, err)
		}
		plans = append(plans, plan)
	}
	return plans, nil
}

func applyConflictPolicy(p *linkPlan, policy string) {
	if len(p.conflicts) == 0 {
		return
	}
	switch policy {
	case domain.ConflictTakeOver:
		for name := range p.conflicts {
			p.takeOver[name] = true
		}
	case domain.ConflictKeep:
		var left []blockEntry
		for _, e := range p.entries {
			if _, clash := p.conflicts[e.Package]; clash {
				p.kept = append(p.kept, e.Package)
				continue
			}
			left = append(left, e)
		}
		sort.Strings(p.kept)
		p.entries = left
	}
}

// settleConflicts returns the policy for the manual overrides: the input's, else
// the user's answer, else an error that says what to pass.
func (s *LinkRemoteService) settleConflicts(input domain.LinkRemoteInput, conflicts []domain.LinkRemoteConflict) (string, error) {
	policy := input.OnConflict
	if policy == "" {
		var lines []string
		for _, c := range conflicts {
			lines = append(lines, "  "+c.Repo+": "+c.Package)
		}
		message := fmt.Sprintf("%d package(s) already have a manual override in dependency_overrides:\n%s\n"+
			"take-over replaces them while linked (unlink gives them back), keep leaves them alone, abort changes nothing.",
			len(conflicts), strings.Join(lines, "\n"))
		if s.prompt == nil || input.NonInteractive {
			return "", domain.NewError(domain.CategoryPrecondition, 3,
				fmt.Sprintf("%d manual override(s) conflict with link-remote and no decision was given. Nothing was changed.", len(conflicts)),
				"Re-run with --on-conflict take-over, keep or abort. Conflicts: "+conflictSummary(conflicts), nil)
		}
		answer, err := s.prompt.SelectOne(message, []string{domain.ConflictTakeOver, domain.ConflictKeep, domain.ConflictAbort}, false)
		if err != nil {
			return "", err
		}
		policy = answer
	}
	if policy == domain.ConflictAbort {
		return "", domain.NewError(domain.CategoryPrecondition, 3,
			"Aborted: manual overrides conflict with link-remote. Nothing was changed.", "Conflicts: "+conflictSummary(conflicts), nil)
	}
	return policy, nil
}

func conflictSummary(conflicts []domain.LinkRemoteConflict) string {
	parts := make([]string, len(conflicts))
	for i, c := range conflicts {
		parts[i] = c.Repo + "/" + c.Package
	}
	return strings.Join(parts, ", ")
}

// checkBranches asks origin (ls-remote, no fetch) for every branch the entries
// point to and records the ones it does not have.
func (s *LinkRemoteService) checkBranches(result *domain.LinkRemoteResult, members []linkMember, plans []*linkPlan) error {
	referenced := map[int]bool{}
	for _, p := range plans {
		for _, e := range p.entries {
			referenced[p.nodes[e.Package].member] = true
		}
	}
	var order []int
	for i := range referenced {
		order = append(order, i)
	}
	sort.Ints(order)
	for _, i := range order {
		m := members[i]
		onOrigin, err := s.git.RemoteHeadExists(m.path, m.branch)
		if err != nil {
			return err
		}
		result.Branches = append(result.Branches, domain.LinkRemoteBranch{Repo: m.repoName, Branch: m.branch, URL: m.url, OnOrigin: onOrigin})
		if !onOrigin {
			result.Unpushed = append(result.Unpushed, m.repoName)
		}
	}
	return nil
}

func (s *LinkRemoteService) settleUnpushed(input domain.LinkRemoteInput, unpushed []string) error {
	policy := input.OnUnpushed
	if policy == "" {
		if s.prompt == nil || input.NonInteractive {
			return domain.NewError(domain.CategoryPrecondition, 3,
				"The branch of "+strings.Join(unpushed, ", ")+" is not on origin yet. Nothing was changed.",
				"Push it first, or re-run with --on-unpushed continue to link anyway.", nil)
		}
		answer, err := s.prompt.SelectOne("The branch of "+strings.Join(unpushed, ", ")+" is not on origin: CI cannot resolve the link until it is pushed. Continue?",
			[]string{domain.UnpushedContinue, domain.UnpushedAbort}, false)
		if err != nil {
			return err
		}
		policy = answer
	}
	if policy == domain.UnpushedAbort {
		return domain.NewError(domain.CategoryPrecondition, 3,
			"Aborted: the branch of "+strings.Join(unpushed, ", ")+" is not on origin. Nothing was changed.", "Push it, then run link-remote again.", nil)
	}
	return nil
}

// swapOverrides points the git overrides of the packages in nodes at the same
// folder of their worktree, for the pubspec_overrides.yaml of member.
func swapOverrides(member linkMember, graph *linkGraph, nodes []pkgNode) overrideSet {
	set := overrideSet{}
	for _, node := range nodes {
		target := filepath.Join(graph.members[node.member].path, filepath.FromSlash(node.sub))
		rel, err := filepath.Rel(member.path, target)
		if err != nil {
			rel = target
		}
		set[node.name] = pathOverrideNode(filepath.ToSlash(rel))
	}
	return set
}

// regenerate rewrites the pubspec_overrides.yaml of the root and of every
// package so a local `pub get` keeps resolving to the worktrees: the committed
// dependency_overrides (managed git ones included) are carried over and the
// workspace packages are swapped to their path. forget lists, per member,
// override-file entries that an earlier link added and are no longer wanted.
func (s *LinkRemoteService) regenerate(members []linkMember, extras map[int]overrideSet, forget map[int][]string) ([]string, error) {
	var packages []domain.PlannedWorktree
	for _, m := range members[1:] {
		packages = append(packages, plannedWorktree(m))
	}
	var written []string
	for i, m := range members {
		path := filepath.Join(m.path, overrideFileName)
		if len(forget[i]) > 0 {
			if err := forgetOverrides(path, forget[i]); err != nil {
				return written, err
			}
		}
		if i == 0 {
			if err := writeOverrideFile(path, m.path, m.rec.RepoRoot, packages, extras[i]); err != nil {
				return written, err
			}
			written = append(written, path)
			continue
		}
		if packageUsesPubWorkspace(m.path) {
			continue
		}
		reachable, err := packageGraphMembers(plannedWorktree(m), packages, false)
		if err != nil {
			return written, fmt.Errorf("%s: %w", m.repoName, err)
		}
		content, entries, err := renderOverrides(overrideTarget{worktree: m.path, source: m.rec.RepoRoot, overridePath: path,
			packages: reachable, self: m.pkgName, extra: extras[i]})
		if err != nil {
			return written, fmt.Errorf("%s: %w", m.repoName, err)
		}
		if entries == 0 {
			continue
		}
		if err := writeIfChanged(path, content); err != nil {
			return written, err
		}
		if err := s.git.EnsureLocalExclude(m.path, overrideExcludePattern); err != nil {
			return written, err
		}
		written = append(written, path)
	}
	return written, nil
}

func plannedWorktree(m linkMember) domain.PlannedWorktree {
	return domain.PlannedWorktree{
		Repo: domain.DiscoveredFlutterRepo{Name: m.repoName, RepoRoot: m.rec.RepoRoot, PackageName: m.pkgName},
		Role: m.role, Path: m.path, Branch: m.rec.Branch, BaseBranch: m.base,
	}
}

// forgetOverrides drops names from an existing pubspec_overrides.yaml so the
// next regeneration does not carry them over.
func forgetOverrides(path string, names []string) error {
	set, err := readOverridesSection(path)
	if err != nil || len(set) == 0 {
		return err
	}
	changed := false
	for _, name := range names {
		if _, ok := set[name]; ok {
			delete(set, name)
			changed = true
		}
	}
	if !changed {
		return nil
	}
	content, err := formatOverrides(set)
	if err != nil {
		return err
	}
	return os.WriteFile(path, []byte(content), 0o644)
}

// writeKeepingMode overwrites a file keeping its permission bits.
func writeKeepingMode(path, content string) error {
	mode := fs.FileMode(0o644)
	if info, err := os.Stat(path); err == nil {
		mode = info.Mode().Perm()
	}
	return os.WriteFile(path, []byte(content), mode)
}

// Unlink removes the managed blocks of the workspace from every pubspec.yaml,
// gives back the manual entries a take-over kept, optionally replaces managed
// entries with a pin outside the block, and regenerates pubspec_overrides.yaml.
// Without pins and with nothing else changed, the files are byte-identical to
// what they were before link-remote.
func (s *LinkRemoteService) Unlink(input domain.UnlinkRemoteInput) (domain.UnlinkRemoteResult, error) {
	ws, members, err := s.loadMembers(input.Name, false)
	if err != nil {
		return domain.UnlinkRemoteResult{}, err
	}
	result := domain.UnlinkRemoteResult{Schema: domain.UnlinkRemoteSchema, Workspace: ws,
		Files: []domain.UnlinkRemoteFile{}, Overrides: []string{}}

	type change struct {
		member  int
		content string
		file    domain.UnlinkRemoteFile
	}
	var changes []change
	pinned := map[string]bool{}
	removed := map[int][]string{}
	for i, m := range members {
		raw, err := os.ReadFile(m.pubspec)
		if err != nil {
			return result, err
		}
		next, removal, err := stripManagedBlock(string(raw), ws, input.Pin)
		if err != nil {
			return result, fmt.Errorf("%s: %w", m.repoName, err)
		}
		for _, other := range removal.Foreign {
			result.Warnings = append(result.Warnings, m.repoName+" also holds a block of workspace '"+other+"', which was left alone.")
		}
		file := domain.UnlinkRemoteFile{Repo: m.repoName, Pubspec: m.pubspec, Status: "unchanged",
			Pinned: removal.Pinned, Restored: removal.Restored}
		if removal.Removed {
			file.Status = "unlinked"
			for name := range removal.Entries {
				removed[i] = append(removed[i], name)
			}
			for _, name := range removal.Pinned {
				pinned[name] = true
			}
			changes = append(changes, change{member: i, content: next, file: file})
		}
		result.Files = append(result.Files, file)
	}
	for _, name := range sortedPinNames(input.Pin) {
		if !pinned[name] {
			return result, domain.NewError(domain.CategoryInput, 2,
				"Package '"+name+"' has no managed override in workspace '"+ws+"' to pin.",
				"Run 'flutree status "+ws+"' to see the linked files; --pin takes <package>=<ref>.", nil)
		}
	}
	for _, c := range changes {
		if err := writeKeepingMode(members[c.member].pubspec, c.content); err != nil {
			return result, fmt.Errorf("%s: %w", members[c.member].repoName, err)
		}
		for i := range result.Files {
			if result.Files[i].Pubspec == c.file.Pubspec {
				result.Files[i] = c.file
			}
		}
	}
	result.Unlinked = len(changes) > 0

	registered := map[string]bool{}
	for _, m := range members {
		registered[m.pkgName] = true
	}
	forget := map[int][]string{}
	for i, names := range removed {
		for _, name := range names {
			if !registered[name] && !pinned[name] {
				forget[i] = append(forget[i], name)
			}
		}
	}
	// A package override file may carry the swap of a package that only the
	// block mentioned, in any member: forget it everywhere.
	all := map[string]bool{}
	for _, names := range forget {
		for _, name := range names {
			all[name] = true
		}
	}
	for i := range members {
		forget[i] = sortedBoolKeys(all)
	}
	if result.Unlinked {
		if result.Overrides, err = s.regenerate(members, map[int]overrideSet{}, forget); err != nil {
			return result, err
		}
	}
	return result, nil
}

// skippedDirs are never searched by check-unlinked: they hold generated or
// third-party pubspecs that are not the repository's own.
var skippedDirs = map[string]bool{".git": true, ".dart_tool": true, "build": true, "node_modules": true, ".symlinks": true, ".pub-cache": true}

// CheckUnlinked looks for flutree managed blocks in the pubspec.yaml files at
// path (a pubspec.yaml, or a folder searched recursively without following
// symlinks). It only reads files.
func (s *LinkRemoteService) CheckUnlinked(path string) (domain.CheckUnlinkedResult, error) {
	if strings.TrimSpace(path) == "" {
		path = "."
	}
	abs, err := filepath.Abs(path)
	if err != nil {
		return domain.CheckUnlinkedResult{}, err
	}
	info, err := os.Lstat(abs)
	if err != nil {
		return domain.CheckUnlinkedResult{}, domain.NewError(domain.CategoryInput, 2,
			"Path does not exist: "+path, "Pass a repository folder or a pubspec.yaml.", err)
	}
	result := domain.CheckUnlinkedResult{Schema: domain.CheckUnlinkedSchema, Path: abs, Linked: []domain.LinkedFile{}}
	check := func(file, shown string) error {
		content, err := os.ReadFile(file)
		if err != nil {
			return err
		}
		result.Checked++
		for _, found := range findLinkedWorkspaces(string(content)) {
			found.File = shown
			result.Linked = append(result.Linked, found)
		}
		return nil
	}
	if !info.IsDir() {
		if err := check(abs, filepath.ToSlash(path)); err != nil {
			return result, err
		}
	} else {
		err = filepath.WalkDir(abs, func(p string, d fs.DirEntry, walkErr error) error {
			if walkErr != nil {
				return nil
			}
			if d.IsDir() {
				if p != abs && skippedDirs[d.Name()] {
					return filepath.SkipDir
				}
				return nil
			}
			if d.Name() != "pubspec.yaml" || d.Type()&fs.ModeSymlink != 0 {
				return nil
			}
			rel, relErr := filepath.Rel(abs, p)
			if relErr != nil {
				rel = p
			}
			return check(p, filepath.ToSlash(rel))
		})
		if err != nil {
			return result, err
		}
	}
	result.OK = len(result.Linked) == 0
	return result, nil
}

// linkedPubspecs lists, among the given worktree folders, the pubspec.yaml files
// that hold a managed block of the workspace (any workspace when ws is empty).
func linkedPubspecs(ws string, worktrees ...string) []string {
	files := []string{}
	for _, dir := range worktrees {
		file := filepath.Join(dir, "pubspec.yaml")
		content, err := os.ReadFile(file)
		if err != nil {
			continue
		}
		for _, found := range findLinkedWorkspaces(string(content)) {
			if ws == "" || found.Workspace == ws {
				files = append(files, file)
				break
			}
		}
	}
	return files
}

func sortedPlanConflicts(m map[string]string) []string {
	names := make([]string, 0, len(m))
	for name := range m {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

func sortedBoolKeys(m map[string]bool) []string {
	names := make([]string, 0, len(m))
	for name := range m {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

func containsString(list []string, want string) bool {
	for _, item := range list {
		if item == want {
			return true
		}
	}
	return false
}
