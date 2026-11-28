//go:build !windows

// Not built on Windows: uses symlinks and the PTY-free helpers of the cleanup suite.

package integration_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// These tests pin G2 (make cleanup complete and consistent): prune --all and
// --stale-days 0, one removal routine for missing legacy entries, unregistered
// folders under the workspaces root, unverifiable loss and the doctor --fix
// worktree prune. Origins are local bare repos; every test owns its HOME.

func worktreesRoot(home string) string { return filepath.Join(home, "Documents", "worktrees") }

// appendRegistryRecord adds a record to the registry file of home.
func appendRegistryRecord(t *testing.T, home string, rec map[string]any) {
	t.Helper()
	raw, err := os.ReadFile(registryPath(home))
	if err != nil {
		t.Fatal(err)
	}
	var doc map[string]any
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatal(err)
	}
	doc["records"] = append(doc["records"].([]any), rec)
	out, _ := json.MarshalIndent(doc, "", "  ")
	if err := os.WriteFile(registryPath(home), out, 0o644); err != nil {
		t.Fatal(err)
	}
}

// legacyMissingEntry registers a worktree that is NOT at <container>/root/<repo>
// (a legacy layout), then deletes its folder by hand: the registry entry and
// git's worktree metadata stay behind.
func legacyMissingEntry(t *testing.T, home, repo, name string) (path string) {
	t.Helper()
	path = filepath.Join(worktreesRoot(home), name, "app-"+name)
	branch := "feature/" + name
	runGit(t, repo, "worktree", "add", "-b", branch, path, "main")
	appendRegistryRecord(t, home, map[string]any{
		"name": name, "branch": branch, "path": path, "repo_root": repo,
		"created_at": "2025-01-01T00:00:00Z", "status": "active", "base_branch": "main",
	})
	if err := os.RemoveAll(path); err != nil {
		t.Fatal(err)
	}
	return path
}

func worktreeListed(t *testing.T, repo, path string) bool {
	t.Helper()
	return strings.Contains(runGit(t, repo, "worktree", "list", "--porcelain"), filepath.Base(path))
}

// ── G2.2: one removal routine for missing and legacy entries ──────────────────

// Reproduces the error reported on 2.2.0: prune failed on a legacy entry whose
// folder no longer existed with "Cannot determine worktree container for root
// completion. (Expected root worktree path in '<container>/root/<repository>'.)".
func TestPruneRemovesALegacyMissingEntryWithoutTheRootLayout(t *testing.T) {
	home := t.TempDir()
	keeper := newPruneWS(t, home, "keeper")
	legacy := legacyMissingEntry(t, home, keeper.repo, "legacy-one")
	if !worktreeListed(t, keeper.repo, legacy) {
		t.Fatal("setup: git must still list the legacy worktree")
	}

	res, doc := pruneJSON(t, home, "--yes")
	res.requireCode(t, 0)
	if got := removedStatus(t, doc, "legacy-one"); got != "removed" {
		t.Fatalf("the legacy missing entry must be removed, got %q: %v", got, doc["removed"])
	}
	if strings.Contains(res.stdout, "Cannot determine worktree container") {
		t.Errorf("the layout error must be gone:\n%s", res.stdout)
	}
	b, _ := os.ReadFile(registryPath(home))
	if strings.Contains(string(b), `"name": "legacy-one"`) {
		t.Error("the registry entry must be removed")
	}
	if worktreeListed(t, keeper.repo, legacy) {
		t.Error("the git worktree metadata must be removed in the source repository")
	}
	if !keeper.registered(t) || !exists(keeper.wt) {
		t.Error("prune must not touch the healthy workspace")
	}
}

