//go:build !windows

// Not built on Windows: uses symlinks and cli_contract_test.go helpers (PTY, sh scripts).

package integration_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// These tests pin block 2 (cleanup): `flutree prune`, the S2 removal of
// broken worktrees, `complete --delete-merged-branches` and the size/age
// columns of `list`. Every test owns its HOME; origins are local bare repos.

// pruneWS is one single-repo workspace created through the real CLI.
type pruneWS struct {
	home, name, repo, wt, container, branch string
}

func newPruneWS(t *testing.T, home, name string) pruneWS {
	t.Helper()
	scope := filepath.Join(t.TempDir(), "scope")
	repoName := "app-" + name
	repo := filepath.Join(scope, repoName)
	initRepoWithPackageName(t, repo, "app_"+strings.ReplaceAll(name, "-", "_"))
	runE2E(t, repo, testEnv(home), "create", name, "--scope", scope, "--root-repo", repoName,
		"--no-package", "--yes", "--non-interactive").requireCode(t, 0)
	container := filepath.Join(home, "Documents", "worktrees", name)
	return pruneWS{
		home: home, name: name, repo: repo, container: container,
		wt:     filepath.Join(container, "root", repoName),
		branch: "feature/" + name,
	}
}

// commitWork adds a commit to the workspace branch.
func (w pruneWS) commitWork(t *testing.T) {
	t.Helper()
	writeFile(t, filepath.Join(w.wt, "feature.txt"), "work\n")
	runGit(t, w.wt, "add", "-A")
	runGit(t, w.wt, "commit", "-q", "-m", "feature work")
}

// merge fast-forwards main in the source repo to the workspace branch and
// pushes it, so the branch is merged into origin/main.
func (w pruneWS) merge(t *testing.T) {
	t.Helper()
	w.commitWork(t)
	runGit(t, w.repo, "merge", "-q", "--ff-only", w.branch)
	runGit(t, w.repo, "push", "-q", "origin", "main")
}

func (w pruneWS) makeDirty(t *testing.T) {
	t.Helper()
	writeFile(t, filepath.Join(w.wt, "scratch.txt"), "wip\n")
}

func (w pruneWS) branchExists(t *testing.T) bool {
	t.Helper()
	return strings.TrimSpace(runGit(t, w.repo, "branch", "--list", w.branch)) != ""
}

func (w pruneWS) registered(t *testing.T) bool {
	t.Helper()
	b, err := os.ReadFile(registryPath(w.home))
	if err != nil {
		t.Fatal(err)
	}
	return strings.Contains(string(b), `"name": "`+w.name+`"`)
}

// backdate rewrites created_at of the workspace records to days ago.
func backdate(t *testing.T, home, name string, days int) {
	t.Helper()
	editRegistry(t, home, func(rec map[string]any) {
		n, _ := rec["name"].(string)
		if n == name || strings.HasPrefix(n, name+"__pkg__") {
			rec["created_at"] = time.Now().AddDate(0, 0, -days).UTC().Format(time.RFC3339)
		}
	})
}

func editRegistry(t *testing.T, home string, edit func(rec map[string]any)) {
	t.Helper()
	raw, err := os.ReadFile(registryPath(home))
	if err != nil {
		t.Fatal(err)
	}
	var doc map[string]any
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatal(err)
	}
	for _, r := range doc["records"].([]any) {
		edit(r.(map[string]any))
	}
	out, _ := json.MarshalIndent(doc, "", "  ")
	if err := os.WriteFile(registryPath(home), out, 0o644); err != nil {
		t.Fatal(err)
	}
}

func pruneJSON(t *testing.T, home string, args ...string) (e2eResult, map[string]any) {
	t.Helper()
	res := runE2E(t, t.TempDir(), testEnv(home), append([]string{"prune", "--json"}, args...)...)
	var doc map[string]any
	if err := json.Unmarshal([]byte(res.stdout), &doc); err != nil {
		t.Fatalf("prune --json stdout is not one JSON document: %v\nstdout:\n%s\nstderr:\n%s", err, res.stdout, res.stderr)
	}
	return res, doc
}

