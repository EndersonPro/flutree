//go:build !windows

// Not built on Windows: uses sh fake gh scripts and the symlink-based cleanup helpers.

package integration_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// These tests pin G3 (merge detection without a recorded base): the base of a
// record without base_branch is inferred (configured default base, then
// origin/HEAD, then the closest of develop, main and master), marked as
// inferred, forceable with --base, and squash merges plus branches deleted on
// origin are detected. Origins are local bare repos; no network is used.

// removeRecordedBase drops base_branch from the records of a workspace, as the
// records written before the field existed.
func removeRecordedBase(t *testing.T, home, name string) {
	t.Helper()
	editRegistry(t, home, func(rec map[string]any) {
		if n, _ := rec["name"].(string); n == name || strings.HasPrefix(n, name+"__pkg__") {
			delete(rec, "base_branch")
		}
	})
}

func parseJSONMap(t *testing.T, raw string) map[string]any {
	t.Helper()
	var doc map[string]any
	if err := json.Unmarshal([]byte(raw), &doc); err != nil {
		t.Fatalf("not one JSON document: %v\n%s", err, raw)
	}
	return doc
}

func firstWorktree(t *testing.T, candidate map[string]any) map[string]any {
	t.Helper()
	wts := asSlice(t, candidate["worktrees"])
	if len(wts) == 0 {
		t.Fatalf("candidate has no worktrees: %v", candidate)
	}
	return asMap(t, wts[0])
}

func doctorMergedItem(t *testing.T, home, name string, args ...string) map[string]any {
	t.Helper()
	_, doc := runFlutreeDoctor(t, e2eWorkspace{home: home}, args...)
	return findItem(doctorItems(t, doc, "merged_branches"), "warn", name)
}

// ── inference ─────────────────────────────────────────────────────────────────

func TestPruneAndDoctorInferTheBaseOfARecordWithoutBase(t *testing.T) {
	home := t.TempDir()
	nobase := newPruneWS(t, home, "nobase")
	nobase.merge(t)
	removeRecordedBase(t, home, "nobase")
	recorded := newPruneWS(t, home, "recorded")
	recorded.merge(t)

	res, doc := pruneJSON(t, home)
	res.requireCode(t, 0)
	c := pruneCandidate(t, doc, "nobase")
	if c == nil || c["merged"] != true || c["safe"] != true {
		t.Fatalf("a merged branch without a recorded base must be a safe candidate: %v", c)
	}
	wt := firstWorktree(t, c)
	if wt["base_branch"] != "main" || wt["base_inferred"] != true || wt["base_source"] != "closest" {
		t.Errorf("the inferred base must be reported: %v", wt)
	}
	rec := firstWorktree(t, pruneCandidate(t, doc, "recorded"))
	if rec["base_branch"] != "main" || rec["base_inferred"] != false || rec["base_source"] != "recorded" {
		t.Errorf("a recorded base is not inferred: %v", rec)
	}

	human := runE2E(t, t.TempDir(), testEnv(home), "prune")
	if !strings.Contains(human.stdout, "inferred") || !strings.Contains(human.stdout, "base main") {
		t.Errorf("the text report must mark the inferred base:\n%s", human.stdout)
	}

	item := doctorMergedItem(t, home, "nobase")
	if item == nil || item["base_inferred"] != true || item["base_branch"] != "main" || !strings.Contains(item["message"].(string), "inferred") {
		t.Fatalf("doctor must check the worktree with an inferred base instead of skipping it: %v", item)
	}
	if rec := doctorMergedItem(t, home, "recorded"); rec == nil || rec["base_inferred"] == true {
		t.Errorf("a recorded base is not marked inferred: %v", rec)
	}

	_, doc = pruneJSON(t, home, "--yes")
	if removedStatus(t, doc, "nobase") != "removed" || exists(nobase.wt) {
		t.Errorf("--yes removes the safe merged workspace: %v", doc["removed"])
	}
}

