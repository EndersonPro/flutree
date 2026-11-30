//go:build !windows

// Not built on Windows: uses the POSIX link-remote fixtures and path strings.

package integration_test

// Acceptance cases ADD-02, RMV-01 and RMV-02 (odd/tasks/acceptance-catalog.catalog.md,
// section 6): add-repo refreshes the managed blocks of a linked workspace, and
// remove-repo takes one repository out of a workspace. Scratch, HOME and PUB_CACHE
// live in t.TempDir() and git never prompts.

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func init() {
	// MCP-01: remove_repo is confirmation-gated; the table of
	// acceptance_lifecycle_test.go gets its fixture here.
	accMutatingTools["remove_repo"] = struct {
		gated  bool
		reason string
		setup  func(t *testing.T) accMCPCase
	}{gated: true, setup: func(t *testing.T) accMCPCase {
		s := newAccLinkScenario(t)
		s.pushAll(t)
		return accMCPCase{cwd: s.root, env: s.env, args: map[string]any{"name": s.name, "repo": "pkg-a"},
			roots: []string{s.home, s.scope}, repos: []string{s.root, filepath.Join(s.scope, "pkg-a")}}
	}}
}

// accRmvLinked is the link scenario with every branch pushed and the workspace linked.
func accRmvLinked(t *testing.T) *linkScenario {
	t.Helper()
	s := newAccLinkScenario(t)
	s.pushAll(t)
	s.link(t)
	return s
}

// accRmvUnlinked is the link scenario with every branch pushed and nothing linked.
func accRmvUnlinked(t *testing.T) *linkScenario {
	t.Helper()
	s := newAccLinkScenario(t)
	s.pushAll(t)
	return s
}

func accRmvObject(t *testing.T, text string) map[string]any {
	t.Helper()
	var out map[string]any
	if err := json.Unmarshal([]byte(text), &out); err != nil {
		t.Fatalf("not a JSON object: %v\n%s", err, text)
	}
	return out
}

func accRmvMap(t *testing.T, v any, what string) map[string]any {
	t.Helper()
	m, ok := v.(map[string]any)
	if !ok {
		t.Fatalf("%s is not an object: %#v", what, v)
	}
	return m
}

// accRmvLinkRefresh returns the link_refresh object of a result.
func accRmvLinkRefresh(t *testing.T, out map[string]any) map[string]any {
	t.Helper()
	return accRmvMap(t, out["link_refresh"], "link_refresh")
}

func accRmvStrings(v any) []string {
	var out []string
	items, _ := v.([]any)
	for _, item := range items {
		if s, ok := item.(string); ok {
			out = append(out, s)
		}
	}
	return out
}

func accRmvAnyContains(items []string, parts ...string) bool {
	for _, item := range items {
		ok := true
		for _, p := range parts {
			if !strings.Contains(item, p) {
				ok = false
			}
		}
		if ok {
			return true
		}
	}
	return false
}

// accRmvLinkedEntries lists the packages the link_refresh report names for repo.
func accRmvLinkedEntries(t *testing.T, lr map[string]any, repo string) []string {
	t.Helper()
	repos, _ := lr["repos"].([]any)
	var packages []string
	for _, r := range repos {
		m := accRmvMap(t, r, "link_refresh repo")
		if m["repo"] != repo {
			continue
		}
		entries, _ := m["entries"].([]any)
		for _, e := range entries {
			packages = append(packages, accRmvMap(t, e, "entry")["package"].(string))
		}
	}
	return packages
}

// accRmvBlock returns the managed block of a pubspec.yaml ("" without one).
func accRmvBlock(content string) string {
	begin := strings.Index(content, "# flutree:managed-begin")
	end := strings.Index(content, "# flutree:managed-end")
	if begin < 0 || end < begin {
		return ""
	}
	return content[begin : end+len("# flutree:managed-end")]
}

func accRmvRegistryNames(t *testing.T, home string) []string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(home, "Documents", "worktrees", ".worktrees_registry.json"))
	if err != nil {
		t.Fatal(err)
	}
	var doc struct {
		Records []struct {
			Name string `json:"name"`
		} `json:"records"`
	}
	if err := json.Unmarshal(b, &doc); err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, r := range doc.Records {
		names = append(names, r.Name)
	}
	return names
}

