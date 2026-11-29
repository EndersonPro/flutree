//go:build !windows

// Not built on Windows: asserts POSIX path strings in pubspec_overrides.yaml.

package integration_test

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/EndersonPro/flutree/internal/domain"
)

// linkScenario is a workspace with a hub:
//
//	root-app  -> pkg-hub (git)
//	pkg-hub   -> pkg-a (git), inner (git, path: packages/inner, inside the mono repo)
//	pkg-a, mono (mono holds packages/inner)
//
// Every repository has a local bare origin; nothing uses the network.
type linkScenario struct {
	home    string
	scope   string
	name    string
	env     []string
	origin  map[string]string // repo folder -> origin URL
	wt      map[string]string // repo folder -> worktree path
	root    string            // source of the root repository
	branch  string
	repos   []string
	pubspec map[string]string // original pubspec.yaml of every worktree, by repo folder
}

const linkSDK = "environment:\n  sdk: '>=3.0.0 <4.0.0'\n"

func newLinkScenario(t *testing.T) *linkScenario {
	t.Helper()
	s := &linkScenario{
		home: t.TempDir(), scope: filepath.Join(t.TempDir(), "workspace"), name: "ticket-1",
		origin: map[string]string{}, wt: map[string]string{}, branch: "feature/ticket-1",
		repos: []string{"root-app", "pkg-hub", "pkg-a", "mono"},
	}
	s.env = testEnv(s.home)
	names := map[string]string{"root-app": "root_app", "pkg-hub": "pkg_hub", "pkg-a": "pkg_a", "mono": "mono"}
	for _, repo := range s.repos {
		initRepoWithPackageName(t, filepath.Join(s.scope, repo), names[repo])
		s.origin[repo] = strings.TrimSpace(runGit(t, filepath.Join(s.scope, repo), "remote", "get-url", "origin"))
	}
	s.root = filepath.Join(s.scope, "root-app")

	write := func(repo, rel, content string) {
		writeFile(t, filepath.Join(s.scope, repo, rel), content)
	}
	write("root-app", "pubspec.yaml", "name: root_app\n# The application.\n"+linkSDK+"\ndependencies:\n  # the hub brings everything else\n  pkg_hub:\n    git:\n      url: "+s.origin["pkg-hub"]+"\n      ref: main\n")
	write("pkg-hub", "pubspec.yaml", "name: pkg_hub\n"+linkSDK+"\ndependencies:\n  pkg_a:\n    git:\n      url: "+s.origin["pkg-a"]+"\n      ref: main\n  inner:\n    git:\n      url: "+s.origin["mono"]+"\n      ref: main\n      path: packages/inner\n")
	write("pkg-a", "pubspec.yaml", "name: pkg_a\n"+linkSDK)
	write("mono", "pubspec.yaml", "name: mono\n"+linkSDK)
	write("mono", "packages/inner/pubspec.yaml", "name: inner\n"+linkSDK)
	for _, repo := range s.repos {
		dir := filepath.Join(s.scope, repo)
		runGit(t, dir, "add", "-A")
		runGit(t, dir, "commit", "-m", "pubspec")
		runGit(t, dir, "push", "origin", "main")
	}

	args := []string{"create", s.name, "--scope", s.scope, "--root-repo", "root-app", "--yes", "--non-interactive"}
	for _, repo := range s.repos[1:] {
		args = append(args, "--package", repo, "--package-base", repo+"=main")
	}
	runE2E(t, s.root, s.env, args...).requireCode(t, 0)

	base := filepath.Join(s.home, "Documents", "worktrees", s.name)
	s.wt["root-app"] = filepath.Join(base, "root", "root-app")
	for _, repo := range s.repos[1:] {
		s.wt[repo] = filepath.Join(base, "packages", repo)
	}
	s.pubspec = s.readPubspecs(t)
	return s
}

func (s *linkScenario) readPubspecs(t *testing.T) map[string]string {
	t.Helper()
	out := map[string]string{}
	for repo, dir := range s.wt {
		b, err := os.ReadFile(filepath.Join(dir, "pubspec.yaml"))
		if err != nil {
			t.Fatal(err)
		}
		out[repo] = string(b)
	}
	return out
}

func (s *linkScenario) push(t *testing.T, repos ...string) {
	t.Helper()
	for _, repo := range repos {
		runGit(t, s.wt[repo], "push", "-u", "origin", "HEAD")
	}
}

func (s *linkScenario) pushAll(t *testing.T) { t.Helper(); s.push(t, s.repos...) }

func (s *linkScenario) run(t *testing.T, args ...string) e2eResult {
	t.Helper()
	return runE2E(t, s.root, s.env, args...)
}

func (s *linkScenario) link(t *testing.T, extra ...string) domain.LinkRemoteResult {
	t.Helper()
	res := s.run(t, append([]string{"link-remote", s.name, "--json"}, extra...)...)
	res.requireCode(t, 0)
	var out domain.LinkRemoteResult
	if err := json.Unmarshal([]byte(res.stdout), &out); err != nil {
		t.Fatalf("link-remote --json is not a link_remote document: %v\n%s", err, res.stdout)
	}
	return out
}

func decodeJSONInto(t *testing.T, text string, into any) {
	t.Helper()
	if err := json.Unmarshal([]byte(text), into); err != nil {
		t.Fatalf("not valid JSON: %v\n%s", err, text)
	}
}

func repoResult(res domain.LinkRemoteResult, repo string) (domain.LinkRemoteRepo, bool) {
	for _, r := range res.Repos {
		if r.Repo == repo {
			return r, true
		}
	}
	return domain.LinkRemoteRepo{}, false
}

func entryOf(t *testing.T, res domain.LinkRemoteResult, repo, pkg string) domain.LinkRemoteEntry {
	t.Helper()
	r, ok := repoResult(res, repo)
	if !ok {
		t.Fatalf("no result for repo %s: %+v", repo, res.Repos)
	}
	for _, e := range r.Entries {
		if e.Package == pkg {
			return e
		}
	}
	t.Fatalf("repo %s has no entry for %s: %+v", repo, pkg, r.Entries)
	return domain.LinkRemoteEntry{}
}

