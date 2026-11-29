//go:build !windows

package integration_test

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// Regression probes of the independent verifier of the acceptance decisions
// (odd/tasks/acceptance-catalog.md, L20) and the corrections they led to.
// Helpers are prefixed accReg; the scenarios come from the other acceptance
// files.

// accRegUnlinkJSON runs unlink-remote --json and decodes the document.
func accRegUnlinkJSON(t *testing.T, s *linkScenario, args ...string) (e2eResult, map[string]any) {
	t.Helper()
	res := s.run(t, append([]string{"unlink-remote", s.name, "--json"}, args...)...)
	var doc map[string]any
	if res.code == 0 {
		decodeJSONInto(t, res.stdout, &doc)
	}
	return res, doc
}

func accRegWarnings(doc map[string]any) string {
	var all []string
	if list, ok := doc["warnings"].([]any); ok {
		for _, w := range list {
			all = append(all, w.(string))
		}
	}
	return strings.Join(all, "\n")
}

// UNL-04: --pin <package>=<tag-or-ref>: a branch that exists on origin is
// accepted, like a tag.
func TestACC_UNL04_PinAcceptsABranchThatExistsOnOrigin(t *testing.T) {
	s := newAccLinkScenario(t)
	s.pushAll(t)
	s.link(t)
	res, doc := accRegUnlinkJSON(t, s, "--pin", "pkg_a="+s.branch)
	res.requireCode(t, 0)
	if doc["remote_checked"] != true {
		t.Errorf("a branch pin is checked on origin: %v", doc["remote_checked"])
	}
	if !strings.Contains(s.read(t, "root-app", "pubspec.yaml"), "ref: "+s.branch) {
		t.Errorf("the branch pin was written:\n%s", s.read(t, "root-app", "pubspec.yaml"))
	}
	pins, _ := doc["pins"].([]any)
	if len(pins) != 1 {
		t.Fatalf("one pin is reported: %v", doc["pins"])
	}
	if pin := pins[0].(map[string]any); pin["package"] != "pkg_a" || pin["kind"] != "branch" || pin["checked"] != true {
		t.Errorf("pin = %v", pin)
	}
}

// A full commit sha cannot be asked from origin with ls-remote: it is accepted
// with a warning, and reported per pin as not checked.
func TestACC_UNL04_PinAcceptsAShaWithAWarningThatItWasNotChecked(t *testing.T) {
	s := newAccLinkScenario(t)
	s.pushAll(t)
	s.link(t)
	sha := strings.TrimSpace(runGit(t, s.wt["pkg-a"], "rev-parse", "HEAD"))
	res, doc := accRegUnlinkJSON(t, s, "--pin", "pkg_a="+sha)
	res.requireCode(t, 0)
	if !strings.Contains(s.read(t, "root-app", "pubspec.yaml"), "ref: "+sha) {
		t.Errorf("the sha pin was written:\n%s", s.read(t, "root-app", "pubspec.yaml"))
	}
	if w := accRegWarnings(doc); !strings.Contains(w, sha) || !strings.Contains(w, "not checked") {
		t.Errorf("a sha pin warns that it was not checked: %q", w)
	}
	pins, _ := doc["pins"].([]any)
	if len(pins) != 1 {
		t.Fatalf("one pin is reported: %v", doc["pins"])
	}
	if pin := pins[0].(map[string]any); pin["kind"] != "sha" || pin["checked"] != false {
		t.Errorf("pin = %v", pin)
	}
}

// A ref that is neither a tag nor a branch of origin is refused writing
// nothing, and the message says "ref" (not "tag").
func TestACC_UNL04_PinRefusesARefOriginDoesNotHave(t *testing.T) {
	s := newAccLinkScenario(t)
	s.pushAll(t)
	s.link(t)
	before := accLifeSnapshot(t, s)
	res := s.run(t, "unlink-remote", s.name, "--pin", "pkg_a=no-such-ref")
	if res.code == 0 {
		t.Fatalf("a ref origin does not have must fail:\n%s", res.stdout)
	}
	if !strings.Contains(res.stderr, "Ref 'no-such-ref'") || strings.Contains(res.stderr, "Tag 'no-such-ref'") {
		t.Errorf("the message says ref, not tag:\n%s", res.stderr)
	}
	accLifeRequireSameSnapshot(t, "missing ref", before, accLifeSnapshot(t, s))
}