func TestCompleteRemovesALegacyMissingEntryLikeDoctorFixDoes(t *testing.T) {
	home := t.TempDir()
	keeper := newPruneWS(t, home, "keeper")
	legacy := legacyMissingEntry(t, home, keeper.repo, "legacy-two")

	runE2E(t, t.TempDir(), testEnv(home), "complete", "legacy-two", "--yes", "--non-interactive").requireCode(t, 0)
	b, _ := os.ReadFile(registryPath(home))
	if strings.Contains(string(b), `"name": "legacy-two"`) || worktreeListed(t, keeper.repo, legacy) {
		t.Errorf("complete must drop the entry and the git metadata:\n%s", b)
	}

	// doctor --fix keeps doing the same for the same kind of entry.
	legacy = legacyMissingEntry(t, home, keeper.repo, "legacy-three")
	runE2E(t, t.TempDir(), testEnv(home), "doctor", "--fix", "--yes", "--json").requireCode(t, 0)
	b, _ = os.ReadFile(registryPath(home))
	if strings.Contains(string(b), `"name": "legacy-three"`) || worktreeListed(t, keeper.repo, legacy) {
		t.Errorf("doctor --fix must drop the entry and the git metadata:\n%s", b)
	}
}

func TestCompleteStillRefusesALegacyLayoutWhoseFolderExists(t *testing.T) {
	home := t.TempDir()
	keeper := newPruneWS(t, home, "keeper")
	path := filepath.Join(worktreesRoot(home), "legacy-live", "app-legacy")
	runGit(t, keeper.repo, "worktree", "add", "-b", "feature/legacy-live", path, "main")
	appendRegistryRecord(t, home, map[string]any{
		"name": "legacy-live", "branch": "feature/legacy-live", "path": path, "repo_root": keeper.repo,
		"created_at": "2025-01-01T00:00:00Z", "status": "active", "base_branch": "main",
	})
	res := runE2E(t, t.TempDir(), testEnv(home), "complete", "legacy-live", "--yes", "--non-interactive")
	if res.code == 0 || !strings.Contains(res.stderr+res.stdout, "Cannot determine worktree container") || !exists(path) {
		t.Fatalf("an existing folder at an unknown layout must still be refused (code %d):\n%s%s", res.code, res.stdout, res.stderr)
	}
}

// ── G2.1: --all and --stale-days 0 ────────────────────────────────────────────

func TestPruneAllSelectsEveryWorkspaceAndStillNeedsYes(t *testing.T) {
	home := t.TempDir()
	done := newPruneWS(t, home, "done")
	done.merge(t)
	wip := newPruneWS(t, home, "wip")
	wip.commitWork(t)
	wip.makeDirty(t)

	res, doc := pruneJSON(t, home, "--all")
	res.requireCode(t, 0)
	if doc["dry_run"] != true || !exists(done.wt) || !exists(wip.wt) {
		t.Fatalf("--all without --yes must only report: %v", doc["dry_run"])
	}
	for _, name := range []string{"done", "wip"} {
		if c := pruneCandidate(t, doc, name); c == nil || c["selected"] != true {
			t.Errorf("--all must select %s: %v", name, c)
		}
	}
	c := pruneCandidate(t, doc, "wip")
	loss := asMap(t, c["would_lose"])
	if intField(t, loss, "uncommitted_files") != 1 || intField(t, loss, "unmerged_commits") != 1 {
		t.Errorf("--all must still show what would be lost: %v", loss)
	}

	res, doc = pruneJSON(t, home, "--all", "--yes")
	res.requireCode(t, 0)
	if removedStatus(t, doc, "done") != "removed" || removedStatus(t, doc, "wip") != "removed" {
		t.Fatalf("--all --yes must remove every workspace: %v", doc["removed"])
	}
	if exists(done.wt) || exists(wip.wt) || done.registered(t) || wip.registered(t) {
		t.Error("both workspaces must be gone")
	}
	if !wip.branchExists(t) {
		t.Error("branches are never deleted")
	}
}