func hasEntry(res domain.LinkRemoteResult, repo, pkg string) bool {
	r, _ := repoResult(res, repo)
	for _, e := range r.Entries {
		if e.Package == pkg {
			return true
		}
	}
	return false
}

func (s *linkScenario) read(t *testing.T, repo, file string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(s.wt[repo], file))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func (s *linkScenario) requirePubspecsUnchanged(t *testing.T, label string) {
	t.Helper()
	for repo, want := range s.pubspec {
		if got := s.read(t, repo, "pubspec.yaml"); got != want {
			t.Errorf("%s: pubspec.yaml of %s changed\n--- want\n%s\n--- got\n%s", label, repo, want, got)
		}
	}
}

func (s *linkScenario) heads(t *testing.T) map[string]string {
	t.Helper()
	out := map[string]string{}
	for repo, dir := range s.wt {
		out[repo] = strings.TrimSpace(runGit(t, dir, "rev-parse", "HEAD"))
	}
	return out
}

func TestLinkRemoteRoundTripIsByteIdenticalAndNeverCommits(t *testing.T) {
	s := newLinkScenario(t)
	s.pushAll(t)
	headsBefore := s.heads(t)

	res := s.link(t)
	if res.Schema != "flutree.link_remote/v1" || !res.Applied || res.DryRun || res.Workspace != s.name {
		t.Fatalf("result = %+v", res)
	}
	root := s.read(t, "root-app", "pubspec.yaml")
	for _, want := range []string{
		"# The application.", "# the hub brings everything else", // comments outside the block stay
		"# flutree:managed-begin ticket-1", "# Temporary: remove before merging into main", "# flutree:managed-end",
		"dependency_overrides:", "url: " + s.origin["pkg-a"], "ref: feature/ticket-1",
	} {
		if !strings.Contains(root, want) {
			t.Errorf("root pubspec.yaml lacks %q:\n%s", want, root)
		}
	}
	// The dependencies the user wrote are untouched: the file only grew.
	if !strings.HasPrefix(root, s.pubspec["root-app"]) {
		t.Errorf("the original content must be a prefix of the linked file:\n%s", root)
	}

	// Only pubspec.yaml changed, and only in the repos that got entries; nothing was committed.
	for repo, dir := range s.wt {
		status := strings.TrimSpace(runGit(t, dir, "status", "--porcelain"))
		want := ""
		if repo == "root-app" || repo == "pkg-hub" {
			want = "M pubspec.yaml"
		}
		if status != want {
			t.Errorf("git status of %s = %q, want %q", repo, status, want)
		}
	}
	for repo, head := range s.heads(t) {
		if head != headsBefore[repo] {
			t.Errorf("flutree committed in %s", repo)
		}
	}

	un := s.run(t, "unlink-remote", s.name, "--json")
	un.requireCode(t, 0)
	var unlinked domain.UnlinkRemoteResult
	decodeJSONInto(t, un.stdout, &unlinked)
	if unlinked.Schema != "flutree.unlink_remote/v1" || !unlinked.Unlinked || len(unlinked.Files) != 4 {
		t.Fatalf("unlink result = %+v", unlinked)
	}
	s.requirePubspecsUnchanged(t, "after unlink")

	again := s.run(t, "unlink-remote", s.name, "--json")
	again.requireCode(t, 0)
	var noop domain.UnlinkRemoteResult
	decodeJSONInto(t, again.stdout, &noop)
	if noop.Unlinked {
		t.Errorf("unlinking twice is a no-op: %+v", noop)
	}
}

func TestLinkRemoteRelinkIsIdempotent(t *testing.T) {
	s := newLinkScenario(t)
	s.pushAll(t)
	s.link(t)
	first := s.readPubspecs(t)
	second := s.link(t)
	for _, r := range second.Repos {
		if r.Status != "unchanged" {
			t.Errorf("relinking must leave %s unchanged, got %s", r.Repo, r.Status)
		}
	}
	for repo, content := range s.readPubspecs(t) {
		if content != first[repo] {
			t.Errorf("relink changed %s", repo)
		}
	}
	s.run(t, "unlink-remote", s.name).requireCode(t, 0)
	s.requirePubspecsUnchanged(t, "after relink and unlink")
}

func TestLinkRemoteUsesTheRealBranchOfEveryWorktree(t *testing.T) {
	s := newLinkScenario(t)
	runGit(t, s.wt["pkg-a"], "branch", "-m", "Feature/ABC-1/x")
	s.pushAll(t)

	res := s.link(t)
	if got := entryOf(t, res, "root-app", "pkg_a"); got.Ref != "Feature/ABC-1/x" {
		t.Errorf("pkg_a must use the spelling of its own branch, got %q", got.Ref)
	}
	if got := entryOf(t, res, "root-app", "pkg_hub"); got.Ref != "feature/ticket-1" {
		t.Errorf("pkg_hub ref = %q", got.Ref)
	}
	if !strings.Contains(s.read(t, "pkg-hub", "pubspec.yaml"), "ref: Feature/ABC-1/x") {
		t.Errorf("the hub's own pubspec must carry the same ref:\n%s", s.read(t, "pkg-hub", "pubspec.yaml"))
	}
}

