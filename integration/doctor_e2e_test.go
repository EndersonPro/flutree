//go:build !windows

// Not built on Windows: uses symlinks and chmod permission bits.

package integration_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// These tests pin S3: flutree doctor (CLI and MCP tool) is read-only by
// default, reports each check, has a versioned --json document and only
// applies the safe fixes.

var doctorCheckOrder = []string{
	"registry_vs_disk", "worktree_health", "prunable_worktrees", "source_repos",
	"merged_branches", "dirty_worktrees", "disk_usage", "mcp_binary",
}

func doctorWorkspace(t *testing.T) e2eWorkspace {
	t.Helper()
	return createWorkspace(t, "feature-doctor", []string{"core-pkg"}, "")
}

// runFlutreeDoctor runs `flutree doctor --json <args>` outside any repository and
// decodes the report, which is printed even when the exit code is 1.
func runFlutreeDoctor(t *testing.T, ws e2eWorkspace, args ...string) (e2eResult, map[string]any) {
	t.Helper()
	res := runE2E(t, t.TempDir(), testEnv(ws.home), append([]string{"doctor", "--json"}, args...)...)
	var doc map[string]any
	if err := json.Unmarshal([]byte(res.stdout), &doc); err != nil {
		t.Fatalf("doctor --json stdout is not one JSON document: %v\nstdout:\n%s\nstderr:\n%s", err, res.stdout, res.stderr)
	}
	return res, doc
}

func doctorCheck(t *testing.T, doc map[string]any, id string) map[string]any {
	t.Helper()
	for _, c := range asSlice(t, doc["checks"]) {
		if m := asMap(t, c); m["id"] == id {
			return m
		}
	}
	t.Fatalf("report has no check %q: %v", id, doc["checks"])
	return nil
}

func doctorItems(t *testing.T, doc map[string]any, id string) []map[string]any {
	t.Helper()
	var out []map[string]any
	for _, it := range asSlice(t, doctorCheck(t, doc, id)["items"]) {
		out = append(out, asMap(t, it))
	}
	return out
}

func findItem(items []map[string]any, status, subject string) map[string]any {
	for _, it := range items {
		if it["status"] == status && (subject == "" || it["subject"] == subject) {
			return it
		}
	}
	return nil
}

func fixActions(t *testing.T, doc map[string]any) map[string]bool {
	t.Helper()
	got := map[string]bool{}
	for _, f := range asSlice(t, doc["fixes"]) {
		m := asMap(t, f)
		got[m["action"].(string)+"|"+m["subject"].(string)] = true
	}
	return got
}

func TestDoctorHealthyWorkspaceReportIsStableAndReadOnly(t *testing.T) {
	ws := doctorWorkspace(t)
	before, _ := os.ReadFile(registryPath(ws.home))

	res, doc := runFlutreeDoctor(t, ws)
	res.requireCode(t, 0)
	if doc["schema"] != "flutree.doctor/v1" || doc["ok"] != true {
		t.Fatalf("schema/ok = %v/%v", doc["schema"], doc["ok"])
	}
	summary := asMap(t, doc["summary"])
	if intField(t, summary, "err") != 0 || intField(t, summary, "ok") == 0 {
		t.Errorf("summary = %v", summary)
	}
	checks := asSlice(t, doc["checks"])
	if len(checks) != len(doctorCheckOrder) {
		t.Fatalf("checks = %d, want %d: %v", len(checks), len(doctorCheckOrder), checks)
	}
	for i, id := range doctorCheckOrder {
		c := asMap(t, checks[i])
		if c["id"] != id || c["title"] == "" {
			t.Errorf("check %d = %v, want id %s", i, c, id)
		}
		if c["status"] == "err" {
			t.Errorf("healthy workspace: check %s is err: %v", id, c)
		}
	}
	if fixes := asSlice(t, doc["fixes"]); len(fixes) != 0 {
		t.Errorf("a healthy workspace has no fixes: %v", fixes)
	}
	if _, has := doc["applied"]; has {
		t.Errorf("a read-only run has no applied list: %v", doc["applied"])
	}

	disk := findItem(doctorItems(t, doc, "disk_usage"), "ok", ws.name)
	if disk == nil || intField(t, disk, "size_bytes") <= 0 {
		t.Errorf("disk_usage must report a size for %s: %v", ws.name, doctorItems(t, doc, "disk_usage"))
	}
	if findItem(doctorItems(t, doc, "mcp_binary"), "ok", "handshake") == nil {
		t.Errorf("the MCP binary must answer the handshake: %v", doctorItems(t, doc, "mcp_binary"))
	}

	if after, _ := os.ReadFile(registryPath(ws.home)); string(after) != string(before) {
		t.Error("doctor without --fix must not modify the registry")
	}
}

