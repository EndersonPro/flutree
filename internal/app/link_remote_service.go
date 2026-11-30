package app

import (
	"fmt"
	"io/fs"
	"os"
	"path"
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
// repository: its link_remote defaults (via_hub, on_unpushed, on_conflict,
// package_overrides, root_only_graph) and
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
		if input.PackageOverrides == "" && lr.PackageOverrides != "" {
			input.PackageOverrides = lr.PackageOverrides
			defaults["package_overrides"] = lr.PackageOverrides
		}
		if !input.RootOnlyGraphSet && !input.RootOnlyGraph && lr.RootOnlyGraph != nil {
			input.RootOnlyGraph = *lr.RootOnlyGraph
			defaults["root_only_graph"] = fmt.Sprint(*lr.RootOnlyGraph)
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
		if len(rec.Subpaths) > 0 && role == "package" {
			// A repository whose packages live in subfolders: its members, each
			// with its own name, instead of a package at the root.
			for _, sub := range rec.Subpaths {
				name, err := readPubspecName(filepath.Join(rec.Path, filepath.FromSlash(sub)))
				if err != nil {
					return "", nil, err
				}
				m.members = append(m.members, domain.RepoPackage{Name: name, Subpath: sub})
			}
			domain.SortRepoPackages(m.members)
			m.pubspec = ""
		} else if m.pkgName, err = readPubspecName(rec.Path); err != nil {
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
	member int
	// pkgName and pubspec identify the package that holds the block: the one at
	// the repository root, or a nested one (sub is its folder).
	pkgName   string
	pubspec   string
	sub       string
	original  string
	stripped  string
	entries   []blockEntry
	reasons   map[string]string
	nodes     map[string]pkgNode
	conflicts map[string]string
	takeOver  map[string]bool
	kept      []string
}

// pushSteps turns the dependency graph of the members into the ordered push
// steps link-remote reports: leaves first, dependents next, the root last.
func pushSteps(members []linkMember, deps map[int]map[int]bool, include map[int]bool) []domain.LinkRemotePushStep {
	var steps []domain.LinkRemotePushStep
	for n, i := range pushOrder(members, deps, include) {
		m := members[i]
		steps = append(steps, domain.LinkRemotePushStep{Order: n + 1, Repo: m.repoName, Role: m.role, Branch: m.branch, Path: m.path})
	}
	return steps
}

// WorkspacePushOrder returns the order in which the repositories of a workspace
// must be pushed (leaves first, the root last), exactly as link-remote reports
// it with its default options. It is meant for a push command: it runs the
// link-remote plan as an offline dry run, so it writes nothing and does not
// contact origin. The warnings are the plan's (cycles, tracked lockfiles, ...).
func (s *LinkRemoteService) WorkspacePushOrder(name string) ([]domain.LinkRemotePushStep, []string, error) {
	result, err := s.Run(domain.LinkRemoteInput{Name: name, DryRun: true, Offline: true})
	if err != nil {
		return nil, nil, err
	}
	return result.PushOrder, result.Warnings, nil
}

// Run links the workspace (or, with DryRun, reports what it would do).
func (s *LinkRemoteService) Run(input domain.LinkRemoteInput) (domain.LinkRemoteResult, error) {
	for _, v := range []struct {
		value, flag string
		ok          []string
	}{
		{input.OnConflict, "--on-conflict", []string{domain.ConflictTakeOver, domain.ConflictKeep, domain.ConflictAbort}},
		{input.OnUnpushed, "--on-unpushed", []string{domain.UnpushedContinue, domain.UnpushedAbort}},
		{input.PackageOverrides, "--package-overrides", []string{domain.PackageOverridesGraph, domain.PackageOverridesAll, domain.PackageOverridesNone}},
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
	mode := input.PackageOverrides
	if mode == "" {
		mode = domain.PackageOverridesGraph
	}
	useHub := input.ViaHub || strings.TrimSpace(input.Hub) != ""
	rootRule := domain.RootRuleAll
	switch {
	case useHub:
		rootRule = domain.RootRuleHub
	case input.RootOnlyGraph:
		rootRule = domain.RootRuleGraph
	}
	result := domain.LinkRemoteResult{
		Schema: domain.LinkRemoteSchema, Workspace: ws, DryRun: input.DryRun, Profile: profileName, ProfileDefaults: profileDefaults,
		Repos: []domain.LinkRemoteRepo{}, Conflicts: []domain.LinkRemoteConflict{}, Branches: []domain.LinkRemoteBranch{},
		Unpushed: []string{}, PushOrder: []domain.LinkRemotePushStep{}, TrackedLockfiles: []string{}, Overrides: []string{},
		RootRule: rootRule, PackageOverrides: mode, RemoteChecked: !input.Offline, Cycles: [][]string{}, Delivery: []string{},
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
	if useHub {
		if hub, err = graph.hubMember(input.Hub); err != nil {
			return result, err
		}
		result.Hub = members[hub].label()
		if name := strings.TrimSpace(input.Hub); name != "" {
			result.Hub = name
		}
	}

	plans, err := s.planLinks(ws, graph, hub, mode, rootRule)
	if err != nil {
		return result, err
	}
	if !plansHaveEntries(plans) {
		return result, emptyPlanError(graph, mode, rootRule)
	}
	for _, p := range plans {
		m := members[p.member]
		for _, name := range sortedPlanConflicts(p.conflicts) {
			result.Conflicts = append(result.Conflicts, domain.LinkRemoteConflict{
				Repo: m.repoName, Package: name, Pubspec: p.pubspec, Existing: p.conflicts[name]})
		}
	}

	// Ask origin before anything is decided or written: a failed look-up stops
	// here, and no policy (--on-unpushed continue included) hides it.
	if input.Offline {
		result.Warnings = append(result.Warnings, "Offline: origin was not checked (--offline), so branches that are not pushed yet cannot be reported. CI cannot resolve the link until every branch it points to is on origin.")
	} else if err := s.checkBranches(&result, members, plans); err != nil {
		return result, err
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
	if len(result.Unpushed) > 0 && !input.DryRun {
		if err := s.settleUnpushed(input, result.Unpushed); err != nil {
			return result, err
		}
	}

	deps := map[int]map[int]bool{}
	include := map[int]bool{0: true}
	contents := map[*linkPlan]string{}
	planNodes := map[int]map[string]pkgNode{}
	for _, p := range plans {
		m := members[p.member]
		repo := domain.LinkRemoteRepo{Repo: m.repoName, Role: m.role, Package: p.pkgName, Pubspec: p.pubspec,
			Branch: m.branch, Base: m.base, Status: "planned", Entries: []domain.LinkRemoteEntry{}, Kept: p.kept}
		if len(p.entries) > 0 {
			include[p.member] = true
			if deps[p.member] == nil {
				deps[p.member] = map[int]bool{}
			}
			if planNodes[p.member] == nil {
				planNodes[p.member] = map[string]pkgNode{}
			}
		}
		for _, e := range p.entries {
			node := p.nodes[e.Package]
			include[node.member] = true
			// An override that only --package-overrides all adds, and a sibling
			// of the same repository, order nothing and make no cycle.
			if p.reasons[e.Package] != domain.LinkReasonAll && node.member != p.member {
				deps[p.member][node.member] = true
			}
			planNodes[p.member][node.name] = node
			repo.Entries = append(repo.Entries, domain.LinkRemoteEntry{Package: e.Package, URL: e.URL, Ref: e.Ref,
				Path: e.Path, Repo: members[node.member].repoName, TookOver: p.takeOver[e.Package], Reason: p.reasons[e.Package]})
		}
		if len(p.entries) > 0 {
			next, err := applyManagedBlock(p.stripped, ws, m.base, p.entries, p.takeOver)
			if err != nil {
				return result, fmt.Errorf("%s: %w", m.repoName, err)
			}
			contents[p] = next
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
			contents[p] = p.stripped
			if !input.DryRun {
				repo.Status = "unlinked"
			}
			result.Repos = append(result.Repos, repo)
		}
	}
	result.PushOrder = append(result.PushOrder, pushSteps(members, deps, include)...)
	for _, cycle := range dependencyCycles(members, deps) {
		result.Cycles = append(result.Cycles, cycle)
		result.Warnings = append(result.Warnings, "Cycle: "+strings.Join(cycle, " and ")+" override each other, so all of them must be pushed before either CI can pass.")
	}
	result.Delivery = deliveryNotes(ws, result.Cycles)
	result.ReleasePlan = s.releasePlan(ws, members, graph, hub, input.Offline)
	trackedSeen := map[string]bool{}
	for _, p := range plans {
		if len(p.entries) == 0 {
			continue
		}
		m := members[p.member]
		lock := path.Join(p.sub, "pubspec.lock")
		if tracked, err := s.git.TracksFile(m.path, lock); err == nil && tracked && !trackedSeen[m.repoName] {
			trackedSeen[m.repoName] = true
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
		next, ok := contents[p]
		if !ok || next == p.original {
			continue
		}
		if err := writeKeepingMode(p.pubspec, next); err != nil {
			return result, fmt.Errorf("%s: %w", members[p.member].repoName, err)
		}
	}
	extras := map[int]overrideSet{}
	for i := range members {
		nodes := graph.closure(i, -1)
		have := map[string]bool{}
		for _, n := range nodes {
			have[n.name] = true
		}
		for _, name := range sortedNodeNames(planNodes[i]) {
			if !have[name] {
				nodes = append(nodes, planNodes[i][name])
			}
		}
		extras[i] = swapOverrides(members[i], graph, nodes)
	}
	if result.Overrides, err = s.regenerate(members, extras, nil); err != nil {
		return result, err
	}
	result.Applied = len(result.Repos) > 0
	return result, nil
}

func plansHaveEntries(plans []*linkPlan) bool {
	for _, p := range plans {
		if len(p.entries) > 0 {
			return true
		}
	}
	return false
}

func sortedNodeNames(nodes map[string]pkgNode) []string {
	names := make([]string, 0, len(nodes))
	for name := range nodes {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

// emptyPlanError explains a plan that links nothing although the workspace has
// packages: silence would look like success.
func emptyPlanError(graph *linkGraph, mode, rootRule string) error {
	var unlinked []string
	for name, node := range graph.nodes {
		if node.member != 0 {
			unlinked = append(unlinked, name)
		}
	}
	sort.Strings(unlinked)
	var through []string
	for _, d := range declaredDeps(graph.members[0].pubspec, true) {
		if _, ok := graph.nodes[d.name]; ok {
			continue
		}
		if _, _, git := gitSpec(d.spec); git {
			through = append(through, d.name)
		} else if _, isPath := pathSpec(d.spec); isPath {
			through = append(through, d.name)
		}
	}
	message := "Nothing would be linked: the root does not declare " + strings.Join(unlinked, ", ")
	if len(through) > 0 {
		message += "; it is probably reached through " + strings.Join(through, ", ")
	}
	var disabled []string
	if rootRule != domain.RootRuleAll {
		disabled = append(disabled, "the root rule was disabled ("+map[string]string{domain.RootRuleGraph: "--root-only-graph", domain.RootRuleHub: "--via-hub"}[rootRule]+")")
	}
	if mode == domain.PackageOverridesNone {
		disabled = append(disabled, "packages are not linked (--package-overrides none)")
	}
	if len(disabled) > 0 {
		message += "; " + strings.Join(disabled, " and ")
	}
	message += ". Nothing was changed."
	return domain.NewError(domain.CategoryPrecondition, 3, message,
		"Run without --root-only-graph so the root overrides every workspace package, or use --package-overrides graph|all so the packages are linked.", nil)
}

// dependencyCycles returns the groups of repositories that depend on each other
// through link-remote overrides, as sorted repository names.
func dependencyCycles(members []linkMember, deps map[int]map[int]bool) [][]string {
	index := map[int]int{}
	low := map[int]int{}
	onStack := map[int]bool{}
	var stack []int
	next := 0
	var groups [][]string
	var visit func(v int)
	visit = func(v int) {
		index[v], low[v] = next, next
		next++
		stack = append(stack, v)
		onStack[v] = true
		var targets []int
		for w := range deps[v] {
			targets = append(targets, w)
		}
		sort.Ints(targets)
		for _, w := range targets {
			if _, seen := index[w]; !seen {
				visit(w)
				if low[w] < low[v] {
					low[v] = low[w]
				}
			} else if onStack[w] && index[w] < low[v] {
				low[v] = index[w]
			}
		}
		if low[v] != index[v] {
			return
		}
		var group []string
		for {
			w := stack[len(stack)-1]
			stack = stack[:len(stack)-1]
			onStack[w] = false
			group = append(group, members[w].repoName)
			if w == v {
				break
			}
		}
		if len(group) > 1 {
			sort.Strings(group)
			groups = append(groups, group)
		}
	}
	var starts []int
	for v := range deps {
		starts = append(starts, v)
	}
	sort.Ints(starts)
	for _, v := range starts {
		if _, seen := index[v]; !seen {
			visit(v)
		}
	}
	sort.Slice(groups, func(i, j int) bool { return strings.Join(groups[i], ",") < strings.Join(groups[j], ",") })
	return groups
}

// deliveryNotes says what a plan means for package CI and for merging.
func deliveryNotes(ws string, cycles [][]string) []string {
	notes := []string{
		"A package's CI only passes once the sibling branches it points to are pushed: push in the order shown (leaf packages first, the root last).",
	}
	for _, cycle := range cycles {
		notes = append(notes, "Cycle: "+strings.Join(cycle, " and ")+" point at each other's branch, so push all of them before expecting any of their CI to pass.")
	}
	return append(notes,
		"Every repository that got a managed block, packages included and not only the root, must run 'flutree unlink-remote "+ws+"' before merging into its base branch.",
		"To keep a package pinned to its released tag instead of removing the override, run 'flutree unlink-remote "+ws+" --pin <package>=<tag>' (--pin) before merging.",
		"Add 'flutree check-unlinked' to the CI of every repository, packages included, so a managed block cannot be merged by mistake.",
	)
}

// planLinks computes, for every pubspec.yaml that may get a block (the
// repositories' own and the nested packages found in them), the entries to write
// and the manual overrides they collide with. Nothing is written.
func (s *LinkRemoteService) planLinks(ws string, graph *linkGraph, hub int, mode, rootRule string) ([]*linkPlan, error) {
	resolver := &siblingResolver{graph: graph, hub: hub, registry: s.registry, git: s.git, cache: pubCacheDir()}
	var requests []siblingRequest
	for i, m := range graph.members {
		if len(m.members) > 0 {
			continue // its packages are the nested requests below
		}
		requests = append(requests, siblingRequest{member: i, name: m.pkgName, pubspec: m.pubspec})
	}
	var nested []pkgNode
	for _, node := range graph.nodes {
		if node.sub != "" {
			nested = append(nested, node)
		}
	}
	sort.Slice(nested, func(i, j int) bool { return nested[i].name < nested[j].name })
	for _, node := range nested {
		file := graph.nodeFile(node)
		if _, err := os.Stat(file); err != nil {
			continue
		}
		requests = append(requests, siblingRequest{member: node.member, sub: node.sub, name: node.name, pubspec: file})
	}

	var plans []*linkPlan
	for _, req := range requests {
		m := graph.members[req.member]
		raw, err := os.ReadFile(req.pubspec)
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
		plan := &linkPlan{member: req.member, pkgName: req.name, pubspec: req.pubspec, sub: req.sub, original: string(raw), stripped: stripped,
			nodes: map[string]pkgNode{}, reasons: map[string]string{}, takeOver: map[string]bool{}}
		var siblings []sibling
		if req.member == 0 && req.sub == "" {
			switch rootRule {
			case domain.RootRuleAll:
				siblings = resolver.allSiblings(req)
			default:
				siblings = resolver.declaredSiblings(req)
			}
		} else if siblings, err = resolver.siblingsOf(req, mode); err != nil {
			return nil, err
		}
		for _, sib := range siblings {
			owner := graph.members[sib.node.member]
			plan.entries = append(plan.entries, blockEntry{Package: sib.node.name, URL: owner.url, Ref: owner.branch, Path: sib.node.sub})
			plan.nodes[sib.node.name] = sib.node
			plan.reasons[sib.node.name] = sib.reason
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
			return originCheckError(m.repoName, err)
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
	// Packages in subfolders of one repository are packages of their own.
	views := memberViews(packages)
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
		if len(m.members) > 0 {
			files, err := s.regenerateMembers(m, views, extras[i], forget[i])
			if err != nil {
				return written, err
			}
			written = append(written, files...)
			continue
		}
		if packageUsesPubWorkspace(m.path) {
			continue
		}
		reachable, err := packageGraphMembers(plannedWorktree(m), views, false)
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
		Repo: domain.DiscoveredFlutterRepo{Name: m.repoName, RepoRoot: m.rec.RepoRoot, PackageName: m.pkgName, Members: m.members},
		Role: m.role, Path: m.path, Branch: m.rec.Branch, BaseBranch: m.base,
	}
}

// regenerateMembers rewrites the pubspec_overrides.yaml of every package a
// repository holds in a subfolder: each is a package of its own with its own
// file next to its pubspec.yaml. extra is expressed from the repository's
// worktree and is rebased to each package folder.
func (s *LinkRemoteService) regenerateMembers(m linkMember, views []domain.PlannedWorktree, extra overrideSet, forget []string) ([]string, error) {
	var written []string
	for _, view := range memberViews([]domain.PlannedWorktree{plannedWorktree(m)}) {
		path := filepath.Join(view.Path, overrideFileName)
		if len(forget) > 0 {
			if err := forgetOverrides(path, forget); err != nil {
				return written, err
			}
		}
		if packageUsesPubWorkspace(view.Path) {
			continue
		}
		reachable, err := packageGraphMembers(view, views, false)
		if err != nil {
			return written, fmt.Errorf("%s: %w", view.Repo.Name, err)
		}
		content, entries, err := renderOverrides(overrideTarget{worktree: view.Path, source: view.Repo.RepoRoot, overridePath: path,
			packages: reachable, self: view.Repo.PackageName, extra: rebaseSwaps(extra, m.path, view.Path)})
		if err != nil {
			return written, fmt.Errorf("%s: %w", view.Repo.Name, err)
		}
		if entries == 0 {
			continue
		}
		if err := writeIfChanged(path, content); err != nil {
			return written, err
		}
		if err := s.git.EnsureLocalExclude(view.Path, overrideExcludeFor(view)); err != nil {
			return written, err
		}
		written = append(written, path)
	}
	return written, nil
}

// rebaseSwaps returns a copy of swaps, whose relative paths are written from
// fromDir, as seen from toDir.
func rebaseSwaps(swaps overrideSet, fromDir, toDir string) overrideSet {
	out := overrideSet{}
	for name, spec := range swaps {
		rel, ok := pathSpec(spec)
		if !ok || filepath.IsAbs(rel) {
			out[name] = spec
			continue
		}
		target := filepath.Join(fromDir, filepath.FromSlash(rel))
		if back, err := filepath.Rel(toDir, target); err == nil {
			target = back
		}
		out[name] = pathOverrideNode(filepath.ToSlash(target))
	}
	return out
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
		Files: []domain.UnlinkRemoteFile{}, Overrides: []string{}, RemoteChecked: false}
	if input.DropCovered && len(input.PinDependency) == 0 {
		return result, domain.NewError(domain.CategoryInput, 2,
			"--drop-covered needs --pin-dependency.", "It removes the overrides a pinned dependency covers: flutree unlink-remote <workspace> --pin-dependency <package>=<ref> --drop-covered.", nil)
	}
	if len(input.PinDependency) > 0 {
		// A separate mode: it pins a dependency of the root and does not unlink.
		return result, s.pinDependencies(input, ws, members, &result)
	}

	type change struct {
		member  int
		pubspec string
		content string
		file    domain.UnlinkRemoteFile
	}
	var changes []change
	pinned := map[string]bool{}
	removed := map[int][]string{}
	var edited []string
	for i, m := range members {
		for _, pubspec := range workspacePubspecs(m) {
			raw, err := os.ReadFile(pubspec)
			if err != nil {
				return result, err
			}
			if edits := managedBlockEdits(string(raw), ws); len(edits) > 0 && !input.Force {
				edited = append(edited, describeBlockEdits(m.repoName, pubspec, edits))
			}
			next, removal, err := stripManagedBlock(string(raw), ws, input.Pin)
			if err != nil {
				return result, fmt.Errorf("%s: %w", m.repoName, err)
			}
			for _, other := range removal.Foreign {
				result.Warnings = append(result.Warnings, m.repoName+" also holds a block of workspace '"+other+"', which was left alone.")
			}
			file := domain.UnlinkRemoteFile{Repo: m.repoName, Pubspec: pubspec, Status: "unchanged",
				Pinned: removal.Pinned, Restored: removal.Restored}
			if removal.Removed {
				file.Status = "unlinked"
				for name := range removal.Entries {
					removed[i] = append(removed[i], name)
				}
				for _, name := range removal.Pinned {
					pinned[name] = true
				}
				changes = append(changes, change{member: i, pubspec: pubspec, content: next, file: file})
			}
			result.Files = append(result.Files, file)
		}
	}
	if len(edited) > 0 {
		return result, domain.NewError(domain.CategoryPrecondition, 3,
			"The managed block of workspace '"+ws+"' was edited by hand; nothing was changed.",
			strings.Join(edited, "\n")+"\nRemoving the block would lose these edits. Review them, or run 'flutree unlink-remote "+ws+" --force' (MCP: force=true) to remove the block anyway.", nil)
	}
	for _, name := range sortedPinNames(input.Pin) {
		if !pinned[name] {
			return result, domain.NewError(domain.CategoryInput, 2,
				"Package '"+name+"' has no managed override in workspace '"+ws+"' to pin.",
				"Run 'flutree status "+ws+"' to see the linked files; --pin takes <package>=<ref>.", nil)
		}
	}
	// remote_checked is true only when origin was asked about at least one pin;
	// without pins (or with --offline) nothing was checked.
	result.RemoteChecked = false
	if len(pinned) > 0 {
		if input.Offline {
			result.Warnings = append(result.Warnings, "Offline: the pinned refs ("+pinList(input.Pin, pinned)+") were not checked on origin (--offline), so a ref that does not exist there is accepted. Make sure each one is pushed before merging.")
			for _, name := range sortedPinNames(input.Pin) {
				if pinned[name] {
					result.Pins = append(result.Pins, domain.UnlinkRemotePin{Package: name, Ref: input.Pin[name], Kind: pinKindOf(input.Pin[name]), Checked: false})
				}
			}
		} else {
			pins, warnings, err := s.checkPins(members, input.Pin, pinned)
			if err != nil {
				return result, err
			}
			result.Pins, result.Warnings = pins, append(result.Warnings, warnings...)
			for _, pin := range pins {
				result.RemoteChecked = result.RemoteChecked || pin.Checked
			}
		}
	}
	for _, c := range changes {
		if err := writeKeepingMode(c.pubspec, c.content); err != nil {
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
	for i, m := range members {
		for _, node := range m.packageNodes(i) {
			registered[node.name] = true
		}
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

// describeBlockEdits lists the changed lines of one file for the refusal.
func describeBlockEdits(repo, pubspec string, edits []blockEdit) string {
	var b strings.Builder
	fmt.Fprintf(&b, "%s (%s):", repo, pubspec)
	for _, e := range edits {
		if e.SumEdited {
			fmt.Fprintf(&b, "\n  the checksum lines were edited (# flutree:sum, block at line %d)", e.Line)
		}
		for _, line := range e.Changed {
			fmt.Fprintf(&b, "\n  changed or added (block at line %d): %s", e.Line, strings.TrimSpace(line))
		}
		if e.Missing > 0 {
			fmt.Fprintf(&b, "\n  %d line(s) flutree wrote are gone (block at line %d)", e.Missing, e.Line)
		}
	}
	return b.String()
}

// pinList renders the pins that apply, sorted, as package=tag.
func pinList(pin map[string]string, applied map[string]bool) string {
	var parts []string
	for _, name := range sortedPinNames(pin) {
		if applied[name] {
			parts = append(parts, name+"="+pin[name])
		}
	}
	return strings.Join(parts, ", ")
}

// Kinds of a pinned ref, as reported in unlink-remote's pins.
const (
	PinKindTag    = "tag"
	PinKindBranch = "branch"
	PinKindSHA    = "sha"
	// PinKindUnknown is a ref that was not asked from origin (--offline).
	PinKindUnknown = "ref"
)

// pinKindOf is "sha" for a full 40-hex commit id (origin cannot be asked for
// it with ls-remote) and "ref" for anything else that was not looked up.
func pinKindOf(ref string) string {
	if isFullSHA(ref) {
		return PinKindSHA
	}
	return PinKindUnknown
}

// checkPins asks the origin of each pinned package (git ls-remote over tags and
// branches, no fetch) whether the ref exists. A tag or a branch of origin is
// accepted; a full commit sha cannot be asked that way, so it is accepted with
// a warning and reported as not checked; anything else is an input error. An
// origin that cannot be asked is the typed "could not check ... on origin".
func (s *LinkRemoteService) checkPins(members []linkMember, pin map[string]string, pinned map[string]bool) ([]domain.UnlinkRemotePin, []string, error) {
	var pins []domain.UnlinkRemotePin
	var warnings []string
	for _, name := range sortedPinNames(pin) {
		if !pinned[name] {
			continue
		}
		var owner *linkMember
		for i, m := range members {
			for _, node := range m.packageNodes(i) {
				if node.name == name {
					owner = &members[i]
				}
			}
		}
		if owner == nil {
			return nil, nil, domain.NewError(domain.CategoryPrecondition, 3,
				"Cannot find the repository of package '"+name+"' in workspace to check its ref on origin.",
				"Pass --offline (MCP: offline=true) to pin without checking origin.", nil)
		}
		ref := pin[name]
		if isFullSHA(ref) {
			warnings = append(warnings, "The pin "+name+"="+ref+" is a commit sha: origin cannot be asked for it (git ls-remote), so it was not checked. Make sure that commit is pushed before merging.")
			pins = append(pins, domain.UnlinkRemotePin{Package: name, Ref: ref, Kind: PinKindSHA, Checked: false})
			continue
		}
		kind, err := s.git.RemoteRefKind(owner.path, ref)
		if err != nil {
			return nil, nil, originLookupError("ref '"+ref+"' of "+name, owner.repoName, err,
				"Nothing was changed. Fix the network or the credentials and run again, or pass --offline to pin without checking origin.")
		}
		if kind == "" {
			return nil, nil, domain.NewError(domain.CategoryInput, 2,
				"Ref '"+ref+"' of package '"+name+"' does not exist on origin ("+owner.repoName+"): it is neither a tag nor a branch there. Nothing was changed.",
				"Push it first ('git push origin "+ref+"' in "+owner.repoName+"), pin a full commit sha, or pass --offline (MCP: offline=true) to pin without checking origin.", nil)
		}
		pins = append(pins, domain.UnlinkRemotePin{Package: name, Ref: ref, Kind: kind, Checked: true})
	}
	return pins, warnings, nil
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
// (the repository's own and those of nested packages) that hold a managed block
// of the workspace (any workspace when ws is empty).
func linkedPubspecs(ws string, worktrees ...string) []string {
	files := []string{}
	for _, dir := range worktrees {
		for _, file := range append([]string{filepath.Join(dir, "pubspec.yaml")}, nestedLinkedPubspecs(dir)...) {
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
	}
	return files
}

// workspacePubspecs lists the pubspec.yaml files unlink-remote looks at in a
// repository: its own, then the nested packages' that hold a managed block.
func workspacePubspecs(m linkMember) []string {
	if m.pubspec == "" {
		return nestedLinkedPubspecs(m.path) // no pubspec.yaml at the repository root
	}
	return append([]string{m.pubspec}, nestedLinkedPubspecs(m.path)...)
}

// buildOnlyDirs are never searched for nested pubspec.yaml files with a block:
// platform folders and generated or third-party trees.
var buildOnlyDirs = map[string]bool{"ios": true, "android": true, "macos": true, "windows": true, "linux": true, "web": true, "Pods": true}

// nestedLinkedPubspecs finds, below dir (not following symlinks), the
// pubspec.yaml files other than dir's own that hold a flutree managed block.
func nestedLinkedPubspecs(dir string) []string {
	var found []string
	root := filepath.Join(dir, "pubspec.yaml")
	_ = filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.IsDir() {
			if p != dir && (skippedDirs[d.Name()] || buildOnlyDirs[d.Name()] || strings.HasPrefix(d.Name(), ".")) {
				return filepath.SkipDir
			}
			return nil
		}
		if d.Name() != "pubspec.yaml" || p == root || d.Type()&fs.ModeSymlink != 0 {
			return nil
		}
		if content, readErr := os.ReadFile(p); readErr == nil && len(findLinkedWorkspaces(string(content))) > 0 {
			found = append(found, p)
		}
		return nil
	})
	sort.Strings(found)
	return found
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