// remote_checked is true only when origin was asked: without --pin nothing was
// checked, so it is false and there is no warning (offline keeps its warning
// only when there is something to pin).
func TestACC_UNL04_RemoteCheckedIsFalseWhenNothingWasChecked(t *testing.T) {
	s := newAccLinkScenario(t)
	s.pushAll(t)
	s.link(t)
	res, doc := accRegUnlinkJSON(t, s)
	res.requireCode(t, 0)
	if doc["remote_checked"] != false {
		t.Errorf("no --pin: nothing was checked, remote_checked = %v", doc["remote_checked"])
	}
	if w := accRegWarnings(doc); w != "" {
		t.Errorf("nothing to warn about without a pin: %q", w)
	}
	if _, has := doc["pins"]; has {
		t.Errorf("no pins, no pins field: %v", doc["pins"])
	}

	s2 := newAccLinkScenario(t)
	s2.pushAll(t)
	accUnlTag(t, s2, "pkg-a", "v1.0.0")
	s2.link(t)
	res, doc = accRegUnlinkJSON(t, s2, "--pin", "pkg_a=v1.0.0")
	res.requireCode(t, 0)
	if doc["remote_checked"] != true {
		t.Errorf("a checked tag pin: remote_checked = %v", doc["remote_checked"])
	}
}

// accRegEditSums rewrites every "# flutree:sum" line of the pubspec of repo.
func accRegEditSums(t *testing.T, s *linkScenario, repo, replacement string) {
	t.Helper()
	path := filepath.Join(s.wt[repo], "pubspec.yaml")
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	edited := false
	for _, line := range strings.SplitAfter(string(b), "\n") {
		if strings.Contains(line, "# flutree:sum") {
			indent := line[:len(line)-len(strings.TrimLeft(line, " "))]
			line = indent + replacement + "\n"
			edited = true
		}
		out = append(out, line)
	}
	if !edited {
		t.Fatalf("%s has no sum line:\n%s", repo, b)
	}
	writeFile(t, path, strings.Join(out, ""))
}

// UNL-03: when the checksum lines themselves were edited, the refusal says so
// instead of listing every line of the block as changed; a real edit next to
// it is still listed. Nothing is touched, and --force removes the block.
func TestACC_UNL03_TamperedChecksumLineIsReportedAsSuch(t *testing.T) {
	s := newAccLinkScenario(t)
	s.pushAll(t)
	s.link(t)
	accRegEditSums(t, s, "root-app", "# flutree:sum zzzzzzzz not-a-hash")
	before := accLifeSnapshot(t, s)

	res := s.run(t, "unlink-remote", s.name)
	if res.code == 0 {
		t.Fatalf("a block with edited checksum lines must stop unlink-remote:\n%s", res.stdout)
	}
	if !strings.Contains(res.stderr, "checksum lines were edited") || !strings.Contains(res.stderr, "--force") {
		t.Errorf("the refusal says the checksum lines were edited:\n%s", res.stderr)
	}
	if strings.Contains(res.stderr, "changed or added") {
		t.Errorf("no block line was edited, none may be listed:\n%s", res.stderr)
	}
	accLifeRequireSameSnapshot(t, "tampered sums", before, accLifeSnapshot(t, s))

	s.run(t, "unlink-remote", s.name, "--force").requireCode(t, 0)
	if got := s.read(t, "root-app", "pubspec.yaml"); strings.Contains(got, "flutree:") {
		t.Errorf("--force removes the block:\n%s", got)
	}

	// One hash garbled in place plus a real edit: the checksum edit is
	// reported, and so is the edited line, and only that one.
	g := newAccLinkScenario(t)
	g.pushAll(t)
	g.link(t)
	path := filepath.Join(g.wt["root-app"], "pubspec.yaml")
	raw, _ := os.ReadFile(path)
	sumAt := strings.Index(string(raw), "# flutree:sum ") + len("# flutree:sum ")
	writeFile(t, path, string(raw[:sumAt])+"zzzzzzzz"+string(raw[sumAt+8:]))
	accUnlEdit(t, g, "root-app", "ref: "+g.branch, "ref: hacked-by-hand")
	res = g.run(t, "unlink-remote", g.name)
	if res.code == 0 {
		t.Fatal("must refuse")
	}
	if !strings.Contains(res.stderr, "checksum lines were edited") || !strings.Contains(res.stderr, "ref: hacked-by-hand") {
		t.Errorf("both the checksum edit and the real edit are reported:\n%s", res.stderr)
	}
	if n := strings.Count(res.stderr, "changed or added"); n != 1 {
		t.Errorf("exactly the one edited line is listed, got %d:\n%s", n, res.stderr)
	}
}