func TestInferenceOrderIsConfigThenOriginHeadThenClosest(t *testing.T) {
	home := t.TempDir()
	w := newPruneWS(t, home, "order")
	w.commitWork(t)
	// release holds the work, main does not.
	runGit(t, w.repo, "branch", "release", w.branch)
	runGit(t, w.repo, "push", "-q", "origin", "release")
	removeRecordedBase(t, home, "order")
	backdate(t, home, "order", 90) // makes it a candidate even when unmerged

	baseOf := func() map[string]any {
		_, doc := pruneJSON(t, home)
		c := pruneCandidate(t, doc, "order")
		if c == nil {
			t.Fatalf("order must be a (stale) candidate: %v", doc)
		}
		return firstWorktree(t, c)
	}

	if wt := baseOf(); wt["base_branch"] != "main" || wt["base_source"] != "closest" || wt["merged"] != false {
		t.Fatalf("with nothing else the closest of develop, main and master wins: %v", wt)
	}

	runGit(t, w.repo, "remote", "set-head", "origin", "release")
	if wt := baseOf(); wt["base_branch"] != "release" || wt["base_source"] != "origin_head" || wt["merged"] != true || wt["base_inferred"] != true {
		t.Fatalf("origin/HEAD must win over the closest: %v", wt)
	}

	runE2E(t, t.TempDir(), testEnv(home), "config", "set", "--project", w.repo, "base_branch", "main").requireCode(t, 0)
	if wt := baseOf(); wt["base_branch"] != "main" || wt["base_source"] != "config" || wt["merged"] != false {
		t.Fatalf("the configured default base must win over origin/HEAD: %v", wt)
	}
}

func TestBaseFlagForcesTheBaseInPruneAndDoctor(t *testing.T) {
	home := t.TempDir()
	w := newPruneWS(t, home, "forced")
	w.commitWork(t)
	runGit(t, w.repo, "branch", "release", w.branch) // merged into release, not into the recorded main

	_, doc := pruneJSON(t, home)
	if pruneCandidate(t, doc, "forced") != nil {
		t.Fatal("setup: the recorded base is main, where the work is not")
	}
	res, doc := pruneJSON(t, home, "--base", "release")
	res.requireCode(t, 0)
	c := pruneCandidate(t, doc, "forced")
	if c == nil || c["merged"] != true {
		t.Fatalf("--base release must be used instead of the recorded main: %v", doc["candidates"])
	}
	if wt := firstWorktree(t, c); wt["base_branch"] != "release" || wt["base_source"] != "flag" || wt["base_inferred"] != true {
		t.Errorf("the forced base must be reported: %v", wt)
	}

	if doctorMergedItem(t, home, "forced") != nil {
		t.Fatal("setup: doctor must not see it merged into main")
	}
	if item := doctorMergedItem(t, home, "forced", "--base", "release"); item == nil || item["base_branch"] != "release" {
		t.Errorf("doctor --base release must check against release: %v", item)
	}
}

