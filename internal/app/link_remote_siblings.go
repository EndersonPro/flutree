package app

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"

	"github.com/EndersonPro/flutree/internal/domain"
	"gopkg.in/yaml.v3"
)

// This file decides which sibling workspace packages a package gets a git
// override for.
//
// Pub applies only the dependency_overrides of the package being resolved, and
// ignores the ones its dependencies declare. The root's overrides make the app
// build, but the CI of each package repository resolves that package alone, so a
// package that needs a sibling's ticket branch needs its own override, even when
// it reaches the sibling only through a dependency that is not a workspace
// package (a "hub" that lives in another repository).
//
// The graph of a package is detected in this order, and flutree never assumes
// "no dependency" when it cannot tell:
//  1. the package's pubspec.lock (tracked, or the local one pub get left), whose
//     packages section lists the transitive dependencies;
//  2. the pubspec.yaml of the dependency, from the pub cache or from a local clone
//     with the same origin URL;
//  3. otherwise it stops and says how to go on.

// siblingRequest is one pubspec.yaml that may get a managed block: the package at
// a repository root (sub is empty) or a package inside it.
type siblingRequest struct {
	member  int
	sub     string
	name    string
	pubspec string
}

// sibling is a workspace package a request links, and why.
type sibling struct {
	node   pkgNode
	reason string
}

// siblingResolver detects the graph of a package.
type siblingResolver struct {
	graph *linkGraph
	// hub is the member index of --via-hub's hub, or -1.
	hub int
	// registry and git find local clones; both may be nil.
	registry RegistryPort
	git      LinkRemoteGitPort
	cache    string

	clones     []string
	clonesDone bool
}

// declaredDep is a dependency a pubspec.yaml declares.
type declaredDep struct {
	name string
	spec *yaml.Node
}

// declaredDeps lists the dependencies (and, with dev, the dev_dependencies) a
// pubspec.yaml declares, in name order. An unreadable pubspec declares none.
func declaredDeps(file string, dev bool) []declaredDep {
	sections := []string{"dependencies"}
	if dev {
		sections = append(sections, "dev_dependencies")
	}
	var out []declaredDep
	for _, section := range sections {
		deps, err := readPubspecSection(file, section)
		if err != nil {
			continue
		}
		for _, name := range sortedNames(deps) {
			out = append(out, declaredDep{name: name, spec: deps[name]})
		}
	}
	return out
}

// nodeFile is the pubspec.yaml of a workspace package.
func (g *linkGraph) nodeFile(node pkgNode) string {
	return filepath.Join(g.members[node.member].path, filepath.FromSlash(node.sub), "pubspec.yaml")
}

// siblingsOf returns the siblings a package repository gets under mode, ordered
// by package name. The root follows its own rule (see rootSiblings).
func (r *siblingResolver) siblingsOf(req siblingRequest, mode string) ([]sibling, error) {
	switch mode {
	case domain.PackageOverridesNone:
		return nil, nil
	case domain.PackageOverridesAll:
		return r.allSiblings(req), nil
	}
	return r.graphSiblings(req, true)
}

// sameRepoByGit reports whether spec reaches node, a package of the same
// repository as req, through a git dependency on that repository's origin. A
// path dependency inside the repository already follows its branch; a git one
// resolves the default branch in the package's own CI, so it needs an override.
func (r *siblingResolver) sameRepoByGit(req siblingRequest, node pkgNode, spec *yaml.Node) bool {
	if node.member != req.member || node.name == req.name {
		return false
	}
	url, _, ok := gitSpec(spec)
	if !ok {
		return false
	}
	own := r.graph.members[req.member].url
	return own != "" && normalizeRemote(url) == normalizeRemote(own)
}

// declaredSiblings is the strict graph: what the pubspec.yaml files of the
// workspace packages declare, directly or through each other.
func (r *siblingResolver) declaredSiblings(req siblingRequest) []sibling {
	out, _ := r.graphSiblings(req, false)
	return out
}