// ── CMP-02 / CMP-06: complete --delete-merged-branches never deletes unproven work ──

// accRegKept requires that complete kept the branch, and returns its outcome.
func accRegKept(t *testing.T, home string, w pruneWS) map[string]any {
	t.Helper()
	out := completeJSON(t, home, w.name, "--delete-merged-branches")
	b := branchOutcome(t, out, w.branch)
	if !w.branchExists(t) || b == nil || b["status"] != "kept" {
		t.Fatalf("the branch must be kept: exists=%v outcome=%v", w.branchExists(t), b)
	}
	return b
}

// accRegCommit adds one commit to the workspace branch.
func accRegCommit(t *testing.T, w pruneWS, file string) {
	t.Helper()
	writeFile(t, filepath.Join(w.wt, file), file+"\n")
	runGit(t, w.wt, "add", "-A")
	runGit(t, w.wt, "commit", "-q", "-m", "add "+file)
}

func TestACC_CMP02_SquashThenAnUnpushedCommitIsKept(t *testing.T) {
	home := t.TempDir()
	w := newPruneWS(t, home, "reg-unpushed")
	accCmpPushedWork(t, w)
	w.squashMerge(t)
	accRegCommit(t, w, "after-squash.txt")
	if b := accRegKept(t, home, w); b["merge_method"] != nil && b["merge_method"] != "" {
		t.Errorf("a kept branch reports no merge method: %v", b)
	}
}

func TestACC_CMP02_SquashThenAPushedCommitIsKept(t *testing.T) {
	home := t.TempDir()
	w := newPruneWS(t, home, "reg-pushed")
	accCmpPushedWork(t, w)
	w.squashMerge(t)
	accRegCommit(t, w, "after-squash.txt")
	runGit(t, w.wt, "push", "-q", "origin", w.branch)
	accRegKept(t, home, w)
}

func TestACC_CMP02_SquashIntoADifferentBaseThanRecordedIsKept(t *testing.T) {
	home := t.TempDir()
	w := newPruneWS(t, home, "reg-otherbase")
	accCmpPushedWork(t, w)
	// The work lands in develop, not in the recorded base (main).
	runGit(t, w.repo, "branch", "develop", "main")
	runGit(t, w.repo, "checkout", "-q", "develop")
	runGit(t, w.repo, "merge", "--squash", w.branch)
	runGit(t, w.repo, "commit", "-q", "-m", "squash into develop")
	runGit(t, w.repo, "push", "-q", "origin", "develop")
	runGit(t, w.repo, "checkout", "-q", "main")
	accRegKept(t, home, w)
}

func TestACC_CMP02_StaleOriginBaseKeepsTheBranch(t *testing.T) {
	home := t.TempDir()
	w := newPruneWS(t, home, "reg-stale")
	accCmpPushedWork(t, w)
	// Squash-merged locally only: origin/main does not hold the content.
	runGit(t, w.repo, "merge", "--squash", w.branch)
	runGit(t, w.repo, "commit", "-q", "-m", "squash "+w.branch)
	b := accRegKept(t, home, w)
	if reason, _ := b["reason"].(string); !strings.Contains(reason, "not merged") {
		t.Errorf("the reason says it is not merged into origin/main: %v", b)
	}
}

