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
		"--sync-policy", "never", "--non-interactive", "--json"}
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
