//go:build !windows

// Not built on Windows: uses symlinks and the cleanup helpers.

package integration_test

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// These tests pin the H4 cleanup gaps found in 2.3.0: orphan worktrees of a
// repository the registry does not know, honest removal results when paths go
// through a symlink, and base inference ties. Scratch repos, origins and HOME
// live in t.TempDir() directories outside the worktree.

// symlinkedHome returns a HOME path that is a symlink to a real temp directory,
// like /tmp -> /private/tmp on macOS: the registry stores the symlinked paths
// while git prints the resolved ones.
func symlinkedHome(t *testing.T) string {
	t.Helper()
	real := t.TempDir()
	link := filepath.Join(t.TempDir(), "home-link")
	if err := os.Symlink(real, link); err != nil {
		t.Fatal(err)
	}
	return link
}

// gitListsWorktree reports whether repo's `git worktree list` has a worktree at
// path, comparing resolved paths (git prints the resolved ones). Unlike
// worktreeListed it does not match the main worktree by base name.
func gitListsWorktree(t *testing.T, repo, path string) bool {
	t.Helper()
	want := realPathLoose(path)
	for _, line := range strings.Split(runGit(t, repo, "worktree", "list", "--porcelain"), "\n") {
		if p, ok := strings.CutPrefix(line, "worktree "); ok && realPathLoose(p) == want {
			return true
		}
	}
	return false
}

// ── H4.1: orphan worktrees of an unknown repository ───────────────────────────

func TestPruneResolvesAnOrphanWorktreeOfARepositoryTheRegistryDoesNotKnow(t *testing.T) {
	home := t.TempDir()
	keeper := newPruneWS(t, home, "keeper")
	stranger := filepath.Join(t.TempDir(), "stranger")
	initRepo(t, stranger)
	orphan := filepath.Join(worktreesRoot(home), "adhoc", "root", "stranger-wt")
	runGit(t, stranger, "worktree", "add", "-b", "adhoc-branch", orphan, "main")

	res, doc := pruneJSON(t, home)
	res.requireCode(t, 0)
	e := unregisteredEntry(t, doc, "adhoc/root/stranger-wt")
	if e == nil {
		t.Fatalf("the orphan must be listed: %v", doc["unregistered"])
	}
	if e["kind"] != "live_worktree" || e["removable"] != true || e["owner_from_gitdir"] != true {
		t.Fatalf("an orphan whose owner resolves from its gitdir is a removable live_worktree: %v", e)
	}
	if got, _ := e["repo_root"].(string); realPathLoose(got) != realPathLoose(stranger) {
		t.Errorf("repo_root = %q, want the owning repository %q", got, stranger)
	}
	if e["safe"] != true {
		t.Errorf("a clean orphan with nothing unmerged is safe: %v", e)
	}
	if e["base_inferred"] != true || e["base_branch"] != "main" || e["base_source"] != "closest" {
		t.Errorf("an orphan has no recorded base, so it reports the inferred one: base_inferred=true base_branch=main base_source=closest, got %v", e)
	}
	human := runE2E(t, t.TempDir(), testEnv(home), "prune")
	if !strings.Contains(human.stdout, "adhoc/root/stranger-wt") || strings.Contains(human.stdout, "never removed") {
		t.Errorf("the text report must offer the orphan for removal:\n%s", human.stdout)
	}
	_, report := runFlutreeDoctor(t, e2eWorkspace{home: home})
	var found bool
	for _, it := range doctorItems(t, report, "registry_vs_disk") {
		if it["kind"] == "live_worktree" && strings.Contains(it["message"].(string), "git worktree remove") {
			found = true
		}
	}
	if !found {
		t.Errorf("doctor must report the orphan and how prune removes it: %v", doctorItems(t, report, "registry_vs_disk"))
	}

	// Unpushed commits are refused unless the orphan is selected.
	writeFile(t, filepath.Join(orphan, "work.txt"), "unpushed\n")
	runGit(t, orphan, "add", "-A")
	runGit(t, orphan, "commit", "-q", "-m", "unpushed")
	writeFile(t, filepath.Join(orphan, "scratch.txt"), "wip\n")
	_, doc = pruneJSON(t, home, "--include-unregistered", "--yes")
	if !exists(orphan) || removedStatus(t, doc, "adhoc/root/stranger-wt") != "" {
		t.Fatalf("an orphan with unpushed commits must not be removed by --yes: %v", doc["removed"])
	}
	e = unregisteredEntry(t, doc, "adhoc/root/stranger-wt")
	if e["safe"] != false || intField(t, asMap(t, e["would_lose"]), "unmerged_commits") != 1 {
		t.Errorf("the entry must show what it would lose: %v", e)
	}

	_, doc = pruneJSON(t, home, "--include-unregistered", "--yes", "--select", "adhoc/root/stranger-wt")
	if removedStatus(t, doc, "adhoc/root/stranger-wt") != "removed" || exists(orphan) || gitListsWorktree(t, stranger, orphan) {
		t.Fatalf("a selected orphan is removed through git worktree remove in its owning repository: %v", doc["removed"])
	}
	if strings.TrimSpace(runGit(t, stranger, "branch", "--list", "adhoc-branch")) == "" {
		t.Error("branches are never deleted")
	}
	if !keeper.registered(t) || !exists(keeper.wt) {
		t.Error("registered workspaces are untouched")
	}
}