// Two bases at different commits, each one commit past the fork point, tie; the
// branch is merged into neither, so it is kept and both candidates are listed.
func TestACC_CMP06_TieBetweenBasesAtDifferentCommitsKeepsTheBranch(t *testing.T) {
	home := t.TempDir()
	w := newPruneWS(t, home, "reg-tie")
	accCmpPushedWork(t, w)
	if strings.TrimSpace(runGit(t, w.repo, "branch", "--list", "master")) != "" {
		runGit(t, w.repo, "branch", "-D", "master")
	}
	// The branch was cut from the commit both bases start from.
	fork := strings.TrimSpace(runGit(t, w.repo, "rev-parse", "main"))
	runGit(t, w.repo, "branch", "develop", fork)
	for _, base := range []string{"develop", "main"} {
		runGit(t, w.repo, "checkout", "-q", base)
		writeFile(t, filepath.Join(w.repo, base+"-only.txt"), base+"\n")
		runGit(t, w.repo, "add", "-A")
		runGit(t, w.repo, "commit", "-q", "-m", base+" only")
		runGit(t, w.repo, "push", "-q", "origin", base)
	}
	runGit(t, w.repo, "checkout", "-q", "main")
	removeRecordedBase(t, home, w.name)

	b := accRegKept(t, home, w)
	if b["base_ambiguous"] != true || len(asSlice(t, b["base_candidates"])) != 2 {
		t.Errorf("both tied bases are reported: %v", b)
	}
	for _, c := range asSlice(t, b["base_candidates"]) {
		if asMap(t, c)["merged"] == true {
			t.Errorf("the branch is merged into neither base: %v", b["base_candidates"])
		}
	}
}

// ── UNL-03 ───────────────────────────────────────────────────────────────────

// CRLF only inside the block (the file around it is LF): the block still counts
// as unedited and unlinks to the exact original bytes.
func TestACC_UNL03_CRLFOnlyInsideTheBlockIsNotAnEdit(t *testing.T) {
	s := newAccLinkScenario(t)
	s.pushAll(t)
	s.link(t)
	path := filepath.Join(s.wt["root-app"], "pubspec.yaml")
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	inside := false
	for _, line := range strings.SplitAfter(string(raw), "\n") {
		if strings.Contains(line, "# flutree:managed-begin") {
			inside = true
		}
		if inside {
			line = strings.TrimSuffix(line, "\n") + "\r\n"
			if strings.HasSuffix(strings.TrimSpace(line), "\r") || !strings.HasSuffix(line, "\r\n") {
				t.Fatalf("bad line %q", line)
			}
		}
		if strings.Contains(line, "# flutree:managed-end") {
			inside = false
		}
		out = append(out, line)
	}
	writeFile(t, path, strings.TrimSuffix(strings.Join(out, ""), "\r\n")+"\n")
	if !strings.Contains(s.read(t, "root-app", "pubspec.yaml"), "\r\n") {
		t.Fatal("the fixture must hold CRLF inside the block")
	}
	s.run(t, "unlink-remote", s.name).requireCode(t, 0)
	if got := s.read(t, "root-app", "pubspec.yaml"); got != s.pubspec["root-app"] {
		t.Errorf("the file must come back byte-identical:\n%q\nwant:\n%q", got, s.pubspec["root-app"])
	}
}

// A block written before the checksum existed (no sum lines) is never checked:
// an edited one still unlinks, as it always did.
func TestACC_UNL03_EditedLegacyBlockWithoutSumLinesUnlinks(t *testing.T) {
	s := newAccLinkScenario(t)
	s.pushAll(t)
	s.link(t)
	for _, repo := range s.repos {
		path := filepath.Join(s.wt[repo], "pubspec.yaml")
		b, _ := os.ReadFile(path)
		var kept []string
		for _, line := range strings.SplitAfter(string(b), "\n") {
			if !strings.Contains(line, "# flutree:sum") {
				kept = append(kept, line)
			}
		}
		writeFile(t, path, strings.Join(kept, ""))
	}
	accUnlEdit(t, s, "root-app", "ref: "+s.branch, "ref: edited-legacy")
	s.run(t, "unlink-remote", s.name).requireCode(t, 0)
	if got := s.read(t, "root-app", "pubspec.yaml"); strings.Contains(got, "flutree:") {
		t.Errorf("a legacy block unlinks even when edited:\n%s", got)
	}
}