// allSiblings links every workspace package of other repositories, never the
// root application (a package does not depend on the app that consumes it), and
// the same-repository siblings it declares by git URL; the reason is direct or
// hub when the declared graph reaches it, all otherwise.
func (r *siblingResolver) allSiblings(req siblingRequest) []sibling {
	reached := map[string]string{}
	for _, s := range r.declaredSiblings(req) {
		reached[s.node.name] = s.reason
	}
	var out []sibling
	for _, node := range r.graph.nodes {
		reason, declared := reached[node.name]
		if node.member == req.member && !declared {
			continue
		}
		if r.graph.members[node.member].role == "root" && !declared {
			continue
		}
		if !declared {
			reason = domain.LinkReasonAll
		}
		out = append(out, sibling{node: node, reason: reason})
	}
	sortSiblings(out)
	return out
}

func sortSiblings(list []sibling) {
	sort.Slice(list, func(i, j int) bool { return list[i].node.name < list[j].node.name })
}

// graphSiblings walks the declared dependencies of req through the workspace
// packages. With detect it also uses the lockfile and, without one, the pubspec
// of the dependencies that are not workspace packages; a dependency it cannot
// read is an error.
func (r *siblingResolver) graphSiblings(req siblingRequest, detect bool) ([]sibling, error) {
	g := r.graph
	type item struct {
		declaredDep
		depth int
		from  string
	}
	var queue []item
	for _, d := range declaredDeps(req.pubspec, true) {
		queue = append(queue, item{d, 0, req.pubspec})
	}
	var lock map[string]bool
	haveLock := false
	if detect && r.hub < 0 {
		lock, haveLock = readLockfileNames(filepath.Join(filepath.Dir(req.pubspec), "pubspec.lock"))
	}
	found := map[string]sibling{}
	seen := map[string]bool{req.name: true}
	var missing []string
	for len(queue) > 0 {
		it := queue[0]
		queue = queue[1:]
		if seen[it.name] {
			continue
		}
		seen[it.name] = true
		if node, ok := g.nodes[it.name]; ok {
			if node.member != req.member || r.sameRepoByGit(req, node, it.spec) {
				reason := domain.LinkReasonHub
				if it.depth == 0 {
					reason = domain.LinkReasonDirect
				}
				found[node.name] = sibling{node: node, reason: reason}
			}
			if r.hub >= 0 && req.member != r.hub && node.member == r.hub {
				continue // the hub stands for what it depends on
			}
			for _, d := range declaredDeps(g.nodeFile(node), false) {
				queue = append(queue, item{d, it.depth + 1, g.nodeFile(node)})
			}
			continue
		}
		if !detect || haveLock || r.hub >= 0 {
			continue
		}
		deps, readable, relevant := r.externalDeps(it.declaredDep, it.from)
		if !relevant {
			continue // hosted or sdk dependency: it cannot lead to a workspace package
		}
		if !readable {
			missing = append(missing, it.name+" ("+describeSpec(it.spec)+")")
			continue
		}
		for _, d := range deps {
			queue = append(queue, item{d, it.depth + 1, ""})
		}
	}
	if len(missing) > 0 {
		return nil, domain.NewError(domain.CategoryPrecondition, 3,
			fmt.Sprintf("Cannot tell which sibling packages %s reaches: it depends on %s, there is no pubspec.lock for it and no copy of that dependency was found in the pub cache or in a local clone with the same origin URL. Nothing was changed.",
				req.name, strings.Join(missing, ", ")),
			"Run 'dart pub get' (or 'flutter pub get') in "+filepath.Dir(req.pubspec)+" so pubspec.lock lists its graph, or pass --package-overrides all (an override for a package outside the graph has no effect, it only adds lines) or --package-overrides none (link only the root).", nil)
	}
	if haveLock {
		for name := range lock {
			node, ok := g.nodes[name]
			if !ok || node.member == req.member || name == req.name {
				continue
			}
			if cur, exists := found[name]; exists && cur.reason == domain.LinkReasonDirect {
				continue
			}
			found[name] = sibling{node: node, reason: domain.LinkReasonLockfile}
		}
	}
	out := make([]sibling, 0, len(found))
	for _, s := range found {
		out = append(out, s)
	}
	sortSiblings(out)
	return out, nil
}