func TestAnUnknownBaseKeepsTheWorkspaceUnverifiedNeverMerged(t *testing.T) {
	home := t.TempDir()
	w := newPruneWS(t, home, "lost-base")
	// Nothing develop, main or master is left, and origin/HEAD is not set.
	runGit(t, w.repo, "branch", "-m", "main", "trunk")
	runGit(t, w.repo, "push", "-q", "origin", "trunk")
	runGit(t, w.repo, "update-ref", "-d", "refs/remotes/origin/main")
	// git init may leave a seed branch behind, depending on init.defaultBranch.
	for _, seed := range []string{"master", "develop"} {
		if strings.TrimSpace(runGit(t, w.repo, "branch", "--list", seed)) != "" {
			runGit(t, w.repo, "branch", "-D", seed)
		}
	}
	removeRecordedBase(t, home, "lost-base")
	backdate(t, home, "lost-base", 90)

	res, doc := pruneJSON(t, home, "--yes")
	res.requireCode(t, 0)
	c := pruneCandidate(t, doc, "lost-base")
	if c == nil || c["merged"] != false || c["safe"] != false {
		t.Fatalf("a worktree whose base cannot be inferred is unverified, never safe: %v", c)
	}
	wt := firstWorktree(t, c)
	if intField(t, wt, "unmerged_commits") != -1 || wt["base_inferred"] != false {
		t.Errorf("unverified worktree = %v", wt)
	}
	if !exists(w.wt) {
		t.Error("--yes must not remove an unverified workspace")
	}
	_, report := runFlutreeDoctor(t, e2eWorkspace{home: home})
	var skipped bool
	for _, it := range doctorItems(t, report, "merged_branches") {
		skipped = skipped || strings.Contains(it["message"].(string), "skipped")
	}
	if !skipped {
		t.Errorf("doctor must say it skipped the worktree: %v", doctorItems(t, report, "merged_branches"))
	}
}

// ── squash merges and branches deleted on origin ──────────────────────────────

// squashMerge lands the branch in main as ONE new commit, like a squash merge.
func (w pruneWS) squashMerge(t *testing.T) {
	t.Helper()
	runGit(t, w.repo, "merge", "--squash", w.branch)
	runGit(t, w.repo, "commit", "-q", "-m", "squash "+w.branch)
	runGit(t, w.repo, "push", "-q", "origin", "main")
}

func TestASquashMergedBranchIsMergedAndSafe(t *testing.T) {
	home := t.TempDir()
	w := newPruneWS(t, home, "squashed")
	w.commitWork(t)
	writeFile(t, filepath.Join(w.wt, "second.txt"), "second\n")
	runGit(t, w.wt, "add", "-A")
	runGit(t, w.wt, "commit", "-q", "-m", "second commit")
	w.squashMerge(t)

	res, doc := pruneJSON(t, home)
	res.requireCode(t, 0)
	c := pruneCandidate(t, doc, "squashed")
	if c == nil || c["merged"] != true || c["safe"] != true {
		t.Fatalf("a squash-merged branch must be a safe, merged candidate: %v", doc["candidates"])
	}
	wt := firstWorktree(t, c)
	if wt["merge_method"] != "squash" || intField(t, wt, "unmerged_commits") != 0 {
		t.Errorf("the merge evidence must be reported: %v", wt)
	}
	human := runE2E(t, t.TempDir(), testEnv(home), "prune")
	if !strings.Contains(human.stdout, "squash") {
		t.Errorf("the text report must say how it was merged:\n%s", human.stdout)
	}
	if item := doctorMergedItem(t, home, "squashed"); item == nil || item["merge_method"] != "squash" || !strings.Contains(item["message"].(string), "squash") {
		t.Errorf("doctor must report the squash merge: %v", item)
	}
	_, doc = pruneJSON(t, home, "--yes")
	if removedStatus(t, doc, "squashed") != "removed" || !w.branchExists(t) {
		t.Errorf("--yes removes it and keeps the branch: %v", doc["removed"])
	}
}

func TestABranchWithWorkAfterTheSquashIsNotMerged(t *testing.T) {
	home := t.TempDir()
	w := newPruneWS(t, home, "partial")
	w.commitWork(t)
	w.squashMerge(t)
	writeFile(t, filepath.Join(w.wt, "after.txt"), "work after the squash\n")
	runGit(t, w.wt, "add", "-A")
	runGit(t, w.wt, "commit", "-q", "-m", "after the squash")

	_, doc := pruneJSON(t, home)
	if pruneCandidate(t, doc, "partial") != nil {
		t.Fatalf("content that is not in the base yet must keep the branch unmerged: %v", doc["candidates"])
	}
	if doctorMergedItem(t, home, "partial") != nil {
		t.Error("doctor must not report it merged either")
	}
}