func accRmvHas(items []string, want string) bool {
	for _, item := range items {
		if item == want {
			return true
		}
	}
	return false
}

func accRmvContainer(s *linkScenario) string {
	return filepath.Join(s.home, "Documents", "worktrees", s.name)
}

// accRmvWorld is every file of the scenario plus the registry file, so a test can
// prove that nothing changed.
func accRmvWorld(t *testing.T, s *linkScenario) map[string]string {
	t.Helper()
	world := accLifeWorld(t, []string{s.home, s.scope}, []string{s.root})
	return world
}

// accRmvAddExtra creates one more repository in the scope and returns the add-repo
// arguments that attach it.
func accRmvAddExtra(t *testing.T, s *linkScenario, extra ...string) []string {
	t.Helper()
	initRepoWithPackageName(t, filepath.Join(s.scope, "extra"), "extra_pkg")
	args := []string{"add-repo", s.name, "--scope", s.scope, "--repo", "extra", "--package-base", "extra=main",
		"--sync-policy", "never", "--non-interactive", "--yes", "--json"}
	return append(args, extra...)
}

func accRmvBreakOrigin(t *testing.T, s *linkScenario, repo string) {
	t.Helper()
	runGit(t, s.wt[repo], "remote", "set-url", "origin", filepath.Join(t.TempDir(), "missing.git"))
}

// ------------------------------------------------------------------ ADD-02

func TestACC_ADD02_AddRepoOnALinkedWorkspaceRefreshesTheManagedBlocks(t *testing.T) {
	s := accRmvLinked(t)
	if strings.Contains(accRmvBlock(s.read(t, "root-app", "pubspec.yaml")), "extra_pkg") {
		t.Fatal("fixture: extra_pkg must not be linked yet")
	}
	res := s.run(t, accRmvAddExtra(t, s)...)
	res.requireCode(t, 0)
	out := accRmvObject(t, res.stdout)
	if got := accRmvStrings(out["added_repos"]); len(got) != 1 || got[0] != "extra" {
		t.Fatalf("added_repos = %v", got)
	}

	lr := accRmvLinkRefresh(t, out)
	if lr["applied"] != true || lr["error"] != nil {
		t.Fatalf("link_refresh = %v", lr)
	}
	if !accRmvHas(accRmvLinkedEntries(t, lr, "root-app"), "extra_pkg") {
		t.Errorf("link_refresh.repos must list the new override of the root: %v", lr)
	}
	if !accRmvAnyContains(accRmvStrings(lr["warnings"]), "extra", "not on origin") {
		t.Errorf("the new branch is not on origin: link_refresh.warnings must say so, got %v", lr["warnings"])
	}
	block := accRmvBlock(s.read(t, "root-app", "pubspec.yaml"))
	if !strings.Contains(block, "extra_pkg:") || !strings.Contains(block, "pkg_hub:") {
		t.Errorf("the root block must hold the new package and keep the others:\n%s", block)
	}
	if !strings.Contains(s.read(t, "root-app", "pubspec_overrides.yaml"), "extra_pkg:") {
		t.Error("pubspec_overrides.yaml of the root must point extra_pkg at its worktree")
	}
	// The pubspec.yaml of every repository stays what link-remote wrote, outside the block.
	if err := exec1(t, s, "check-unlinked", s.wt["root-app"]); err == 0 {
		t.Error("the workspace is still linked")
	}
}

// exec1 runs a flutree command from the root and returns its exit code.
func exec1(t *testing.T, s *linkScenario, args ...string) int {
	t.Helper()
	return s.run(t, args...).code
}

func TestACC_ADD02_NoRelinkLeavesTheManagedBlocksAlone(t *testing.T) {
	s := accRmvLinked(t)
	before := s.read(t, "root-app", "pubspec.yaml")
	res := s.run(t, accRmvAddExtra(t, s, "--no-relink")...)
	res.requireCode(t, 0)
	out := accRmvObject(t, res.stdout)
	if got := accRmvStrings(out["added_repos"]); len(got) != 1 || got[0] != "extra" {
		t.Fatalf("added_repos = %v", got)
	}
	if lr := accRmvLinkRefresh(t, out); lr["applied"] != false {
		t.Errorf("--no-relink: link_refresh.applied must be false, got %v", lr)
	} else if !accRmvAnyContains(accRmvStrings(lr["warnings"]), "link-remote") {
		t.Errorf("--no-relink must tell the user to run link-remote: %v", lr["warnings"])
	}
	if after := s.read(t, "root-app", "pubspec.yaml"); after != before {
		t.Errorf("--no-relink must not touch the managed block\n--- before\n%s\n--- after\n%s", before, after)
	}
}