// ── STA-05 ───────────────────────────────────────────────────────────────────

// Renaming the branch of a package repository (not the root) makes the
// overrides that point at it stale.
func TestACC_STA05_RenamingThePackageBranchMarksItsOverridesStale(t *testing.T) {
	s := newAccLinkScenario(t)
	s.pushAll(t)
	s.link(t)
	runGit(t, s.wt["pkg-a"], "branch", "-m", "feature/renamed-pkg")
	res := s.run(t, "status", s.name, "--json")
	res.requireCode(t, 0)
	var doc struct {
		Stale []struct {
			Package string `json:"package"`
			Ref     string `json:"ref"`
			Branch  string `json:"branch"`
		} `json:"stale_overrides"`
	}
	decodeJSONInto(t, res.stdout, &doc)
	if len(doc.Stale) == 0 {
		t.Fatalf("a renamed package branch is stale: %s", res.stdout)
	}
	for _, st := range doc.Stale {
		if st.Package != "pkg_a" || st.Ref != s.branch || st.Branch != "feature/renamed-pkg" {
			t.Errorf("unexpected stale entry %+v", st)
		}
	}
}

// ------------------------------------------------------------------ T13 probes

// accRegGitLog puts a git wrapper first on the scenario PATH that appends the
// argv of every git call whose arguments match the shell pattern to the
// returned log file.
func accRegGitLog(t *testing.T, s *linkScenario, pattern string) string {
	t.Helper()
	realGit, err := exec.LookPath("git")
	if err != nil {
		t.Fatal(err)
	}
	bin := t.TempDir()
	log := filepath.Join(t.TempDir(), "git.log")
	writeFile(t, filepath.Join(bin, "git"), "#!/bin/sh\ncase \"$*\" in "+pattern+") echo \"$@\" >> '"+log+"';; esac\nexec '"+realGit+"' \"$@\"\n")
	if err := osChmodExec(filepath.Join(bin, "git")); err != nil {
		t.Fatal(err)
	}
	s.env = append(s.env, "PATH="+bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	return log
}

// accRegLogged returns the lines the wrapper recorded (none when it never ran).
func accRegLogged(t *testing.T, log string) []string {
	t.Helper()
	raw, err := os.ReadFile(log)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		t.Fatal(err)
	}
	return strings.Split(strings.TrimSpace(string(raw)), "\n")
}

// accRegAdvanceOrigin pushes one commit to origin/main of repo from a throwaway
// clone, as a teammate would.
func accRegAdvanceOrigin(t *testing.T, s *linkScenario, repo, file, content string) {
	t.Helper()
	clone := filepath.Join(t.TempDir(), "mate")
	runGit(t, filepath.Dir(clone), "clone", "-q", "-b", "main", s.origin[repo], clone)
	runGit(t, clone, "config", "user.email", "mate@example.com")
	runGit(t, clone, "config", "user.name", "Mate")
	writeFile(t, filepath.Join(clone, file), content)
	runGit(t, clone, "add", "-A")
	runGit(t, clone, "commit", "-q", "-m", "upstream "+file)
	runGit(t, clone, "push", "-q", "origin", "main")
}

