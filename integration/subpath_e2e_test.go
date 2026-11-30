//go:build !windows

// Not built on Windows: asserts POSIX path strings, uses symlinks and sh scripts.

package integration_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/EndersonPro/flutree/internal/domain"
)

// subpathScenario is the topology of a repository whose packages live in
// subfolders (a "hub" without a pubspec.yaml at its root):
//
//	root-app (root_app) -> pkg_a, pkg_b (git dependencies on the hub, with path:)
//	hub                 -> pkg_a/ (depends on pkg_b by path and on solo_pkg by git), pkg_b/
//	solo                -> solo_pkg (an ordinary package repository)
//
// Every repository has a local bare origin; nothing uses the network.
type subpathScenario struct {
	home, scope, name string
	env               []string
	root              string // source of the root repository
	hub               string // source of the hub repository
	hubOrigin         string
	soloOrigin        string
	branch            string
}

const subSDK = "environment:\n  sdk: '>=3.0.0 <4.0.0'\n"

// initHubRepo creates a git repository with a bare origin whose root has no
// pubspec.yaml and returns the origin URL.
func initHubRepo(t *testing.T, path string, files map[string]string) string {
	t.Helper()
	if err := os.MkdirAll(path, 0o755); err != nil {
		t.Fatal(err)
	}
	runGit(t, path, "init")
	runGit(t, path, "config", "user.email", "flutree@example.com")
	runGit(t, path, "config", "user.name", "Flutree Tests")
	writeFile(t, filepath.Join(path, "README.md"), "hub\n")
	for rel, content := range files {
		writeFile(t, filepath.Join(path, rel), content)
	}
	runGit(t, path, "add", "-A")
	runGit(t, path, "commit", "-m", "init")
	runGit(t, path, "checkout", "-B", "main")
	remote := filepath.Join(t.TempDir(), "origin.git")
	runGit(t, filepath.Dir(remote), "init", "--bare", remote)
	runGit(t, path, "remote", "add", "origin", remote)
	runGit(t, path, "push", "-u", "origin", "main")
	return remote
}

func newSubpathScenario(t *testing.T, symlinkHome bool) *subpathScenario {
	t.Helper()
	home := t.TempDir()
	if symlinkHome {
		link := filepath.Join(t.TempDir(), "via-link")
		if err := os.Symlink(home, link); err != nil {
			t.Skip("symlinks unavailable: " + err.Error())
		}
		home = link
	}
	s := &subpathScenario{home: home, scope: filepath.Join(t.TempDir(), "workspace"), name: "ticket-1", branch: "feature/ticket-1"}
	s.env = testEnv(home)

	solo := filepath.Join(s.scope, "solo")
	initRepoWithPackageName(t, solo, "solo_pkg")
	s.soloOrigin = strings.TrimSpace(runGit(t, solo, "remote", "get-url", "origin"))

	s.hub = filepath.Join(s.scope, "hub")
	s.hubOrigin = initHubRepo(t, s.hub, map[string]string{
		"pkg_a/pubspec.yaml": "name: pkg_a\n" + subSDK + "\ndependencies:\n  pkg_b:\n    path: ../pkg_b\n  solo_pkg:\n    git:\n      url: " + s.soloOrigin + "\n      ref: main\n",
		"pkg_b/pubspec.yaml": "name: pkg_b\n" + subSDK,
	})

	s.root = filepath.Join(s.scope, "root-app")
	initRepoWithPackageName(t, s.root, "root_app")
	dep := func(name string) string {
		return "  " + name + ":\n    git:\n      url: " + s.hubOrigin + "\n      ref: main\n      path: " + name + "\n"
	}
	writeFile(t, filepath.Join(s.root, "pubspec.yaml"), "name: root_app\n"+subSDK+"\ndependencies:\n"+dep("pkg_a")+dep("pkg_b"))
	runGit(t, s.root, "commit", "-am", "depend on the hub")
	runGit(t, s.root, "push", "origin", "main")
	return s
}

func (s *subpathScenario) base() string {
	return filepath.Join(s.home, "Documents", "worktrees", s.name)
}
func (s *subpathScenario) rootWT() string { return filepath.Join(s.base(), "root", "root-app") }
func (s *subpathScenario) hubWT() string  { return filepath.Join(s.base(), "packages", "hub") }
func (s *subpathScenario) soloWT() string { return filepath.Join(s.base(), "packages", "solo") }