func TestACC_ADD02_RelinkFailureKeepsTheAddAndExitsOne(t *testing.T) {
	s := accRmvLinked(t)
	accRmvBreakOrigin(t, s, "pkg-a") // the relink asks every origin which branches exist
	res := s.run(t, accRmvAddExtra(t, s)...)
	res.requireCode(t, 1)
	out := accRmvObject(t, res.stdout)
	if got := accRmvStrings(out["added_repos"]); len(got) != 1 || got[0] != "extra" {
		t.Fatalf("the add is kept and reported: added_repos = %v", got)
	}
	lr := accRmvLinkRefresh(t, out)
	if msg, _ := lr["error"].(string); msg == "" || lr["applied"] != false {
		t.Errorf("link_refresh must carry the error: %v", lr)
	}
	if !exists(filepath.Join(accRmvContainer(s), "packages", "extra")) || !accRmvHas(accRmvRegistryNames(t, s.home), s.name+"__pkg__extra") {
		t.Error("the new worktree and its registry entry must stay")
	}
	if res.stderr == "" {
		t.Error("the failure must be reported on stderr")
	}
}

func TestACC_ADD02_AddRepoOnAnUnlinkedWorkspaceIsUnchanged(t *testing.T) {
	s := accRmvUnlinked(t)
	res := s.run(t, accRmvAddExtra(t, s)...)
	res.requireCode(t, 0)
	out := accRmvObject(t, res.stdout)
	if _, present := out["link_refresh"]; present {
		t.Errorf("an unlinked workspace has no link_refresh: %v", out["link_refresh"])
	}
	s.requirePubspecsUnchanged(t, "add-repo on an unlinked workspace")
	for repo := range s.wt {
		if accRmvBlock(s.read(t, repo, "pubspec.yaml")) != "" {
			t.Errorf("%s: add-repo must never link an unlinked workspace", repo)
		}
	}
	if got := accRmvStrings(out["added_repos"]); len(got) != 1 || got[0] != "extra" {
		t.Fatalf("added_repos = %v", got)
	}
}

// ------------------------------------------------------------------ RMV-01

func TestACC_RMV01_RemovesAPackageFromAnUnlinkedWorkspace(t *testing.T) {
	s := accRmvUnlinked(t)
	res := s.run(t, "remove-repo", s.name, "--repo", "pkg-a", "--yes", "--json")
	res.requireCode(t, 0)
	out := accRmvObject(t, res.stdout)
	if out["schema"] != "flutree.remove_repo/v1" || out["removed"] != true || out["dry_run"] != false || out["partial"] == true {
		t.Fatalf("result = %v", out)
	}
	if out["branch"] != s.branch || out["branch_command"] != "git branch -d "+s.branch {
		t.Errorf("the branch is kept and its delete command printed: branch=%v command=%v", out["branch"], out["branch_command"])
	}
	if _, present := out["link_refresh"]; present {
		t.Errorf("an unlinked workspace has no link_refresh: %v", out["link_refresh"])
	}

	if exists(s.wt["pkg-a"]) {
		t.Error("the worktree folder must be gone")
	}
	if strings.Contains(runGit(t, filepath.Join(s.scope, "pkg-a"), "worktree", "list"), s.wt["pkg-a"]) {
		t.Error("git must not list the removed worktree")
	}
	if strings.TrimSpace(runGit(t, filepath.Join(s.scope, "pkg-a"), "branch", "--list", s.branch)) == "" {
		t.Error("the branch must be kept")
	}
	names := accRmvRegistryNames(t, s.home)
	if accRmvHas(names, s.name+"__pkg__pkg-a") || !accRmvHas(names, s.name) || !accRmvHas(names, s.name+"__pkg__pkg-hub") {
		t.Errorf("registry = %v", names)
	}
	if overrides := s.read(t, "root-app", "pubspec_overrides.yaml"); strings.Contains(overrides, "pkg_a:") || !strings.Contains(overrides, "pkg_hub:") {
		t.Errorf("the root overrides must drop pkg_a and keep the others:\n%s", overrides)
	}
	if exists(filepath.Join(s.wt["pkg-hub"], "pubspec_overrides.yaml")) {
		t.Errorf("pkg-hub only overrode pkg_a: its override file must be gone, not stale:\n%s", s.read(t, "pkg-hub", "pubspec_overrides.yaml"))
	}
	codeWorkspace := readFileT(t, filepath.Join(accRmvContainer(s), s.name+".code-workspace"))
	if strings.Contains(codeWorkspace, "pkg-a") || !strings.Contains(codeWorkspace, "pkg-hub") {
		t.Errorf(".code-workspace must drop the removed folder only:\n%s", codeWorkspace)
	}
	// pkg_hub still declares pkg_a: a warning, never a block.
	if !accRmvAnyContains(accRmvStrings(out["warnings"]), "pkg_hub", "pkg_a") {
		t.Errorf("warnings must name the package that still depends on pkg_a: %v", out["warnings"])
	}
	if out["agent_dir"] == nil || out["container_path"] == nil {
		t.Errorf("the result must say where the workspace is: %v", out)
	}
}