func pruneCandidate(t *testing.T, doc map[string]any, name string) map[string]any {
	t.Helper()
	for _, c := range asSlice(t, doc["candidates"]) {
		if m := asMap(t, c); m["name"] == name {
			return m
		}
	}
	return nil
}

func removedStatus(t *testing.T, doc map[string]any, name string) string {
	t.Helper()
	for _, r := range asSlice(t, doc["removed"]) {
		if m := asMap(t, r); m["name"] == name {
			s, _ := m["status"].(string)
			return s
		}
	}
	return ""
}

// ── prune ────────────────────────────────────────────────────────────────────

func TestPruneYesRemovesOnlySafeCandidatesAndListsWhatWouldBeLost(t *testing.T) {
	home := t.TempDir()
	safe := newPruneWS(t, home, "merged-clean")
	safe.merge(t)
	dirty := newPruneWS(t, home, "merged-dirty")
	dirty.merge(t)
	dirty.makeDirty(t)
	unmerged := newPruneWS(t, home, "stale-unmerged")
	unmerged.commitWork(t)
	backdate(t, home, "stale-unmerged", 90)

	res, doc := pruneJSON(t, home, "--yes")
	res.requireCode(t, 0)

	if exists(safe.wt) || exists(safe.container) || safe.registered(t) {
		t.Error("a merged, clean workspace must be removed (folder, container and registry entry)")
	}
	if !safe.branchExists(t) {
		t.Error("prune must keep the branch of a removed workspace")
	}
	if !exists(dirty.wt) || !dirty.registered(t) || !exists(unmerged.wt) || !unmerged.registered(t) {
		t.Fatal("--yes must never remove a dirty or unmerged workspace")
	}
	if removedStatus(t, doc, "merged-clean") != "removed" {
		t.Errorf("removed list = %v", doc["removed"])
	}

	d := pruneCandidate(t, doc, "merged-dirty")
	if d == nil || d["safe"] != false {
		t.Fatalf("merged-dirty must be an unsafe candidate: %v", d)
	}
	if loss := asMap(t, d["would_lose"]); intField(t, loss, "uncommitted_files") != 1 {
		t.Errorf("would_lose = %v, want 1 uncommitted file", loss)
	}
	u := pruneCandidate(t, doc, "stale-unmerged")
	if u == nil || u["safe"] != false {
		t.Fatalf("stale-unmerged must be an unsafe candidate: %v", u)
	}
	if loss := asMap(t, u["would_lose"]); intField(t, loss, "unmerged_commits") != 1 {
		t.Errorf("would_lose = %v, want 1 unmerged commit", loss)
	}

	human := runE2E(t, t.TempDir(), testEnv(home), "prune")
	human.requireCode(t, 0)
	for _, want := range []string{"merged-dirty", "stale-unmerged", "uncommitted", "unmerged commit"} {
		if !strings.Contains(human.stdout, want) {
			t.Errorf("human report must mention %q:\n%s", want, human.stdout)
		}
	}
}

func TestPruneDryRunAndNoTerminalChangeNothing(t *testing.T) {
	home := t.TempDir()
	merged := newPruneWS(t, home, "merged-clean")
	merged.merge(t)
	before, _ := os.ReadFile(registryPath(home))

	for _, args := range [][]string{{}, {"--dry-run"}, {"--dry-run", "--yes"}} {
		res, doc := pruneJSON(t, home, args...)
		res.requireCode(t, 0)
		if doc["dry_run"] != true {
			t.Errorf("args %v: dry_run = %v, want true", args, doc["dry_run"])
		}
		if c := pruneCandidate(t, doc, "merged-clean"); c == nil || c["safe"] != true {
			t.Errorf("args %v: merged-clean must be a safe candidate: %v", args, doc["candidates"])
		}
		if !exists(merged.wt) || !merged.registered(t) {
			t.Fatalf("args %v: a dry run must not remove anything", args)
		}
	}
	if after, _ := os.ReadFile(registryPath(home)); string(after) != string(before) {
		t.Error("a dry run must not touch the registry")
	}
	human := runE2E(t, t.TempDir(), testEnv(home), "prune", "--dry-run")
	human.requireCode(t, 0)
	if !strings.Contains(human.stdout, "merged-clean") || !strings.Contains(strings.ToLower(human.stdout), "dry run") {
		t.Errorf("human dry run must list the candidate and say nothing was removed:\n%s", human.stdout)
	}
}