func TestLinkRemoteFollowsTransitiveDependenciesThroughAHubAndWritesPackageOverrides(t *testing.T) {
	s := newLinkScenario(t)
	s.pushAll(t)
	res := s.link(t)

	// The root only depends on the hub, yet it overrides everything behind it.
	for _, pkg := range []string{"pkg_hub", "pkg_a", "inner"} {
		if !hasEntry(res, "root-app", pkg) {
			t.Errorf("root must override %s: %+v", pkg, res.Repos)
		}
	}
	// The default root rule: every workspace package, even one nothing depends on
	// (--root-only-graph, see TestLinkRemoteRootOnlyGraphKeepsTheStrictGraphRule,
	// brings back the strict graph).
	if !hasEntry(res, "root-app", "mono") {
		t.Error("the root overrides every workspace package, mono included")
	}
	inner := entryOf(t, res, "root-app", "inner")
	if inner.URL != s.origin["mono"] || inner.Path != "packages/inner" || inner.Repo != "mono" || inner.Ref != "feature/ticket-1" {
		t.Errorf("inner must point at the mono repository with a path: %+v", inner)
	}
	if !strings.Contains(s.read(t, "root-app", "pubspec.yaml"), "path: packages/inner") {
		t.Errorf("the git override of inner needs path: packages/inner:\n%s", s.read(t, "root-app", "pubspec.yaml"))
	}

	// Package to package: the hub gets overrides for what it depends on, in its own pubspec.
	hub := s.read(t, "pkg-hub", "pubspec.yaml")
	if !strings.Contains(hub, "# flutree:managed-begin ticket-1") || !strings.Contains(hub, "url: "+s.origin["pkg-a"]) {
		t.Errorf("the hub's pubspec.yaml must hold its own block:\n%s", hub)
	}
	if hasEntry(res, "pkg-hub", "pkg_hub") || hasEntry(res, "pkg-a", "pkg_a") {
		t.Error("a package never overrides itself")
	}
	for _, repo := range []string{"pkg-a", "mono"} {
		if got := s.read(t, repo, "pubspec.yaml"); got != s.pubspec[repo] {
			t.Errorf("%s depends on nothing and must stay untouched:\n%s", repo, got)
		}
	}
}

func TestLinkRemoteKeepsLocalPubGetResolvingToTheWorktrees(t *testing.T) {
	s := newLinkScenario(t)
	s.pushAll(t)
	s.link(t)

	rootOverrides := s.read(t, "root-app", "pubspec_overrides.yaml")
	for _, want := range []string{
		"pkg_hub:\n    path: ../../packages/pkg-hub",
		"pkg_a:\n    path: ../../packages/pkg-a",
		"inner:\n    path: ../../packages/mono/packages/inner", // a package inside a repo, not only repo roots
	} {
		if !strings.Contains(rootOverrides, want) {
			t.Errorf("root pubspec_overrides.yaml lacks %q:\n%s", want, rootOverrides)
		}
	}
	if strings.Contains(rootOverrides, "git:") {
		t.Errorf("no git override may survive in pubspec_overrides.yaml (it would beat the worktrees):\n%s", rootOverrides)
	}
	hubOverrides := s.read(t, "pkg-hub", "pubspec_overrides.yaml")
	for _, want := range []string{"pkg_a:\n    path: ../pkg-a", "inner:\n    path: ../mono/packages/inner"} {
		if !strings.Contains(hubOverrides, want) {
			t.Errorf("hub pubspec_overrides.yaml lacks %q:\n%s", want, hubOverrides)
		}
	}
	// The generated files stay out of git.
	if status := runGit(t, s.wt["pkg-hub"], "status", "--porcelain"); strings.Contains(status, "pubspec_overrides.yaml") {
		t.Errorf("pubspec_overrides.yaml must stay git-excluded:\n%s", status)
	}

	t.Run("dart pub get", func(t *testing.T) {
		dart, err := exec.LookPath("dart")
		if err != nil {
			t.Skip("dart is not on PATH: only the generated pubspec_overrides.yaml content is asserted")
		}
		cmd := exec.Command(dart, "pub", "get", "--offline")
		cmd.Dir = s.wt["root-app"]
		cmd.Env = s.env
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("dart pub get: %v\n%s", err, out)
		}
		config := s.read(t, "root-app", ".dart_tool/package_config.json")
		for _, want := range []string{"packages/pkg-a", "packages/mono/packages/inner", "packages/pkg-hub"} {
			if !strings.Contains(config, want) {
				t.Errorf("package_config.json must resolve to %s:\n%s", want, config)
			}
		}
	})

	// Unlinking regenerates the override file without the extra swap of inner.
	s.run(t, "unlink-remote", s.name).requireCode(t, 0)
	after := s.read(t, "root-app", "pubspec_overrides.yaml")
	if !strings.Contains(after, "pkg_a:\n    path: ../../packages/pkg-a") {
		t.Errorf("registered packages still resolve to their worktrees after unlink:\n%s", after)
	}
}

func TestLinkRemoteWarnsAboutUnpushedBranchesAndAsksToContinueOrAbort(t *testing.T) {
	s := newLinkScenario(t)
	s.push(t, "root-app", "pkg-hub", "mono") // pkg-a stays local

	dry := s.run(t, "link-remote", s.name, "--dry-run", "--json")
	dry.requireCode(t, 0)
	var plan domain.LinkRemoteResult
	decodeJSONInto(t, dry.stdout, &plan)
	if !plan.DryRun || plan.Applied || len(plan.Unpushed) != 1 || plan.Unpushed[0] != "pkg-a" {
		t.Fatalf("dry run must report pkg-a as unpushed and write nothing: %+v", plan)
	}
	s.requirePubspecsUnchanged(t, "dry run")

	// Without a decision (no terminal, no flag) the safe default is to abort.
	res := s.run(t, "link-remote", s.name)
	if res.code == 0 || !strings.Contains(res.stderr, "not on origin") || !strings.Contains(res.stderr, "--on-unpushed") {
		t.Fatalf("expected an abort that names the flag, got code %d\n%s", res.code, res.stderr)
	}
	s.requirePubspecsUnchanged(t, "default abort")
	if res := s.run(t, "link-remote", s.name, "--on-unpushed", "abort"); res.code == 0 {
		t.Fatal("--on-unpushed abort must stop")
	}
	s.requirePubspecsUnchanged(t, "--on-unpushed abort")
	if res := s.run(t, "link-remote", s.name, "--on-unpushed", "maybe"); res.code != 2 {
		t.Fatalf("an invalid policy is an input error (2), got %d", res.code)
	}

	linked := s.link(t, "--on-unpushed", "continue")
	if !linked.Applied || len(linked.Unpushed) != 1 || !strings.Contains(strings.Join(linked.Warnings, "\n"), "pkg-a") {
		t.Errorf("continue links and keeps the warning: %+v", linked)
	}
}