func (s *subpathScenario) run(t *testing.T, args ...string) e2eResult {
	t.Helper()
	return runE2E(t, s.root, s.env, args...)
}

// create runs `flutree create` with the hub members and the solo package.
func (s *subpathScenario) create(t *testing.T, extra ...string) e2eResult {
	t.Helper()
	args := []string{"create", s.name, "--scope", s.scope, "--root-repo", "root-app", "--yes", "--non-interactive", "--json",
		"--package", "hub:pkg_a", "--package", "hub:pkg_b", "--package", "solo",
		"--package-base", "hub=main", "--package-base", "solo=main"}
	return s.run(t, append(args, extra...)...)
}

func (s *subpathScenario) registry(t *testing.T) []map[string]any {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(s.home, "Documents", "worktrees", ".worktrees_registry.json"))
	if err != nil {
		t.Fatal(err)
	}
	var doc struct {
		Records []map[string]any `json:"records"`
	}
	if err := json.Unmarshal(b, &doc); err != nil {
		t.Fatal(err)
	}
	return doc.Records
}

func (s *subpathScenario) record(t *testing.T, name string) map[string]any {
	t.Helper()
	for _, rec := range s.registry(t) {
		if rec["name"] == name {
			return rec
		}
	}
	t.Fatalf("registry has no record %q: %v", name, s.registry(t))
	return nil
}

func stringsOf(t *testing.T, v any) []string {
	t.Helper()
	var out []string
	for _, item := range asSlice(t, v) {
		out = append(out, item.(string))
	}
	return out
}

func requireStrings(t *testing.T, label string, got, want []string) {
	t.Helper()
	if strings.Join(got, ",") != strings.Join(want, ",") {
		t.Fatalf("%s = %v, want %v", label, got, want)
	}
}

func requireContains(t *testing.T, label, text string, parts ...string) {
	t.Helper()
	for _, part := range parts {
		if !strings.Contains(text, part) {
			t.Fatalf("%s must contain %q:\n%s", label, part, text)
		}
	}
}

func worktreeCount(t *testing.T, repo string) int {
	t.Helper()
	return strings.Count(runGit(t, repo, "worktree", "list", "--porcelain"), "worktree ")
}

// --- S2.1: selection ---------------------------------------------------------

func TestCreateWithoutASubpathListsTheCandidatesAndCreatesNothing(t *testing.T) {
	s := newSubpathScenario(t, false)
	for _, selector := range []string{"hub", s.hub} {
		res := s.run(t, "create", s.name, "--scope", s.scope, "--root-repo", "root-app", "--package", selector,
			"--package-base", "hub=main", "--yes", "--non-interactive", "--json")
		res.requireCode(t, 2)
		var payload struct {
			Error struct{ Category, Message, Hint string } `json:"error"`
		}
		decodeJSONInto(t, res.stderr, &payload)
		if payload.Error.Category != "input" {
			t.Fatalf("a repository without a root pubspec.yaml needs an explicit subpath (input error): %s", res.stderr)
		}
		requireContains(t, "the error must list the candidates", payload.Error.Message+" "+payload.Error.Hint, "hub:pkg_a", "hub:pkg_b", "pubspec.yaml")
	}
	if exists(s.base()) {
		t.Fatal("nothing may be created when the selection is incomplete")
	}
}

func TestCreateRejectsABadSubpath(t *testing.T) {
	s := newSubpathScenario(t, false)
	for _, selector := range []string{"hub:nope", "hub:../etc", "hub:."} {
		res := s.run(t, "create", s.name, "--scope", s.scope, "--root-repo", "root-app", "--package", selector,
			"--package-base", "hub=main", "--yes", "--non-interactive")
		res.requireCode(t, 2)
	}
	if exists(s.base()) {
		t.Fatal("nothing may be created for an invalid subpath")
	}
	// The root repository cannot be a package of a repository without a root pubspec.
	s.run(t, "create", s.name, "--scope", s.scope, "--root-repo", "hub:pkg_a", "--no-package", "--yes", "--non-interactive").requireCode(t, 2)
}

// --- S2.2: one worktree, several members ------------------------------------------