func TestACC_RMV01_RemovesAPackageOfALinkedWorkspaceAndRefreshesTheBlocks(t *testing.T) {
	s := accRmvLinked(t)
	if !strings.Contains(accRmvBlock(s.read(t, "root-app", "pubspec.yaml")), "pkg_hub:") {
		t.Fatal("fixture: the root block must link pkg_hub")
	}
	// pkg-hub holds a managed block: that is flutree's change, not the user's work.
	res := s.run(t, "remove-repo", s.name, "--repo", "pkg-hub", "--yes", "--json")
	res.requireCode(t, 0)
	out := accRmvObject(t, res.stdout)
	if out["removed"] != true || out["partial"] == true {
		t.Fatalf("result = %v", out)
	}
	lr := accRmvLinkRefresh(t, out)
	if lr["applied"] != true || lr["error"] != nil {
		t.Fatalf("link_refresh = %v", lr)
	}
	if got := accRmvLinkedEntries(t, lr, "root-app"); accRmvHas(got, "pkg_hub") || !accRmvHas(got, "pkg_a") {
		t.Errorf("link_refresh entries of the root = %v", got)
	}
	block := accRmvBlock(s.read(t, "root-app", "pubspec.yaml"))
	if strings.Contains(block, "pkg_hub:") || !strings.Contains(block, "pkg_a:") {
		t.Errorf("the root block must drop the removed package and keep the others:\n%s", block)
	}
	if overrides := s.read(t, "root-app", "pubspec_overrides.yaml"); strings.Contains(overrides, "pkg_hub:") {
		t.Errorf("the root overrides must drop pkg_hub:\n%s", overrides)
	}
	if exists(s.wt["pkg-hub"]) {
		t.Error("the worktree folder must be gone")
	}
	if !accRmvAnyContains(accRmvStrings(out["warnings"]), "root_app", "pkg_hub") {
		t.Errorf("warnings must name the package that still depends on pkg_hub: %v", out["warnings"])
	}
	// The workspace is still linked for the remaining repositories.
	if exec1(t, s, "check-unlinked", s.wt["root-app"]) == 0 {
		t.Error("the root must stay linked")
	}
}

func TestACC_RMV01_NoRelinkKeepsTheBlocksAndSaysSo(t *testing.T) {
	s := accRmvLinked(t)
	before := s.read(t, "root-app", "pubspec.yaml")
	res := s.run(t, "remove-repo", s.name, "--repo", "pkg-a", "--yes", "--no-relink", "--json")
	res.requireCode(t, 0)
	out := accRmvObject(t, res.stdout)
	lr := accRmvLinkRefresh(t, out)
	if lr["applied"] != false || !accRmvAnyContains(accRmvStrings(lr["warnings"]), "link-remote") {
		t.Errorf("link_refresh = %v", lr)
	}
	if after := s.read(t, "root-app", "pubspec.yaml"); after != before {
		t.Errorf("--no-relink must not touch the managed block\n--- before\n%s\n--- after\n%s", before, after)
	}
	if exists(s.wt["pkg-a"]) {
		t.Error("the worktree must still be removed")
	}
}