func TestPruneKeepsForeignGitWhenTheOwnerCannotBeResolved(t *testing.T) {
	home := t.TempDir()
	newPruneWS(t, home, "keeper")
	standalone := filepath.Join(worktreesRoot(home), "plain", "root", "standalone")
	initRepo(t, standalone)

	_, doc := pruneJSON(t, home, "--include-unregistered", "--yes")
	e := unregisteredEntry(t, doc, "plain/root/standalone")
	if e == nil || e["kind"] != "foreign_git" || e["removable"] != false {
		t.Fatalf("a standalone clone has no owner to resolve: it stays foreign_git: %v", e)
	}
	if !exists(standalone) {
		t.Error("foreign_git is never removed")
	}
}

// ── H4.2: honest removal results ──────────────────────────────────────────────

// Reproduces the false "registry entry and git metadata removed (the folders
// were already gone)" report: registry paths go through a symlink while git
// lists the resolved ones, so the metadata was never removed.
func TestPruneRemovesGitMetadataWhenPathsGoThroughASymlink(t *testing.T) {
	home := symlinkedHome(t)
	w := newPruneWS(t, home, "viasym")
	if !strings.HasPrefix(w.wt, home) {
		t.Fatalf("setup: the worktree %q must be registered through the symlink %q", w.wt, home)
	}
	if err := os.RemoveAll(w.wt); err != nil {
		t.Fatal(err)
	}
	if !gitListsWorktree(t, w.repo, w.wt) {
		t.Fatal("setup: git must still list the worktree whose folder was deleted by hand")
	}

	res, doc := pruneJSON(t, home, "--yes")
	res.requireCode(t, 0)
	if removedStatus(t, doc, "viasym") != "removed" {
		t.Fatalf("the missing workspace must be removed: %v", doc["removed"])
	}
	if gitListsWorktree(t, w.repo, w.wt) {
		t.Errorf("prune reported success but git still lists the worktree: %v", doc["removed"])
	}
}

// ── H4.3: base inference ties ─────────────────────────────────────────────────

// tiedWorkspace builds a workspace without a recorded base whose branch is at
// the same distance from develop and main, and whose work was squash-merged
// into main only: develop and main each hold one commit the branch lacks.
func tiedWorkspace(t *testing.T, home, name string) pruneWS {
	t.Helper()
	w := newPruneWS(t, home, name)
	w.commitWork(t)
	// git init may leave a seed master behind, which would be closer than both.
	if strings.TrimSpace(runGit(t, w.repo, "branch", "--list", "master")) != "" {
		runGit(t, w.repo, "branch", "-D", "master")
	}
	runGit(t, w.repo, "branch", "develop", "main")
	runGit(t, w.repo, "checkout", "-q", "develop")
	writeFile(t, filepath.Join(w.repo, "develop-only.txt"), "develop\n")
	runGit(t, w.repo, "add", "-A")
	runGit(t, w.repo, "commit", "-q", "-m", "develop only")
	runGit(t, w.repo, "push", "-q", "origin", "develop")
	runGit(t, w.repo, "checkout", "-q", "main")
	w.squashMerge(t)
	removeRecordedBase(t, home, name)
	return w
}

