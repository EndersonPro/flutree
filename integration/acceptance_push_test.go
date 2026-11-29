//go:build !windows

// Not built on Windows: it reuses the link scenario, which asserts POSIX paths.

package integration_test

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func osChmodExec(path string) error { return os.Chmod(path, 0o755) }

// accPshReady is the ready_to_push block of status --json and workspace_status.
type accPshReady struct {
	Repos []struct {
		Repo            string `json:"repo"`
		Branch          string `json:"branch"`
		UnpushedCommits int    `json:"unpushed_commits"`
		OnOrigin        any    `json:"on_origin"`
		NewBranch       bool   `json:"new_branch"`
	} `json:"repos"`
	TotalUnpushed   int      `json:"total_unpushed"`
	MissingOnOrigin []string `json:"missing_on_origin"`
}

func accPshStatus(t *testing.T, s *linkScenario, extra ...string) accPshReady {
	t.Helper()
	res := s.run(t, append([]string{"status", s.name, "--json"}, extra...)...)
	res.requireCode(t, 0)
	var doc struct {
		Ready *accPshReady `json:"ready_to_push"`
	}
	decodeJSONInto(t, res.stdout, &doc)
	if doc.Ready == nil {
		t.Fatalf("status --json has no ready_to_push block:\n%s", res.stdout)
	}
	return *doc.Ready
}

func (r accPshReady) repo(t *testing.T, name string) (unpushed int, onOrigin any, newBranch bool) {
	t.Helper()
	for _, x := range r.Repos {
		if x.Repo == name {
			return x.UnpushedCommits, x.OnOrigin, x.NewBranch
		}
	}
	t.Fatalf("ready_to_push has no repo %q: %+v", name, r.Repos)
	return 0, nil, false
}

func accPshCommit(t *testing.T, dir, file string) {
	t.Helper()
	writeFile(t, filepath.Join(dir, file), file+"\n")
	runGit(t, dir, "add", file)
	runGit(t, dir, "commit", "-m", "add "+file)
}

// ------------------------------------------------------------------ STA-06

// STA-06 (decision D7): status reports what is ready to push from local refs
// only (fetch-free); --remote / MCP remote=true asks origin with ls-remote.
func TestACC_STA06_StatusReportsUnpushedCommitsAndBranchesMissingOnOrigin(t *testing.T) {
	s := newLinkScenario(t)

	// Nothing pushed yet and no commits of their own: every branch is new on
	// origin (new_branch) but there is nothing to push, so none is listed in
	// missing_on_origin and the text line does not warn (push agrees).
	ready := accPshStatus(t, s)
	if len(ready.Repos) != len(s.repos) || len(ready.MissingOnOrigin) != 0 {
		t.Fatalf("a fresh workspace has nothing to push, so nothing is missing on origin: %+v", ready)
	}
	for _, repo := range s.repos {
		unpushed, onOrigin, newBranch := ready.repo(t, repo)
		if onOrigin != false || !newBranch || unpushed != 0 {
			t.Errorf("%s: on_origin=%v new_branch=%v unpushed=%d, want false/true/0", repo, onOrigin, newBranch, unpushed)
		}
	}
	fresh := s.run(t, "status", s.name)
	fresh.requireCode(t, 0)
	if strings.Contains(fresh.stdout, "branch not on origin") || !strings.Contains(fresh.stdout, "nothing to push") {
		t.Errorf("a fresh workspace must say nothing to push:\n%s", fresh.stdout)
	}
	// A new branch WITH commits of its own is listed.
	accPshCommit(t, s.wt["pkg-a"], "own.txt")
	withOwn := accPshStatus(t, s)
	if len(withOwn.MissingOnOrigin) != 1 || withOwn.MissingOnOrigin[0] != "pkg-a" || withOwn.TotalUnpushed != 1 {
		t.Errorf("a new branch with commits is missing on origin: %+v", withOwn)
	}
	runGit(t, s.wt["pkg-a"], "reset", "-q", "--hard", "HEAD~1")

	s.pushAll(t)
	accPshCommit(t, s.wt["root-app"], "a.txt")
	accPshCommit(t, s.wt["root-app"], "b.txt")
	accPshCommit(t, s.wt["pkg-a"], "c.txt")
	ready = accPshStatus(t, s)
	if ready.TotalUnpushed != 3 || len(ready.MissingOnOrigin) != 0 {
		t.Fatalf("total_unpushed=%d missing=%v, want 3 and none: %+v", ready.TotalUnpushed, ready.MissingOnOrigin, ready)
	}
	if n, onOrigin, newBranch := ready.repo(t, "root-app"); n != 2 || onOrigin != true || newBranch {
		t.Errorf("root-app: unpushed=%d on_origin=%v new_branch=%v, want 2/true/false", n, onOrigin, newBranch)
	}
	if n, _, _ := ready.repo(t, "pkg-a"); n != 1 {
		t.Errorf("pkg-a unpushed = %d, want 1", n)
	}
	for _, x := range ready.Repos {
		if x.Branch != s.branch {
			t.Errorf("%s: branch = %q, want the real branch %q", x.Repo, x.Branch, s.branch)
		}
	}

	// The human text shows a short summary.
	text := s.run(t, "status", s.name)
	text.requireCode(t, 0)
	if !strings.Contains(text.stdout, "Ready to push") || !strings.Contains(text.stdout, "3 unpushed commit") {
		t.Errorf("status text must summarize what is ready to push:\n%s", text.stdout)
	}
}