func TestACC_RMV01_RelinkFailureIsAPartialReportAndExitsOne(t *testing.T) {
	s := accRmvLinked(t)
	accRmvBreakOrigin(t, s, "mono")
	res := s.run(t, "remove-repo", s.name, "--repo", "pkg-a", "--yes", "--json")
	res.requireCode(t, 1)
	out := accRmvObject(t, res.stdout)
	if out["removed"] != true || out["partial"] != true {
		t.Fatalf("the removal is done and the report is partial: %v", out)
	}
	if lr := accRmvLinkRefresh(t, out); lr["error"] == nil || lr["applied"] != false {
		t.Errorf("link_refresh must carry the error: %v", lr)
	}
	if exists(s.wt["pkg-a"]) || accRmvHas(accRmvRegistryNames(t, s.home), s.name+"__pkg__pkg-a") {
		t.Error("the removal itself is kept")
	}
}

func TestACC_RMV01_RemovingTheLastPackageUnlinksTheRoot(t *testing.T) {
	s := accRmvLinked(t)
	for _, repo := range []string{"pkg-hub", "pkg-a", "mono"} {
		s.run(t, "remove-repo", s.name, "--repo", repo, "--yes", "--json").requireCode(t, 0)
	}
	if block := accRmvBlock(s.read(t, "root-app", "pubspec.yaml")); block != "" {
		t.Errorf("a root without packages has nothing to link:\n%s", block)
	}
	if got := s.read(t, "root-app", "pubspec.yaml"); got != s.pubspec["root-app"] {
		t.Errorf("the root pubspec.yaml must be byte-identical again\n--- want\n%s\n--- got\n%s", s.pubspec["root-app"], got)
	}
	if exists(filepath.Join(s.wt["root-app"], "pubspec_overrides.yaml")) {
		t.Errorf("a root without packages needs no override file, found:\n%s", s.read(t, "root-app", "pubspec_overrides.yaml"))
	}
}

func TestACC_RMV01_RemovingTheLastPackageKeepsAnOverridesFileThatCarriesUserEntries(t *testing.T) {
	s := accRmvUnlinked(t)
	file := filepath.Join(s.wt["root-app"], "pubspec_overrides.yaml")
	userEntry := "dependency_overrides:\n  user_pkg:\n    path: ../somewhere_else\n"
	writeFile(t, file, userEntry)
	for _, repo := range []string{"pkg-hub", "pkg-a", "mono"} {
		s.run(t, "remove-repo", s.name, "--repo", repo, "--yes", "--json").requireCode(t, 0)
	}
	if got := readFileT(t, file); !strings.Contains(got, "user_pkg:") || !strings.Contains(got, "../somewhere_else") {
		t.Errorf("an override file with user entries must stay:\n%s", got)
	}
}