func TestPruneJSONSchema(t *testing.T) {
	home := t.TempDir()
	merged := newPruneWS(t, home, "merged-clean")
	merged.merge(t)

	res, doc := pruneJSON(t, home)
	res.requireCode(t, 0)
	if doc["schema"] != "flutree.prune/v1" {
		t.Errorf("schema = %v", doc["schema"])
	}
	if intField(t, doc, "stale_days") != 60 {
		t.Errorf("stale_days = %v, want the default 60", doc["stale_days"])
	}
	if _, ok := doc["removed"].([]any); !ok {
		t.Errorf("removed must be an array even when empty: %v", doc["removed"])
	}
	c := pruneCandidate(t, doc, "merged-clean")
	if c == nil {
		t.Fatalf("no candidate: %v", doc)
	}
	for _, key := range []string{"name", "branch", "path", "status", "size_bytes", "age_days", "stale", "dirty", "merged", "reasons", "safe", "worktrees"} {
		if _, ok := c[key]; !ok {
			t.Errorf("candidate lacks %q: %v", key, c)
		}
	}
	if intField(t, c, "size_bytes") <= 0 || c["merged"] != true || c["dirty"] != false || c["status"] != "active" {
		t.Errorf("candidate = %v", c)
	}
	if reasons := asSlice(t, c["reasons"]); len(reasons) != 1 || reasons[0] != "merged" {
		t.Errorf("reasons = %v, want [merged]", reasons)
	}
	if wts := asSlice(t, c["worktrees"]); len(wts) != 1 || asMap(t, wts[0])["role"] != "root" {
		t.Errorf("worktrees = %v", c["worktrees"])
	}
	if summary := asMap(t, doc["summary"]); intField(t, summary, "candidates") != 1 || intField(t, summary, "safe") != 1 {
		t.Errorf("summary = %v", doc["summary"])
	}
}

// A broken worktree whose folder is still on disk cannot be inspected by git
// (its source repo is gone), so it may hold the only copy of uncommitted or
// unpushed work: --yes keeps it, and only an explicit --select removes it.
func TestPruneBrokenWorkspaceWithFolderNeedsSelect(t *testing.T) {
	home := t.TempDir()
	broken := newPruneWS(t, home, "orphaned")
	healthy := newPruneWS(t, home, "keep-me")
	if err := os.RemoveAll(broken.repo); err != nil {
		t.Fatal(err)
	}

	_, doc := pruneJSON(t, home, "--dry-run")
	c := pruneCandidate(t, doc, "orphaned")
	if c == nil || c["status"] != "broken" || c["safe"] != false {
		t.Fatalf("a broken workspace with its folder present is a candidate but not safe: %v", doc["candidates"])
	}
	if lose, _ := c["would_lose"].(map[string]any); lose == nil || lose["unverified_worktrees"] == nil {
		t.Errorf("it must report its worktrees as unverified: %v", c)
	}
	if pruneCandidate(t, doc, "keep-me") != nil {
		t.Error("a healthy fresh workspace is not a candidate")
	}

	res, _ := pruneJSON(t, home, "--yes")
	res.requireCode(t, 0)
	if !exists(broken.wt) || !broken.registered(t) {
		t.Fatal("--yes must not delete a broken workspace whose folder may hold unverified work")
	}

	res, doc = pruneJSON(t, home, "--yes", "--select", "orphaned")
	res.requireCode(t, 0)
	if exists(broken.wt) || exists(broken.container) || broken.registered(t) {
		t.Error("with --select the broken workspace folder, its container and its registry entry must be gone")
	}
	if !exists(healthy.wt) || !healthy.registered(t) {
		t.Error("an unrelated healthy workspace must be untouched")
	}
	if removedStatus(t, doc, "orphaned") != "removed" {
		t.Errorf("removed = %v", doc["removed"])
	}
}