func TestACC_STA06_StatusStaysFetchFreeAndRemoteAsksOrigin(t *testing.T) {
	s := newLinkScenario(t)
	s.pushAll(t)
	accPshCommit(t, s.wt["pkg-a"], "own.txt") // a branch without commits of its own is never "missing"

	// The branch disappears from origin behind flutree's back: the local
	// remote-tracking ref is stale, and a fetch-free status must not notice.
	runGit(t, s.origin["pkg-a"], "branch", "-D", s.branch)
	before := runGit(t, s.wt["pkg-a"], "for-each-ref", "refs/remotes/origin")
	local := accPshStatus(t, s)
	if _, onOrigin, _ := local.repo(t, "pkg-a"); onOrigin != true {
		t.Errorf("without --remote the answer comes from local refs, got on_origin=%v", onOrigin)
	}
	if after := runGit(t, s.wt["pkg-a"], "for-each-ref", "refs/remotes/origin"); after != before {
		t.Errorf("status must not fetch or touch refs:\n%s\n%s", before, after)
	}

	remote := accPshStatus(t, s, "--remote")
	if _, onOrigin, newBranch := remote.repo(t, "pkg-a"); onOrigin != false || !newBranch {
		t.Errorf("--remote asks origin: on_origin=%v new_branch=%v, want false/true", onOrigin, newBranch)
	}
	if len(remote.MissingOnOrigin) != 1 || remote.MissingOnOrigin[0] != "pkg-a" {
		t.Errorf("missing_on_origin = %v, want [pkg-a]", remote.MissingOnOrigin)
	}

	// MCP: remote=true is the same opt-in.
	via := toolJSON(t, s.root, s.env, "workspace_status", map[string]any{"name": s.name, "remote": true})
	raw, _ := json.Marshal(via["ready_to_push"])
	var mcpReady accPshReady
	decodeJSONInto(t, string(raw), &mcpReady)
	if len(mcpReady.MissingOnOrigin) != 1 || mcpReady.MissingOnOrigin[0] != "pkg-a" {
		t.Errorf("workspace_status remote=true: missing_on_origin = %v", mcpReady.MissingOnOrigin)
	}
	localMCP := toolJSON(t, s.root, s.env, "workspace_status", map[string]any{"name": s.name})
	if localMCP["ready_to_push"] == nil {
		t.Errorf("workspace_status must report ready_to_push without remote")
	}
}