func TestPruneStaleDaysZeroMeansEverythingIsStale(t *testing.T) {
	home := t.TempDir()
	fresh := newPruneWS(t, home, "fresh")
	fresh.commitWork(t)

	_, doc := pruneJSON(t, home)
	if pruneCandidate(t, doc, "fresh") != nil {
		t.Fatal("a fresh workspace is not a candidate with the default 60 days")
	}
	res, doc := pruneJSON(t, home, "--stale-days", "0")
	res.requireCode(t, 0)
	if intField(t, doc, "stale_days") != 0 {
		t.Errorf("stale_days = %v, want 0", doc["stale_days"])
	}
	c := pruneCandidate(t, doc, "fresh")
	if c == nil || c["stale"] != true || c["safe"] != false {
		t.Fatalf("--stale-days 0 must make every workspace a stale candidate: %v", c)
	}
	bad := runE2E(t, t.TempDir(), testEnv(home), "prune", "--stale-days", "-1", "--json")
	bad.requireCode(t, 2)
}

// ── G2.3 / G2.4: unregistered content ─────────────────────────────────────────

type unregisteredFixture struct {
	home, outside string
	keeper        pruneWS
	live          string // a live worktree of the keeper's source repository
	dead          string // a checkout whose git metadata is gone
	empty         string
	link          string
}

func newUnregisteredFixture(t *testing.T) unregisteredFixture {
	t.Helper()
	home := t.TempDir()
	root := worktreesRoot(home)
	f := unregisteredFixture{home: home, keeper: newPruneWS(t, home, "keeper"), outside: t.TempDir()}

	f.live = filepath.Join(root, "manual", "root", "app-manual")
	runGit(t, f.keeper.repo, "worktree", "add", "-b", "manual-branch", f.live, "main")

	f.dead = filepath.Join(root, "legacy-dead", "packages", "pkg_dead")
	writeFile(t, filepath.Join(f.dead, ".git"), "gitdir: "+filepath.Join(f.keeper.repo, ".git", "worktrees", "pkg_dead")+"\n")
	writeFile(t, filepath.Join(f.dead, "lib", "a.dart"), "void main() {}\n")

	f.empty = filepath.Join(root, "empty-dir")
	if err := os.MkdirAll(f.empty, 0o755); err != nil {
		t.Fatal(err)
	}

	// A symlink to a folder outside the workspaces root that looks like a
	// workspace: it must be listed and removed as a link, never traversed.
	writeFile(t, filepath.Join(f.outside, "root", "precious", "keep.txt"), "do not delete\n")
	f.link = filepath.Join(root, "linked")
	if err := os.Symlink(f.outside, f.link); err != nil {
		t.Fatal(err)
	}
	return f
}

func unregisteredEntry(t *testing.T, doc map[string]any, name string) map[string]any {
	t.Helper()
	for _, e := range asSlice(t, doc["unregistered"]) {
		if m := asMap(t, e); m["name"] == name {
			return m
		}
	}
	return nil
}

func TestPruneListsUnregisteredFoldersClassifiedAndRemovesNothingByDefault(t *testing.T) {
	f := newUnregisteredFixture(t)

	res, doc := pruneJSON(t, f.home, "--yes")
	res.requireCode(t, 0)
	want := map[string]string{
		"manual/root/app-manual":        "live_worktree",
		"legacy-dead/packages/pkg_dead": "dead_git",
		"empty-dir":                     "empty_or_non_git",
		"linked":                        "empty_or_non_git",
	}
	for name, kind := range want {
		e := unregisteredEntry(t, doc, name)
		if e == nil || e["kind"] != kind {
			t.Errorf("%s must be listed as %s: %v", name, kind, e)
		}
	}
	if got := len(asSlice(t, doc["unregistered"])); got != len(want) {
		t.Errorf("unregistered = %d entries, want %d (registered and symlinked content is not listed): %v", got, len(want), doc["unregistered"])
	}
	if link := unregisteredEntry(t, doc, "linked"); link["symlink"] != true {
		t.Errorf("the symlink must be flagged: %v", link)
	}
	if intField(t, asMap(t, doc["summary"]), "unregistered") != len(want) {
		t.Errorf("summary = %v", doc["summary"])
	}
	for _, p := range []string{f.live, f.dead, f.empty, f.link} {
		if _, err := os.Lstat(p); err != nil {
			t.Errorf("without --include-unregistered nothing is removed, %s is gone", p)
		}
	}

	human := runE2E(t, t.TempDir(), testEnv(f.home), "prune")
	human.requireCode(t, 0)
	for _, text := range []string{"Unregistered folders", "manual/root/app-manual", "live_worktree", "legacy-dead/packages/pkg_dead", "dead_git", "--include-unregistered"} {
		if !strings.Contains(human.stdout, text) {
			t.Errorf("the text report must mention %q:\n%s", text, human.stdout)
		}
	}
}