// fakeGH installs a gh that answers like `gh pr list --state merged --json number`.
func fakeGH(t *testing.T, output string, exitCode int) []string {
	t.Helper()
	dir := t.TempDir()
	script := "#!/bin/sh\necho '" + output + "'\nexit " + string(rune('0'+exitCode)) + "\n"
	if err := os.WriteFile(filepath.Join(dir, "gh"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	return []string{"PATH=" + dir + string(os.PathListSeparator) + os.Getenv("PATH")}
}

// goneFromOrigin pushes the workspace branch with tracking and then deletes it
// on origin, as a forge does after merging the pull request.
func (w pruneWS) goneFromOrigin(t *testing.T) {
	t.Helper()
	runGit(t, w.wt, "push", "-q", "-u", "origin", w.branch)
	runGit(t, w.repo, "push", "-q", "origin", "--delete", w.branch)
	runGit(t, w.repo, "fetch", "-q", "--prune", "origin")
}

func TestABranchDeletedOnOriginIsMergedOnlyWhenTheForgeConfirms(t *testing.T) {
	home := t.TempDir()
	w := newPruneWS(t, home, "pr-merged")
	w.commitWork(t)
	w.goneFromOrigin(t)

	run := func(env []string) (e2eResult, map[string]any) {
		res := runE2E(t, t.TempDir(), append(testEnv(home), env...), "prune", "--json")
		return res, parseJSONMap(t, res.stdout)
	}

	// No evidence (a failing forge CLI): graceful, silent, and still unmerged.
	res, doc := run(fakeGH(t, "error: not logged in", 1))
	res.requireCode(t, 0)
	if pruneCandidate(t, doc, "pr-merged") != nil || strings.Contains(res.stderr, "gh") {
		t.Fatalf("a failing forge CLI must be skipped silently and leave the branch unmerged: %v / %s", doc["candidates"], res.stderr)
	}
	tip := strings.TrimSpace(runGit(t, w.wt, "rev-parse", "HEAD"))
	// A merged pull request whose head is an older commit: the work after it
	// is not covered, so the branch stays unmerged.
	res, doc = run(fakeGH(t, `[{"number":7,"headRefOid":"0000000000000000000000000000000000000000"}]`, 0))
	res.requireCode(t, 0)
	if pruneCandidate(t, doc, "pr-merged") != nil {
		t.Fatalf("a merged pull request that does not cover the tip is no evidence: %v", doc["candidates"])
	}
	// A forge that says the pull request whose head is the tip is merged.
	res, doc = run(fakeGH(t, `[{"number":7,"headRefOid":"`+tip+`"}]`, 0))
	res.requireCode(t, 0)
	c := pruneCandidate(t, doc, "pr-merged")
	if c == nil || c["merged"] != true || firstWorktree(t, c)["merge_method"] != "forge_pr" {
		t.Fatalf("the forge confirmation must make it merged: %v", doc["candidates"])
	}
	// A forge that finds no merged pull request.
	_, doc = run(fakeGH(t, `[]`, 0))
	if pruneCandidate(t, doc, "pr-merged") != nil {
		t.Fatal("an empty answer is no evidence")
	}
}

func TestABranchStillOnOriginNeverAsksTheForge(t *testing.T) {
	home := t.TempDir()
	w := newPruneWS(t, home, "still-there")
	w.commitWork(t)
	runGit(t, w.wt, "push", "-q", "-u", "origin", w.branch)

	env := append(testEnv(home), fakeGH(t, `[{"number":9,"headRefOid":"`+strings.TrimSpace(runGit(t, w.wt, "rev-parse", "HEAD"))+`"}]`, 0)...)
	res := runE2E(t, t.TempDir(), env, "prune", "--json")
	res.requireCode(t, 0)
	if pruneCandidate(t, parseJSONMap(t, res.stdout), "still-there") != nil {
		t.Fatal("a branch that is still on origin is not merged because a forge says so")
	}
}