func TestLinkRemoteUnreachableOriginIsATypedNetworkError(t *testing.T) {
	s := newLinkScenario(t)
	s.pushAll(t)
	runGit(t, s.wt["pkg-a"], "remote", "set-url", "origin", filepath.Join(s.home, "gone.git"))

	res := s.run(t, "link-remote", s.name, "--json")
	if res.code == 0 || !strings.Contains(res.stderr, "fetch failed") || !strings.Contains(res.stderr, `"category": "git"`) {
		t.Fatalf("expected the typed fetch error, got code %d\n%s", res.code, res.stderr)
	}
	s.requirePubspecsUnchanged(t, "unreachable origin")
}

func TestLinkRemoteStopsBeforePlanningWhenOriginCannotBeChecked(t *testing.T) {
	s := newLinkScenario(t)
	s.pushAll(t)
	runGit(t, s.wt["pkg-a"], "remote", "set-url", "origin", filepath.Join(s.home, "gone.git"))

	for _, args := range [][]string{
		{"link-remote", s.name, "--json"},
		{"link-remote", s.name, "--dry-run", "--json"},
		{"link-remote", s.name, "--on-unpushed", "continue", "--on-conflict", "take-over"}, // must not hide it
	} {
		res := s.run(t, args...)
		if res.code == 0 || !strings.Contains(res.stderr, "could not check branches on origin: ") {
			t.Fatalf("%v: expected 'could not check branches on origin: <reason>', got code %d\n%s", args, res.code, res.stderr)
		}
		if res.stdout != "" {
			t.Errorf("%v: nothing is planned or printed on stdout:\n%s", args, res.stdout)
		}
	}
	s.requirePubspecsUnchanged(t, "unreachable origin")
}

func TestLinkRemoteOfflinePlansWithoutAskingOrigin(t *testing.T) {
	s := newLinkScenario(t)
	runGit(t, s.wt["pkg-a"], "remote", "set-url", "origin", filepath.Join(s.home, "gone.git"))

	res := s.link(t, "--offline", "--dry-run")
	if res.RemoteChecked || len(res.Branches) != 0 || len(res.Unpushed) != 0 {
		t.Errorf("offline asks nobody: remote_checked=%v branches=%v unpushed=%v", res.RemoteChecked, res.Branches, res.Unpushed)
	}
	if w := strings.Join(res.Warnings, "\n"); !strings.Contains(strings.ToLower(w), "offline") || !strings.Contains(w, "not checked") {
		t.Errorf("the warning says origin was not checked: %s", w)
	}
	if len(res.PushOrder) == 0 || !hasEntry(res, "root-app", "pkg_a") {
		t.Errorf("the plan is still complete: %+v", res)
	}
	text := s.run(t, "link-remote", s.name, "--offline", "--dry-run")
	text.requireCode(t, 0)
	if !strings.Contains(strings.ToLower(text.stdout), "offline") {
		t.Errorf("the text report warns too:\n%s", text.stdout)
	}
	applied := s.link(t, "--offline")
	if !applied.Applied || applied.RemoteChecked {
		t.Errorf("offline can apply: %+v", applied)
	}
}

func TestLinkRemoteTakeOverMergesIntoASingleManagedBlockPerFile(t *testing.T) {
	s := newLinkScenario(t)
	s.pushAll(t)
	manual := s.pubspec["root-app"] + "\ndependency_overrides:\n  # mine\n  pkg_a:\n    path: ../manual/pkg_a\n  other:\n    path: ../manual/other\n  pkg_hub:\n    path: ../manual/pkg_hub\n"
	writeFile(t, filepath.Join(s.wt["root-app"], "pubspec.yaml"), manual)

	res := s.link(t, "--on-conflict", "take-over")
	if !entryOf(t, res, "root-app", "pkg_a").TookOver || !entryOf(t, res, "root-app", "pkg_hub").TookOver {
		t.Fatalf("both manual entries are taken over: %+v", res.Repos)
	}
	got := s.read(t, "root-app", "pubspec.yaml")
	if n := strings.Count(got, "# flutree:managed-begin"); n != 1 {
		t.Fatalf("a file holds ONE managed block, found %d:\n%s", n, got)
	}
	if strings.Count(got, "# flutree:managed-end") != 1 || !strings.Contains(got, "  other:\n    path: ../manual/other") {
		t.Errorf("the untouched manual entry stays outside the block:\n%s", got)
	}
	relinked := s.link(t, "--on-conflict", "take-over")
	if r, _ := repoResult(relinked, "root-app"); r.Status != "unchanged" {
		t.Errorf("relinking the merged block is idempotent: %+v", r)
	}
	s.run(t, "unlink-remote", s.name).requireCode(t, 0)
	if back := s.read(t, "root-app", "pubspec.yaml"); back != manual {
		t.Errorf("unlink must give the manual file back byte for byte:\n--- want\n%s\n--- got\n%s", manual, back)
	}
}