// PSH: a record without base_branch infers its base like prune and complete;
// the worktree on that inferred base is refused, nothing is pushed.
func TestACC_PSH_RefusesABaseBranchInferredFromARecordWithoutBaseBranch(t *testing.T) {
	s := newLinkScenario(t)
	log := accRegGitLog(t, s, "*push*")
	// pkg-a's worktree sits on main (the source moves to another branch first,
	// so git lets the worktree take main) and its record has no base_branch.
	runGit(t, filepath.Join(s.root, "..", "pkg-a"), "checkout", "-q", "-b", "elsewhere")
	runGit(t, s.wt["pkg-a"], "checkout", "-q", "main")
	registryFile := filepath.Join(s.home, "Documents", "worktrees", ".worktrees_registry.json")
	raw, err := os.ReadFile(registryFile)
	if err != nil {
		t.Fatal(err)
	}
	var doc struct {
		Version int              `json:"version"`
		Records []map[string]any `json:"records"`
	}
	decodeJSONInto(t, string(raw), &doc)
	for _, rec := range doc.Records {
		if rec["name"] == s.name+"__pkg__pkg-a" {
			delete(rec, "base_branch")
		}
	}
	edited, _ := json.Marshal(doc)
	if err := os.WriteFile(registryFile, edited, 0o644); err != nil {
		t.Fatal(err)
	}

	for _, args := range [][]string{{"--dry-run"}, {"--yes"}} {
		res := s.run(t, append([]string{"push", s.name, "--json"}, args...)...)
		if res.code != 1 || !strings.Contains(res.stderr, "Refusing to push the base branch 'main'") || !strings.Contains(res.stderr, `"category": "precondition"`) {
			t.Fatalf("push %v: the inferred base branch is refused (precondition, exit 1), got %d\n%s", args, res.code, res.stderr)
		}
	}
	if lines := accRegLogged(t, log); len(lines) != 0 {
		t.Errorf("a refused push must run no git push: %v", lines)
	}
}

// PSH / MCP: a declined or cancelled confirmation pushes nothing, with or
// without confirm=true in the arguments.
func TestACC_PSH_MCPDeclineAndCancelPushNothing(t *testing.T) {
	for name, answer := range map[string]map[string]any{"decline": declineAnswer, "cancel": cancelAnswer} {
		for _, withConfirm := range []bool{false, true} {
			t.Run(name+map[bool]string{false: "", true: " with confirm=true"}[withConfirm], func(t *testing.T) {
				s := newAccLinkScenario(t)
				accPshWorkWithCommits(t, s, s.repos...)
				log := accRegGitLog(t, s, "*push*")
				c := startMCPClient(t, s.root, s.env, true, confirmScript(answer))
				args := map[string]any{"name": s.name}
				if withConfirm {
					args["confirm"] = true
				}
				_, out := c.callTool("push_workspace", args)
				if len(c.asked) != 1 {
					t.Errorf("the user is asked exactly once, got %d", len(c.asked))
				}
				if out["user_declined"] != true && out["applied"] == true {
					t.Errorf("a %s must not apply: %v", name, out)
				}
				if pushed, _ := out["pushed"].([]any); len(pushed) != 0 {
					t.Errorf("pushed = %v, want nothing", pushed)
				}
				if lines := accRegLogged(t, log); len(lines) != 0 {
					t.Errorf("git push ran after a %s: %v", name, lines)
				}
				for _, repo := range s.repos {
					if accPshOriginHasBranch(t, s, repo) {
						t.Errorf("%s: origin has the branch after a %s", repo, name)
					}
				}
			})
		}
	}
}