func TestCreateWithSubpathMembersMakesOneWorktreeForTheRepository(t *testing.T) {
	s := newSubpathScenario(t, false)
	res := s.create(t)
	res.requireCode(t, 0)
	var created domain.CreateResult
	decodeJSONInto(t, res.stdout, &created)
	requireStrings(t, "selected_packages", created.SelectedPackages, []string{"pkg_a", "pkg_b", "solo_pkg"})

	// One worktree for the whole repository, on one branch.
	if worktreeCount(t, s.hub) != 2 {
		t.Fatalf("the hub gets ONE worktree:\n%s", runGit(t, s.hub, "worktree", "list"))
	}
	if !exists(filepath.Join(s.hubWT(), "pkg_a", "pubspec.yaml")) || !exists(filepath.Join(s.hubWT(), "pkg_b", "pubspec.yaml")) {
		t.Fatal("both members live in the one hub worktree")
	}
	if got := strings.TrimSpace(runGit(t, s.hubWT(), "rev-parse", "--abbrev-ref", "HEAD")); got != s.branch {
		t.Fatalf("hub branch = %q, want %q", got, s.branch)
	}

	// The registry keeps one record for the repository and remembers its members;
	// an ordinary repository keeps the record it always had.
	requireStrings(t, "subpaths", stringsOf(t, s.record(t, s.name+"__pkg__hub")["subpaths"]), []string{"pkg_a", "pkg_b"})
	if _, has := s.record(t, s.name+"__pkg__solo")["subpaths"]; has {
		t.Fatal("an ordinary repository must not gain a subpaths key")
	}
	if _, has := s.record(t, s.name)["subpaths"]; has {
		t.Fatal("the root record must not gain a subpaths key")
	}

	// The root overrides every member with the path of its own subfolder.
	rootOverrides := readFileT(t, filepath.Join(s.rootWT(), "pubspec_overrides.yaml"))
	requireContains(t, "root pubspec_overrides.yaml", rootOverrides,
		"pkg_a:\n    path: ../../packages/hub/pkg_a", "pkg_b:\n    path: ../../packages/hub/pkg_b", "solo_pkg:\n    path: ../../packages/solo")
	// pkg_a reaches solo_pkg by git, so its own file points at the solo worktree.
	pkgAOverrides := readFileT(t, filepath.Join(s.hubWT(), "pkg_a", "pubspec_overrides.yaml"))
	requireContains(t, "pkg_a pubspec_overrides.yaml", pkgAOverrides, "solo_pkg:\n    path: ../../solo")
	// Nothing generated shows up as untracked: the exclude patterns are per member.
	if dirty := strings.TrimSpace(runGit(t, s.hubWT(), "status", "--porcelain")); dirty != "" {
		t.Fatalf("the generated files must be git-excluded in the hub worktree:\n%s", dirty)
	}
	requireContains(t, "package override reports", res.stdout, "pkg_a")
}

func TestCreateDryPlanShowsTheMembersOfTheRepository(t *testing.T) {
	s := newSubpathScenario(t, false)
	plan := toolJSON(t, s.root, s.env, "plan_create", map[string]any{
		"name": s.name, "root_repo": "root-app", "base_branch": "main", "scope": s.scope,
		"packages": []string{"hub:pkg_a", "hub:pkg_b"}, "package_base": map[string]any{"hub": "main"},
	})
	pkgs := asSlice(t, plan["packages"])
	if len(pkgs) != 1 {
		t.Fatalf("two members of one repository are one planned worktree: %v", pkgs)
	}
	members := asSlice(t, pkgs[0].(map[string]any)["members"])
	if len(members) != 2 || members[0].(map[string]any)["subpath"] != "pkg_a" || members[1].(map[string]any)["name"] != "pkg_b" {
		t.Fatalf("members = %v", members)
	}
	requireContains(t, "override_content", plan["override_content"].(string), "pkg_a:\n    path: ../../packages/hub/pkg_a")
	if exists(s.base()) {
		t.Fatal("plan_create must create nothing")
	}
}

// --- add-repo ---------------------------------------------------------------------