func TestACC_STA06_RemoteWithAnUnreachableOriginIsATypedError(t *testing.T) {
	s := newLinkScenario(t)
	s.pushAll(t)
	runGit(t, s.wt["pkg-a"], "remote", "set-url", "origin", filepath.Join(s.home, "gone.git"))

	// Fetch-free status keeps working: it never talks to origin.
	accPshStatus(t, s)

	res := s.run(t, "status", s.name, "--json", "--remote")
	if res.code == 0 || !strings.Contains(res.stderr, "fetch failed") || !strings.Contains(res.stderr, `"category": "git"`) {
		t.Fatalf("--remote with an unreachable origin must be a typed fetch error, got code %d\n%s", res.code, res.stderr)
	}
	if category := toolErrorCategory(t, s.root, s.env, "workspace_status", map[string]any{"name": s.name, "remote": true}); category != "git" {
		t.Errorf("workspace_status remote=true with an unreachable origin: category %s, want git", category)
	}
}

// ------------------------------------------------------------------ PSH

// accPshPlanStep and accPshResult decode the flutree.push/v1 document.
type accPshPlanStep struct {
	Order       int    `json:"order"`
	Repo        string `json:"repo"`
	Role        string `json:"role"`
	Branch      string `json:"branch"`
	Commits     int    `json:"commits"`
	SetUpstream bool   `json:"set_upstream"`
	Action      string `json:"action"`
	Reason      string `json:"reason"`
}

type accPshResult struct {
	Schema string           `json:"schema"`
	DryRun bool             `json:"dry_run"`
	Plan   []accPshPlanStep `json:"plan"`
	Pushed []struct {
		Repo   string `json:"repo"`
		Branch string `json:"branch"`
	} `json:"pushed"`
	Failed *struct {
		Repo string `json:"repo"`
		Kind string `json:"kind"`
		Hint string `json:"hint"`
	} `json:"failed"`
	NotAttempted []struct {
		Repo string `json:"repo"`
	} `json:"not_attempted"`
	Warnings []string `json:"warnings"`
}

func (r accPshResult) pushed() []string {
	var out []string
	for _, p := range r.Pushed {
		out = append(out, p.Repo)
	}
	return out
}

func (r accPshResult) notAttempted() []string {
	var out []string
	for _, p := range r.NotAttempted {
		out = append(out, p.Repo)
	}
	return out
}

func (r accPshResult) planRepos(action string) []string {
	var out []string
	for _, p := range r.Plan {
		if p.Action == action {
			out = append(out, p.Repo)
		}
	}
	return out
}

func (r accPshResult) step(t *testing.T, repo string) accPshPlanStep {
	t.Helper()
	for _, p := range r.Plan {
		if p.Repo == repo {
			return p
		}
	}
	t.Fatalf("plan has no step for %s: %+v", repo, r.Plan)
	return accPshPlanStep{}
}

func accPshRun(t *testing.T, s *linkScenario, wantCode int, extra ...string) (accPshResult, e2eResult) {
	t.Helper()
	res := s.run(t, append([]string{"push", s.name, "--json"}, extra...)...)
	res.requireCode(t, wantCode)
	var doc accPshResult
	decodeJSONInto(t, res.stdout, &doc)
	if doc.Schema != "flutree.push/v1" {
		t.Fatalf("schema = %q, want flutree.push/v1:\n%s", doc.Schema, res.stdout)
	}
	return doc, res
}

// accPshOriginHasBranch asks the bare origin of a repository whether the
// workspace branch is there.
func accPshOriginHasBranch(t *testing.T, s *linkScenario, repo string) bool {
	t.Helper()
	return strings.TrimSpace(runGit(t, s.origin[repo], "branch", "--list", s.branch)) != ""
}

func accPshIndex(list []string, repo string) int {
	for i, r := range list {
		if r == repo {
			return i
		}
	}
	return -1
}

// A workspace with real work in every repository: hub-shaped graph
// root-app -> pkg-hub -> pkg-a / mono, so the order is leaves, hub, root.
func accPshWorkWithCommits(t *testing.T, s *linkScenario, repos ...string) {
	t.Helper()
	for _, repo := range repos {
		accPshCommit(t, s.wt[repo], "work-"+repo+".txt")
	}
}

