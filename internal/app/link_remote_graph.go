package app

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/EndersonPro/flutree/internal/domain"
	"gopkg.in/yaml.v3"
)

// linkMember is one repository of a workspace as link-remote sees it: its
// worktree, the real branch checked out in it and the origin URL.
type linkMember struct {
	rec      domain.RegistryRecord
	role     string
	repoName string
	// pkgName and pubspec are the package at the repository root. A repository
	// whose packages live in subfolders has none (both are empty); members lists
	// its packages instead, and the one worktree, branch and push entry belong
	// to the repository.
	pkgName string
	members []domain.RepoPackage
	path    string
	pubspec string
	branch  string
	url     string
	base    string
}

// label names the member in messages: its root package, else its repository.
func (m linkMember) label() string {
	if m.pkgName != "" {
		return m.pkgName
	}
	return m.repoName
}

// packageNodes lists the workspace packages the member holds (index i in the
// graph): the one at its root, or each package in a subfolder.
func (m linkMember) packageNodes(i int) []pkgNode {
	if len(m.members) == 0 {
		return []pkgNode{{name: m.pkgName, member: i}}
	}
	nodes := make([]pkgNode, 0, len(m.members))
	for _, p := range m.members {
		nodes = append(nodes, pkgNode{name: p.Name, member: i, sub: p.Subpath})
	}
	return nodes
}

// memberPubspecs lists the pubspec.yaml files of the packages the member holds.
func (m linkMember) memberPubspecs() []string {
	if len(m.members) == 0 {
		return []string{m.pubspec}
	}
	files := make([]string, 0, len(m.members))
	for _, p := range m.members {
		files = append(files, filepath.Join(m.path, filepath.FromSlash(p.Subpath), "pubspec.yaml"))
	}
	return files
}

// pkgNode is a package that belongs to the workspace: the package at the root
// of a member repository (sub is empty) or one inside it (sub is the
// slash-separated folder, which becomes the `path:` of a git dependency).
type pkgNode struct {
	name   string
	member int
	sub    string
}

// linkGraph is the dependency graph between the packages of a workspace.
type linkGraph struct {
	members []linkMember
	nodes   map[string]pkgNode
}

// buildLinkGraph maps every package name that lives in a workspace repository.
// A package is known when it is the pubspec at a repository root, when another
// pubspec reaches it with a git dependency whose URL is that repository's origin
// (the git `path:` is its folder) or when a path dependency lands inside the
// repository's worktree. Nested packages found that way are read too, so their
// own workspace dependencies join the graph.
func buildLinkGraph(members []linkMember) (*linkGraph, error) {
	g := &linkGraph{members: members, nodes: map[string]pkgNode{}}
	for i, m := range members {
		for _, node := range m.packageNodes(i) {
			g.nodes[node.name] = node
		}
	}
	byRemote := map[string]int{}
	for i, m := range members {
		if m.url != "" {
			byRemote[normalizeRemote(m.url)] = i
		}
	}
	// Discover from every repository root, then from each nested package the
	// discovery reaches, until nothing new appears: a nested package can
	// declare workspace packages of its own (app -> mono/inner -> mono/leaf).
	type source struct {
		pubspec  string
		sections []string
		nested   bool
	}
	queue := []source{}
	for _, m := range members {
		for _, pubspec := range m.memberPubspecs() {
			queue = append(queue, source{pubspec, []string{"dependencies", "dev_dependencies", "dependency_overrides"}, false})
		}
	}
	for len(queue) > 0 {
		src := queue[0]
		queue = queue[1:]
		for _, section := range src.sections {
			deps, err := readPubspecSection(src.pubspec, section)
			if err != nil {
				if src.nested {
					// Like nodeDeps: an unreadable nested pubspec adds nothing.
					break
				}
				return nil, err
			}
			for _, name := range sortedNames(deps) {
				if _, known := g.nodes[name]; known {
					continue
				}
				node, ok := g.resolveDependency(name, deps[name], src.pubspec, byRemote)
				if !ok {
					continue
				}
				g.nodes[name] = node
				if node.sub != "" {
					nested := filepath.Join(members[node.member].path, filepath.FromSlash(node.sub), "pubspec.yaml")
					queue = append(queue, source{nested, []string{"dependencies"}, true})
				}
			}
		}
	}
	return g, nil
}