func TestPruneYesRemovesMissingWorkspace(t *testing.T) {
	home := t.TempDir()
	gone := newPruneWS(t, home, "deleted-by-hand")
	if err := os.RemoveAll(gone.container); err != nil {
		t.Fatal(err)
	}
	res, doc := pruneJSON(t, home, "--yes")
	res.requireCode(t, 0)
	if gone.registered(t) || removedStatus(t, doc, "deleted-by-hand") != "removed" {
		t.Errorf("a missing workspace must lose its registry entry: %v", doc)
	}
	if strings.Contains(runGit(t, gone.repo, "worktree", "list", "--porcelain"), gone.wt) {
		t.Error("git must not keep metadata for the removed worktree")
	}
}

func TestPruneSelectRemovesDirtyWorkspace(t *testing.T) {
	home := t.TempDir()
	wip := newPruneWS(t, home, "wip")
	wip.commitWork(t)
	wip.makeDirty(t)

	res, doc := pruneJSON(t, home, "--yes")
	res.requireCode(t, 0)
	if !exists(wip.wt) || pruneCandidate(t, doc, "wip") != nil {
		t.Fatalf("a dirty unmerged workspace is not removed (nor a candidate) without --select: %v", doc["candidates"])
	}

	res, doc = pruneJSON(t, home, "--yes", "--select", "wip")
	res.requireCode(t, 0)
	if exists(wip.wt) || wip.registered(t) {
		t.Fatal("--select must remove the named dirty workspace")
	}
	if !wip.branchExists(t) {
		t.Error("prune never deletes branches, not even for a selected workspace")
	}
	c := pruneCandidate(t, doc, "wip")
	if c == nil || c["selected"] != true {
		t.Fatalf("the selected workspace must be reported as selected: %v", doc["candidates"])
	}
	loss := asMap(t, c["would_lose"])
	if intField(t, loss, "uncommitted_files") != 1 || intField(t, loss, "unmerged_commits") != 1 {
		t.Errorf("the report must list what is lost: %v", loss)
	}
}

func TestPruneSelectUnknownWorkspaceFailsAndRemovesNothing(t *testing.T) {
	home := t.TempDir()
	merged := newPruneWS(t, home, "merged-clean")
	merged.merge(t)
	res := runE2E(t, t.TempDir(), testEnv(home), "prune", "--yes", "--select", "nope")
	res.requireCode(t, 2)
	if !exists(merged.wt) || !merged.registered(t) {
		t.Error("a bad --select must abort before removing anything")
	}
}

func TestPruneStaleDaysFlagAndConfigKey(t *testing.T) {
	home := t.TempDir()
	old := newPruneWS(t, home, "old-clean")
	backdate(t, home, "old-clean", 30)
	env := testEnv(home)

	if got := runE2E(t, t.TempDir(), env, "config", "get", "cleanup.stale_days"); got.code != 0 || strings.TrimSpace(got.stdout) != "60" {
		t.Fatalf("default cleanup.stale_days = %q (code %d)", got.stdout, got.code)
	}
	_, doc := pruneJSON(t, home)
	if pruneCandidate(t, doc, "old-clean") != nil {
		t.Error("30 days old is not stale with the default 60")
	}

	_, doc = pruneJSON(t, home, "--stale-days", "10")
	c := pruneCandidate(t, doc, "old-clean")
	if c == nil || c["stale"] != true || intField(t, doc, "stale_days") != 10 || c["safe"] != true {
		t.Fatalf("--stale-days 10 must make it a safe stale candidate: %v", doc)
	}
	if reasons := asSlice(t, c["reasons"]); len(reasons) != 1 || reasons[0] != "stale" {
		t.Errorf("reasons = %v, want [stale]", reasons)
	}

	runE2E(t, t.TempDir(), env, "config", "set", "cleanup.stale_days", "10").requireCode(t, 0)
	if got := runE2E(t, t.TempDir(), env, "config", "get", "cleanup.stale_days"); strings.TrimSpace(got.stdout) != "10" {
		t.Errorf("config get = %q, want 10", got.stdout)
	}
	_, doc = pruneJSON(t, home)
	if pruneCandidate(t, doc, "old-clean") == nil || intField(t, doc, "stale_days") != 10 {
		t.Errorf("the config key must drive the threshold: %v", doc)
	}
	for _, bad := range []string{"0", "-3", "abc", "1.5"} {
		runE2E(t, t.TempDir(), env, "config", "set", "cleanup.stale_days", bad).requireCode(t, 2)
	}
	// The config key still needs a positive value, but the flag accepts 0 since G2
	// ("everything is stale"); only a negative flag value is rejected.
	runE2E(t, t.TempDir(), env, "prune", "--stale-days", "0").requireCode(t, 0)
	runE2E(t, t.TempDir(), env, "prune", "--stale-days", "-3").requireCode(t, 2)
	if !exists(old.wt) {
		t.Error("no stale-days test may remove a workspace without --yes")
	}
}