// PSH-01: --dry-run (and no --yes) prints the push plan in order and pushes nothing.
func TestACC_PSH01_DryRunPrintsThePushPlanInOrderAndPushesNothing(t *testing.T) {
	s := newLinkScenario(t)
	accPshWorkWithCommits(t, s, s.repos...)
	s.link(t, "--on-unpushed", "continue") // the graph needs the managed blocks: leaves first

	for _, args := range [][]string{{"--dry-run"}, {}, {"--dry-run", "--yes"}} {
		doc, _ := accPshRun(t, s, 0, args...)
		if !doc.DryRun && len(args) > 0 {
			t.Errorf("%v: dry_run must be true: %+v", args, doc)
		}
		if len(doc.Plan) != len(s.repos) {
			t.Fatalf("%v: plan = %+v", args, doc.Plan)
		}
		for i, step := range doc.Plan {
			if step.Order != i+1 || step.Action != "push" || step.Branch != s.branch || !step.SetUpstream || step.Commits < 1 {
				t.Errorf("%v: step %d = %+v, want order %d, push, %s, set_upstream and commits >= 1", args, i, step, i+1, s.branch)
			}
		}
		repos := doc.planRepos("push")
		if accPshIndex(repos, "root-app") != len(repos)-1 {
			t.Errorf("%v: the root goes last: %v", args, repos)
		}
		if !(accPshIndex(repos, "pkg-a") < accPshIndex(repos, "pkg-hub") && accPshIndex(repos, "mono") < accPshIndex(repos, "pkg-hub") && accPshIndex(repos, "pkg-hub") < accPshIndex(repos, "root-app")) {
			t.Errorf("%v: leaves first, then the hub, then the root: %v", args, repos)
		}
		if len(doc.Pushed) != 0 {
			t.Errorf("%v: a plan pushes nothing: %+v", args, doc.Pushed)
		}
	}
	for _, repo := range s.repos {
		if accPshOriginHasBranch(t, s, repo) {
			t.Errorf("%s: a dry run must not create the branch on origin", repo)
		}
	}
	text := s.run(t, "push", s.name, "--dry-run")
	text.requireCode(t, 0)
	if !strings.Contains(text.stdout, "pkg-a") || !strings.Contains(text.stdout, "--yes") {
		t.Errorf("the text plan names the repositories and says how to push:\n%s", text.stdout)
	}
}

// PSH-02: confirmed, it pushes leaf first, stops at the first failure and
// reports what was pushed, what failed and what was not attempted.
func TestACC_PSH02_ConfirmedPushGoesLeafFirstAndStopsAtTheFirstFailure(t *testing.T) {
	s := newLinkScenario(t)
	accPshWorkWithCommits(t, s, s.repos...)
	s.link(t, "--on-unpushed", "continue")

	// Happy path first, on a scenario where everything can be pushed.
	doc, _ := accPshRun(t, s, 0, "--yes")
	want := doc.planRepos("push")
	if got := doc.pushed(); strings.Join(got, ",") != strings.Join(want, ",") || len(got) != len(s.repos) {
		t.Fatalf("pushed = %v, want the plan order %v", got, want)
	}
	for _, repo := range s.repos {
		if !accPshOriginHasBranch(t, s, repo) {
			t.Errorf("%s: the branch must be on origin after a confirmed push", repo)
		}
	}
	if len(doc.NotAttempted) != 0 || doc.Failed != nil {
		t.Errorf("nothing failed: %+v", doc)
	}
	// The upstream is set: status no longer asks to push anything.
	if ready := accPshStatus(t, s); ready.TotalUnpushed != 0 || len(ready.MissingOnOrigin) != 0 {
		t.Errorf("after the push nothing is left: %+v", ready)
	}
}