func TestAddRepoAcceptsSubpathsAndExtendsTheSameWorktree(t *testing.T) {
	s := newSubpathScenario(t, false)
	s.run(t, "create", s.name, "--scope", s.scope, "--root-repo", "root-app", "--no-package", "--yes", "--non-interactive").requireCode(t, 0)

	// A bare repository name does not guess its package.
	bare := s.run(t, "add-repo", s.name, "--scope", s.scope, "--repo", "hub", "--package-base", "hub=main", "--sync-policy", "never", "--non-interactive", "--yes", "--json")
	bare.requireCode(t, 2)
	requireContains(t, "bare add-repo error", bare.stderr, "hub:pkg_a", "hub:pkg_b")

	first := s.run(t, "add-repo", s.name, "--scope", s.scope, "--repo", "hub:pkg_a", "--package-base", "hub=main", "--sync-policy", "never", "--non-interactive", "--yes", "--json")
	first.requireCode(t, 0)
	var added domain.AddRepoResult
	decodeJSONInto(t, first.stdout, &added)
	requireStrings(t, "added_repos", added.AddedRepos, []string{"hub"})
	requireStrings(t, "added_packages", added.AddedPackages, []string{"hub:pkg_a"})
	requireStrings(t, "subpaths", stringsOf(t, s.record(t, s.name+"__pkg__hub")["subpaths"]), []string{"pkg_a"})
	requireContains(t, "root override", readFileT(t, filepath.Join(s.rootWT(), "pubspec_overrides.yaml")), "pkg_a:\n    path: ../../packages/hub/pkg_a")

	// A second member of the same repository joins the same worktree.
	second := s.run(t, "add-repo", s.name, "--scope", s.scope, "--repo", "hub:pkg_b", "--sync-policy", "never", "--non-interactive", "--yes", "--json")
	second.requireCode(t, 0)
	decodeJSONInto(t, second.stdout, &added)
	requireStrings(t, "added_packages", added.AddedPackages, []string{"hub:pkg_b"})
	requireStrings(t, "subpaths", stringsOf(t, s.record(t, s.name+"__pkg__hub")["subpaths"]), []string{"pkg_a", "pkg_b"})
	if worktreeCount(t, s.hub) != 2 {
		t.Fatalf("a second member must not create a second worktree:\n%s", runGit(t, s.hub, "worktree", "list"))
	}
	rootOverrides := readFileT(t, filepath.Join(s.rootWT(), "pubspec_overrides.yaml"))
	requireContains(t, "root override", rootOverrides, "pkg_a:\n    path: ../../packages/hub/pkg_a", "pkg_b:\n    path: ../../packages/hub/pkg_b")
	// Attaching a member that is already attached is refused, not duplicated.
	s.run(t, "add-repo", s.name, "--scope", s.scope, "--repo", "hub:pkg_b", "--sync-policy", "never", "--non-interactive", "--yes").requireCode(t, 2)
}

// --- status and pubget -----------------------------------------------------------------

func TestStatusAndPubGetCoverEveryMember(t *testing.T) {
	s := newSubpathScenario(t, false)
	s.create(t).requireCode(t, 0)

	res := s.run(t, "status", s.name, "--json")
	res.requireCode(t, 0)
	var status domain.WorkspaceStatus
	decodeJSONInto(t, res.stdout, &status)
	var hub *domain.WorktreeStatus
	for i := range status.Packages {
		if status.Packages[i].Name == "hub" {
			hub = &status.Packages[i]
		}
	}
	if hub == nil || len(hub.Members) != 2 || hub.Members[0].Subpath != "pkg_a" || hub.Members[1].Package != "pkg_b" {
		t.Fatalf("status must list the members of the hub: %+v", status.Packages)
	}
	if !hub.Members[0].Overrides.Exists || hub.Members[1].Overrides.Exists {
		t.Fatalf("pkg_a has an override file (it reaches solo_pkg), pkg_b has none: %+v", hub.Members)
	}
	if status.Status != "active" {
		t.Fatalf("workspace status = %s", status.Status)
	}

	tc := newFakeToolchain(t, 0)
	pub := runE2E(t, s.root, tc.env(s.home), "pubget", s.name, "--json")
	pub.requireCode(t, 0)
	var got domain.PubGetResult
	decodeJSONInto(t, pub.stdout, &got)
	if len(got.Packages) != 3 {
		t.Fatalf("pub get runs once per member plus the ordinary package: %+v", got.Packages)
	}
	calls := strings.Join(tc.calls(t), "\n")
	requireContains(t, "pub get calls", calls, "@ "+realPath(t, filepath.Join(s.hubWT(), "pkg_a")), "@ "+realPath(t, filepath.Join(s.hubWT(), "pkg_b")), "@ "+realPath(t, s.soloWT()))
	if strings.Contains(calls, "@ "+realPath(t, s.hubWT())+"\n") || strings.HasSuffix(calls, "@ "+realPath(t, s.hubWT())) {
		t.Fatalf("pub get must not run at the hub root, which has no pubspec.yaml:\n%s", calls)
	}
}

// --- S2.3: link-remote ---------------------------------------------------------------------