func (g *linkGraph) resolveDependency(name string, spec *yaml.Node, declaringPubspec string, byRemote map[string]int) (pkgNode, bool) {
	if url, sub, ok := gitSpec(spec); ok {
		if idx, found := byRemote[normalizeRemote(url)]; found {
			return pkgNode{name: name, member: idx, sub: sub}, true
		}
		return pkgNode{}, false
	}
	if rel, ok := pathSpec(spec); ok {
		target := rel
		if !filepath.IsAbs(rel) {
			target = filepath.Join(filepath.Dir(declaringPubspec), filepath.FromSlash(rel))
		}
		best, bestRel := -1, ""
		for i, m := range g.members {
			inside, err := filepath.Rel(m.path, target)
			if err != nil || isOutside(inside) {
				continue
			}
			if best < 0 || len(m.path) > len(g.members[best].path) {
				best, bestRel = i, inside
			}
		}
		if best >= 0 {
			if bestRel == "." {
				bestRel = ""
			}
			return pkgNode{name: name, member: best, sub: filepath.ToSlash(bestRel)}, true
		}
	}
	return pkgNode{}, false
}

// gitSpec returns the URL and the `path:` of a git dependency, in the map form
// (git: {url, ref, path}) and the string form (git: <url>).
func gitSpec(spec *yaml.Node) (url, sub string, ok bool) {
	if spec == nil || spec.Kind != yaml.MappingNode {
		return "", "", false
	}
	for i := 0; i+1 < len(spec.Content); i += 2 {
		if spec.Content[i].Value != "git" {
			continue
		}
		body := spec.Content[i+1]
		if body.Kind == yaml.ScalarNode {
			return body.Value, "", body.Value != ""
		}
		if body.Kind != yaml.MappingNode {
			return "", "", false
		}
		for j := 0; j+1 < len(body.Content); j += 2 {
			switch body.Content[j].Value {
			case "url":
				url = body.Content[j+1].Value
			case "path":
				sub = strings.Trim(filepath.ToSlash(body.Content[j+1].Value), "/")
			}
		}
		return url, sub, url != ""
	}
	return "", "", false
}

// normalizeRemote reduces the usual spellings of one remote (https, ssh, scp
// style, with or without .git) to a comparable form.
func normalizeRemote(raw string) string {
	u := strings.TrimSpace(raw)
	if i := strings.Index(u, "://"); i >= 0 {
		u = u[i+3:]
		if at, slash := strings.Index(u, "@"), strings.Index(u, "/"); at >= 0 && (slash < 0 || at < slash) {
			u = u[at+1:]
		}
	} else if at := strings.Index(u, "@"); at >= 0 && strings.Contains(u[at:], ":") {
		u = strings.Replace(u[at+1:], ":", "/", 1)
	}
	u = strings.TrimSuffix(strings.TrimRight(u, "/"), ".git")
	return strings.ToLower(u)
}

// nodeDeps lists the dependency names a package declares. The dev dependencies
// count only for the package being resolved; pub ignores them for dependencies.
func (g *linkGraph) nodeDeps(node pkgNode, withDev bool) []string {
	m := g.members[node.member]
	file := filepath.Join(m.path, filepath.FromSlash(node.sub), "pubspec.yaml")
	sections := []string{"dependencies"}
	if withDev {
		sections = append(sections, "dev_dependencies")
	}
	var names []string
	for _, section := range sections {
		deps, err := readPubspecSection(file, section)
		if err != nil {
			continue
		}
		names = append(names, sortedNames(deps)...)
	}
	return names
}

// memberDeps lists the dependency names of every package a member holds.
func (g *linkGraph) memberDeps(member int, withDev bool) []string {
	var names []string
	for _, node := range g.members[member].packageNodes(member) {
		names = append(names, g.nodeDeps(node, withDev)...)
	}
	return names
}

// closure returns the workspace packages of other repositories that member
// `from` depends on, directly or transitively, ordered by name. When hub is a
// member index (>= 0) the search does not descend into the hub's own
// dependencies: the hub stands for them.
func (g *linkGraph) closure(from, hub int) []pkgNode {
	own := g.members[from]
	queue := g.memberDeps(from, true)
	seen := map[string]bool{}
	for _, node := range own.packageNodes(from) {
		seen[node.name] = true
	}
	var out []pkgNode
	for len(queue) > 0 {
		name := queue[0]
		queue = queue[1:]
		node, ok := g.nodes[name]
		if !ok || seen[name] {
			continue
		}
		seen[name] = true
		if node.member != from {
			out = append(out, node)
		}
		if hub >= 0 && from != hub && node.member == hub {
			continue
		}
		queue = append(queue, g.nodeDeps(node, false)...)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].name < out[j].name })
	return out
}