func TestACC_PSH02_AFailureStopsTheRunAndReportsPushedFailedNotAttempted(t *testing.T) {
	s := newLinkScenario(t)
	accPshWorkWithCommits(t, s, s.repos...)
	s.link(t, "--on-unpushed", "continue")
	plan, _ := accPshRun(t, s, 0, "--dry-run")
	order := plan.planRepos("push")
	if len(order) != len(s.repos) {
		t.Fatalf("plan = %v", order)
	}
	// Break the second repository of the order: its origin refuses the push.
	broken := order[1]
	hook := filepath.Join(s.origin[broken], "hooks", "pre-receive")
	writeFile(t, hook, "#!/bin/sh\necho 'rejected on purpose' >&2\nexit 1\n")
	runGit(t, s.home, "-C", s.origin[broken], "config", "core.hooksPath", filepath.Join(s.origin[broken], "hooks"))
	if err := osChmodExec(hook); err != nil {
		t.Fatal(err)
	}

	doc, res := accPshRun(t, s, 1, "--yes")
	if got := doc.pushed(); len(got) != 1 || got[0] != order[0] {
		t.Errorf("pushed = %v, want only %s", got, order[0])
	}
	if doc.Failed == nil || doc.Failed.Repo != broken {
		t.Fatalf("failed = %+v, want %s", doc.Failed, broken)
	}
	if got := doc.notAttempted(); strings.Join(got, ",") != strings.Join(order[2:], ",") {
		t.Errorf("not_attempted = %v, want %v", got, order[2:])
	}
	if accPshOriginHasBranch(t, s, order[2]) {
		t.Errorf("%s was after the failure and must not have been pushed", order[2])
	}
	if !strings.Contains(res.stderr, "git") {
		t.Errorf("the failure is a typed error on stderr:\n%s", res.stderr)
	}
}

// PSH-03: never force. The plan and the git commands that run carry no
// --force, --force-with-lease, -f or "+" refspec, and a non-fast-forward
// rejection stops with a hint to sync.
func TestACC_PSH03_NeverForcePushes(t *testing.T) {
	s := newLinkScenario(t)
	accPshWorkWithCommits(t, s, s.repos...)
	s.link(t, "--on-unpushed", "continue")

	// A git wrapper on PATH records every `git push` argv.
	realGit, err := exec.LookPath("git")
	if err != nil {
		t.Fatal(err)
	}
	bin := t.TempDir()
	log := filepath.Join(t.TempDir(), "push.log")
	writeFile(t, filepath.Join(bin, "git"), "#!/bin/sh\ncase \"$*\" in *push*) echo \"$@\" >> '"+log+"';; esac\nexec '"+realGit+"' \"$@\"\n")
	if err := osChmodExec(filepath.Join(bin, "git")); err != nil {
		t.Fatal(err)
	}
	s.env = append(s.env, "PATH="+bin+string(os.PathListSeparator)+os.Getenv("PATH"))

	plan, planRes := accPshRun(t, s, 0, "--dry-run")
	for _, bad := range []string{"--force", "force-with-lease", " -f", "+refs", ":+", " +"} {
		if strings.Contains(planRes.stdout, bad) {
			t.Errorf("the plan must not mention %q:\n%s", bad, planRes.stdout)
		}
	}
	if len(plan.Plan) == 0 {
		t.Fatal("empty plan")
	}
	if res := s.run(t, "push", s.name, "--force", "--yes"); res.code != 2 {
		t.Errorf("there is no --force flag: want a usage error (2), got %d\n%s", res.code, res.stderr)
	}

	accPshRun(t, s, 0, "--yes")
	raw, err := os.ReadFile(log)
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(string(raw)), "\n")
	if len(lines) != len(s.repos) {
		t.Fatalf("expected one git push per repository, got %v", lines)
	}
	for _, line := range lines {
		fields := strings.Fields(line)
		if len(fields) < 4 || fields[0] != "push" || fields[len(fields)-2] != "origin" || fields[len(fields)-1] != s.branch {
			t.Errorf("only `git push [-u] origin <branch>` may run, got %q", line)
		}
		for _, f := range fields[1 : len(fields)-2] {
			if f != "-u" {
				t.Errorf("unexpected push option %q in %q", f, line)
			}
		}
		if strings.Contains(line, "+") || strings.Contains(line, "force") || strings.Contains(line, " -f") {
			t.Errorf("a forcing push ran: %q", line)
		}
	}

	// Someone else moved the branch on origin: our push is not a fast-forward.
	other := filepath.Join(t.TempDir(), "other")
	runGit(t, s.home, "clone", "-q", s.origin["pkg-a"], other)
	runGit(t, other, "config", "user.email", "o@example.com")
	runGit(t, other, "config", "user.name", "Other")
	runGit(t, other, "checkout", "-q", s.branch)
	accPshCommit(t, other, "theirs.txt")
	runGit(t, other, "push", "-q", "origin", s.branch)
	accPshCommit(t, s.wt["pkg-a"], "mine.txt")
	before := strings.TrimSpace(runGit(t, s.origin["pkg-a"], "rev-parse", s.branch))

	doc, res := accPshRun(t, s, 1, "--yes")
	if doc.Failed == nil || doc.Failed.Repo != "pkg-a" || doc.Failed.Kind != "rejected" || !strings.Contains(doc.Failed.Hint, "flutree sync") {
		t.Fatalf("a non-fast-forward rejection stops with a hint to sync: %+v\n%s", doc.Failed, res.stderr)
	}
	if after := strings.TrimSpace(runGit(t, s.origin["pkg-a"], "rev-parse", s.branch)); after != before {
		t.Errorf("origin moved: %s -> %s; a rejected push must leave it alone", before, after)
	}
}