func TestLinkRemoteNestedPackageGetsItsOwnManagedBlock(t *testing.T) {
	s := newLinkScenario(t)
	s.pushAll(t)
	// The nested package packages/inner of the mono repository depends on pkg_a.
	nested := "name: inner\n" + linkSDK + "\ndependencies:\n  pkg_a:\n    git:\n      url: " + s.origin["pkg-a"] + "\n      ref: main\n"
	writeFile(t, filepath.Join(s.wt["mono"], "packages", "inner", "pubspec.yaml"), nested)

	res := s.link(t)
	var found domain.LinkRemoteRepo
	for _, r := range res.Repos {
		if r.Package == "inner" {
			found = r
		}
	}
	wantFile := filepath.Join(s.wt["mono"], "packages", "inner", "pubspec.yaml")
	if found.Pubspec != wantFile || len(found.Entries) != 1 || found.Entries[0].Package != "pkg_a" {
		t.Fatalf("the nested package is reported with its own pubspec and entry: %+v", res.Repos)
	}
	got := s.read(t, "mono", "packages/inner/pubspec.yaml")
	if strings.Count(got, "# flutree:managed-begin ticket-1") != 1 || !strings.Contains(got, "url: "+s.origin["pkg-a"]) {
		t.Errorf("the nested pubspec.yaml holds its own block:\n%s", got)
	}
	if rootOfRepo := s.read(t, "mono", "pubspec.yaml"); rootOfRepo != s.pubspec["mono"] {
		t.Errorf("the repository's root pubspec.yaml is not the nested package's:\n%s", rootOfRepo)
	}
	if check := s.run(t, "check-unlinked", s.wt["mono"]); check.code != 1 {
		t.Errorf("check-unlinked sees the nested block, exit %d", check.code)
	}
	un := s.run(t, "unlink-remote", s.name, "--json")
	un.requireCode(t, 0)
	if back := s.read(t, "mono", "packages/inner/pubspec.yaml"); back != nested {
		t.Errorf("unlink restores the nested pubspec.yaml byte for byte:\n%s", back)
	}
	s.requirePubspecsUnchanged(t, "after nested round trip")
}

func TestLinkRemotePrintsPushOrderLeavesFirstRootLast(t *testing.T) {
	s := newLinkScenario(t)
	s.pushAll(t)
	res := s.link(t)
	pos := map[string]int{}
	for _, step := range res.PushOrder {
		pos[step.Repo] = step.Order
		if step.Branch != "feature/ticket-1" || step.Path != s.wt[step.Repo] {
			t.Errorf("push step = %+v", step)
		}
	}
	if !(pos["pkg-a"] < pos["pkg-hub"] && pos["mono"] < pos["pkg-hub"] && pos["pkg-hub"] < pos["root-app"]) ||
		res.PushOrder[len(res.PushOrder)-1].Repo != "root-app" {
		t.Errorf("push order must be leaves, dependents, root: %+v", res.PushOrder)
	}
	text := s.run(t, "link-remote", s.name, "--dry-run")
	text.requireCode(t, 0)
	if !strings.Contains(text.stdout, "Push order") || !strings.Contains(text.stdout, "1. ") {
		t.Errorf("the text report prints the push order:\n%s", text.stdout)
	}
}

func TestLinkRemoteReportsRepositoriesThatTrackPubspecLock(t *testing.T) {
	s := newLinkScenario(t)
	writeFile(t, filepath.Join(s.wt["root-app"], "pubspec.lock"), "packages: {}\n")
	runGit(t, s.wt["root-app"], "add", "pubspec.lock")
	runGit(t, s.wt["root-app"], "commit", "-m", "lock")
	s.pushAll(t)

	res := s.link(t)
	if len(res.TrackedLockfiles) != 1 || res.TrackedLockfiles[0] != "root-app" {
		t.Fatalf("tracked_lockfiles = %v", res.TrackedLockfiles)
	}
	if w := strings.Join(res.Warnings, "\n"); !strings.Contains(w, "verify-remote") || !strings.Contains(w, "pubspec.lock") {
		t.Errorf("the warning must point at verify-remote: %s", w)
	}
	if got := s.read(t, "root-app", "pubspec.lock"); got != "packages: {}\n" {
		t.Errorf("the lock file is never touched: %q", got)
	}
}

func TestLinkRemoteConflictWithAManualEntry(t *testing.T) {
	s := newLinkScenario(t)
	s.pushAll(t)
	manual := s.pubspec["root-app"] + "\ndependency_overrides:\n  pkg_a:\n    path: ../manual/pkg_a\n"
	writeFile(t, filepath.Join(s.wt["root-app"], "pubspec.yaml"), manual)
	reset := func() { writeFile(t, filepath.Join(s.wt["root-app"], "pubspec.yaml"), manual) }

	// Reported, never silently duplicated.
	dry := s.run(t, "link-remote", s.name, "--dry-run", "--json")
	dry.requireCode(t, 0)
	var plan domain.LinkRemoteResult
	decodeJSONInto(t, dry.stdout, &plan)
	if len(plan.Conflicts) != 1 || plan.Conflicts[0].Package != "pkg_a" || plan.Conflicts[0].Repo != "root-app" ||
		!strings.Contains(plan.Conflicts[0].Existing, "path: ../manual/pkg_a") {
		t.Fatalf("conflicts = %+v", plan.Conflicts)
	}

	// No flag and no terminal: abort with a clear error and change nothing.
	res := s.run(t, "link-remote", s.name)
	if res.code == 0 || !strings.Contains(res.stderr, "conflict") || !strings.Contains(res.stderr, "--on-conflict") {
		t.Fatalf("expected an abort naming --on-conflict, got code %d\n%s", res.code, res.stderr)
	}
	if s.read(t, "root-app", "pubspec.yaml") != manual {
		t.Error("an aborted link must not touch the file")
	}
	if res := s.run(t, "link-remote", s.name, "--on-conflict", "abort"); res.code == 0 {
		t.Fatal("--on-conflict abort must stop")
	}
	if s.read(t, "root-app", "pubspec.yaml") != manual {
		t.Error("an aborted link must not touch the file")
	}

	t.Run("keep", func(t *testing.T) {
		defer reset()
		kept := s.link(t, "--on-conflict", "keep")
		if hasEntry(kept, "root-app", "pkg_a") {
			t.Errorf("a kept manual entry gets no managed entry: %+v", kept.Repos)
		}
		got := s.read(t, "root-app", "pubspec.yaml")
		if strings.Count(got, "pkg_a:") != 1 || !strings.Contains(got, "path: ../manual/pkg_a") {
			t.Errorf("the manual entry must stay alone:\n%s", got)
		}
		if !strings.Contains(got, "pkg_hub:\n      git:") && !strings.Contains(got, "url: "+s.origin["pkg-hub"]) {
			t.Errorf("the other packages are still linked:\n%s", got)
		}
		s.run(t, "unlink-remote", s.name).requireCode(t, 0)
		if s.read(t, "root-app", "pubspec.yaml") != manual {
			t.Errorf("unlink must give the manual file back:\n%s", s.read(t, "root-app", "pubspec.yaml"))
		}
	})
	t.Run("take over", func(t *testing.T) {
		defer reset()
		took := s.link(t, "--on-conflict", "take-over")
		if e := entryOf(t, took, "root-app", "pkg_a"); !e.TookOver || e.Ref != "feature/ticket-1" {
			t.Errorf("entry = %+v", e)
		}
		got := s.read(t, "root-app", "pubspec.yaml")
		if strings.Contains(got, "\n  pkg_a:\n    path: ../manual/pkg_a") || !strings.Contains(got, "# flutree:was") {
			t.Errorf("the manual entry moves into the block as comments:\n%s", got)
		}
		s.run(t, "unlink-remote", s.name).requireCode(t, 0)
		if s.read(t, "root-app", "pubspec.yaml") != manual {
			t.Errorf("unlink must give the manual entry back byte for byte:\n%s", s.read(t, "root-app", "pubspec.yaml"))
		}
	})
}