func TestPruneAgeFallsBackToTheFolderMtime(t *testing.T) {
	home := t.TempDir()
	ws := newPruneWS(t, home, "no-created-at")
	editRegistry(t, home, func(rec map[string]any) { delete(rec, "created_at") })
	past := time.Now().AddDate(0, 0, -90)
	if err := os.Chtimes(ws.container, past, past); err != nil {
		t.Fatal(err)
	}
	_, doc := pruneJSON(t, home)
	c := pruneCandidate(t, doc, "no-created-at")
	if c == nil || intField(t, c, "age_days") < 89 || c["stale"] != true {
		t.Fatalf("without created_at the container mtime is the age: %v", doc["candidates"])
	}
}

func TestPruneNeverDeletesBrokenFoldersOutsideTheWorktreesRoot(t *testing.T) {
	home := t.TempDir()
	outside := filepath.Join(t.TempDir(), "precious")
	writeFile(t, filepath.Join(outside, "root", "app", "keep.txt"), "do not delete\n")
	writeFile(t, filepath.Join(outside, "root", "app", ".git"), "gitdir: /nonexistent\n")

	// A registry entry whose folder is outside the managed root, and one whose
	// managed-looking parent is a symlink that leaves the root.
	link := filepath.Join(home, "Documents", "worktrees", "evil")
	if err := os.MkdirAll(filepath.Dir(link), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, link); err != nil {
		t.Fatal(err)
	}
	missingRepo := filepath.Join(t.TempDir(), "gone-repo")
	writeRegistry(t, home, map[string]any{"version": 1, "records": []map[string]any{
		{"name": "elsewhere", "branch": "b1", "path": filepath.Join(outside, "root", "app"), "repo_root": missingRepo, "status": "active"},
		{"name": "evil", "branch": "b2", "path": filepath.Join(link, "root", "app"), "repo_root": missingRepo, "status": "active"},
	}})

	// --yes alone keeps broken folders (unverified); select them explicitly
	// so the removal path, and its guards, are exercised.
	res, doc := pruneJSON(t, home, "--yes", "--select", "elsewhere", "--select", "evil")
	res.requireCode(t, 1)
	if !exists(filepath.Join(outside, "root", "app", "keep.txt")) {
		t.Fatal("prune deleted a folder outside the worktrees root")
	}
	for _, name := range []string{"elsewhere", "evil"} {
		if s := removedStatus(t, doc, name); s != "failed" && s != "skipped" {
			t.Errorf("%s: removed status = %q, want failed or skipped (%v)", name, s, doc["removed"])
		}
	}
}

// ── complete --delete-merged-branches ────────────────────────────────────────

func completeJSON(t *testing.T, home, name string, extra ...string) map[string]any {
	t.Helper()
	args := append([]string{"complete", name, "--yes", "--non-interactive", "--json"}, extra...)
	res := runE2E(t, t.TempDir(), testEnv(home), args...)
	res.requireCode(t, 0)
	var out map[string]any
	if err := json.Unmarshal([]byte(res.stdout), &out); err != nil {
		t.Fatalf("complete --json is not JSON: %v\n%s", err, res.stdout)
	}
	return out
}