func TestACC_RMV01_RefusesDirtyOrUnpushedWorkUnlessForced(t *testing.T) {
	atRisk := func(t *testing.T, res e2eResult) map[string]any {
		t.Helper()
		env := accRmvObject(t, res.stderr)
		details := accRmvMap(t, accRmvMap(t, env["error"], "error")["details"], "error.details")
		list, _ := details["at_risk"].([]any)
		if len(list) != 1 {
			t.Fatalf("details.at_risk = %v", details["at_risk"])
		}
		return accRmvMap(t, list[0], "at_risk[0]")
	}

	t.Run("dirty", func(t *testing.T) {
		s := accRmvUnlinked(t)
		writeFile(t, filepath.Join(s.wt["pkg-a"], "scratch.txt"), "unsaved work\n")
		before := accRmvWorld(t, s)
		res := s.run(t, "remove-repo", s.name, "--repo", "pkg-a", "--yes", "--json")
		res.requireCode(t, 1)
		risk := atRisk(t, res)
		if !accRmvAnyContains(accRmvStrings(risk["dirty_files"]), "scratch.txt") || risk["dirty_count"] != float64(1) {
			t.Errorf("at_risk = %v", risk)
		}
		accLifeRequireSameWorld(t, "refused removal", before, accRmvWorld(t, s))

		res = s.run(t, "remove-repo", s.name, "--repo", "pkg-a", "--yes", "--force", "--json")
		res.requireCode(t, 0)
		out := accRmvObject(t, res.stdout)
		forced, _ := out["at_risk"].([]any)
		if out["removed"] != true || len(forced) != 1 || !accRmvAnyContains(accRmvStrings(accRmvMap(t, forced[0], "at_risk[0]")["dirty_files"]), "scratch.txt") {
			t.Errorf("--force must list what is lost: %v", out)
		}
		if exists(s.wt["pkg-a"]) {
			t.Error("--force removes the worktree")
		}
	})

	t.Run("unpushed", func(t *testing.T) {
		s := accRmvUnlinked(t)
		writeFile(t, filepath.Join(s.wt["pkg-a"], "feature.txt"), "a commit that is on no remote\n")
		runGit(t, s.wt["pkg-a"], "add", "feature.txt")
		runGit(t, s.wt["pkg-a"], "commit", "-m", "unpushed work")
		before := accRmvWorld(t, s)
		res := s.run(t, "remove-repo", s.name, "--repo", "pkg-a", "--yes", "--json")
		res.requireCode(t, 1)
		if risk := atRisk(t, res); risk["unpushed_commits"] != float64(1) {
			t.Errorf("at_risk = %v", risk)
		}
		accLifeRequireSameWorld(t, "refused removal", before, accRmvWorld(t, s))

		s.run(t, "remove-repo", s.name, "--repo", "pkg-a", "--yes", "--force", "--json").requireCode(t, 0)
		if got := strings.TrimSpace(runGit(t, filepath.Join(s.scope, "pkg-a"), "log", "-1", "--format=%s", s.branch)); got != "unpushed work" {
			t.Errorf("the commits stay on the kept branch, last subject = %q", got)
		}
	})
}

func TestACC_RMV01_DryRunAndMissingConfirmationChangeNothing(t *testing.T) {
	s := accRmvLinked(t)
	before := accRmvWorld(t, s)

	res := s.run(t, "remove-repo", s.name, "--repo", "pkg-a", "--dry-run", "--json")
	res.requireCode(t, 0)
	out := accRmvObject(t, res.stdout)
	if out["dry_run"] != true || out["removed"] != false || out["path"] != s.wt["pkg-a"] || out["branch"] != s.branch {
		t.Errorf("dry run result = %v", out)
	}
	accLifeRequireSameWorld(t, "dry run", before, accRmvWorld(t, s))

	// No terminal and no --yes: nothing to answer the confirmation.
	res = s.run(t, "remove-repo", s.name, "--repo", "pkg-a", "--json")
	res.requireCode(t, 2)
	accLifeRequireSameWorld(t, "no confirmation", before, accRmvWorld(t, s))
}

func TestACC_RMV01_RemovesAWholeRepositoryWithPackagesInSubfolders(t *testing.T) {
	s := newSubpathScenario(t, false)
	s.create(t).requireCode(t, 0)

	res := s.run(t, "remove-repo", s.name, "--repo", "hub", "--yes", "--json")
	res.requireCode(t, 0)
	out := accRmvObject(t, res.stdout)
	if out["removed"] != true {
		t.Fatalf("result = %v", out)
	}
	if exists(s.hubWT()) || worktreeCount(t, s.hub) != 1 {
		t.Errorf("the worktree of the hub must be gone:\n%s", runGit(t, s.hub, "worktree", "list"))
	}
	if overrides := readFileT(t, filepath.Join(s.rootWT(), "pubspec_overrides.yaml")); strings.Contains(overrides, "pkg_a:") || strings.Contains(overrides, "pkg_b:") {
		t.Errorf("the root overrides must drop every member of the hub:\n%s", overrides)
	}
	if !exists(s.soloWT()) {
		t.Error("the other packages stay")
	}
}

// ------------------------------------------------------------------ RMV-02