func TestDoctorListsTheSameUnregisteredFoldersWithTheirKind(t *testing.T) {
	f := newUnregisteredFixture(t)
	res, doc := runFlutreeDoctor(t, e2eWorkspace{home: f.home})
	res.requireCode(t, 0)
	kinds := map[string]string{}
	for _, it := range doctorItems(t, doc, "registry_vs_disk") {
		if it["status"] == "warn" {
			if p, _ := it["path"].(string); p != "" {
				kinds[realPathLoose(p)], _ = it["kind"].(string)
			}
		}
	}
	for path, kind := range map[string]string{f.live: "live_worktree", f.dead: "dead_git", f.empty: "empty_or_non_git", f.link: "empty_or_non_git"} {
		if kinds[realPathLoose(path)] != kind {
			t.Errorf("doctor must report %s as %s, got %v", path, kind, kinds)
		}
	}
	for _, it := range doctorItems(t, doc, "registry_vs_disk") {
		if !strings.Contains(it["message"].(string), "prune --include-unregistered") && it["status"] == "warn" {
			t.Errorf("an orphan item must point to prune --include-unregistered: %v", it)
		}
	}
}

// realPathLoose resolves symlinks of the parent only, so a symlink entry keeps its own path.
func realPathLoose(p string) string {
	if resolved, err := filepath.EvalSymlinks(filepath.Dir(p)); err == nil {
		return filepath.Join(resolved, filepath.Base(p))
	}
	return p
}

func TestPruneIncludeUnregisteredRemovesSafeOnesWithTheSameGuards(t *testing.T) {
	f := newUnregisteredFixture(t)

	res, doc := pruneJSON(t, f.home, "--include-unregistered", "--yes")
	res.requireCode(t, 0)
	for _, name := range []string{"manual/root/app-manual", "empty-dir", "linked"} {
		if removedStatus(t, doc, name) != "removed" {
			t.Errorf("%s must be removed: %v", name, doc["removed"])
		}
	}
	if removedStatus(t, doc, "legacy-dead/packages/pkg_dead") != "" || !exists(f.dead) {
		t.Error("a dead checkout can never be verified: --yes must not remove it")
	}
	if exists(f.live) || worktreeListed(t, f.keeper.repo, f.live) {
		t.Error("a live worktree goes through git worktree remove: folder and metadata must be gone")
	}
	if strings.TrimSpace(runGit(t, f.keeper.repo, "branch", "--list", "manual-branch")) == "" {
		t.Error("branches are never deleted")
	}
	if _, err := os.Lstat(f.link); !os.IsNotExist(err) {
		t.Error("the symlink must be removed")
	}
	if !exists(filepath.Join(f.outside, "root", "precious", "keep.txt")) {
		t.Fatal("a symlink must never be followed: the target was modified")
	}
	if exists(f.empty) {
		t.Error("the empty folder must be removed")
	}
	if !f.keeper.registered(t) || !exists(f.keeper.wt) {
		t.Error("registered workspaces are untouched")
	}
}

func TestPruneUnregisteredLiveWorktreeWithUnpushedWorkNeedsExplicitSelection(t *testing.T) {
	f := newUnregisteredFixture(t)
	writeFile(t, filepath.Join(f.live, "work.txt"), "commit me\n")
	runGit(t, f.live, "add", "-A")
	runGit(t, f.live, "commit", "-q", "-m", "unpushed work")
	writeFile(t, filepath.Join(f.live, "scratch.txt"), "wip\n")

	res, doc := pruneJSON(t, f.home, "--include-unregistered", "--yes")
	res.requireCode(t, 0)
	e := unregisteredEntry(t, doc, "manual/root/app-manual")
	loss := asMap(t, e["would_lose"])
	if e["safe"] != false || intField(t, loss, "unmerged_commits") != 1 || intField(t, loss, "uncommitted_files") != 1 {
		t.Fatalf("the entry must show what it would lose: %v", e)
	}
	if !exists(f.live) {
		t.Fatal("unpushed commits and uncommitted files are refused unless selected")
	}

	res, doc = pruneJSON(t, f.home, "--include-unregistered", "--yes", "--select", "manual/root/app-manual")
	res.requireCode(t, 0)
	if removedStatus(t, doc, "manual/root/app-manual") != "removed" || exists(f.live) || worktreeListed(t, f.keeper.repo, f.live) {
		t.Fatalf("a selected live worktree is removed with git worktree remove: %v", doc["removed"])
	}
}