func candidateByBase(t *testing.T, wt map[string]any, base string) map[string]any {
	t.Helper()
	for _, c := range asSlice(t, wt["base_candidates"]) {
		if m := asMap(t, c); m["base"] == base {
			return m
		}
	}
	return nil
}

func TestPruneReportsEveryTiedBaseAndNeverRemovesOnAnAmbiguousMerge(t *testing.T) {
	home := t.TempDir()
	w := tiedWorkspace(t, home, "tied")
	backdate(t, home, "tied", 90) // a candidate whatever its merge state

	res, doc := pruneJSON(t, home, "--yes")
	res.requireCode(t, 0)
	c := pruneCandidate(t, doc, "tied")
	if c == nil {
		t.Fatalf("tied must be a (stale) candidate: %v", doc["candidates"])
	}
	wt := firstWorktree(t, c)
	if wt["base_ambiguous"] != true || wt["base_source"] != "closest" || wt["base_inferred"] != true {
		t.Fatalf("a tie must be marked base_ambiguous, not picked silently: %v", wt)
	}
	if got := len(asSlice(t, wt["base_candidates"])); got != 2 {
		t.Fatalf("every tied candidate is reported, got %d: %v", got, wt["base_candidates"])
	}
	mainC, devC := candidateByBase(t, wt, "main"), candidateByBase(t, wt, "develop")
	if mainC == nil || devC == nil || mainC["merged"] != true || mainC["merge_method"] != "squash" || devC["merged"] != false {
		t.Fatalf("each candidate carries its own merged state (squash into main only): main=%v develop=%v", mainC, devC)
	}
	if c["safe"] != false || c["merged"] != false {
		t.Errorf("merged into only one of the tied bases is never safe: %v", c)
	}
	if !exists(w.wt) || removedStatus(t, doc, "tied") != "" {
		t.Fatalf("--yes must not remove a workspace whose base is ambiguous: %v", doc["removed"])
	}
	human := runE2E(t, t.TempDir(), testEnv(home), "prune")
	if !strings.Contains(human.stdout, "ambiguous") || !strings.Contains(human.stdout, "develop") || !strings.Contains(human.stdout, "main") {
		t.Errorf("the text report must name the tied bases:\n%s", human.stdout)
	}

	// --base resolves the ambiguity: the workspace is merged into main.
	_, doc = pruneJSON(t, home, "--base", "main")
	wt = firstWorktree(t, pruneCandidate(t, doc, "tied"))
	if wt["base_ambiguous"] == true || wt["merged"] != true || wt["merge_method"] != "squash" {
		t.Errorf("a forced base is never ambiguous: %v", wt)
	}
}

func TestPruneKeepsTheRealUnmergedCountOnAnAmbiguousBase(t *testing.T) {
	home := t.TempDir()
	w := tiedWorkspace(t, home, "tied")
	backdate(t, home, "tied", 90)

	res, doc := pruneJSON(t, home, "--yes")
	res.requireCode(t, 0)
	c := pruneCandidate(t, doc, "tied")
	if c == nil {
		t.Fatalf("tied must be a (stale) candidate: %v", doc["candidates"])
	}
	wt := firstWorktree(t, c)
	if wt["base_ambiguous"] != true {
		t.Fatalf("setup: the base must be ambiguous: %v", wt)
	}
	// The count is the real one against the base that was picked, never the -1
	// sentinel: the ambiguity is reported by base_ambiguous and base_candidates.
	want := strings.TrimSpace(runGit(t, w.wt, "rev-list", "--count", fmt.Sprint(wt["compared_to"])+"..HEAD"))
	if got := fmt.Sprint(wt["unmerged_commits"]); got != want || got == "-1" {
		t.Fatalf("unmerged_commits = %s, want the real count %s against %v: %v", got, want, wt["compared_to"], wt)
	}
	if c["safe"] != false || wt["merged"] != false {
		t.Errorf("an ambiguous merge is still never safe: %v", c)
	}
	if !exists(w.wt) || removedStatus(t, doc, "tied") != "" {
		t.Fatalf("--yes must not remove a workspace whose base is ambiguous: %v", doc["removed"])
	}
}