func TestLinkRemoteLinksSeveralMembersOfOneRepositoryWithOnePushEntry(t *testing.T) {
	for _, symlinked := range []bool{false, true} {
		name := "plain home"
		if symlinked {
			name = "home behind a symlink"
		}
		t.Run(name, func(t *testing.T) {
			s := newSubpathScenario(t, symlinked)
			s.create(t).requireCode(t, 0)
			for _, wt := range []string{s.rootWT(), s.hubWT(), s.soloWT()} {
				runGit(t, wt, "push", "-u", "origin", "HEAD")
			}
			originals := map[string]string{}
			for _, file := range []string{
				filepath.Join(s.rootWT(), "pubspec.yaml"), filepath.Join(s.hubWT(), "pkg_a", "pubspec.yaml"),
				filepath.Join(s.hubWT(), "pkg_b", "pubspec.yaml"), filepath.Join(s.soloWT(), "pubspec.yaml"),
			} {
				originals[file] = readFileT(t, file)
			}

			res := s.run(t, "link-remote", s.name, "--json")
			res.requireCode(t, 0)
			var out domain.LinkRemoteResult
			decodeJSONInto(t, res.stdout, &out)

			// One branch, one worktree, one push entry, several packages.
			hubPush := 0
			for _, step := range out.PushOrder {
				if step.Repo == "hub" {
					hubPush++
				}
			}
			if hubPush != 1 || len(out.PushOrder) != 3 || out.PushOrder[0].Repo != "solo" || out.PushOrder[1].Repo != "hub" || out.PushOrder[2].Repo != "root-app" {
				t.Fatalf("push_order must list solo, hub (once) and the root last: %+v", out.PushOrder)
			}
			hubBranches := 0
			for _, b := range out.Branches {
				if b.Repo == "hub" {
					hubBranches++
				}
			}
			if hubBranches != 1 {
				t.Fatalf("the hub branch is checked once: %+v", out.Branches)
			}
			rootRepo, ok := repoResult(out, "root-app")
			if !ok {
				t.Fatalf("root-app must be linked: %+v", out.Repos)
			}
			for _, pkg := range []string{"pkg_a", "pkg_b"} {
				entry := entryOf(t, out, "root-app", pkg)
				if entry.Repo != "hub" || entry.Path != pkg || entry.Ref != s.branch || entry.URL != s.hubOrigin {
					t.Fatalf("root entry for %s = %+v", pkg, entry)
				}
			}
			if len(rootRepo.Entries) != 3 {
				t.Fatalf("the root links pkg_a, pkg_b and solo_pkg: %+v", rootRepo.Entries)
			}
			// pkg_a, a member that reaches solo_pkg, gets a managed block of its own.
			var memberBlocks []domain.LinkRemoteRepo
			for _, r := range out.Repos {
				if r.Repo == "hub" {
					memberBlocks = append(memberBlocks, r)
				}
			}
			if len(memberBlocks) != 1 || memberBlocks[0].Package != "pkg_a" || memberBlocks[0].Pubspec != filepath.Join(s.hubWT(), "pkg_a", "pubspec.yaml") {
				t.Fatalf("only pkg_a needs a block in the hub: %+v", memberBlocks)
			}
			requireContains(t, "pkg_a pubspec", readFileT(t, filepath.Join(s.hubWT(), "pkg_a", "pubspec.yaml")), "# flutree:managed-begin "+s.name, "solo_pkg")
			if got := readFileT(t, filepath.Join(s.hubWT(), "pkg_b", "pubspec.yaml")); got != originals[filepath.Join(s.hubWT(), "pkg_b", "pubspec.yaml")] {
				t.Fatalf("pkg_b has nothing to link and stays untouched:\n%s", got)
			}
			rootPubspec := readFileT(t, filepath.Join(s.rootWT(), "pubspec.yaml"))
			requireContains(t, "root pubspec", rootPubspec, "path: pkg_a", "path: pkg_b", "ref: "+s.branch)
			if strings.Count(rootPubspec, "flutree:managed-begin") != 1 {
				t.Fatalf("one managed block in the root:\n%s", rootPubspec)
			}
			// A local pub get keeps resolving to the worktrees.
			requireContains(t, "root overrides", readFileT(t, filepath.Join(s.rootWT(), "pubspec_overrides.yaml")),
				"pkg_a:\n    path: ../../packages/hub/pkg_a", "pkg_b:\n    path: ../../packages/hub/pkg_b")
			requireContains(t, "pkg_a overrides", readFileT(t, filepath.Join(s.hubWT(), "pkg_a", "pubspec_overrides.yaml")), "solo_pkg:\n    path: ../../solo")

			// The workspace knows both blocks, and check-unlinked finds them.
			st := s.run(t, "status", s.name, "--json")
			st.requireCode(t, 0)
			var status domain.WorkspaceStatus
			decodeJSONInto(t, st.stdout, &status)
			if !status.Linked || len(status.LinkedFiles) != 2 {
				t.Fatalf("status must show the two linked files: %+v", status.LinkedFiles)
			}
			s.run(t, "check-unlinked", s.base()).requireCode(t, 1)

			// Idempotent, then a byte-identical round trip.
			s.run(t, "link-remote", s.name, "--json").requireCode(t, 0)
			unlink := s.run(t, "unlink-remote", s.name, "--json")
			unlink.requireCode(t, 0)
			for file, want := range originals {
				if got := readFileT(t, file); got != want {
					t.Fatalf("%s must be byte-identical after unlink-remote:\n%s", file, got)
				}
			}
			s.run(t, "check-unlinked", s.base()).requireCode(t, 0)
			// The overrides keep pointing at the worktrees after unlink.
			requireContains(t, "root overrides after unlink", readFileT(t, filepath.Join(s.rootWT(), "pubspec_overrides.yaml")),
				"pkg_a:\n    path: ../../packages/hub/pkg_a")
		})
	}
}