func TestPruneSelectingAnUnregisteredFolderRequiresTheFlag(t *testing.T) {
	f := newUnregisteredFixture(t)
	res := runE2E(t, t.TempDir(), testEnv(f.home), "prune", "--yes", "--select", "legacy-dead/packages/pkg_dead", "--json")
	res.requireCode(t, 2)
	if !exists(f.dead) {
		t.Error("nothing may be removed")
	}
}

func TestPruneCannotVerifyUnpushedWorkOfADeadCheckoutAndRequiresSelection(t *testing.T) {
	home := t.TempDir()
	ghost := newPruneWS(t, home, "ghost")
	// The registry remembers a branch that exists neither locally nor on origin.
	editRegistry(t, home, func(rec map[string]any) {
		if rec["name"] == "ghost" {
			rec["branch"] = "feature/vanished"
		}
	})
	dead := filepath.Join(ghost.container, "packages", "pkg_dead")
	writeFile(t, filepath.Join(dead, ".git"), "gitdir: "+filepath.Join(ghost.repo, ".git", "worktrees", "pkg_dead")+"\n")
	writeFile(t, filepath.Join(dead, "lib", "unpushed.dart"), "// work\n")

	res, doc := pruneJSON(t, home, "--include-unregistered", "--yes")
	res.requireCode(t, 0)
	name := "ghost/packages/pkg_dead"
	e := unregisteredEntry(t, doc, name)
	if e == nil || e["kind"] != "dead_git" || e["safe"] != false || e["selected"] == true {
		t.Fatalf("the dead checkout must be listed and never safe: %v", e)
	}
	if want := "cannot verify unpushed work: branch feature/vanished not found locally or on origin"; e["warning"] != want {
		t.Errorf("warning = %q, want %q", e["warning"], want)
	}
	if !exists(dead) {
		t.Fatal("--yes must not remove what cannot be verified")
	}
	human := runE2E(t, t.TempDir(), testEnv(home), "prune")
	if !strings.Contains(human.stdout, "cannot verify unpushed work: branch feature/vanished not found locally or on origin") {
		t.Errorf("the text report must say it too:\n%s", human.stdout)
	}

	res, doc = pruneJSON(t, home, "--include-unregistered", "--yes", "--select", name)
	res.requireCode(t, 0)
	if removedStatus(t, doc, name) != "removed" || exists(dead) {
		t.Fatalf("an explicit selection removes it: %v", doc["removed"])
	}
	if !ghost.registered(t) || !exists(ghost.wt) {
		t.Error("the registered workspace next to it is untouched")
	}
}

// ── G2.5: doctor --fix --prune-worktrees ──────────────────────────────────────