func TestLinkRemoteViaHubLinksTheHubInsteadOfEveryPackageBehindIt(t *testing.T) {
	s := newLinkScenario(t)
	s.pushAll(t)

	res := s.link(t, "--via-hub")
	if res.Hub != "pkg_hub" {
		t.Fatalf("the hub is detected from the graph: %+v", res)
	}
	if !hasEntry(res, "root-app", "pkg_hub") || hasEntry(res, "root-app", "pkg_a") || hasEntry(res, "root-app", "inner") {
		t.Errorf("the root overrides only the hub: %+v", res.Repos)
	}
	if !hasEntry(res, "pkg-hub", "pkg_a") || !hasEntry(res, "pkg-hub", "inner") {
		t.Errorf("the hub's pubspec links its packages: %+v", res.Repos)
	}
	// The local resolution still reaches every worktree.
	if got := s.read(t, "root-app", "pubspec_overrides.yaml"); !strings.Contains(got, "pkg_a:\n    path: ../../packages/pkg-a") {
		t.Errorf("local pub get must keep resolving to the worktrees:\n%s", got)
	}
	s.run(t, "unlink-remote", s.name).requireCode(t, 0)
	s.requirePubspecsUnchanged(t, "via-hub round trip")

	if res := s.run(t, "link-remote", s.name, "--via-hub", "--hub", "nope"); res.code != 2 {
		t.Errorf("an unknown --hub is an input error, got %d", res.code)
	}
	if res := s.run(t, "link-remote", s.name, "--via-hub", "--hub", "pkg_a", "--dry-run", "--json"); res.code != 0 {
		t.Errorf("an explicit hub is accepted: %d %s", res.code, res.stderr)
	}
}

func TestCheckUnlinkedExitCodes(t *testing.T) {
	s := newLinkScenario(t)
	s.pushAll(t)
	base := filepath.Dir(filepath.Dir(s.wt["root-app"]))

	clean := s.run(t, "check-unlinked", base, "--json")
	clean.requireCode(t, 0)
	var ok domain.CheckUnlinkedResult
	decodeJSONInto(t, clean.stdout, &ok)
	if ok.Schema != "flutree.check_unlinked/v1" || !ok.OK || ok.Checked < 5 || len(ok.Linked) != 0 {
		t.Fatalf("clean result = %+v", ok)
	}

	s.link(t)
	res := runE2E(t, s.wt["root-app"], s.env, "check-unlinked") // default path is the current directory
	if res.code != 1 || !strings.Contains(res.stdout, "pubspec.yaml:") || !strings.Contains(res.stderr, "unlink-remote") {
		t.Fatalf("a linked repository must fail with exit 1, got %d\nstdout=%s\nstderr=%s", res.code, res.stdout, res.stderr)
	}
	all := s.run(t, "check-unlinked", base, "--json")
	if all.code != 1 {
		t.Fatalf("exit = %d", all.code)
	}
	var bad domain.CheckUnlinkedResult
	decodeJSONInto(t, all.stdout, &bad)
	files := map[string]bool{}
	for _, l := range bad.Linked {
		files[l.File] = true
		if l.Workspace != s.name || l.Line < 1 {
			t.Errorf("linked = %+v", l)
		}
	}
	if bad.OK || !files["root/root-app/pubspec.yaml"] || !files["packages/pkg-hub/pubspec.yaml"] || len(files) != 2 {
		t.Errorf("both linked pubspecs are found, the others not: %+v", bad)
	}
	if one := s.run(t, "check-unlinked", filepath.Join(s.wt["pkg-a"], "pubspec.yaml")); one.code != 0 {
		t.Errorf("a clean pubspec.yaml passes: %d", one.code)
	}
	if missing := s.run(t, "check-unlinked", filepath.Join(base, "nope")); missing.code != 2 {
		t.Errorf("a missing path is an input error, got %d", missing.code)
	}

	s.run(t, "unlink-remote", s.name).requireCode(t, 0)
	s.run(t, "check-unlinked", base).requireCode(t, 0)
}