// PSH-04: repositories with nothing to push are skipped, with the reason.
func TestACC_PSH04_RepositoriesWithNothingToPushAreSkipped(t *testing.T) {
	s := newLinkScenario(t)
	s.pushAll(t)
	accPshCommit(t, s.wt["pkg-a"], "only.txt")

	doc, _ := accPshRun(t, s, 0, "--dry-run")
	if got := doc.planRepos("push"); len(got) != 1 || got[0] != "pkg-a" {
		t.Fatalf("only pkg-a has something to push: %v\n%+v", got, doc.Plan)
	}
	skipped := doc.planRepos("skip")
	if len(skipped) != len(s.repos)-1 {
		t.Fatalf("every other repository is skipped: %v", skipped)
	}
	for _, repo := range skipped {
		if doc.step(t, repo).Reason == "" {
			t.Errorf("%s: a skipped repository says why", repo)
		}
	}
	if step := doc.step(t, "pkg-a"); step.Commits != 1 || step.SetUpstream {
		t.Errorf("pkg-a: commits=%d set_upstream=%v, want 1/false (its upstream is already origin)", step.Commits, step.SetUpstream)
	}

	pushed, _ := accPshRun(t, s, 0, "--yes")
	if got := pushed.pushed(); len(got) != 1 || got[0] != "pkg-a" {
		t.Errorf("pushed = %v, want [pkg-a]", got)
	}
	// Nothing left: a second confirmed run pushes nothing and succeeds.
	again, _ := accPshRun(t, s, 0, "--yes")
	if len(again.Pushed) != 0 || len(again.planRepos("push")) != 0 {
		t.Errorf("nothing to push: %+v", again)
	}
}

// PSH-04 review finding: a push destination that already exists is compared
// with its own remote branch. A ticket branch fast-forwarded to a newer
// origin/main has a tip that origin/main already contains, but
// origin/<ticket> is behind, so it must still be pushed (and status lists it).
func TestACC_PSH_AnExistingDestinationBehindItsTipIsPushedEvenWhenAnotherOriginBranchHasIt(t *testing.T) {
	s := newLinkScenario(t)
	s.pushAll(t)

	// A teammate advances origin/main; the ticket branch fast-forwards to it.
	clone := filepath.Join(t.TempDir(), "mate")
	runGit(t, filepath.Dir(clone), "clone", "-q", "-b", "main", s.origin["pkg-a"], clone)
	runGit(t, clone, "config", "user.email", "mate@example.com")
	runGit(t, clone, "config", "user.name", "Mate")
	accPshCommit(t, clone, "upstream.txt")
	runGit(t, clone, "push", "-q", "origin", "main")
	wt := s.wt["pkg-a"]
	runGit(t, wt, "fetch", "-q", "origin")
	runGit(t, wt, "merge", "-q", "--ff-only", "origin/main")

	ready := accPshStatus(t, s)
	unpushed, onOrigin, newBranch := ready.repo(t, "pkg-a")
	if unpushed != 1 || onOrigin != true || newBranch {
		t.Errorf("pkg-a ready_to_push: unpushed=%d on_origin=%v new_branch=%v, want 1/true/false (origin/%s is behind)", unpushed, onOrigin, newBranch, s.branch)
	}
	if ready.TotalUnpushed != 1 {
		t.Errorf("total_unpushed = %d, want 1", ready.TotalUnpushed)
	}

	plan, _ := accPshRun(t, s, 0, "--dry-run")
	if got := plan.planRepos("push"); len(got) != 1 || got[0] != "pkg-a" {
		t.Fatalf("pkg-a must be planned for push: %v\n%+v", got, plan.Plan)
	}
	if step := plan.step(t, "pkg-a"); step.Commits != 1 {
		t.Errorf("pkg-a commits = %d, want 1", step.Commits)
	}

	done, _ := accPshRun(t, s, 0, "--yes")
	if got := done.pushed(); len(got) != 1 || got[0] != "pkg-a" {
		t.Fatalf("pushed = %v, want [pkg-a]", got)
	}
	if want, got := accSynHead(t, wt), strings.TrimSpace(runGit(t, s.origin["pkg-a"], "rev-parse", s.branch)); got != want {
		t.Errorf("origin/%s = %s, want the workspace tip %s", s.branch, got, want)
	}
}