func branchOutcome(t *testing.T, out map[string]any, branch string) map[string]any {
	t.Helper()
	for _, b := range asSlice(t, out["branches"]) {
		if m := asMap(t, b); m["branch"] == branch {
			return m
		}
	}
	return nil
}

func TestCompleteDeleteMergedBranchesDeletesOnlyMergedOnes(t *testing.T) {
	ws := createWorkspace(t, "feature-del", []string{"core-pkg"}, "")
	wsRoot := pruneWS{home: ws.home, name: ws.name, repo: ws.rootRepo, wt: ws.rootWT, branch: "feature/feature-del"}
	wsRoot.merge(t)
	// The package branch gets a commit that is never merged.
	writeFile(t, filepath.Join(ws.pkgWTs["core-pkg"], "pkg.txt"), "x\n")
	runGit(t, ws.pkgWTs["core-pkg"], "add", "-A")
	runGit(t, ws.pkgWTs["core-pkg"], "commit", "-q", "-m", "pkg work")
	pkgRepo := filepath.Join(ws.scope, "core-pkg")

	out := completeJSON(t, ws.home, ws.name, "--delete-merged-branches")
	if wsRoot.branchExists(t) {
		t.Error("the merged root branch must be deleted")
	}
	if strings.TrimSpace(runGit(t, pkgRepo, "branch", "--list", "feature/feature-del")) == "" {
		t.Error("an unmerged branch must be kept")
	}
	if b := branchOutcome(t, out, "feature/feature-del"); b == nil {
		t.Fatalf("branches = %v", out["branches"])
	}
	var deleted, kept map[string]any
	for _, b := range asSlice(t, out["branches"]) {
		m := asMap(t, b)
		if m["repo_root"] == ws.rootRepo {
			deleted = m
		} else {
			kept = m
		}
	}
	if deleted == nil || deleted["status"] != "deleted" {
		t.Errorf("root outcome = %v", deleted)
	}
	if kept == nil || kept["status"] != "kept" || !strings.Contains(kept["reason"].(string), "not merged") {
		t.Errorf("package outcome must say it is kept because it is not merged: %v", kept)
	}
	if out["removed_branch"] != true {
		t.Errorf("removed_branch must be true when a branch was deleted: %v", out["removed_branch"])
	}
}

func TestCompleteDeleteMergedBranchesKeepsBranchCheckedOutElsewhere(t *testing.T) {
	home := t.TempDir()
	ws := newPruneWS(t, home, "held")
	ws.merge(t)
	manual := filepath.Join(t.TempDir(), "manual-wt")
	runGit(t, ws.repo, "worktree", "add", "-q", "-f", manual, ws.branch)

	out := completeJSON(t, home, "held", "--delete-merged-branches")
	if !ws.branchExists(t) {
		t.Fatal("a branch checked out in another worktree must never be deleted")
	}
	b := branchOutcome(t, out, ws.branch)
	if b == nil || b["status"] != "kept" || !strings.Contains(b["reason"].(string), "checked out") {
		t.Errorf("outcome = %v", b)
	}
}

func TestCompleteWithoutTheFlagStillKeepsEveryBranch(t *testing.T) {
	home := t.TempDir()
	ws := newPruneWS(t, home, "plain")
	ws.merge(t)
	out := completeJSON(t, home, "plain")
	if !ws.branchExists(t) {
		t.Error("complete without --delete-merged-branches must keep the branch")
	}
	if _, has := out["branches"]; has || out["removed_branch"] != false {
		t.Errorf("the JSON of a plain complete must not change: %v", out)
	}
	human := runE2E(t, t.TempDir(), testEnv(home), "complete", "nothing", "--yes", "--non-interactive")
	if human.code == 0 {
		t.Error("completing an unknown workspace must still fail")
	}
}