func TestUnlinkRemotePinReplacesTheManagedEntryOutsideTheBlock(t *testing.T) {
	s := newLinkScenario(t)
	s.pushAll(t)
	runGit(t, s.wt["pkg-a"], "tag", "v1.0.0")
	runGit(t, s.wt["pkg-a"], "push", "origin", "v1.0.0")
	s.link(t)

	if res := s.run(t, "unlink-remote", s.name, "--pin", "nothing=v1"); res.code != 2 || !strings.Contains(res.stderr, "no managed override") {
		t.Fatalf("pinning an unlinked package must fail with an input error, got %d\n%s", res.code, res.stderr)
	}
	if res := s.run(t, "unlink-remote", s.name, "--pin", "broken"); res.code != 2 {
		t.Fatalf("a bad --pin is a usage error, got %d", res.code)
	}
	if !strings.Contains(s.read(t, "root-app", "pubspec.yaml"), "flutree:managed-begin") {
		t.Fatal("a failed unlink must not change anything")
	}

	res := s.run(t, "unlink-remote", s.name, "--pin", "pkg_a=v1.0.0", "--json")
	res.requireCode(t, 0)
	var out domain.UnlinkRemoteResult
	decodeJSONInto(t, res.stdout, &out)
	pinnedIn := 0
	for _, f := range out.Files {
		if len(f.Pinned) == 1 && f.Pinned[0] == "pkg_a" {
			pinnedIn++
		}
	}
	if pinnedIn != 2 { // the root and the hub both overrode pkg_a
		t.Errorf("pkg_a is pinned in the root and the hub: %+v", out.Files)
	}
	root := s.read(t, "root-app", "pubspec.yaml")
	if strings.Contains(root, "flutree:") || !strings.Contains(root, "url: "+s.origin["pkg-a"]) || !strings.Contains(root, "ref: v1.0.0") {
		t.Errorf("the pin lives outside any block:\n%s", root)
	}
	if strings.Contains(root, "pkg_hub:\n      git:\n        url: "+s.origin["pkg-hub"]+"\n        ref: feature") {
		t.Errorf("everything that was not pinned is unlinked:\n%s", root)
	}
	s.run(t, "check-unlinked", s.wt["root-app"]).requireCode(t, 0)
	if got := s.read(t, "root-app", "pubspec_overrides.yaml"); !strings.Contains(got, "pkg_a:\n    path: ../../packages/pkg-a") {
		t.Errorf("a pinned package still resolves to its worktree locally:\n%s", got)
	}
}

func TestStatusAndDoctorShowWhetherAWorkspaceIsLinked(t *testing.T) {
	s := newLinkScenario(t)
	s.pushAll(t)

	status := func() map[string]any {
		res := s.run(t, "status", s.name, "--json")
		res.requireCode(t, 0)
		var doc map[string]any
		decodeJSONInto(t, res.stdout, &doc)
		return doc
	}
	doctorChecks := func() (map[string]string, map[string]any) {
		res := s.run(t, "doctor", "--json")
		var doc map[string]any
		decodeJSONInto(t, res.stdout, &doc)
		ids := map[string]string{}
		for _, c := range asSlice(t, doc["checks"]) {
			check := c.(map[string]any)
			ids[check["id"].(string)] = check["status"].(string)
		}
		return ids, doc
	}

	// Regression: an unlinked workspace reports linked=false and doctor has no extra check.
	before := status()
	if before["linked"] != false || len(asSlice(t, before["linked_files"])) != 0 {
		t.Errorf("unlinked status = linked %v files %v", before["linked"], before["linked_files"])
	}
	for _, field := range []string{"name", "branch", "status", "container_path", "root", "packages", "pubspec_overrides"} {
		if _, ok := before[field]; !ok {
			t.Errorf("status lost its %q field", field)
		}
	}
	if ids, _ := doctorChecks(); ids["linked_overrides"] != "" {
		t.Errorf("doctor must not add a check for an unlinked workspace: %v", ids)
	}

	s.link(t)
	after := status()
	files := asSlice(t, after["linked_files"])
	if after["linked"] != true || len(files) != 2 {
		t.Fatalf("linked status = %v %v", after["linked"], files)
	}
	var names []string
	for _, f := range files {
		names = append(names, filepath.ToSlash(f.(string)))
	}
	if !strings.HasSuffix(names[0], "/root/root-app/pubspec.yaml") && !strings.HasSuffix(names[1], "/root/root-app/pubspec.yaml") {
		t.Errorf("linked_files = %v", names)
	}
	text := s.run(t, "status", s.name)
	text.requireCode(t, 0)
	if !strings.Contains(text.stdout, "Linked") {
		t.Errorf("the text status shows the link:\n%s", text.stdout)
	}

	ids, doc := doctorChecks()
	if ids["linked_overrides"] != "warn" {
		t.Fatalf("doctor must warn about a linked workspace: %v", ids)
	}
	if doc["ok"] != true {
		t.Errorf("a linked workspace is a warning, not an error: %v", doc["summary"])
	}
	if plain := s.run(t, "doctor"); !strings.Contains(plain.stdout, "unlink-remote") {
		t.Errorf("the text doctor names the way out:\n%s", plain.stdout)
	}

	s.run(t, "unlink-remote", s.name).requireCode(t, 0)
	if status()["linked"] != false {
		t.Error("after unlink the workspace is not linked")
	}
}

func TestLinkRemoteRejectsUnknownWorkspaceAndWorkspaceWithoutPackages(t *testing.T) {
	s := newLinkScenario(t)
	if res := s.run(t, "link-remote", "nope"); res.code != 1 || !strings.Contains(res.stderr, "not found") {
		t.Errorf("unknown workspace: %d %s", res.code, res.stderr)
	}
	if res := s.run(t, "link-remote"); res.code != 2 {
		t.Errorf("missing name: %d", res.code)
	}
	if res := s.run(t, "unlink-remote", "nope"); res.code != 1 {
		t.Errorf("unknown workspace: %d", res.code)
	}

	solo := createWorkspace(t, "solo", nil, "")
	res := runE2E(t, solo.rootRepo, testEnv(solo.home), "link-remote", "solo", "--json")
	res.requireCode(t, 0)
	var out domain.LinkRemoteResult
	decodeJSONInto(t, res.stdout, &out)
	if out.Applied || len(out.Warnings) == 0 {
		t.Errorf("a root-only workspace has nothing to link: %+v", out)
	}
}