// describeSpec renders where a git or path dependency comes from for messages.
func describeSpec(spec *yaml.Node) string {
	if url, sub, ok := gitSpec(spec); ok {
		text := "git " + domain.RedactURLCredentials(url)
		if sub != "" {
			text += ", path " + sub
		}
		return text
	}
	if rel, ok := pathSpec(spec); ok {
		return "path " + rel
	}
	return "unknown source"
}

// externalDeps reads the dependencies of a dependency that is not a workspace
// package. relevant is false for sources that cannot lead to a workspace package
// (hosted, sdk); readable is false when it is a git or path dependency whose
// pubspec.yaml could not be found.
func (r *siblingResolver) externalDeps(dep declaredDep, from string) (deps []declaredDep, readable, relevant bool) {
	if url, sub, ok := gitSpec(dep.spec); ok {
		var files []string
		files = append(files, r.cachedPubspecs(url, sub, gitRef(dep.spec))...)
		files = append(files, r.clonedPubspecs(url, sub)...)
		for _, file := range files {
			if pubspecName(file) != dep.name {
				continue
			}
			readable = true
			deps = append(deps, declaredDeps(file, false)...)
		}
		return deps, readable, true
	}
	if rel, ok := pathSpec(dep.spec); ok {
		dir := rel
		if !filepath.IsAbs(rel) && from != "" {
			dir = filepath.Join(filepath.Dir(from), filepath.FromSlash(rel))
		}
		file := filepath.Join(dir, "pubspec.yaml")
		if _, err := os.Stat(file); err != nil || from == "" {
			return nil, false, true
		}
		return declaredDeps(file, false), true, true
	}
	return nil, false, false
}

// gitRef returns the `ref:` of a git dependency.
func gitRef(spec *yaml.Node) string {
	if spec == nil || spec.Kind != yaml.MappingNode {
		return ""
	}
	for i := 0; i+1 < len(spec.Content); i += 2 {
		if spec.Content[i].Value != "git" || spec.Content[i+1].Kind != yaml.MappingNode {
			continue
		}
		body := spec.Content[i+1]
		for j := 0; j+1 < len(body.Content); j += 2 {
			if body.Content[j].Value == "ref" {
				return body.Content[j+1].Value
			}
		}
	}
	return ""
}

// pubspecName returns the package name a pubspec.yaml declares ("" when it
// cannot be read).
func pubspecName(file string) string {
	content, err := os.ReadFile(file)
	if err != nil {
		return ""
	}
	var doc struct {
		Name string `yaml:"name"`
	}
	if yaml.Unmarshal(content, &doc) != nil {
		return ""
	}
	return strings.TrimSpace(doc.Name)
}

// readLockfileNames returns the package names of a pubspec.lock; ok is false
// when there is no readable lockfile.
func readLockfileNames(path string) (map[string]bool, bool) {
	content, err := os.ReadFile(path)
	if err != nil {
		return nil, false
	}
	var doc struct {
		Packages map[string]yaml.Node `yaml:"packages"`
	}
	if yaml.Unmarshal(content, &doc) != nil {
		return nil, false
	}
	names := map[string]bool{}
	for name := range doc.Packages {
		names[name] = true
	}
	return names, true
}

// pubCacheDir is where pub keeps git checkouts: $PUB_CACHE, else the default
// location of the platform.
func pubCacheDir() string {
	if dir := strings.TrimSpace(os.Getenv("PUB_CACHE")); dir != "" {
		return dir
	}
	if runtime.GOOS == "windows" {
		if local := os.Getenv("LOCALAPPDATA"); local != "" {
			return filepath.Join(local, "Pub", "Cache")
		}
	}
	if home, err := os.UserHomeDir(); err == nil {
		return filepath.Join(home, ".pub-cache")
	}
	return ""
}

// repoBaseName is the folder name pub gives a git dependency's checkout: the
// last segment of the URL without .git.
func repoBaseName(url string) string {
	u := strings.TrimRight(strings.TrimSpace(url), "/")
	if i := strings.LastIndexAny(u, "/:"); i >= 0 {
		u = u[i+1:]
	}
	return strings.TrimSuffix(u, ".git")
}