func TestCompleteHumanOutputReportsBranchOutcomes(t *testing.T) {
	home := t.TempDir()
	merged := newPruneWS(t, home, "human-merged")
	merged.merge(t)
	res := runE2E(t, t.TempDir(), testEnv(home), "complete", "human-merged", "--yes", "--non-interactive", "--delete-merged-branches")
	res.requireCode(t, 0)
	if !strings.Contains(res.stdout, "feature/human-merged") || !strings.Contains(strings.ToLower(res.stdout), "deleted") {
		t.Errorf("human output must report the deleted branch:\n%s", res.stdout)
	}
	unmerged := newPruneWS(t, home, "human-unmerged")
	unmerged.commitWork(t)
	res = runE2E(t, t.TempDir(), testEnv(home), "complete", "human-unmerged", "--yes", "--non-interactive", "--delete-merged-branches")
	res.requireCode(t, 0)
	if !strings.Contains(res.stdout, "not merged") {
		t.Errorf("human output must say why a branch was kept:\n%s", res.stdout)
	}
}

// ── list ─────────────────────────────────────────────────────────────────────

func TestListShowsSizeAgeAndStaleFlag(t *testing.T) {
	home := t.TempDir()
	fresh := newPruneWS(t, home, "fresh")
	oldWS := newPruneWS(t, home, "ancient")
	backdate(t, home, "ancient", 75)
	env := testEnv(home)

	res := runE2E(t, t.TempDir(), env, "list", "--global", "--json")
	res.requireCode(t, 0)
	var rows []map[string]any
	if err := json.Unmarshal([]byte(res.stdout), &rows); err != nil {
		t.Fatal(err)
	}
	byName := map[string]map[string]any{}
	for _, r := range rows {
		byName[r["name"].(string)] = r
	}
	f, a := byName["fresh"], byName["ancient"]
	if f == nil || a == nil {
		t.Fatalf("rows = %v", rows)
	}
	if intField(t, f, "size_bytes") <= 0 || intField(t, f, "age_days") != 0 || f["stale"] != false {
		t.Errorf("fresh = %v", f)
	}
	if intField(t, a, "age_days") < 74 || a["stale"] != true || intField(t, a, "size_bytes") <= 0 {
		t.Errorf("ancient = %v", a)
	}
	// The healthy fields keep their shape.
	for _, key := range []string{"name", "branch", "path", "repo_root", "status", "package_count"} {
		if _, ok := f[key]; !ok {
			t.Errorf("list row lost %q: %v", key, f)
		}
	}
	if f["status"] != "active" || f["branch"] != "feature/fresh" || f["path"] != fresh.wt || intField(t, f, "package_count") != 0 {
		t.Errorf("healthy fields changed: %v (want path %s)", f, fresh.wt)
	}
	if _, has := f["reason"]; has {
		t.Errorf("a healthy row has no reason: %v", f)
	}

	// The stale threshold is configurable.
	runE2E(t, t.TempDir(), env, "config", "set", "cleanup.stale_days", "100").requireCode(t, 0)
	res = runE2E(t, t.TempDir(), env, "list", "--global", "--json")
	_ = json.Unmarshal([]byte(res.stdout), &rows)
	for _, r := range rows {
		if r["name"] == "ancient" && r["stale"] != false {
			t.Errorf("75 days is not stale with a threshold of 100: %v", r)
		}
	}

	human := runE2E(t, t.TempDir(), env, "list", "--global")
	human.requireCode(t, 0)
	for _, want := range []string{"Size", "Age", "ancient", "fresh"} {
		if !strings.Contains(human.stdout, want) {
			t.Errorf("human list must contain %q:\n%s", want, human.stdout)
		}
	}
	runE2E(t, t.TempDir(), env, "config", "set", "cleanup.stale_days", "60").requireCode(t, 0)
	human = runE2E(t, t.TempDir(), env, "list", "--global")
	if !strings.Contains(human.stdout, "stale") {
		t.Errorf("human list must flag the stale workspace:\n%s", human.stdout)
	}
	_ = oldWS
}

// ── MCP ──────────────────────────────────────────────────────────────────────