func TestDoctorHumanOutputIsGroupedByCheck(t *testing.T) {
	ws := doctorWorkspace(t)
	res := runE2E(t, t.TempDir(), testEnv(ws.home), "doctor")
	res.requireCode(t, 0)
	for _, want := range []string{"Registry vs disk", "Worktree health", "Prunable worktrees", "Source repositories",
		"Merged branches", "Dirty worktrees", "Disk usage", "MCP binary", "[OK]", "Summary:"} {
		if !strings.Contains(res.stdout, want) {
			t.Errorf("doctor output must contain %q:\n%s", want, res.stdout)
		}
	}

	if err := os.RemoveAll(ws.pkgWTs["core-pkg"]); err != nil {
		t.Fatal(err)
	}
	broken := runE2E(t, t.TempDir(), testEnv(ws.home), "doctor")
	broken.requireCode(t, 1)
	if !strings.Contains(broken.stdout, "[ERR]") || !strings.Contains(broken.stdout, "[WARN]") {
		t.Errorf("a missing folder must print [ERR] and the prunable [WARN]:\n%s", broken.stdout)
	}
}

func TestDoctorReportsRegistryEntriesWithoutAFolder(t *testing.T) {
	ws := doctorWorkspace(t)
	if err := os.RemoveAll(ws.pkgWTs["core-pkg"]); err != nil {
		t.Fatal(err)
	}
	res, doc := runFlutreeDoctor(t, ws)
	res.requireCode(t, 1)
	if doc["ok"] != false {
		t.Errorf("ok must be false with an [ERR]: %v", doc["ok"])
	}
	if doctorCheck(t, doc, "registry_vs_disk")["status"] != "err" {
		t.Errorf("registry_vs_disk must be err: %v", doctorCheck(t, doc, "registry_vs_disk"))
	}
	record := ws.name + "__pkg__core-pkg"
	if findItem(doctorItems(t, doc, "registry_vs_disk"), "err", record) == nil {
		t.Errorf("the entry %s must be reported: %v", record, doctorItems(t, doc, "registry_vs_disk"))
	}
	fixes := fixActions(t, doc)
	if !fixes["remove_registry_entry|"+record] || !fixes["remove_worktree_metadata|"+ws.pkgWTs["core-pkg"]] {
		t.Errorf("the safe fixes must be listed: %v", fixes)
	}
}

func TestDoctorReportsOrphanWorktreeFolders(t *testing.T) {
	ws := doctorWorkspace(t)
	stray := filepath.Join(ws.home, "Documents", "worktrees", ws.name, "packages", "stray-pkg")
	if err := os.MkdirAll(stray, 0o755); err != nil {
		t.Fatal(err)
	}
	res, doc := runFlutreeDoctor(t, ws)
	res.requireCode(t, 0)
	var found bool
	for _, it := range doctorItems(t, doc, "registry_vs_disk") {
		if it["status"] == "warn" && realPath(t, it["path"].(string)) == realPath(t, stray) {
			found = true
		}
	}
	if !found {
		t.Errorf("the orphan folder must be a warn: %v", doctorItems(t, doc, "registry_vs_disk"))
	}
}

