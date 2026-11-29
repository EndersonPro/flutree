package app

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/EndersonPro/flutree/internal/domain"
)

func TestNormalizeRemoteComparesTheUsualSpellingsOfOneRemote(t *testing.T) {
	same := [][]string{
		{"git@github.com:Team/pkg.git", "https://github.com/team/pkg", "ssh://git@github.com/team/pkg.git", "https://user:token@github.com/team/pkg.git/"},
		{"/tmp/x/origin.git", "/tmp/x/origin"},
	}
	for _, group := range same {
		want := normalizeRemote(group[0])
		for _, raw := range group[1:] {
			if got := normalizeRemote(raw); got != want {
				t.Errorf("normalizeRemote(%q) = %q, want %q", raw, got, want)
			}
		}
	}
	if normalizeRemote("git@github.com:team/a.git") == normalizeRemote("git@github.com:team/b.git") {
		t.Error("different repositories must differ")
	}
}

// hubGraph builds root -> hub -> {a, b} (and a second candidate when twin is set).
func hubGraph(t *testing.T, twin bool) *linkGraph {
	t.Helper()
	dir := t.TempDir()
	write := func(repo, body string) {
		if err := os.MkdirAll(filepath.Join(dir, repo), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, repo, "pubspec.yaml"), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	dep := func(name string) string { return "  " + name + ":\n    path: ../" + name + "\n" }
	write("root", "name: root\ndependencies:\n"+dep("hub")+map[bool]string{true: dep("twin"), false: ""}[twin])
	write("hub", "name: hub\ndependencies:\n"+dep("a")+dep("b"))
	write("twin", "name: twin\ndependencies:\n"+dep("a")+dep("b"))
	write("a", "name: a\n")
	write("b", "name: b\n")
	var members []linkMember
	for i, repo := range []string{"root", "hub", "twin", "a", "b"} {
		if repo == "twin" && !twin {
			continue
		}
		role := "package"
		if i == 0 {
			role = "root"
		}
		members = append(members, linkMember{role: role, repoName: repo, pkgName: repo, path: filepath.Join(dir, repo), pubspec: filepath.Join(dir, repo, "pubspec.yaml")})
	}
	g, err := buildLinkGraph(members)
	if err != nil {
		t.Fatal(err)
	}
	return g
}

func TestHubIsDetectedFromTheDependencyGraph(t *testing.T) {
	g := hubGraph(t, false)
	hub, err := g.detectHub()
	if err != nil || g.members[hub].pkgName != "hub" {
		t.Fatalf("hub = %v, %v", hub, err)
	}
	names := func(nodes []pkgNode) string {
		var out []string
		for _, n := range nodes {
			out = append(out, n.name)
		}
		return strings.Join(out, ",")
	}
	if got := names(g.closure(0, -1)); got != "a,b,hub" {
		t.Errorf("without a hub the root reaches everything: %s", got)
	}
	if got := names(g.closure(0, hub)); got != "hub" {
		t.Errorf("with the hub the root stops at it: %s", got)
	}
}

func TestAmbiguousHubNeedsAnExplicitName(t *testing.T) {
	g := hubGraph(t, true)
	if _, err := g.detectHub(); err == nil || !strings.Contains(err.Error(), "hub") {
		t.Fatalf("two equal candidates are ambiguous: %v", err)
	}
	if idx, err := g.hubMember("twin"); err != nil || g.members[idx].pkgName != "twin" {
		t.Errorf("an explicit hub wins: %v, %v", idx, err)
	}
	if _, err := g.hubMember("root"); err == nil {
		t.Error("the root cannot be the hub")
	}
}

func TestCheckUnlinkedSkipsGeneratedFoldersAndSymlinks(t *testing.T) {
	dir := t.TempDir()
	linked, err := applyManagedBlock("name: app\n", "ws", "main", blockTestEntries, nil)
	if err != nil {
		t.Fatal(err)
	}
	put := func(rel, body string) {
		path := filepath.Join(dir, rel)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	put("pubspec.yaml", "name: clean\n")
	put("packages/a/pubspec.yaml", linked)
	put(".dart_tool/x/pubspec.yaml", linked)
	put("node_modules/y/pubspec.yaml", linked)
	if err := os.Symlink(filepath.Join(dir, "packages/a/pubspec.yaml"), filepath.Join(dir, "link-pubspec.yaml")); err != nil {
		t.Skip("symlinks unavailable: " + err.Error())
	}

	res, err := NewLinkRemoteService(nil, nil, nil).CheckUnlinked(dir)
	if err != nil {
		t.Fatal(err)
	}
	if res.OK || len(res.Linked) != 1 || res.Linked[0].File != "packages/a/pubspec.yaml" || res.Linked[0].Workspace != "ws" || res.Checked != 2 {
		t.Errorf("result = %+v", res)
	}
	if _, err := NewLinkRemoteService(nil, nil, nil).CheckUnlinked(filepath.Join(dir, "missing")); err == nil {
		t.Error("a missing path is an error")
	} else if appErr, ok := err.(*domain.AppError); !ok || appErr.Category != domain.CategoryInput {
		t.Errorf("a missing path is an input error: %v", err)
	}
}

// app -> mono/packages/inner -> mono/packages/leaf, both edges git: the leaf is
// declared only inside a nested package and must still join the graph.
func TestLinkGraphDiscoversDependenciesOfNestedPackages(t *testing.T) {
	dir := t.TempDir()
	write := func(rel, body string) {
		p := filepath.Join(dir, rel)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	monoURL := "https://example.com/team/mono.git"
	write("app/pubspec.yaml", "name: app\ndependencies:\n  inner:\n    git:\n      url: "+monoURL+"\n      path: packages/inner\n")
	write("mono/pubspec.yaml", "name: mono\n")
	write("mono/packages/inner/pubspec.yaml", "name: inner\ndependencies:\n  leaf:\n    git:\n      url: "+monoURL+"\n      path: packages/leaf\n  sibling:\n    path: ../sibling\n")
	write("mono/packages/leaf/pubspec.yaml", "name: leaf\n")
	write("mono/packages/sibling/pubspec.yaml", "name: sibling\n")
	members := []linkMember{
		{role: "root", repoName: "app", pkgName: "app", path: filepath.Join(dir, "app"), pubspec: filepath.Join(dir, "app", "pubspec.yaml")},
		{role: "package", repoName: "mono", pkgName: "mono", path: filepath.Join(dir, "mono"), pubspec: filepath.Join(dir, "mono", "pubspec.yaml"), url: monoURL},
	}
	g, err := buildLinkGraph(members)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, n := range g.closure(0, -1) {
		got = append(got, n.name+"@"+n.sub)
	}
	want := "inner@packages/inner leaf@packages/leaf sibling@packages/sibling"
	if strings.Join(got, " ") != want {
		t.Fatalf("closure = %v, want %s", got, want)
	}
}

type fakeProfileMatcher struct{ applied *domain.AppliedProfile }

func (f fakeProfileMatcher) MatchProfile(string) (*domain.AppliedProfile, error) {
	return f.applied, nil
}

func TestProfileSuppliesPackageOverridesAndRootRuleUnlessTheCallerGaveThem(t *testing.T) {
	yes := true
	matcher := fakeProfileMatcher{&domain.AppliedProfile{Name: "acme", Profile: domain.Profile{
		LinkRemote: &domain.ProfileLinkRemote{PackageOverrides: domain.PackageOverridesAll, RootOnlyGraph: &yes},
	}}}
	svc := NewLinkRemoteService(nil, nil, nil).WithProfiles(matcher)

	input := domain.LinkRemoteInput{}
	name, defaults, err := svc.applyProfile(&input, "/repo")
	if err != nil || name != "acme" {
		t.Fatalf("applyProfile = %q, %v", name, err)
	}
	if input.PackageOverrides != domain.PackageOverridesAll || !input.RootOnlyGraph ||
		defaults["package_overrides"] != "all" || defaults["root_only_graph"] != "true" {
		t.Errorf("the profile fills what the caller left unset: %+v %v", input, defaults)
	}

	given := domain.LinkRemoteInput{PackageOverrides: domain.PackageOverridesNone, RootOnlyGraphSet: true}
	if _, defaults, _ := svc.applyProfile(&given, "/repo"); given.PackageOverrides != domain.PackageOverridesNone || given.RootOnlyGraph || len(defaults) != 0 {
		t.Errorf("a flag always wins over the profile: %+v %v", given, defaults)
	}
}

func TestOriginCheckErrorNamesTheTypedReasonAndStaysAFetchError(t *testing.T) {
	cases := map[string]string{
		"fatal: unable to access 'https://h/x.git/': The requested URL returned error: 403": "credentials",
		"fatal: unable to access 'https://h/x.git/': Could not resolve host: h":             "network",
		"fatal: '/nowhere' does not appear to be a git repository":                          "origin could not be queried",
	}
	for output, kind := range cases {
		cause := domain.NewFetchError("pkg-a", "origin", "https://user:secret@h/x.git", output, nil)
		err := originCheckError("pkg-a", cause)
		appErr, ok := err.(*domain.AppError)
		if !ok || !strings.HasPrefix(appErr.Message, "could not check branches on origin: ") || !strings.Contains(appErr.Message, kind) {
			t.Errorf("%q: message = %v, want the reason %q", output, err, kind)
			continue
		}
		if !errors.Is(err, domain.ErrFetchFailed) || appErr.Category != domain.CategoryGit {
			t.Errorf("%q: it stays the typed fetch error: %+v", output, appErr)
		}
		if strings.Contains(appErr.Message+appErr.Hint, "secret") {
			t.Errorf("credentials must never reach the report: %+v", appErr)
		}
		if !strings.Contains(appErr.Hint, "fetch failed") || !strings.Contains(appErr.Hint, "--offline") {
			t.Errorf("the hint keeps the fetch failure and names --offline: %q", appErr.Hint)
		}
	}
	plain := domain.NewError(domain.CategoryPrecondition, 3, "no origin", "", nil)
	if originCheckError("x", plain) != error(plain) {
		t.Error("an error that is not a fetch failure passes through unchanged")
	}
}

func newFakeCloneRegistry(root, other string) fakeCloneRegistryWithRoots {
	return fakeCloneRegistryWithRoots{root: root, other: other}
}

type fakeCloneRegistryWithRoots struct {
	RegistryPort
	root, other string
}

func (f fakeCloneRegistryWithRoots) ListRecords() ([]domain.RegistryRecord, error) {
	return []domain.RegistryRecord{{RepoRoot: f.root}, {RepoRoot: f.other}}, nil
}

type fakeOriginGit struct {
	LinkRemoteGitPort
	origins map[string]string
}

func (f fakeOriginGit) OriginURL(repoRoot string) (string, error) { return f.origins[repoRoot], nil }

// A package without a lockfile and with an empty pub cache finds the hub's
// pubspec.yaml in a local clone that has the same origin URL (and ignores a clone
// of another repository).
func TestSiblingsAreDetectedFromALocalCloneOfTheHubWithTheSameOriginURL(t *testing.T) {
	dir := t.TempDir()
	write := func(rel, body string) {
		p := filepath.Join(dir, rel)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	hubURL := "https://example.com/team/hub.git"
	write("a/pubspec.yaml", "name: pkg_a\ndependencies:\n  hub_pkg:\n    git:\n      url: "+hubURL+"\n      path: hubsub\n")
	write("b/pubspec.yaml", "name: pkg_b\n")
	write("clone/hubsub/pubspec.yaml", "name: hub_pkg\ndependencies:\n  pkg_b:\n    path: ../../b\n")
	write("decoy/hubsub/pubspec.yaml", "name: hub_pkg\ndependencies:\n  pkg_a:\n    path: ../../a\n")
	members := []linkMember{
		{role: "root", repoName: "app", pkgName: "app", path: filepath.Join(dir, "app"), pubspec: filepath.Join(dir, "app", "pubspec.yaml")},
		{role: "package", repoName: "a", pkgName: "pkg_a", path: filepath.Join(dir, "a"), pubspec: filepath.Join(dir, "a", "pubspec.yaml")},
		{role: "package", repoName: "b", pkgName: "pkg_b", path: filepath.Join(dir, "b"), pubspec: filepath.Join(dir, "b", "pubspec.yaml")},
	}
	g := &linkGraph{members: members, nodes: map[string]pkgNode{"pkg_a": {name: "pkg_a", member: 1}, "pkg_b": {name: "pkg_b", member: 2}}}
	r := &siblingResolver{graph: g, hub: -1, cache: t.TempDir(),
		registry: newFakeCloneRegistry(filepath.Join(dir, "clone"), filepath.Join(dir, "decoy")),
		git: fakeOriginGit{origins: map[string]string{
			filepath.Join(dir, "clone"): "git@example.com:team/hub",
			filepath.Join(dir, "decoy"): "git@example.com:team/other.git",
		}}}

	got, err := r.siblingsOf(siblingRequest{member: 1, name: "pkg_a", pubspec: members[1].pubspec}, domain.PackageOverridesGraph)
	if err != nil || len(got) != 1 || got[0].node.name != "pkg_b" || got[0].reason != domain.LinkReasonHub {
		t.Fatalf("siblings = %+v, %v; want pkg_b through the hub", got, err)
	}

	r.registry, r.git = nil, nil
	if _, err := r.siblingsOf(siblingRequest{member: 1, name: "pkg_a", pubspec: members[1].pubspec}, domain.PackageOverridesGraph); err == nil ||
		!strings.Contains(err.Error(), "pkg_a") || !strings.Contains(err.Error(), "hub_pkg") {
		t.Errorf("without any source the graph is not assumed empty: %v", err)
	}
}

// A repository whose packages live in subfolders is one member of the workspace
// (one worktree, one branch, one push entry) that holds several packages.
func TestBuildLinkGraphMapsEveryPackageOfARepositoryWithoutARootPubspec(t *testing.T) {
	dir := t.TempDir()
	write := func(rel, body string) {
		path := filepath.Join(dir, rel)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("root/pubspec.yaml", "name: root\ndependencies:\n  pkg_a:\n    path: ../hub/pkg_a\n  solo:\n    path: ../solo\n")
	write("hub/pkg_a/pubspec.yaml", "name: pkg_a\ndependencies:\n  pkg_b:\n    path: ../pkg_b\n  solo:\n    path: ../../solo\n")
	write("hub/pkg_b/pubspec.yaml", "name: pkg_b\n")
	write("solo/pubspec.yaml", "name: solo\n")
	members := []linkMember{
		{role: "root", repoName: "root", pkgName: "root", path: filepath.Join(dir, "root"), pubspec: filepath.Join(dir, "root", "pubspec.yaml")},
		{role: "package", repoName: "hub", path: filepath.Join(dir, "hub"), members: []domain.RepoPackage{{Name: "pkg_a", Subpath: "pkg_a"}, {Name: "pkg_b", Subpath: "pkg_b"}}},
		{role: "package", repoName: "solo", pkgName: "solo", path: filepath.Join(dir, "solo"), pubspec: filepath.Join(dir, "solo", "pubspec.yaml")},
	}
	g, err := buildLinkGraph(members)
	if err != nil {
		t.Fatal(err)
	}
	for name, want := range map[string]pkgNode{
		"pkg_a": {name: "pkg_a", member: 1, sub: "pkg_a"},
		"pkg_b": {name: "pkg_b", member: 1, sub: "pkg_b"},
		"solo":  {name: "solo", member: 2},
	} {
		if g.nodes[name] != want {
			t.Errorf("node %s = %+v, want %+v", name, g.nodes[name], want)
		}
	}
	if members[1].label() != "hub" || members[2].label() != "solo" {
		t.Errorf("labels: %q, %q", members[1].label(), members[2].label())
	}
	// The hub's closure lists the packages of other repositories it reaches, not
	// its own members, and the push order has the hub once, before the root.
	if got := g.closure(1, -1); len(got) != 1 || got[0].name != "solo" {
		t.Fatalf("closure of the hub = %+v", got)
	}
	deps := map[int]map[int]bool{0: {1: true, 2: true}, 1: {2: true}}
	order := pushOrder(members, deps, map[int]bool{0: true, 1: true, 2: true})
	if len(order) != 3 || order[0] != 2 || order[1] != 1 || order[2] != 0 {
		t.Fatalf("push order = %v", order)
	}
	if files := workspacePubspecs(members[1]); len(files) != 0 {
		t.Fatalf("a repository without a root pubspec.yaml has no root file to unlink: %v", files)
	}
}

func TestPushStepsListLeavesFirstAndTheRootLast(t *testing.T) {
	members := []linkMember{
		{role: "root", repoName: "root", branch: "feat", path: "/wt/root"},
		{role: "package", repoName: "hub", branch: "feat", path: "/wt/hub"},
		{role: "package", repoName: "solo", branch: "feat", path: "/wt/solo"},
	}
	deps := map[int]map[int]bool{0: {1: true, 2: true}, 1: {2: true}}
	got := pushSteps(members, deps, map[int]bool{0: true, 1: true, 2: true})
	want := []domain.LinkRemotePushStep{
		{Order: 1, Repo: "solo", Role: "package", Branch: "feat", Path: "/wt/solo"},
		{Order: 2, Repo: "hub", Role: "package", Branch: "feat", Path: "/wt/hub"},
		{Order: 3, Repo: "root", Role: "root", Branch: "feat", Path: "/wt/root"},
	}
	if len(got) != len(want) {
		t.Fatalf("steps = %+v", got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("step %d = %+v, want %+v", i, got[i], want[i])
		}
	}
}