func TestMCPPruneReportsWithoutChangingAnything(t *testing.T) {
	home := t.TempDir()
	merged := newPruneWS(t, home, "merged-clean")
	merged.merge(t)
	out := toolJSON(t, t.TempDir(), testEnv(home), "prune", map[string]any{})
	if out["schema"] != "flutree.prune/v1" || out["dry_run"] != true || pruneCandidate(t, out, "merged-clean") == nil {
		t.Fatalf("prune report = %v", out)
	}
	if !exists(merged.wt) {
		t.Fatal("prune without apply is read-only")
	}
}

func TestMCPPruneApplyNeedsConfirmation(t *testing.T) {
	home := t.TempDir()
	env := testEnv(home)
	merged := newPruneWS(t, home, "merged-clean")
	merged.merge(t)
	wip := newPruneWS(t, home, "wip")
	wip.makeDirty(t)

	out := toolJSON(t, t.TempDir(), env, "prune", map[string]any{"apply": true})
	if out["needs_user_input"] != true || out["pruned"] != false {
		t.Fatalf("apply without confirm must ask: %v", out)
	}
	if !exists(merged.wt) {
		t.Fatal("nothing may be removed before the user confirms")
	}

	out = toolJSON(t, t.TempDir(), env, "prune", map[string]any{"apply": true, "confirm": true})
	if exists(merged.wt) || merged.registered(t) || removedStatus(t, out, "merged-clean") != "removed" {
		t.Fatalf("confirmed apply must remove the safe candidate: %v", out)
	}
	if !exists(wip.wt) {
		t.Fatal("a dirty workspace must survive apply without select")
	}

	toolJSON(t, t.TempDir(), env, "prune", map[string]any{"apply": true, "confirm": true, "select": []string{"wip"}})
	if exists(wip.wt) || wip.registered(t) {
		t.Fatal("select must let the agent remove a named dirty workspace once the user confirmed")
	}
}

func TestMCPPruneAsksTheUserWhenTheClientCanElicit(t *testing.T) {
	home := t.TempDir()
	env := testEnv(home)
	merged := newPruneWS(t, home, "merged-clean")
	merged.merge(t)

	c := startMCPClient(t, t.TempDir(), env, true, confirmScript(declineAnswer))
	isErr, out := c.callTool("prune", map[string]any{"apply": true, "confirm": true})
	if isErr || out["user_declined"] != true || out["pruned"] != false {
		t.Fatalf("declined prune = %v", out)
	}
	if len(c.asked) != 1 || !strings.Contains(c.asked[0].Message, "merged-clean") {
		t.Fatalf("the question must name what is removed: %+v", c.asked)
	}
	if !exists(merged.wt) {
		t.Fatal("a declined prune must keep everything")
	}

	c2 := startMCPClient(t, t.TempDir(), env, true, confirmScript(accept(map[string]any{"confirm": true})))
	isErr, out = c2.callTool("prune", map[string]any{"apply": true})
	if isErr || removedStatus(t, out, "merged-clean") != "removed" || exists(merged.wt) {
		t.Fatalf("accepted prune = %v", out)
	}
}

func TestMCPCompleteWorktreeCanDeleteMergedBranches(t *testing.T) {
	home := t.TempDir()
	env := testEnv(home)
	merged := newPruneWS(t, home, "merged-clean")
	merged.merge(t)

	keep := toolJSON(t, t.TempDir(), env, "complete_worktree", map[string]any{"name": "merged-clean", "confirm": true})
	if !merged.branchExists(t) {
		t.Fatal("without delete_merged_branches the branch stays")
	}
	if _, has := keep["branches"]; has {
		t.Errorf("a plain complete_worktree result must not change: %v", keep)
	}

	other := newPruneWS(t, home, "other")
	other.merge(t)
	out := toolJSON(t, t.TempDir(), env, "complete_worktree", map[string]any{"name": "other", "confirm": true, "delete_merged_branches": true})
	if other.branchExists(t) {
		t.Fatal("delete_merged_branches must delete the merged branch")
	}
	if b := branchOutcome(t, out, other.branch); b == nil || b["status"] != "deleted" {
		t.Errorf("branches = %v", out["branches"])
	}
}