// detectHub finds the aggregator package from the dependency graph alone: a
// package of a non-root repository that depends on at least two packages of
// other repositories and that another repository depends on directly. The one
// with the most dependencies wins; a tie is ambiguous and the caller must name
// the hub. A configured hub (the matching team profile's hub, or --hub) is
// resolved before this heuristic runs: see hubMember and
// LinkRemoteService.applyProfile.
func (g *linkGraph) detectHub() (int, error) {
	type candidate struct {
		member, deps int
	}
	var found []candidate
	for i, m := range g.members {
		if m.role == "root" {
			continue
		}
		deps := map[int]bool{}
		for _, name := range g.memberDeps(i, false) {
			if node, ok := g.nodes[name]; ok && node.member != i {
				deps[node.member] = true
			}
		}
		if len(deps) < 2 || !g.dependedUpon(i) {
			continue
		}
		found = append(found, candidate{member: i, deps: len(deps)})
	}
	if len(found) == 0 {
		return -1, domain.NewError(domain.CategoryPrecondition, 3,
			"No hub package was found in the dependency graph.",
			"A hub is a package repository that depends on two or more other workspace packages and that another repository depends on. Pass --hub <package> to name it, or run without --via-hub.", nil)
	}
	sort.Slice(found, func(i, j int) bool {
		if found[i].deps != found[j].deps {
			return found[i].deps > found[j].deps
		}
		return g.members[found[i].member].label() < g.members[found[j].member].label()
	})
	if len(found) > 1 && found[0].deps == found[1].deps {
		var names []string
		for _, c := range found {
			if c.deps == found[0].deps {
				names = append(names, g.members[c.member].label())
			}
		}
		return -1, domain.NewError(domain.CategoryPrecondition, 3,
			"Several packages could be the hub: "+strings.Join(names, ", ")+".",
			"Pass --hub <package> to choose one.", nil)
	}
	return found[0].member, nil
}

func (g *linkGraph) dependedUpon(member int) bool {
	for i, m := range g.members {
		if i == member {
			continue
		}
		for _, name := range g.memberDeps(i, m.role == "root") {
			if node, ok := g.nodes[name]; ok && node.member == member {
				return true
			}
		}
	}
	return false
}

// hubMember resolves the hub of a --via-hub run: the named package, else the
// one the graph points to.
func (g *linkGraph) hubMember(name string) (int, error) {
	if strings.TrimSpace(name) == "" {
		return g.detectHub()
	}
	node, ok := g.nodes[strings.TrimSpace(name)]
	if !ok {
		return -1, domain.NewError(domain.CategoryInput, 2,
			"Hub package '"+name+"' is not a package of this workspace.", "Pass the package name of one of its repositories.", nil)
	}
	if g.members[node.member].role == "root" {
		return -1, domain.NewError(domain.CategoryInput, 2,
			"The root repository cannot be the hub.", "Pass a package repository, or run without --via-hub.", nil)
	}
	return node.member, nil
}

// readPubspecName returns the package name declared by dir/pubspec.yaml.
func readPubspecName(dir string) (string, error) {
	content, err := os.ReadFile(filepath.Join(dir, "pubspec.yaml"))
	if err != nil {
		return "", domain.NewError(domain.CategoryPrecondition, 3,
			"pubspec.yaml not found in "+dir+".", "Every repository of the workspace needs a pubspec.yaml at its root.", err)
	}
	var doc struct {
		Name string `yaml:"name"`
	}
	if err := yaml.Unmarshal(content, &doc); err != nil || strings.TrimSpace(doc.Name) == "" {
		return "", domain.NewError(domain.CategoryPrecondition, 3,
			"pubspec.yaml in "+dir+" has no package name.", fmt.Sprint(err), err)
	}
	return strings.TrimSpace(doc.Name), nil
}

// pushOrder lists the repositories leaves first, dependents next and the root
// last. deps maps a member to the members it depends on.
func pushOrder(members []linkMember, deps map[int]map[int]bool, include map[int]bool) []int {
	level := map[int]int{}
	var depth func(i int, visiting map[int]bool) int
	depth = func(i int, visiting map[int]bool) int {
		if l, ok := level[i]; ok {
			return l
		}
		if visiting[i] {
			return 0
		}
		visiting[i] = true
		best := 0
		for d := range deps[i] {
			if l := depth(d, visiting) + 1; l > best {
				best = l
			}
		}
		delete(visiting, i)
		level[i] = best
		return best
	}
	var order []int
	for i := range members {
		if include[i] {
			depth(i, map[int]bool{})
			order = append(order, i)
		}
	}
	sort.SliceStable(order, func(a, b int) bool {
		ma, mb := members[order[a]], members[order[b]]
		if (ma.role == "root") != (mb.role == "root") {
			return mb.role == "root"
		}
		if level[order[a]] != level[order[b]] {
			return level[order[a]] < level[order[b]]
		}
		return ma.repoName < mb.repoName
	})
	return order
}