// --- MCP ------------------------------------------------------------------------------------

func TestMCPSubpathSelectionEndToEnd(t *testing.T) {
	s := newSubpathScenario(t, false)
	call := func(tool string, args map[string]any) map[string]any {
		return toolJSON(t, s.root, s.env, tool, args)
	}

	// Discovery lists one row per package of the hub, with the selector to pass.
	found := call("discover_repos", map[string]any{"scope": s.scope})
	selectors := map[string]bool{}
	for _, item := range asSlice(t, found["repos"]) {
		row := item.(map[string]any)
		if sel, ok := row["selector"].(string); ok {
			selectors[sel] = true
			if row["subpath"] == "" || row["repo_root"] != s.hub {
				t.Fatalf("a package row names its subpath and repo_root: %v", row)
			}
		}
	}
	if !selectors["hub:pkg_a"] || !selectors["hub:pkg_b"] || len(selectors) != 2 {
		t.Fatalf("discover_repos must list hub:pkg_a and hub:pkg_b: %v", found["repos"])
	}
	inspected := call("inspect_repo", map[string]any{"path": s.hub})
	if inspected["is_flutter"] != false || len(asSlice(t, inspected["packages"])) != 2 {
		t.Fatalf("inspect_repo must list the packages one level below a repository without a root pubspec.yaml: %v", inspected)
	}

	// A bare repository name is refused with the candidates, never guessed.
	res := callMCPTool(t, s.root, s.env, "plan_create", map[string]any{
		"name": s.name, "root_repo": "root-app", "base_branch": "main", "scope": s.scope,
		"packages": []string{"hub"}, "package_base": map[string]any{"hub": "main"},
	})
	if !res.IsError {
		t.Fatalf("a repository without a root pubspec.yaml needs a subpath: %s", res.text(t))
	}
	requireContains(t, "plan_create error", res.text(t), `"category":"input"`, "hub:pkg_a", "hub:pkg_b")

	args := map[string]any{
		"name": s.name, "root_repo": "root-app", "base_branch": "main", "scope": s.scope,
		"packages": []string{"hub:pkg_a"}, "package_base": map[string]any{"hub": "main"},
	}
	created := call("create_workspace", withConfirm(args))
	if created["created"] != true {
		t.Fatalf("create_workspace = %v", created)
	}
	requireStrings(t, "selected_packages", stringsOf(t, created["result"].(map[string]any)["selected_packages"]), []string{"pkg_a"})

	added := call("add_repo", map[string]any{
		"workspace_name": s.name, "scope": s.scope, "repos": []string{"hub:pkg_b"},
		"package_base": map[string]any{"hub": "main"}, "sync_policy": "never",
	})
	requireStrings(t, "added_packages", stringsOf(t, added["added_packages"]), []string{"hub:pkg_b"})
	requireStrings(t, "subpaths", stringsOf(t, s.record(t, s.name+"__pkg__hub")["subpaths"]), []string{"pkg_a", "pkg_b"})
	status := call("workspace_status", map[string]any{"name": s.name})
	packages := asSlice(t, status["packages"])
	if len(packages) != 1 || len(asSlice(t, packages[0].(map[string]any)["members"])) != 2 {
		t.Fatalf("workspace_status must list the members: %v", status["packages"])
	}
}