// A destination that is ahead of the workspace branch (the branch is behind
// origin) is reported, not pushed.
func TestACC_PSH_AnExistingDestinationAheadOfTheBranchIsSkippedAsBehindOrigin(t *testing.T) {
	s := newLinkScenario(t)
	accPshCommit(t, s.wt["pkg-a"], "mine.txt")
	s.pushAll(t)
	runGit(t, s.wt["pkg-a"], "reset", "-q", "--hard", "HEAD~1")

	plan, _ := accPshRun(t, s, 0, "--dry-run")
	step := plan.step(t, "pkg-a")
	if step.Action != "skip" || !strings.Contains(step.Reason, "behind origin") {
		t.Errorf("pkg-a = %+v, want skip with a 'behind origin' reason", step)
	}
}

// Safety rules of the plan: the base branch and a detached HEAD are refused,
// uncommitted work and uncommitted managed blocks are warned about.
func TestACC_PSH_RefusesTheBaseBranchAndADetachedHead(t *testing.T) {
	s := newLinkScenario(t)
	accPshWorkWithCommits(t, s, "pkg-a")

	runGit(t, s.wt["pkg-a"], "checkout", "-q", "--detach")
	res := s.run(t, "push", s.name, "--yes", "--json")
	if res.code == 0 || !strings.Contains(res.stderr, "detached") || !strings.Contains(res.stderr, `"category": "precondition"`) {
		t.Fatalf("a detached HEAD is refused (precondition), got %d\n%s", res.code, res.stderr)
	}
	runGit(t, s.wt["pkg-a"], "checkout", "-q", s.branch)

	// The workspace branch of pkg-a is recorded as its base: never pushed.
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
			rec["base_branch"] = s.branch
		}
	}
	edited, _ := json.Marshal(doc)
	if err := os.WriteFile(registryFile, edited, 0o644); err != nil {
		t.Fatal(err)
	}
	res = s.run(t, "push", s.name, "--yes", "--json")
	if res.code == 0 || !strings.Contains(res.stderr, "base branch") || !strings.Contains(res.stderr, `"category": "precondition"`) {
		t.Fatalf("the base branch is never pushed (precondition), got %d\n%s", res.code, res.stderr)
	}
	for _, repo := range s.repos {
		if accPshOriginHasBranch(t, s, repo) {
			t.Errorf("%s: a refused push must not push anything", repo)
		}
	}
}

func TestACC_PSH_WarnsAboutUncommittedChangesAndManagedBlocks(t *testing.T) {
	s := newLinkScenario(t)
	accPshWorkWithCommits(t, s, s.repos...)
	s.link(t, "--on-unpushed", "continue") // leaves uncommitted managed blocks
	writeFile(t, filepath.Join(s.wt["pkg-a"], "scratch.txt"), "wip\n")

	doc, _ := accPshRun(t, s, 0, "--dry-run")
	all := strings.Join(doc.Warnings, "\n")
	if !strings.Contains(all, "uncommitted changes") || !strings.Contains(all, "pkg-a") {
		t.Errorf("uncommitted changes must be warned about: %v", doc.Warnings)
	}
	if !strings.Contains(all, "managed block") || !strings.Contains(all, "unlink-remote") {
		t.Errorf("an uncommitted managed block must be warned about: %v", doc.Warnings)
	}
}