func TestDoctorFixPruneWorktreesPrunesKnownSourceRepositories(t *testing.T) {
	home := t.TempDir()
	keeper := newPruneWS(t, home, "keeper")
	stray := filepath.Join(t.TempDir(), "manual-wt")
	runGit(t, keeper.repo, "worktree", "add", "-b", "manual-gone", stray, "main")
	if err := os.RemoveAll(stray); err != nil {
		t.Fatal(err)
	}
	ws := e2eWorkspace{home: home}

	// Without the option nothing changes: that metadata is not flutree's.
	res, doc := runFlutreeDoctor(t, ws, "--fix", "--yes")
	res.requireCode(t, 0)
	for key := range fixActions(t, doc) {
		if strings.HasPrefix(key, "prune_worktrees|") {
			t.Fatalf("prune_worktrees must be opt-in: %v", fixActions(t, doc))
		}
	}
	if !worktreeListed(t, keeper.repo, stray) {
		t.Fatal("setup: git must still list the stray worktree")
	}

	bad := runE2E(t, t.TempDir(), testEnv(home), "doctor", "--prune-worktrees", "--json")
	bad.requireCode(t, 2)

	res, doc = runFlutreeDoctor(t, ws, "--fix", "--prune-worktrees", "--yes")
	res.requireCode(t, 0)
	var applied bool
	for _, a := range asSlice(t, doc["applied"]) {
		if m := asMap(t, a); m["action"] == "prune_worktrees" && m["status"] == "applied" && m["subject"] == keeper.repo {
			applied = true
		}
	}
	if !applied {
		t.Fatalf("prune_worktrees must be applied for the source repository: %v", doc["applied"])
	}
	if worktreeListed(t, keeper.repo, stray) {
		t.Error("git worktree prune must drop the stray metadata")
	}
	if !exists(keeper.wt) || !keeper.registered(t) || !keeper.branchExists(t) {
		t.Error("the live workspace, its registry entry and its branch are untouched")
	}
}

// ── regression: the commands keep their previous behavior ─────────────────────

func TestPruneCompleteDoctorKeepTheirPreviousBehaviorWithoutTheNewFlags(t *testing.T) {
	home := t.TempDir()
	merged := newPruneWS(t, home, "merged-clean")
	merged.merge(t)
	other := newPruneWS(t, home, "plain")

	res, doc := pruneJSON(t, home, "--yes")
	res.requireCode(t, 0)
	if intField(t, doc, "stale_days") != 60 || doc["dry_run"] != false {
		t.Errorf("defaults changed: %v", doc)
	}
	if removedStatus(t, doc, "merged-clean") != "removed" || pruneCandidate(t, doc, "plain") != nil || !exists(other.wt) {
		t.Errorf("only the merged workspace is a candidate: %v", doc["candidates"])
	}
	if reasons := asSlice(t, pruneCandidate(t, doc, "merged-clean")["reasons"]); len(reasons) != 1 || reasons[0] != "merged" {
		t.Errorf("reasons = %v", reasons)
	}

	runE2E(t, t.TempDir(), testEnv(home), "complete", "plain", "--yes", "--non-interactive").requireCode(t, 0)
	if exists(other.container) || other.registered(t) {
		t.Error("complete must still remove the container and the entry of a normal workspace")
	}

	ws := createWorkspace(t, "feature-regress", []string{"core-pkg"}, "")
	if err := os.RemoveAll(ws.pkgWTs["core-pkg"]); err != nil {
		t.Fatal(err)
	}
	res, report := runFlutreeDoctor(t, ws)
	res.requireCode(t, 1)
	for key := range fixActions(t, report) {
		if !strings.HasPrefix(key, "remove_registry_entry|") && !strings.HasPrefix(key, "remove_worktree_metadata|") {
			t.Errorf("doctor without options must only plan the previous fixes: %v", fixActions(t, report))
		}
	}
}

// ── MCP parity ────────────────────────────────────────────────────────────────