func TestLinkRemoteMCPToolsEndToEnd(t *testing.T) {
	s := newLinkScenario(t)
	s.push(t, "root-app", "pkg-hub", "mono") // pkg-a is not on origin
	call := func(tool string, args map[string]any) map[string]any {
		return toolJSON(t, s.root, s.env, tool, args)
	}

	// An agent plans first: nothing is written and the plan says what to ask.
	plan := call("link_remote", map[string]any{"name": s.name, "dry_run": true})
	if plan["schema"] != "flutree.link_remote/v1" || plan["dry_run"] != true || plan["applied"] != false {
		t.Fatalf("plan = %v", plan)
	}
	if unpushed := asSlice(t, plan["unpushed"]); len(unpushed) != 1 || unpushed[0] != "pkg-a" {
		t.Fatalf("unpushed = %v", plan["unpushed"])
	}
	if order := asSlice(t, plan["push_order"]); len(order) == 0 || order[len(order)-1].(map[string]any)["repo"] != "root-app" {
		t.Fatalf("push_order = %v", plan["push_order"])
	}
	s.requirePubspecsUnchanged(t, "dry_run")

	// A client that cannot elicit gets the question, and nothing changes.
	asked := call("link_remote", map[string]any{"name": s.name, "confirm": true})
	if asked["needs_user_input"] != true || asked["status"] != "decision_required" {
		t.Fatalf("an unpushed branch needs the user's decision: %v", asked)
	}
	s.requirePubspecsUnchanged(t, "decision required")
	unconfirmed := call("link_remote", map[string]any{"name": s.name, "on_unpushed": "continue"})
	if unconfirmed["needs_user_input"] != true || unconfirmed["status"] != "confirmation_required" || unconfirmed["applied"] != false {
		t.Fatalf("without confirm the link must not run: %v", unconfirmed)
	}
	s.requirePubspecsUnchanged(t, "no confirm")

	done := call("link_remote", map[string]any{"name": s.name, "on_unpushed": "continue", "confirm": true})
	if done["applied"] != true || done["dry_run"] != false {
		t.Fatalf("link = %v", done)
	}
	if !strings.Contains(s.read(t, "root-app", "pubspec.yaml"), "# flutree:managed-begin ticket-1") {
		t.Fatal("link_remote must write the block")
	}
	if status := call("workspace_status", map[string]any{"name": s.name}); status["linked"] != true || len(asSlice(t, status["linked_files"])) != 2 {
		t.Fatalf("workspace_status must show the link: %v", status["linked"])
	}
	if check := call("check_unlinked", map[string]any{"path": filepath.Dir(filepath.Dir(s.wt["root-app"]))}); check["ok"] != false || len(asSlice(t, check["linked"])) != 2 {
		t.Fatalf("check_unlinked = %v", check)
	}
	if clean := call("check_unlinked", map[string]any{"path": s.wt["pkg-a"]}); clean["ok"] != true {
		t.Fatalf("an unlinked worktree is clean: %v", clean)
	}

	if askedUnlink := call("unlink_remote", map[string]any{"name": s.name}); askedUnlink["needs_user_input"] != true || askedUnlink["unlinked"] != false {
		t.Fatalf("unlink needs the user's approval: %v", askedUnlink)
	}
	if !strings.Contains(s.read(t, "root-app", "pubspec.yaml"), "flutree:managed-begin") {
		t.Fatal("an unconfirmed unlink must not change anything")
	}
	if category := toolErrorCategory(t, s.root, s.env, "unlink_remote", map[string]any{"name": s.name, "confirm": true, "pin": map[string]any{"ghost": "v1"}}); category != "input" {
		t.Fatalf("pinning a package that is not linked is an input error, got %s", category)
	}
	un := call("unlink_remote", map[string]any{"name": s.name, "confirm": true})
	if un["schema"] != "flutree.unlink_remote/v1" || un["unlinked"] != true {
		t.Fatalf("unlink = %v", un)
	}
	s.requirePubspecsUnchanged(t, "after MCP unlink")
	if category := toolErrorCategory(t, s.root, s.env, "link_remote", map[string]any{"name": "nope", "dry_run": true}); category != "precondition" {
		t.Fatalf("an unknown workspace is a precondition error, got %s", category)
	}
}

// A relink with keep after a take-over must give the manual entries back even
// when no managed entry is left in that repository.
func TestLinkRemoteKeepAfterTakeOverRestoresTheManualEntries(t *testing.T) {
	s := newLinkScenario(t)
	s.pushAll(t)
	manual := s.read(t, "pkg-hub", "pubspec.yaml") + "dependency_overrides:\n  pkg_a:\n    path: ../manual/pkg_a\n  inner:\n    path: ../manual/inner\n"
	writeFile(t, filepath.Join(s.wt["pkg-hub"], "pubspec.yaml"), manual)

	s.link(t, "--on-conflict", "take-over")
	if got := s.read(t, "pkg-hub", "pubspec.yaml"); !strings.Contains(got, "# flutree:was") {
		t.Fatalf("setup: the hub's manual entries are taken over:\n%s", got)
	}
	kept := s.link(t, "--on-conflict", "keep")
	if hasEntry(kept, "pkg-hub", "pkg_a") || hasEntry(kept, "pkg-hub", "inner") {
		t.Errorf("kept manual entries get no managed entry: %+v", kept.Repos)
	}
	if got := s.read(t, "pkg-hub", "pubspec.yaml"); got != manual {
		t.Fatalf("keep must give the manual entries back, not leave the old managed block:\n%s", got)
	}
	if !kept.Applied {
		t.Error("restoring the manual entries is a change, so applied must be true")
	}
}