func TestACC_RMV02_TheRootCannotBeRemoved(t *testing.T) {
	s := accRmvLinked(t)
	before := accRmvWorld(t, s)
	for _, selector := range []string{"root-app", "root_app", s.root} {
		res := s.run(t, "remove-repo", s.name, "--repo", selector, "--yes", "--json")
		res.requireCode(t, 2)
		for _, want := range []string{"root", "flutree complete " + s.name} {
			if !strings.Contains(res.stderr, want) {
				t.Errorf("--repo %s: the refusal must say %q:\n%s", selector, want, res.stderr)
			}
		}
		accLifeRequireSameWorld(t, "root refused ("+selector+")", before, accRmvWorld(t, s))
	}
}

func TestACC_RMV02_UnknownSelectorAndSubpathMembersAreRefused(t *testing.T) {
	t.Run("unknown selector lists the candidates", func(t *testing.T) {
		s := accRmvUnlinked(t)
		before := accRmvWorld(t, s)
		res := s.run(t, "remove-repo", s.name, "--repo", "ghost", "--yes", "--json")
		res.requireCode(t, 2)
		if !strings.Contains(res.stderr, "pkg-a") || !strings.Contains(res.stderr, "pkg-hub") {
			t.Errorf("the error must list the packages of the workspace:\n%s", res.stderr)
		}
		accLifeRequireSameWorld(t, "unknown selector", before, accRmvWorld(t, s))
	})

	t.Run("a member of a multi-package repository", func(t *testing.T) {
		s := newSubpathScenario(t, false)
		s.create(t).requireCode(t, 0)
		res := s.run(t, "remove-repo", s.name, "--repo", "hub:pkg_a", "--yes", "--json")
		res.requireCode(t, 2)
		if !strings.Contains(res.stderr, "hub") {
			t.Errorf("the hint must point to removing the whole repository:\n%s", res.stderr)
		}
		if !exists(s.hubWT()) {
			t.Error("nothing is removed")
		}
	})
}

// ------------------------------------------------------------------ MCP

func TestACC_RMV01_MCPRemoveRepoNeedsConfirmAndHonoursDryRunAndRelink(t *testing.T) {
	s := accRmvLinked(t)
	c := startMCPClient(t, s.root, s.env, false, nil)
	accLifeWarmUp(c)

	if tool, ok := accToolList(t, c)["remove_repo"]; !ok || tool.readOnly || !tool.hasConfirm {
		t.Fatalf("tools/list must offer remove_repo with a confirm argument: %+v ok=%v", tool, ok)
	}

	before := accRmvWorld(t, s)
	isErr, out := c.callTool("remove_repo", map[string]any{"name": s.name, "repo": "pkg-a"})
	if isErr || out["needs_user_input"] != true {
		t.Fatalf("without confirm the tool asks: err=%v %v", isErr, out)
	}
	accLifeRequireSameWorld(t, "no confirm", before, accRmvWorld(t, s))

	isErr, out = c.callTool("remove_repo", map[string]any{"name": s.name, "repo": "pkg-a", "dry_run": true})
	if isErr || out["dry_run"] != true || out["removed"] != false {
		t.Fatalf("a dry run needs no confirmation: err=%v %v", isErr, out)
	}
	accLifeRequireSameWorld(t, "dry run", before, accRmvWorld(t, s))

	isErr, out = c.callTool("remove_repo", map[string]any{"name": s.name, "repo": "pkg-a", "confirm": true, "relink": false})
	if isErr || out["removed"] != true {
		t.Fatalf("confirm=true removes: err=%v %v", isErr, out)
	}
	if lr := accRmvLinkRefresh(t, out); lr["applied"] != false {
		t.Errorf("relink=false: link_refresh = %v", lr)
	}
	if exists(s.wt["pkg-a"]) {
		t.Error("the worktree must be gone")
	}
	if !strings.Contains(accRmvBlock(s.read(t, "root-app", "pubspec.yaml")), "pkg_a:") {
		t.Error("relink=false keeps the managed block as it was")
	}
}