func TestMCPPruneAndDoctorExposeTheCleanupArguments(t *testing.T) {
	env := testEnv(t.TempDir())
	var tools struct {
		Tools []struct {
			Name        string `json:"name"`
			Description string `json:"description"`
			InputSchema struct {
				Properties map[string]any `json:"properties"`
			} `json:"inputSchema"`
		} `json:"tools"`
	}
	if err := json.Unmarshal(mcpRPC(t, t.TempDir(), env, "tools/list", map[string]any{}), &tools); err != nil {
		t.Fatal(err)
	}
	want := map[string][]string{
		"prune":  {"all", "include_unregistered", "base", "stale_days", "select"},
		"doctor": {"prune_worktrees", "base", "fix"},
	}
	for _, tool := range tools.Tools {
		for _, arg := range want[tool.Name] {
			if _, ok := tool.InputSchema.Properties[arg]; !ok {
				t.Errorf("%s must expose the %q argument", tool.Name, arg)
			}
		}
		if tool.Name == "prune" {
			for _, text := range []string{"unregistered", "dead_git", "cannot verify unpushed work", "base_inferred", "include_unregistered"} {
				if !strings.Contains(tool.Description, text) {
					t.Errorf("the prune description must explain %q", text)
				}
			}
		}
		if tool.Name == "doctor" && !strings.Contains(tool.Description, "prune_worktrees") {
			t.Error("the doctor description must explain prune_worktrees")
		}
	}
	instructions, _ := mcpInitializeResult(t, t.TempDir(), env)
	guide := readMCPResource(t, t.TempDir(), env, "flutree://guide")
	for _, text := range []string{"include_unregistered", "cannot verify unpushed work"} {
		if !strings.Contains(instructions, text) {
			t.Errorf("the instructions must mention %q", text)
		}
	}
	if !strings.Contains(guide, "include_unregistered") {
		t.Error("the guide must mention include_unregistered")
	}
}

func TestMCPPruneRemovesUnregisteredFoldersOnlyAfterConfirmation(t *testing.T) {
	f := newUnregisteredFixture(t)
	env := testEnv(f.home)

	report := toolJSON(t, t.TempDir(), env, "prune", map[string]any{})
	if unregisteredEntry(t, report, "manual/root/app-manual") == nil || unregisteredEntry(t, report, "legacy-dead/packages/pkg_dead") == nil {
		t.Fatalf("the report must list the unregistered folders: %v", report["unregistered"])
	}
	pending := toolJSON(t, t.TempDir(), env, "prune", map[string]any{"apply": true, "include_unregistered": true})
	if pending["needs_user_input"] != true || !exists(f.live) {
		t.Fatalf("apply must ask before removing anything: %v", pending)
	}
	done := toolJSON(t, t.TempDir(), env, "prune", map[string]any{"apply": true, "include_unregistered": true, "confirm": true})
	if removedStatus(t, done, "manual/root/app-manual") != "removed" || exists(f.live) || !exists(f.dead) {
		t.Fatalf("only the safe unregistered folders are removed: %v", done["removed"])
	}
	if !exists(filepath.Join(f.outside, "root", "precious", "keep.txt")) {
		t.Fatal("a symlink must never be followed")
	}
	toolJSON(t, t.TempDir(), env, "prune", map[string]any{"apply": true, "include_unregistered": true, "confirm": true, "select": []string{"legacy-dead/packages/pkg_dead"}})
	if exists(f.dead) {
		t.Error("a selected dead checkout is removed")
	}
}

func TestMCPDoctorPruneWorktreesIsOptInAndNeedsConfirmation(t *testing.T) {
	home := t.TempDir()
	keeper := newPruneWS(t, home, "keeper")
	stray := filepath.Join(t.TempDir(), "manual-wt")
	runGit(t, keeper.repo, "worktree", "add", "-b", "manual-gone", stray, "main")
	if err := os.RemoveAll(stray); err != nil {
		t.Fatal(err)
	}
	env := testEnv(home)

	plain := toolJSON(t, t.TempDir(), env, "doctor", map[string]any{"fix": true, "prune_worktrees": false})
	if plain["needs_user_input"] == true || !worktreeListed(t, keeper.repo, stray) {
		t.Fatalf("without the option there is nothing to fix and nothing is pruned: %v", plain)
	}
	pending := toolJSON(t, t.TempDir(), env, "doctor", map[string]any{"fix": true, "prune_worktrees": true})
	if pending["needs_user_input"] != true || !worktreeListed(t, keeper.repo, stray) {
		t.Fatalf("pruning the worktree metadata must ask first: %v", pending)
	}
	done := toolJSON(t, t.TempDir(), env, "doctor", map[string]any{"fix": true, "prune_worktrees": true, "confirm": true})
	if worktreeListed(t, keeper.repo, stray) || len(asSlice(t, done["applied"])) == 0 {
		t.Fatalf("the confirmed fix must prune: %v", done["applied"])
	}
}