func isFullSHA(s string) bool {
	if len(s) != 40 {
		return false
	}
	for _, c := range s {
		if !strings.ContainsRune("0123456789abcdef", c) {
			return false
		}
	}
	return true
}

// cachedPubspecs lists the pubspec.yaml files of a git dependency in the pub
// cache (git/<repo>-<sha>/<path>/pubspec.yaml). When ref is a commit only that
// checkout counts; otherwise every checkout of the repository is a candidate.
func (r *siblingResolver) cachedPubspecs(url, sub, ref string) []string {
	if r.cache == "" {
		return nil
	}
	base := filepath.Join(r.cache, "git")
	entries, err := os.ReadDir(base)
	if err != nil {
		return nil
	}
	prefix := repoBaseName(url) + "-"
	var out []string
	for _, e := range entries {
		sha := strings.TrimPrefix(e.Name(), prefix)
		if !e.IsDir() || !strings.HasPrefix(e.Name(), prefix) || !isFullSHA(sha) {
			continue
		}
		if isFullSHA(ref) && sha != ref {
			continue
		}
		file := filepath.Join(base, e.Name(), filepath.FromSlash(sub), "pubspec.yaml")
		if _, err := os.Stat(file); err == nil {
			out = append(out, file)
		}
	}
	return out
}

// clonedPubspecs lists the pubspec.yaml files, at sub, of the local clones known
// to the registry whose origin URL is url.
func (r *siblingResolver) clonedPubspecs(url, sub string) []string {
	if r.registry == nil || r.git == nil {
		return nil
	}
	if !r.clonesDone {
		r.clonesDone = true
		records, _ := r.registry.ListRecords()
		seen := map[string]bool{}
		for _, rec := range records {
			if rec.RepoRoot == "" || seen[rec.RepoRoot] {
				continue
			}
			seen[rec.RepoRoot] = true
			r.clones = append(r.clones, rec.RepoRoot)
		}
	}
	want := normalizeRemote(url)
	var out []string
	for _, root := range r.clones {
		origin, err := r.git.OriginURL(root)
		if err != nil || normalizeRemote(origin) != want {
			continue
		}
		file := filepath.Join(root, filepath.FromSlash(sub), "pubspec.yaml")
		if _, err := os.Stat(file); err == nil {
			out = append(out, file)
		}
	}
	return out
}

// originCheckError turns a failed look-up of the branches on origin into the
// typed report "could not check branches on origin: <reason>". It stays a fetch
// failure (errors.Is(err, domain.ErrFetchFailed)); anything else passes through.
func originCheckError(repo string, err error) error {
	return originLookupError("branches", repo, err,
		"Nothing was planned or changed. Fix the network or the credentials and run again, or pass --offline to plan without checking origin.")
}

// originLookupError is originCheckError for any look-up on origin: what names
// it ("branches", "tag 'v1' of pkg_a"), outcome the closing sentence of the hint.
func originLookupError(what, repo string, err error, outcome string) error {
	if !errors.Is(err, domain.ErrFetchFailed) {
		return err
	}
	detail := ""
	var appErr *domain.AppError
	if errors.As(err, &appErr) {
		detail = appErr.Hint
		if i := strings.Index(detail, "git said: "); i >= 0 {
			detail = detail[i+len("git said: "):]
		}
		if i := strings.Index(detail, ". Nothing was created"); i >= 0 {
			detail = detail[:i]
		}
	}
	reason := "origin could not be queried"
	switch classifyVerifyFailure(detail) {
	case domain.VerifyKindCredentials:
		reason = "credentials: origin refused access"
	case domain.VerifyKindNetwork:
		reason = "network: origin is unreachable"
	}
	hint := "Failed to sync repository '" + repo + "' with remote 'origin': fetch failed."
	if detail != "" {
		hint += " git said: " + domain.RedactURLCredentials(detail) + "."
	}
	hint += " " + outcome
	return domain.NewError(domain.CategoryGit, 1,
		"could not check "+what+" on origin: "+reason+" ("+repo+")", hint, err)
}