// SYN: a pubspec.yaml whose only local difference is the link_remote managed
// block does not make the worktree dirty: an unrelated origin change syncs and
// the block stays. When origin changes pubspec.yaml too, the block is set aside
// while git updates the branch and regenerated on top of the new content.
func TestACC_SYN_ManagedBlockOnlyPubspecDiffStillSyncs(t *testing.T) {
	linked := func(t *testing.T) *linkScenario {
		s := newAccLinkScenario(t)
		s.pushAll(t)
		s.link(t)
		if !strings.Contains(s.read(t, "root-app", "pubspec.yaml"), "dependency_overrides") {
			t.Fatalf("precondition: the root pubspec.yaml must carry the managed block:\n%s", s.read(t, "root-app", "pubspec.yaml"))
		}
		return s
	}
	t.Run("unrelated origin change succeeds and keeps the block", func(t *testing.T) {
		s := linked(t)
		withBlock := s.read(t, "root-app", "pubspec.yaml")
		accRegAdvanceOrigin(t, s, "root-app", "other.txt", "other\n")
		res := s.run(t, "sync", s.name, "--yes", "--json")
		res.requireCode(t, 0)
		if got := s.read(t, "root-app", "pubspec.yaml"); got != withBlock {
			t.Errorf("the managed block must survive the sync\n--- want\n%s\n--- got\n%s", withBlock, got)
		}
		if got := readFileT(t, filepath.Join(s.wt["root-app"], "other.txt")); got != "other\n" {
			t.Errorf("the upstream change must arrive, got %q", got)
		}
	})
	t.Run("origin also changing pubspec.yaml syncs: the block is set aside and comes back", func(t *testing.T) {
		s := linked(t)
		accRegAdvanceOrigin(t, s, "root-app", "pubspec.yaml", "name: root_app\n# changed upstream\n"+linkSDK+"\ndependencies:\n  pkg_hub:\n    git:\n      url: "+s.origin["pkg-hub"]+"\n      ref: main\n")
		res := s.run(t, "sync", s.name, "--yes", "--json")
		res.requireCode(t, 0)
		var out accSynResult
		decodeJSONInto(t, res.stdout, &out)
		if root := out.repo(t, "root-app"); root.Action == "failed" || !root.Applied {
			t.Errorf("root = %+v, want an applied repository", root)
		}
		got := s.read(t, "root-app", "pubspec.yaml")
		if !strings.Contains(got, "# changed upstream") || !strings.Contains(got, "flutree:managed-begin") {
			t.Errorf("the upstream change and the managed block must both be there:\n%s", got)
		}
		gitDir := strings.TrimSpace(runGit(t, s.wt["root-app"], "rev-parse", "--absolute-git-dir"))
		if exists(filepath.Join(gitDir, "MERGE_HEAD")) {
			t.Error("the worktree must not be left in a merge")
		}
	})
}

// STA-06: a workspace whose branches have no commits of their own has nothing
// to push: status (JSON and text) and push say the same thing, and the new
// branches stay visible per repository.
func TestACC_STA06_ReadyToPushAgreesWithPushOnAZeroCommitWorkspace(t *testing.T) {
	s := newAccLinkScenario(t)
	ready := accPshStatus(t, s)
	if len(ready.MissingOnOrigin) != 0 || ready.TotalUnpushed != 0 {
		t.Errorf("missing_on_origin=%v total_unpushed=%d, want none", ready.MissingOnOrigin, ready.TotalUnpushed)
	}
	for _, repo := range s.repos {
		if unpushed, onOrigin, newBranch := ready.repo(t, repo); unpushed != 0 || onOrigin != false || !newBranch {
			t.Errorf("%s: unpushed=%d on_origin=%v new_branch=%v, want 0/false/true", repo, unpushed, onOrigin, newBranch)
		}
	}
	text := s.run(t, "status", s.name)
	text.requireCode(t, 0)
	if strings.Contains(text.stdout, "branch not on origin") || !strings.Contains(text.stdout, "nothing to push") {
		t.Errorf("status text must say nothing to push:\n%s", text.stdout)
	}
	doc, _ := accPshRun(t, s, 0, "--dry-run")
	if got := doc.planRepos("push"); len(got) != 0 {
		t.Errorf("push must agree there is nothing to push, plans %v", got)
	}
}

// STA-06: status without --remote runs no fetch and no ls-remote; --remote
// does ask origin (which also proves the wrapper sees those calls).
func TestACC_STA06_StatusWithoutRemoteRunsNoFetchOrLsRemote(t *testing.T) {
	s := newAccLinkScenario(t)
	log := accRegGitLog(t, s, "*fetch*|*ls-remote*")
	for _, args := range [][]string{{"status", s.name}, {"status", s.name, "--json"}} {
		s.run(t, args...).requireCode(t, 0)
	}
	toolJSON(t, s.root, s.env, "workspace_status", map[string]any{"name": s.name})
	if lines := accRegLogged(t, log); len(lines) != 0 {
		t.Fatalf("status without --remote must stay fetch-free, git ran: %v", lines)
	}
	s.run(t, "status", s.name, "--json", "--remote").requireCode(t, 0)
	if lines := accRegLogged(t, log); len(lines) == 0 {
		t.Error("--remote must ask origin with ls-remote (the wrapper saw nothing)")
	}
}