func TestDoctorReportsAMergeIntoOneOfSeveralTiedBases(t *testing.T) {
	home := t.TempDir()
	tiedWorkspace(t, home, "tieddoc")
	item := doctorMergedItem(t, home, "tieddoc")
	if item == nil || item["base_ambiguous"] != true || len(asSlice(t, item["base_candidates"])) != 2 {
		t.Fatalf("doctor must report the merge and the tie: %v", item)
	}
	if msg := item["message"].(string); !strings.Contains(msg, "ambiguous") || !strings.Contains(msg, "develop") || !strings.Contains(msg, "main") {
		t.Errorf("message = %q", msg)
	}
}

func TestATieBetweenBasesOnTheSameCommitIsNotAmbiguous(t *testing.T) {
	home := t.TempDir()
	w := newPruneWS(t, home, "samecommit")
	w.merge(t)
	if strings.TrimSpace(runGit(t, w.repo, "branch", "--list", "master")) != "" {
		runGit(t, w.repo, "branch", "-D", "master")
	}
	runGit(t, w.repo, "branch", "develop", "main")
	removeRecordedBase(t, home, "samecommit")

	_, doc := pruneJSON(t, home)
	c := pruneCandidate(t, doc, "samecommit")
	wt := firstWorktree(t, c)
	if c["merged"] != true || c["safe"] != true || wt["base_ambiguous"] == true {
		t.Fatalf("develop and main on the same commit are one base, not a tie: %v", wt)
	}
}

// ── regressions: the touched commands keep their previous behavior ────────────

func TestPruneKeepsRemovingAMissingWorkspaceWithTheSameReport(t *testing.T) {
	home := t.TempDir()
	w := newPruneWS(t, home, "gone")
	if err := os.RemoveAll(w.wt); err != nil {
		t.Fatal(err)
	}
	res, doc := pruneJSON(t, home, "--yes")
	res.requireCode(t, 0)
	if removedStatus(t, doc, "gone") != "removed" || gitListsWorktree(t, w.repo, w.wt) || w.registered(t) {
		t.Fatalf("a missing workspace is still removed, entry and metadata: %v", doc["removed"])
	}
	for _, r := range asSlice(t, doc["removed"]) {
		if m := asMap(t, r); m["name"] == "gone" && m["message"] != "registry entry and git metadata removed (the folders were already gone); branches kept" {
			t.Errorf("the message of a clean removal is unchanged: %v", m)
		}
	}
}

func TestCompleteStillForgetsAWorktreeDeletedByHand(t *testing.T) {
	home := t.TempDir()
	w := newPruneWS(t, home, "byhand")
	if err := os.RemoveAll(w.wt); err != nil {
		t.Fatal(err)
	}
	runE2E(t, t.TempDir(), testEnv(home), "complete", "byhand", "--yes", "--non-interactive").requireCode(t, 0)
	if gitListsWorktree(t, w.repo, w.wt) {
		t.Error("complete must still drop the git metadata of a worktree deleted by hand")
	}
}

func TestDoctorKeepsListingADeadCheckoutAndAForgedGitFileNeverBecomesLive(t *testing.T) {
	f := newUnregisteredFixture(t)
	// A .git file that points at a worktree entry git does not list does not
	// make the folder removable: the owner is confirmed by git, not guessed.
	forged := filepath.Join(worktreesRoot(f.home), "forged", "root", "fake")
	writeFile(t, filepath.Join(forged, ".git"), "gitdir: "+filepath.Join(f.keeper.repo, ".git", "worktrees", "not-listed")+"\n")
	writeFile(t, filepath.Join(forged, "lib", "a.dart"), "void main() {}\n")
	_, doc := pruneJSON(t, f.home)
	if e := unregisteredEntry(t, doc, "forged/root/fake"); e == nil || e["kind"] == "live_worktree" {
		t.Fatalf("a forged .git file must not become a removable live worktree: %v", e)
	}
	if e := unregisteredEntry(t, doc, "legacy-dead/packages/pkg_dead"); e == nil || e["kind"] != "dead_git" {
		t.Errorf("dead checkouts are classified as before: %v", e)
	}
	_, report := runFlutreeDoctor(t, e2eWorkspace{home: f.home})
	var seen bool
	for _, it := range doctorItems(t, report, "registry_vs_disk") {
		seen = seen || it["kind"] == "dead_git"
	}
	if !seen {
		t.Errorf("doctor still lists the dead checkout: %v", doctorItems(t, report, "registry_vs_disk"))
	}
}