func TestACC_ADD02_MCPAddRepoRelinksUnlessAskedNotTo(t *testing.T) {
	s := accRmvLinked(t)
	initRepoWithPackageName(t, filepath.Join(s.scope, "extra"), "extra_pkg")
	initRepoWithPackageName(t, filepath.Join(s.scope, "extra2"), "extra2_pkg")
	c := startMCPClient(t, s.root, s.env, false, nil)
	accLifeWarmUp(c)

	args := func(repo string, more map[string]any) map[string]any {
		m := map[string]any{"workspace_name": s.name, "repos": []string{repo}, "scope": s.scope,
			"package_base": map[string]string{repo: "main"}, "sync_policy": "never"}
		for k, v := range more {
			m[k] = v
		}
		return m
	}
	isErr, out := c.callTool("add_repo", args("extra", nil))
	if isErr {
		t.Fatalf("add_repo failed: %v", out)
	}
	if lr := accRmvLinkRefresh(t, out); lr["applied"] != true || !accRmvHas(accRmvLinkedEntries(t, lr, "root-app"), "extra_pkg") {
		t.Errorf("link_refresh = %v", lr)
	}
	isErr, out = c.callTool("add_repo", args("extra2", map[string]any{"relink": false}))
	if isErr {
		t.Fatalf("add_repo failed: %v", out)
	}
	if lr := accRmvLinkRefresh(t, out); lr["applied"] != false {
		t.Errorf("relink=false: link_refresh = %v", lr)
	}
	if strings.Contains(accRmvBlock(s.read(t, "root-app", "pubspec.yaml")), "extra2_pkg:") {
		t.Error("relink=false must not link the new package")
	}
}

// ------------------------------------------------------------------ E2E-06

// E2E-06: while the workspace is linked, add one package (ADD-02) and remove
// another (RMV-01); the managed blocks follow both changes and the workspace
// can still be unlinked cleanly afterwards.
func TestACC_E2E06_AddOnePackageAndRemoveAnotherWhileLinked(t *testing.T) {
	s := accRmvLinked(t)

	res := s.run(t, accRmvAddExtra(t, s)...)
	res.requireCode(t, 0)
	if lr := accRmvLinkRefresh(t, accRmvObject(t, res.stdout)); lr["applied"] != true || lr["error"] != nil {
		t.Fatalf("add-repo link_refresh = %v", lr)
	}
	block := accRmvBlock(s.read(t, "root-app", "pubspec.yaml"))
	if !strings.Contains(block, "extra_pkg:") || !strings.Contains(block, "pkg_hub:") {
		t.Fatalf("after the add the root block holds the new package and the old ones:\n%s", block)
	}

	res = s.run(t, "remove-repo", s.name, "--repo", "pkg-hub", "--yes", "--json")
	res.requireCode(t, 0)
	out := accRmvObject(t, res.stdout)
	if out["removed"] != true || out["partial"] == true {
		t.Fatalf("remove-repo result = %v", out)
	}
	if lr := accRmvLinkRefresh(t, out); lr["applied"] != true || lr["error"] != nil {
		t.Fatalf("remove-repo link_refresh = %v", lr)
	}

	block = accRmvBlock(s.read(t, "root-app", "pubspec.yaml"))
	if strings.Contains(block, "pkg_hub:") || !strings.Contains(block, "extra_pkg:") || !strings.Contains(block, "pkg_a:") {
		t.Errorf("the root block must keep the added package, drop the removed one and keep the rest:\n%s", block)
	}
	overrides := s.read(t, "root-app", "pubspec_overrides.yaml")
	if strings.Contains(overrides, "pkg_hub:") || !strings.Contains(overrides, "extra_pkg:") {
		t.Errorf("pubspec_overrides.yaml must follow both changes:\n%s", overrides)
	}
	names := accRmvRegistryNames(t, s.home)
	if accRmvHas(names, s.name+"__pkg__pkg-hub") || !accRmvHas(names, s.name+"__pkg__extra") {
		t.Errorf("registry must hold the added package and not the removed one: %v", names)
	}
	if exists(s.wt["pkg-hub"]) || !exists(filepath.Join(accRmvContainer(s), "packages", "extra")) {
		t.Error("worktree folders must follow the registry")
	}
	if exec1(t, s, "check-unlinked", s.wt["root-app"]) == 0 {
		t.Error("the root must stay linked")
	}

	// Unlinking restores every pubspec.yaml: the journey leaves no block behind.
	s.run(t, "unlink-remote", s.name).requireCode(t, 0)
	if code := exec1(t, s, "check-unlinked", s.wt["root-app"]); code != 0 {
		t.Errorf("after unlink-remote no block may remain, check-unlinked exit %d", code)
	}
}