func TestDoctorReportsAWorkspaceWhoseSourceCloneIsGone(t *testing.T) {
	ws := doctorWorkspace(t)
	if err := os.RemoveAll(ws.rootRepo); err != nil {
		t.Fatal(err)
	}
	res, doc := runFlutreeDoctor(t, ws)
	res.requireCode(t, 1)
	item := findItem(doctorItems(t, doc, "source_repos"), "err", ws.rootRepo)
	if item == nil || !strings.Contains(item["message"].(string), ws.name) {
		t.Errorf("the missing source clone must be an err naming the workspace: %v", doctorItems(t, doc, "source_repos"))
	}
	if findItem(doctorItems(t, doc, "worktree_health"), "err", "") != nil {
		t.Errorf("a missing source clone is reported once, under source_repos: %v", doctorItems(t, doc, "worktree_health"))
	}
}

func TestDoctorReportsBrokenWorktrees(t *testing.T) {
	ws := doctorWorkspace(t)
	if err := os.WriteFile(filepath.Join(ws.rootWT, ".git"), []byte("not a gitfile\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	res, doc := runFlutreeDoctor(t, ws)
	res.requireCode(t, 1)
	item := findItem(doctorItems(t, doc, "worktree_health"), "err", ws.name)
	if item == nil || !strings.Contains(item["message"].(string), "gitdir_missing") {
		t.Errorf("a corrupt gitdir must be reported with its reason: %v", doctorItems(t, doc, "worktree_health"))
	}
}

func TestDoctorReportsPrunableWorktreeEntriesPerSourceRepo(t *testing.T) {
	ws := doctorWorkspace(t)
	// A worktree git tracks but whose folder is gone, unrelated to the registry.
	extra := filepath.Join(t.TempDir(), "manual-wt")
	runGit(t, ws.rootRepo, "worktree", "add", "-q", "-b", "manual", extra)
	if err := os.RemoveAll(extra); err != nil {
		t.Fatal(err)
	}
	res, doc := runFlutreeDoctor(t, ws)
	res.requireCode(t, 0) // a prunable entry is a warning
	item := findItem(doctorItems(t, doc, "prunable_worktrees"), "warn", ws.rootRepo)
	if item == nil || realPath(t, filepath.Dir(item["path"].(string))) != realPath(t, filepath.Dir(extra)) {
		t.Errorf("the prunable entry must be reported for its source repo: %v", doctorItems(t, doc, "prunable_worktrees"))
	}
	for action := range fixActions(t, doc) {
		if strings.HasPrefix(action, "remove_worktree_metadata|") {
			t.Errorf("a worktree flutree does not manage must never get a fix: %v", fixActions(t, doc))
		}
	}
	if !strings.Contains(item["message"].(string), "not managed by flutree") {
		t.Errorf("the entry must say flutree leaves it alone: %v", item["message"])
	}
}

func TestDoctorDoesNotReportUnmergedBranches(t *testing.T) {
	ws := doctorWorkspace(t)
	writeFile(t, filepath.Join(ws.rootWT, "feature.txt"), "work\n")
	runGit(t, ws.rootWT, "add", "-A")
	runGit(t, ws.rootWT, "commit", "-q", "-m", "feature work")

	_, doc := runFlutreeDoctor(t, ws)
	if findItem(doctorItems(t, doc, "merged_branches"), "warn", "") != nil {
		t.Fatalf("an unmerged branch must not be reported: %v", doctorItems(t, doc, "merged_branches"))
	}
}

func TestDoctorReportsBranchesMergedIntoOrigin(t *testing.T) {
	ws := doctorWorkspace(t)
	writeFile(t, filepath.Join(ws.rootWT, "feature.txt"), "work\n")
	runGit(t, ws.rootWT, "add", "-A")
	runGit(t, ws.rootWT, "commit", "-q", "-m", "feature work")
	runGit(t, ws.rootRepo, "merge", "-q", "--ff-only", "feature/feature-doctor")
	runGit(t, ws.rootRepo, "push", "-q", "origin", "main")

	res, doc := runFlutreeDoctor(t, ws)
	res.requireCode(t, 0)
	item := findItem(doctorItems(t, doc, "merged_branches"), "warn", ws.name)
	if item == nil || !strings.Contains(item["message"].(string), "merged into origin/main") {
		t.Fatalf("the merged root branch must be reported against origin/main: %v", doctorItems(t, doc, "merged_branches"))
	}
	if findItem(doctorItems(t, doc, "merged_branches"), "warn", ws.name+"__pkg__core-pkg") != nil {
		t.Errorf("a package branch with no commits of its own is not merged work: %v", doctorItems(t, doc, "merged_branches"))
	}
}

func TestDoctorMergedBranchesUseTheLocalBaseWithoutAnOriginRef(t *testing.T) {
	ws := doctorWorkspace(t)
	writeFile(t, filepath.Join(ws.rootWT, "feature.txt"), "work\n")
	runGit(t, ws.rootWT, "add", "-A")
	runGit(t, ws.rootWT, "commit", "-q", "-m", "feature work")
	runGit(t, ws.rootRepo, "merge", "-q", "--ff-only", "feature/feature-doctor")
	runGit(t, ws.rootRepo, "remote", "remove", "origin")

	_, doc := runFlutreeDoctor(t, ws)
	item := findItem(doctorItems(t, doc, "merged_branches"), "warn", ws.name)
	if item == nil || !strings.Contains(item["message"].(string), "merged into main") {
		t.Errorf("without origin/main the local base is used: %v", doctorItems(t, doc, "merged_branches"))
	}
}

func TestDoctorReportsUnknownMergeStateWhenThereIsNoReflog(t *testing.T) {
	ws := doctorWorkspace(t)
	writeFile(t, filepath.Join(ws.rootWT, "feature.txt"), "work\n")
	runGit(t, ws.rootWT, "add", "-A")
	runGit(t, ws.rootWT, "commit", "-q", "-m", "feature work")
	runGit(t, ws.rootRepo, "merge", "-q", "--ff-only", "feature/feature-doctor")
	runGit(t, ws.rootRepo, "remote", "remove", "origin")
	runGit(t, ws.rootRepo, "config", "core.logAllRefUpdates", "false")
	runGit(t, ws.rootRepo, "reflog", "expire", "--expire=now", "--all")

	_, doc := runFlutreeDoctor(t, ws)
	item := findItem(doctorItems(t, doc, "merged_branches"), "warn", ws.name)
	if item == nil || !strings.Contains(item["message"].(string), "merge state unknown") {
		t.Errorf("a branch without a reflog must be reported as unknown, not silently unmerged: %v", doctorItems(t, doc, "merged_branches"))
	}
}

func TestDoctorReportsDirtyWorktrees(t *testing.T) {
	ws := doctorWorkspace(t)
	writeFile(t, filepath.Join(ws.rootWT, "scratch.txt"), "wip\n")
	res, doc := runFlutreeDoctor(t, ws)
	res.requireCode(t, 0)
	if findItem(doctorItems(t, doc, "dirty_worktrees"), "warn", ws.name) == nil {
		t.Errorf("a dirty root must be a warn: %v", doctorItems(t, doc, "dirty_worktrees"))
	}
	if findItem(doctorItems(t, doc, "dirty_worktrees"), "warn", ws.name+"__pkg__core-pkg") != nil {
		t.Errorf("a clean package must not be reported: %v", doctorItems(t, doc, "dirty_worktrees"))
	}
}

func TestDoctorReportsWorktreesItCouldNotInspectForChanges(t *testing.T) {
	ws := doctorWorkspace(t)
	gitDir := strings.TrimSpace(runGit(t, ws.rootWT, "rev-parse", "--absolute-git-dir"))
	writeFile(t, filepath.Join(gitDir, "index"), "this is not a git index\n")

	_, doc := runFlutreeDoctor(t, ws)
	item := findItem(doctorItems(t, doc, "dirty_worktrees"), "warn", ws.name)
	if item == nil || !strings.Contains(item["message"].(string), "could not check") {
		t.Fatalf("a failed git status must be a warning naming the worktree: %v", doctorItems(t, doc, "dirty_worktrees"))
	}
}

func TestDoctorDiskSizeWalksTheFolderAndSkipsSymlinks(t *testing.T) {
	ws := doctorWorkspace(t)
	size := func() int {
		_, doc := runFlutreeDoctor(t, ws)
		item := findItem(doctorItems(t, doc, "disk_usage"), "ok", ws.name)
		if item == nil {
			t.Fatalf("no disk_usage item for %s: %v", ws.name, doctorItems(t, doc, "disk_usage"))
		}
		return intField(t, item, "size_bytes")
	}
	before := size()

	writeFile(t, filepath.Join(ws.rootWT, "big.bin"), strings.Repeat("x", 200_000))
	huge := filepath.Join(t.TempDir(), "huge.bin")
	writeFile(t, huge, strings.Repeat("y", 5_000_000))
	if err := os.Symlink(huge, filepath.Join(ws.rootWT, "link.bin")); err != nil {
		t.Fatal(err)
	}
	grown := size() - before
	if grown < 200_000 || grown > 1_000_000 {
		t.Errorf("size grew by %d bytes, want ~200000 (the 5MB symlink target must be skipped)", grown)
	}
}

func TestDoctorFixYesAppliesOnlySafeActions(t *testing.T) {
	ws := doctorWorkspace(t)
	pkgWT := ws.pkgWTs["core-pkg"]
	stray := filepath.Join(ws.home, "Documents", "worktrees", ws.name, "packages", "stray-pkg")
	if err := os.MkdirAll(stray, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.RemoveAll(pkgWT); err != nil {
		t.Fatal(err)
	}

	res, doc := runFlutreeDoctor(t, ws, "--fix", "--yes")
	res.requireCode(t, 0) // after the fixes no [ERR] remains
	applied := asSlice(t, doc["applied"])
	if len(applied) != 2 {
		t.Fatalf("want 2 applied fixes (entry + prune), got %v", applied)
	}
	for _, a := range applied {
		if asMap(t, a)["status"] != "applied" {
			t.Errorf("fix not applied: %v", a)
		}
	}

	_, records := readRegistryRecords(t, ws.home)
	if len(records) != 1 || records[0]["name"] != ws.name {
		t.Errorf("only the entry whose folder is gone is removed: %v", records)
	}
	if !exists(ws.rootWT) || !exists(stray) {
		t.Error("--fix must never delete folders (root worktree, orphan)")
	}
	if branches := runGit(t, pkgSourceRepo(ws), "branch", "--list", "feature/feature-doctor"); !strings.Contains(branches, "feature/feature-doctor") {
		t.Errorf("--fix must never delete branches, got %q", branches)
	}
	if list := runGit(t, pkgSourceRepo(ws), "worktree", "list", "--porcelain"); strings.Contains(list, "prunable") || strings.Contains(list, "core-pkg"+string(filepath.Separator)) {
		t.Errorf("the git metadata of the removed worktree must be gone:\n%s", list)
	}
}

func TestDoctorFixWithoutYesRefusesWhenThereIsNoTerminal(t *testing.T) {
	ws := doctorWorkspace(t)
	if err := os.RemoveAll(ws.pkgWTs["core-pkg"]); err != nil {
		t.Fatal(err)
	}
	before, _ := os.ReadFile(registryPath(ws.home))

	for _, args := range [][]string{{"doctor", "--fix"}, {"doctor", "--fix", "--json"}} {
		res := runE2E(t, t.TempDir(), testEnv(ws.home), args...)
		res.requireCode(t, 2)
		if !strings.Contains(res.stderr, "Confirmation required in non-interactive mode") || !strings.Contains(res.stderr, "--yes") {
			t.Errorf("%v must say it needs --yes:\n%s", args, res.stderr)
		}
		if after, _ := os.ReadFile(registryPath(ws.home)); string(after) != string(before) {
			t.Errorf("%v must not change anything without confirmation", args)
		}
	}
}

func TestDoctorFixWithNothingToFixDoesNotAsk(t *testing.T) {
	ws := doctorWorkspace(t)
	res := runE2E(t, t.TempDir(), testEnv(ws.home), "doctor", "--fix")
	res.requireCode(t, 0)
	if !strings.Contains(res.stdout, "Nothing to fix") {
		t.Errorf("expected 'Nothing to fix':\n%s", res.stdout)
	}
}

func TestDoctorRejectsPositionalArguments(t *testing.T) {
	ws := doctorWorkspace(t)
	runE2E(t, t.TempDir(), testEnv(ws.home), "doctor", "extra").requireCode(t, 2)
}

func TestDoctorMCPToolIsReadOnlyUnlessFixIsConfirmed(t *testing.T) {
	ws := doctorWorkspace(t)
	if err := os.RemoveAll(ws.pkgWTs["core-pkg"]); err != nil {
		t.Fatal(err)
	}
	env := testEnv(ws.home)
	cwd := t.TempDir()
	before, _ := os.ReadFile(registryPath(ws.home))
	record := ws.name + "__pkg__core-pkg"

	report := toolJSON(t, cwd, env, "doctor", map[string]any{})
	if report["schema"] != "flutree.doctor/v1" || report["ok"] != false || !fixActions(t, report)["remove_registry_entry|"+record] {
		t.Fatalf("read-only doctor report = %v", report)
	}
	if after, _ := os.ReadFile(registryPath(ws.home)); string(after) != string(before) {
		t.Fatal("the doctor tool without fix must not modify the registry")
	}

	ask := toolJSON(t, cwd, env, "doctor", map[string]any{"fix": true})
	if ask["needs_user_input"] != true || ask["fixed"] != false {
		t.Fatalf("fix without confirm must ask the user: %v", ask)
	}
	if after, _ := os.ReadFile(registryPath(ws.home)); string(after) != string(before) {
		t.Fatal("fix without confirm must not modify the registry")
	}

	done := toolJSON(t, cwd, env, "doctor", map[string]any{"fix": true, "confirm": true})
	if len(asSlice(t, done["applied"])) != 2 || done["ok"] != true {
		t.Fatalf("fix with confirm must apply both fixes and re-check: %v", done)
	}
	if _, records := readRegistryRecords(t, ws.home); len(records) != 1 {
		t.Errorf("the gone entry must be removed: %v", records)
	}
	if !exists(ws.rootWT) {
		t.Error("the doctor tool must never delete folders")
	}
}

// S6(1): --fix removes the git metadata of the flutree worktree only; a
// worktree the user added by hand and whose folder is gone stays listed.
func TestDoctorFixLeavesUnrelatedMissingWorktreesAlone(t *testing.T) {
	ws := doctorWorkspace(t)
	src := pkgSourceRepo(ws)
	extra := filepath.Join(t.TempDir(), "manual-wt")
	runGit(t, src, "worktree", "add", "-q", "-b", "manual", extra)
	if err := os.RemoveAll(extra); err != nil {
		t.Fatal(err)
	}
	if err := os.RemoveAll(ws.pkgWTs["core-pkg"]); err != nil {
		t.Fatal(err)
	}

	_, plan := runFlutreeDoctor(t, ws)
	var sawDescription bool
	for _, f := range asSlice(t, plan["fixes"]) {
		if d := asMap(t, f)["description"].(string); strings.HasPrefix(d, "remove git metadata of ") && strings.Contains(d, " in "+src) {
			sawDescription = true
		}
		if strings.Contains(asMap(t, f)["description"].(string), "git worktree prune") {
			t.Errorf("no fix may describe a repository-wide prune: %v", f)
		}
	}
	if !sawDescription {
		t.Errorf("the fix must read 'remove git metadata of <path> in <repo>': %v", plan["fixes"])
	}
	runFlutreeDoctor(t, ws, "--fix", "--yes")

	list := runGit(t, src, "worktree", "list", "--porcelain")
	if !strings.Contains(list, filepath.Base(extra)) || !strings.Contains(list, "prunable") {
		t.Errorf("the unrelated worktree must still be listed as prunable:\n%s", list)
	}
	if strings.Contains(list, ws.name) {
		t.Errorf("the flutree worktree metadata must be gone:\n%s", list)
	}
}

// S6(2): a root folder that is gone while package folders still exist removes
// nothing for the workspace and points to `complete --force`.
func TestDoctorFixKeepsEverythingWhenPackageFoldersStillExist(t *testing.T) {
	ws := doctorWorkspace(t)
	if err := os.RemoveAll(ws.rootWT); err != nil {
		t.Fatal(err)
	}
	before, _ := os.ReadFile(registryPath(ws.home))

	res, doc := runFlutreeDoctor(t, ws, "--fix", "--yes")
	if after, _ := os.ReadFile(registryPath(ws.home)); string(after) != string(before) {
		t.Errorf("no registry entry of the workspace may be removed:\n%s", after)
	}
	for action := range fixActions(t, doc) {
		t.Errorf("no fix may be offered for the workspace, got %s", action)
	}
	if !exists(ws.pkgWTs["core-pkg"]) {
		t.Error("the package folder must survive")
	}
	var hint bool
	for _, it := range doctorItems(t, doc, "registry_vs_disk") {
		if m, _ := it["message"].(string); strings.Contains(m, "complete "+ws.name+" --force") {
			hint = true
		}
	}
	if !hint {
		t.Errorf("the report must suggest 'flutree complete %s --force': %v", ws.name, doctorItems(t, doc, "registry_vs_disk"))
	}
	if res.code != 1 {
		t.Errorf("the missing root is still an [ERR], exit = %d", res.code)
	}
	if list := runGit(t, ws.rootRepo, "worktree", "list", "--porcelain"); !strings.Contains(list, "prunable") {
		t.Errorf("git metadata of the workspace must be left as it was:\n%s", list)
	}
}

// S6(2): the root and every package folder gone removes the whole workspace.
func TestDoctorFixRemovesAWorkspaceWhoseFoldersAreAllGone(t *testing.T) {
	ws := doctorWorkspace(t)
	if err := os.RemoveAll(ws.rootWT); err != nil {
		t.Fatal(err)
	}
	if err := os.RemoveAll(ws.pkgWTs["core-pkg"]); err != nil {
		t.Fatal(err)
	}

	res, doc := runFlutreeDoctor(t, ws, "--fix", "--yes")
	res.requireCode(t, 0)
	if n := len(asSlice(t, doc["applied"])); n != 4 {
		t.Errorf("want 4 applied fixes (2 entries + 2 metadata), got %v", doc["applied"])
	}
	_, records := readRegistryRecords(t, ws.home)
	for _, r := range records {
		if strings.HasPrefix(r["name"].(string), ws.name) {
			t.Errorf("workspace record left behind: %v", r)
		}
	}
	if len(records) != 0 {
		t.Errorf("no record may remain: %v", records)
	}
	for _, repo := range []string{ws.rootRepo, pkgSourceRepo(ws)} {
		if list := runGit(t, repo, "worktree", "list", "--porcelain"); strings.Contains(list, "feature-doctor") {
			t.Errorf("git metadata of the workspace must be gone in %s:\n%s", repo, list)
		}
	}
}