// ── H4.2: a refused metadata removal keeps the entry and gives a manual fix ───

// lockedGoneWorkspace deletes the folder of a worktree that git has locked, so
// `git worktree remove --force` refuses to drop its metadata.
func lockedGoneWorkspace(t *testing.T, home, name string) pruneWS {
	t.Helper()
	w := newPruneWS(t, home, name)
	runGit(t, w.repo, "worktree", "lock", w.wt)
	if err := os.RemoveAll(w.wt); err != nil {
		t.Fatal(err)
	}
	if !gitListsWorktree(t, w.repo, w.wt) {
		t.Fatal("setup: git must still list the locked worktree")
	}
	return w
}

func failedMetadata(t *testing.T, doc map[string]any, name string) map[string]any {
	t.Helper()
	for _, r := range asSlice(t, doc["removed"]) {
		m := asMap(t, r)
		if m["name"] != name {
			continue
		}
		for _, g := range asSlice(t, m["git_metadata"]) {
			if gm := asMap(t, g); gm["status"] == "failed" {
				return gm
			}
		}
	}
	t.Fatalf("no failed git_metadata for %q: %v", name, doc["removed"])
	return nil
}

func TestPruneKeepsTheEntryAndGivesAManualFixWhenGitRefusesToDropTheMetadata(t *testing.T) {
	home := t.TempDir()
	w := lockedGoneWorkspace(t, home, "locked")

	res, doc := pruneJSON(t, home, "--yes")
	if res.code == 0 {
		t.Fatalf("a failed removal must exit non-zero\nstdout:\n%s", res.stdout)
	}
	if got := removedStatus(t, doc, "locked"); got != "failed" {
		t.Fatalf("status = %q, want failed: %v", got, doc["removed"])
	}
	if !w.registered(t) {
		t.Fatal("the registry entry must be kept so a later prune can retry")
	}
	gm := failedMetadata(t, doc, "locked")
	fix := asSlice(t, gm["manual_fix"])
	if len(fix) < 2 || fix[len(fix)-1] != "flutree prune --yes" {
		t.Fatalf("manual_fix must end with the retry: %v", fix)
	}

	// The text report prints the same commands under the failed entry.
	text := runE2E(t, t.TempDir(), testEnv(home), "prune", "--yes")
	if text.code == 0 || !strings.Contains(text.stdout, "Manual fix") || !strings.Contains(text.stdout, "flutree prune --yes") {
		t.Errorf("the text output must show the manual fix (code %d):\n%s", text.code, text.stdout)
	}

	// Running the commands of the result by hand drops git's metadata ...
	for _, c := range fix[:len(fix)-1] {
		cmd := exec.Command("sh", "-c", c.(string))
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Logf("manual fix %q: %v\n%s", c, err, out)
		}
	}
	if gitListsWorktree(t, w.repo, w.wt) {
		t.Fatalf("the manual fix must drop git's metadata: %v", fix)
	}
	// ... and the retry then forgets the entry.
	res, doc = pruneJSON(t, home, "--yes")
	res.requireCode(t, 0)
	if removedStatus(t, doc, "locked") != "removed" || w.registered(t) {
		t.Fatalf("after the manual fix the retry removes the entry: %v", doc["removed"])
	}
}

func TestPruneManualFixQuotesPathsWithSpaces(t *testing.T) {
	home := filepath.Join(t.TempDir(), "my home")
	if err := os.MkdirAll(home, 0o755); err != nil {
		t.Fatal(err)
	}
	w := lockedGoneWorkspace(t, home, "spaced")
	_, doc := pruneJSON(t, home, "--yes")
	fix := asSlice(t, failedMetadata(t, doc, "spaced")["manual_fix"])
	if !strings.Contains(fix[0].(string), "'") {
		t.Errorf("a path with spaces must be quoted: %v", fix)
	}
	if out, err := exec.Command("sh", "-c", fix[0].(string)).CombinedOutput(); err != nil {
		t.Fatalf("the quoted manual fix must work: %v\n%s", err, out)
	}
	if gitListsWorktree(t, w.repo, w.wt) {
		t.Error("git still lists the worktree after the manual fix")
	}
}