func TestACC_PSH_OfflinePlansFromLocalRefsAndANonOriginFailureIsTyped(t *testing.T) {
	s := newLinkScenario(t)
	accPshWorkWithCommits(t, s, "pkg-a")
	runGit(t, s.wt["pkg-a"], "remote", "set-url", "origin", filepath.Join(s.home, "gone.git"))

	// Without --offline the plan asks origin and an unreachable origin is typed.
	res := s.run(t, "push", s.name, "--dry-run", "--json")
	if res.code == 0 || !strings.Contains(res.stderr, "fetch failed") {
		t.Fatalf("an unreachable origin is a typed fetch error, got %d\n%s", res.code, res.stderr)
	}
	doc, _ := accPshRun(t, s, 0, "--dry-run", "--offline")
	if got := doc.planRepos("push"); len(got) != 1 || got[0] != "pkg-a" {
		t.Errorf("--offline plans from local refs: %+v", doc.Plan)
	}

	// A confirmed push to an unreachable origin is a typed push error.
	failed, _ := accPshRun(t, s, 1, "--yes", "--offline")
	if failed.Failed == nil || failed.Failed.Repo != "pkg-a" || failed.Failed.Kind == "" {
		t.Errorf("failed = %+v, want a typed failure for pkg-a", failed.Failed)
	}
}

// MCP: push_workspace is listed, plans without confirmation and never pushes
// before the user approved.
func TestACC_PSH_MCPPushWorkspaceNeverPushesWithoutConfirm(t *testing.T) {
	s := newLinkScenario(t)
	accPshWorkWithCommits(t, s, s.repos...)
	call := func(args map[string]any) map[string]any { return toolJSON(t, s.root, s.env, "push_workspace", args) }

	tools := mcpRPC(t, s.root, s.env, "tools/list", map[string]any{})
	if !strings.Contains(string(tools), `"push_workspace"`) {
		t.Fatalf("tools/list must contain push_workspace:\n%s", tools)
	}

	plan := call(map[string]any{"name": s.name, "dry_run": true})
	if plan["schema"] != "flutree.push/v1" || plan["dry_run"] != true || len(asSlice(t, plan["plan"])) != len(s.repos) {
		t.Fatalf("dry_run plan = %v", plan)
	}
	asked := call(map[string]any{"name": s.name})
	if asked["needs_user_input"] != true || asked["status"] != "confirmation_required" || asked["pushed"] == true {
		t.Fatalf("without confirm nothing is pushed and the user is asked: %v", asked)
	}
	for _, repo := range s.repos {
		if accPshOriginHasBranch(t, s, repo) {
			t.Errorf("%s: nothing may be pushed before the user confirmed", repo)
		}
	}
	done := call(map[string]any{"name": s.name, "confirm": true})
	if len(asSlice(t, done["pushed"])) != len(s.repos) || done["failed"] != nil {
		t.Fatalf("confirmed push = %v", done)
	}
	for _, repo := range s.repos {
		if !accPshOriginHasBranch(t, s, repo) {
			t.Errorf("%s: the confirmed push must reach origin", repo)
		}
	}
	if category := toolErrorCategory(t, s.root, s.env, "push_workspace", map[string]any{"name": "nope", "dry_run": true}); category != "precondition" {
		t.Errorf("an unknown workspace is a precondition error, got %s", category)
	}
}

// push_workspace joins the MCP-01 table: it is confirmation-gated and, without
// the user's yes, neither the worktrees nor any origin change.
func init() {
	accMutatingTools["push_workspace"] = struct {
		gated  bool
		reason string
		setup  func(t *testing.T) accMCPCase
	}{gated: true, setup: func(t *testing.T) accMCPCase {
		s := newAccLinkScenario(t)
		accPshWorkWithCommits(t, s, s.repos...)
		roots := []string{s.home, s.scope}
		for _, origin := range s.origin {
			roots = append(roots, origin)
		}
		return accMCPCase{cwd: s.root, env: s.env, args: map[string]any{"name": s.name}, roots: roots, repos: []string{s.root}}
	}}
}