func withConfirm(args map[string]any) map[string]any {
	out := map[string]any{"confirm": true}
	for k, v := range args {
		out[k] = v
	}
	return out
}

func readFileT(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// --- regression: repositories with a root pubspec.yaml behave as before --------------------------

func TestRepositoriesWithARootPubspecKeepTheirPreviousBehavior(t *testing.T) {
	s := newLinkScenario(t)
	s.pushAll(t)

	// create (done by the scenario): the registry and the overrides keep their shape.
	b, err := os.ReadFile(filepath.Join(s.home, "Documents", "worktrees", ".worktrees_registry.json"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(b), "subpaths") {
		t.Fatalf("records of ordinary repositories must not gain subpaths:\n%s", b)
	}
	requireContains(t, "root overrides", readFileT(t, filepath.Join(s.wt["root-app"], "pubspec_overrides.yaml")),
		"pkg_a:\n    path: ../../packages/pkg-a", "pkg_hub:\n    path: ../../packages/pkg-hub")

	// status and list: no new keys.
	for _, args := range [][]string{{"status", s.name, "--json"}, {"list", "--json"}} {
		res := s.run(t, args...)
		res.requireCode(t, 0)
		for _, key := range []string{`"members"`, `"subpath`, `"added_packages"`} {
			if strings.Contains(res.stdout, key) {
				t.Fatalf("%v must not gain %s:\n%s", args, key, res.stdout)
			}
		}
	}

	// pubget runs once per repository, at its root.
	tc := newFakeToolchain(t, 0)
	pub := runE2E(t, s.root, tc.env(s.home), "pubget", s.name, "--json")
	pub.requireCode(t, 0)
	var got domain.PubGetResult
	decodeJSONInto(t, pub.stdout, &got)
	if len(got.Packages) != 3 || strings.Contains(pub.stdout, `"subpath"`) {
		t.Fatalf("pub get = %s", pub.stdout)
	}

	// link-remote: same document, round trip byte-identical.
	out := s.link(t)
	if strings.Contains(s.run(t, "link-remote", s.name, "--json", "--dry-run").stdout, `"subpath`) || out.RootRule != domain.RootRuleAll {
		t.Fatal("link-remote of ordinary repositories must keep its previous document")
	}
	s.run(t, "unlink-remote", s.name).requireCode(t, 0)
	s.requirePubspecsUnchanged(t, "after link and unlink")

	// add-repo of an ordinary repository keeps added_repos and gains no new key.
	extra := filepath.Join(s.scope, "extra")
	initRepoWithPackageName(t, extra, "extra_pkg")
	add := s.run(t, "add-repo", s.name, "--scope", s.scope, "--repo", "extra", "--package-base", "extra=main", "--sync-policy", "never", "--non-interactive", "--yes", "--json")
	add.requireCode(t, 0)
	var added domain.AddRepoResult
	decodeJSONInto(t, add.stdout, &added)
	requireStrings(t, "added_repos", added.AddedRepos, []string{"extra"})
	if strings.Contains(add.stdout, "added_packages") {
		t.Fatalf("add-repo of an ordinary repository must not gain added_packages:\n%s", add.stdout)
	}
	requireContains(t, "root overrides", readFileT(t, filepath.Join(s.wt["root-app"], "pubspec_overrides.yaml")), "extra_pkg:\n    path: ../../packages/extra")
}

// declareSiblingByGit rewrites pkg_a in the hub worktree so it reaches its
// same-repository sibling pkg_b by a git dependency (what its own CI resolves
// from the default branch) instead of a path dependency.
func (s *subpathScenario) declareSiblingByGit(t *testing.T) {
	t.Helper()
	writeFile(t, filepath.Join(s.hubWT(), "pkg_a", "pubspec.yaml"),
		"name: pkg_a\n"+subSDK+"\ndependencies:\n  pkg_b:\n    git:\n      url: "+s.hubOrigin+"\n      ref: main\n      path: pkg_b\n"+
			"  solo_pkg:\n    git:\n      url: "+s.soloOrigin+"\n      ref: main\n")
}

func TestLinkRemoteGivesAPackageAnOverrideForASameRepositorySiblingDeclaredByGit(t *testing.T) {
	s := newSubpathScenario(t, false)
	s.create(t).requireCode(t, 0)
	s.declareSiblingByGit(t)
	for _, wt := range []string{s.rootWT(), s.hubWT(), s.soloWT()} {
		runGit(t, wt, "push", "-u", "origin", "HEAD")
	}
	pkgA := filepath.Join(s.hubWT(), "pkg_a", "pubspec.yaml")
	original := readFileT(t, pkgA)

	for _, mode := range []string{"graph", "all"} {
		res := s.run(t, "link-remote", s.name, "--package-overrides", mode, "--dry-run", "--json")
		res.requireCode(t, 0)
		var out domain.LinkRemoteResult
		decodeJSONInto(t, res.stdout, &out)
		entry := entryOf(t, out, "hub", "pkg_b")
		if entry.Repo != "hub" || entry.Path != "pkg_b" || entry.Ref != s.branch || entry.URL != s.hubOrigin || entry.Reason != domain.LinkReasonDirect {
			t.Fatalf("%s: pkg_a must override pkg_b to the ticket branch of its own repository: %+v", mode, entry)
		}
	}

	s.run(t, "link-remote", s.name, "--json").requireCode(t, 0)
	requireContains(t, "pkg_a pubspec", readFileT(t, pkgA), "# flutree:managed-begin "+s.name, "ref: "+s.branch, "path: pkg_b")
	s.run(t, "unlink-remote", s.name, "--json").requireCode(t, 0)
	if got := readFileT(t, pkgA); got != original {
		t.Fatalf("pkg_a must be byte-identical after unlink-remote:\n%s", got)
	}
}

func TestLinkRemotePathSiblingInTheSameRepositoryStaysUntouched(t *testing.T) {
	s := newSubpathScenario(t, false)
	s.create(t).requireCode(t, 0)
	for _, wt := range []string{s.rootWT(), s.hubWT(), s.soloWT()} {
		runGit(t, wt, "push", "-u", "origin", "HEAD")
	}
	res := s.run(t, "link-remote", s.name, "--dry-run", "--json")
	res.requireCode(t, 0)
	var out domain.LinkRemoteResult
	decodeJSONInto(t, res.stdout, &out)
	for _, r := range out.Repos {
		if r.Repo != "hub" {
			continue
		}
		for _, e := range r.Entries {
			if e.Package == "pkg_b" {
				t.Fatalf("a path dependency inside the same repository already follows the branch: %+v", e)
			}
		}
	}
}

func TestLinkRemotePackageOverridesAllNeverLinksTheRootAppNorReportsAFalseCycle(t *testing.T) {
	s := newSubpathScenario(t, false)
	s.create(t).requireCode(t, 0)
	for _, wt := range []string{s.rootWT(), s.hubWT(), s.soloWT()} {
		runGit(t, wt, "push", "-u", "origin", "HEAD")
	}
	res := s.run(t, "link-remote", s.name, "--package-overrides", "all", "--dry-run", "--json")
	res.requireCode(t, 0)
	var out domain.LinkRemoteResult
	decodeJSONInto(t, res.stdout, &out)
	for _, r := range out.Repos {
		if r.Role == "root" {
			continue
		}
		for _, e := range r.Entries {
			if e.Package == "root_app" {
				t.Fatalf("a package never gets an override for the root application: %s -> %+v", r.Repo, e)
			}
		}
	}
	if len(out.Cycles) != 0 {
		t.Fatalf("no package depends on a sibling that depends on it back: %v", out.Cycles)
	}
}

func TestListCountsTheMembersOfAHubWorkspace(t *testing.T) {
	s := newSubpathScenario(t, false)
	s.create(t).requireCode(t, 0)
	res := s.run(t, "list", "--json")
	res.requireCode(t, 0)
	t.Log(res.stdout)
	var rows []map[string]any
	decodeJSONInto(t, res.stdout, &rows)
	if len(rows) != 1 {
		t.Fatalf("one workspace row: %v", rows)
	}
	// Repositories: the hub and solo (package_count keeps its documented meaning);
	// members: pkg_a, pkg_b and solo_pkg.
	if got := rows[0]["package_count"]; got != float64(2) {
		t.Errorf("package_count counts package repositories: %v", rows[0])
	}
	if got := rows[0]["member_count"]; got != float64(3) {
		t.Errorf("member_count counts the packages of every package repository: %v", rows[0])
	}
}
