//go:build !windows

// Not built on Windows: POSIX paths and `git worktree` folders. The refs that
// collide on disk are covered by internal/infra/git/join_test.go, which runs
// everywhere.

package integration_test

// Acceptance cases JON-07..10 (gaps-2-4 I1): `create --from-existing` with
// branches that differ only by case, --branch-for, and a branch that another
// worktree already has checked out.

import (
	"encoding/json"
	"fmt"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// evalPath resolves symlinks: git reports worktrees by their real path.
func evalPath(t *testing.T, path string) string {
	t.Helper()
	resolved, err := filepath.EvalSymlinks(path)
	if err != nil {
		t.Fatal(err)
	}
	return resolved
}

// accCaseInsensitive reports whether git recorded the fixture repository as
// being on a case-insensitive file system (macOS, Windows).
func accCaseInsensitive(t *testing.T, repo string) bool {
	t.Helper()
	out, _ := accJonGitMaybe(repo, "config", "--bool", "core.ignorecase")
	return strings.TrimSpace(out) == "true"
}

// accVariantFixture: root-app has Feature/x on origin (one commit ahead of main)
// and a local branch feature/x that sits at sameCommit ? that same commit : main.
func accVariantFixture(t *testing.T, names []string, sameCommit bool) (accJonFixture, string) {
	t.Helper()
	fx := newAccJonFixture(t, names...)
	root := fx.repos["root-app"]
	sha := accJonPush(t, root, "Feature/x", "ticket.txt", "origin\n")
	if sameCommit {
		runGit(t, root, "branch", "feature/x", sha)
	} else {
		runGit(t, root, "branch", "feature/x", "main")
	}
	return fx, sha
}

// ------------------------------------------------------------------ JON-07

func TestACC_JON07_CaseVariantsAtTheSameCommitResolveAsOneBranch(t *testing.T) {
	fx, sha := accVariantFixture(t, []string{"root-app"}, true)
	root := fx.repos["root-app"]

	res := accJonCreate(t, fx, "ticket", "feature/x", nil)
	res.requireCode(t, 0)
	doc := accJonDecode(t, res.stdout)
	entry := accJonPlan(t, doc)["root-app"]
	if entry["branch"] != "feature/x" || entry["source"] != "both" || entry["resolution"] != "same_commit" || entry["upstream"] != "origin/Feature/x" {
		t.Errorf("entry = %v, want the local branch reused, same_commit, tracking origin/Feature/x", entry)
	}
	variants, _ := entry["case_variants"].([]any)
	if len(variants) != 2 || variants[0] != "Feature/x" || variants[1] != "feature/x" {
		t.Errorf("case_variants = %v, want [Feature/x feature/x]", entry["case_variants"])
	}
	if got := accJonGit(t, fx.rootWT("ticket"), "branch", "--show-current"); got != "feature/x" {
		t.Errorf("worktree branch = %q, want the local branch feature/x", got)
	}
	if got := accJonGit(t, fx.rootWT("ticket"), "rev-parse", "--abbrev-ref", "feature/x@{upstream}"); got != "origin/Feature/x" {
		t.Errorf("upstream = %q, want the remote's real spelling origin/Feature/x", got)
	}
	if got := accJonGit(t, root, "rev-parse", "feature/x"); got != sha {
		t.Errorf("local feature/x moved to %s, want %s", got, sha)
	}
	// Only origin has the capitalized spelling: no local branch may appear.
	if got := accJonGit(t, root, "branch", "--list", "Feature/x"); got != "" {
		t.Errorf("a local Feature/x was created: %q", got)
	}
}

func TestACC_JON07_OnlyOriginVariantsAtOneCommitCreateTheLocalBranchWithTheRealSpelling(t *testing.T) {
	fx := newAccJonFixture(t, "root-app")
	root := fx.repos["root-app"]
	if accCaseInsensitive(t, root) {
		t.Skip("a bare origin on a case-insensitive file system cannot hold Feature/x and feature/x; the colliding refs are covered by internal/infra/git/join_test.go")
	}
	sha := accJonPush(t, root, "Feature/x", "ticket.txt", "origin\n")
	// A second spelling on origin at the same commit.
	runGit(t, root, "push", "-q", "origin", sha+":refs/heads/feature/x")

	res := accJonCreate(t, fx, "ticket", "feature/x", nil)
	res.requireCode(t, 0)
	entry := accJonPlan(t, accJonDecode(t, res.stdout))["root-app"]
	if entry["resolution"] != "same_commit" || entry["source"] != "origin" {
		t.Errorf("entry = %v", entry)
	}
	// The requested spelling wins when origin has it.
	if got := accJonGit(t, fx.rootWT("ticket"), "branch", "--show-current"); got != "feature/x" {
		t.Errorf("worktree branch = %q", got)
	}
	if got := accJonGit(t, fx.rootWT("ticket"), "rev-parse", "--abbrev-ref", "feature/x@{upstream}"); got != "origin/feature/x" {
		t.Errorf("upstream = %q", got)
	}
}

// ------------------------------------------------------------------ JON-08

func TestACC_JON08_CaseVariantsAtDifferentCommitsAreRefusedWithEachRefsDetails(t *testing.T) {
	fx, sha := accVariantFixture(t, []string{"root-app"}, false)
	mainSHA := accJonGit(t, fx.repos["root-app"], "rev-parse", "main")

	res := accJonCreate(t, fx, "ticket", "feature/x", nil)
	res.requireCode(t, 1)
	for _, want := range []string{
		"differ only by case", "Feature/x", "feature/x",
		"refs/heads/feature/x @ " + mainSHA[:7], "refs/remotes/origin/Feature/x @ " + sha[:7],
		"ahead 0, behind 1 vs refs/remotes/origin/Feature/x", "ahead 1, behind 0 vs refs/heads/feature/x",
		"--branch-for root-app=",
	} {
		if !strings.Contains(res.stderr, want) {
			t.Errorf("the refusal must contain %q:\n%s", want, res.stderr)
		}
	}
	if exists(fx.container("ticket")) {
		t.Fatal("nothing may be created")
	}
}

// ------------------------------------------------------------------ JON-09

func TestACC_JON09_BranchForFollowsTheHintAndBranchStillAppliesToTheOthers(t *testing.T) {
	branchForFollowsTheHint(t, false)
}

// TestACC_JON09_CaseInsensitiveRepoHintOffersOnlyTheLocalSpelling simulates a
// case-insensitive volume (core.ignorecase=true) on any OS.
func TestACC_JON09_CaseInsensitiveRepoHintOffersOnlyTheLocalSpelling(t *testing.T) {
	branchForFollowsTheHint(t, true)
}

func branchForFollowsTheHint(t *testing.T, simulateIgnoreCase bool) {
	fx, sha := accVariantFixture(t, []string{"root-app", "pkg-a"}, false)
	accJonPush(t, fx.repos["pkg-a"], "feature/x", "ticket.txt", "pkg\n")
	root := fx.repos["root-app"]
	if simulateIgnoreCase {
		runGit(t, root, "config", "core.ignorecase", "true")
	}
	caseInsensitive := accCaseInsensitive(t, root)
	mainSHA := accJonGit(t, root, "rev-parse", "main")

	refused := accJonCreate(t, fx, "ticket", "feature/x", []string{"pkg-a"})
	refused.requireCode(t, 1)
	// Follow the hint literally: the flag it suggests.
	hint := regexp.MustCompile(`for example (--branch-for \S+=[^\s;)]+)`).FindStringSubmatch(refused.stderr)
	if hint == nil {
		t.Fatalf("the refusal must suggest a --branch-for example:\n%s", refused.stderr)
	}
	flag := strings.SplitN(hint[1], " ", 2)
	wantBranch, wantSource := "Feature/x", "origin"
	if caseInsensitive {
		wantBranch, wantSource = "feature/x", "local"
		if flag[1] != "root-app=feature/x" {
			t.Fatalf("on a case-insensitive repo the hint may only suggest the local spelling, got %q:\n%s", flag[1], refused.stderr)
		}
	}

	res := accJonCreate(t, fx, "ticket", "feature/x", []string{"pkg-a"}, flag[0], flag[1])
	res.requireCode(t, 0)
	plan := accJonPlan(t, accJonDecode(t, res.stdout))
	if plan["root-app"]["branch"] != wantBranch || plan["root-app"]["source"] != wantSource {
		t.Errorf("root-app entry = %v, want %s from %s", plan["root-app"], wantBranch, wantSource)
	}
	if plan["pkg-a"]["branch"] != "feature/x" {
		t.Errorf("pkg-a entry = %v, want --branch applied to the other repository", plan["pkg-a"])
	}
	if got := accJonGit(t, fx.rootWT("ticket"), "branch", "--show-current"); got != wantBranch {
		t.Errorf("root worktree branch = %q, want %s", got, wantBranch)
	}
	wantHead := sha
	if caseInsensitive {
		wantHead = mainSHA
	}
	if got := accJonGit(t, fx.rootWT("ticket"), "rev-parse", "HEAD"); got != wantHead {
		t.Errorf("root worktree HEAD = %s, want %s", got, wantHead)
	}
	if got := accJonGit(t, root, "rev-parse", "feature/x"); got != mainSHA {
		t.Errorf("the other variant (local feature/x) was touched: %s", got)
	}
	if got := accJonGit(t, root, "branch", "--list", "--format=%(refname:short)", "Feature/x"); !caseInsensitive && got != "Feature/x" {
		t.Errorf("local Feature/x = %q, want it created from origin on a case-sensitive repo", got)
	}
}

// TestACC_JON09_CaseInsensitiveRepoRefusesTheRemoteSpellingAtPlanTime: the
// remote spelling cannot become a local branch next to feature/x on a
// case-insensitive file system, so the plan is refused naming both spellings;
// the suggested way (the local spelling) works. core.ignorecase=true simulates
// the volume on any OS.
func TestACC_JON09_CaseInsensitiveRepoRefusesTheRemoteSpellingAtPlanTime(t *testing.T) {
	fx, _ := accVariantFixture(t, []string{"root-app"}, false)
	root := fx.repos["root-app"]
	runGit(t, root, "config", "core.ignorecase", "true")
	before := accJonGit(t, root, "branch", "--list", "--format=%(refname)")

	res := accJonCreate(t, fx, "ticket", "feature/x", nil, "--branch-for", "root-app=Feature/x")
	res.requireCode(t, 1)
	for _, want := range []string{"Feature/x", "feature/x", "cannot hold both spellings", "--branch-for root-app=feature/x", "git -C", "branch -m"} {
		if !strings.Contains(res.stderr, want) {
			t.Errorf("the refusal must contain %q:\n%s", want, res.stderr)
		}
	}
	if strings.Contains(res.stderr, "Failed to create local branch") {
		t.Errorf("git's raw failure must never surface:\n%s", res.stderr)
	}
	if exists(fx.container("ticket")) {
		t.Fatal("nothing may be created")
	}
	if got := accJonGit(t, root, "branch", "--list", "--format=%(refname)"); got != before {
		t.Errorf("branches changed:\n%s\nwas:\n%s", got, before)
	}

	ok := accJonCreate(t, fx, "ticket", "feature/x", nil, "--branch-for", "root-app=feature/x")
	ok.requireCode(t, 0)
	if got := accJonGit(t, fx.rootWT("ticket"), "branch", "--show-current"); got != "feature/x" {
		t.Errorf("worktree branch = %q", got)
	}
}

func TestACC_JON09_BranchForRejectsUnknownRepositoriesAndNeedsFromExisting(t *testing.T) {
	fx, _ := accVariantFixture(t, []string{"root-app"}, false)
	res := accJonCreate(t, fx, "ticket", "feature/x", nil, "--branch-for", "nope=Feature/x")
	res.requireCode(t, 2)
	if !strings.Contains(res.stderr, "nope") {
		t.Errorf("the error must name the unknown key:\n%s", res.stderr)
	}
	plain := runE2E(t, fx.repos["root-app"], fx.env(), "create", "ticket", "--scope", fx.scope, "--root-repo", "root-app",
		"--no-package", "--yes", "--non-interactive", "--json", "--branch-for", "root-app=Feature/x")
	plain.requireCode(t, 2)
	if !strings.Contains(plain.stderr, "--from-existing") || exists(fx.container("ticket")) {
		t.Errorf("--branch-for without --from-existing must be an input error and create nothing:\n%s", plain.stderr)
	}
}

// ------------------------------------------------------------------ JON-10

func TestACC_JON10_BranchCheckedOutOutsideTheRegistryNamesTheWorktree(t *testing.T) {
	fx := newAccJonFixture(t, "root-app")
	root := fx.repos["root-app"]
	elsewhere := filepath.Join(t.TempDir(), "elsewhere")
	runGit(t, root, "worktree", "add", "-b", "feature/x", elsewhere, "main")

	res := accJonCreate(t, fx, "ticket", "feature/x", nil)
	res.requireCode(t, 1)
	if !strings.Contains(res.stderr, "already checked out in another worktree") || !strings.Contains(res.stderr, evalPath(t, elsewhere)) {
		t.Fatalf("the error must name the worktree %s:\n%s", elsewhere, res.stderr)
	}
	if exists(fx.container("ticket")) {
		t.Fatal("nothing may be created")
	}
}

func TestACC_JON10_RegisteredWorktreeIsRefusedNamingItsWorkspaceAndNeverCheckedOutTwice(t *testing.T) {
	fx := newAccJonFixture(t, "root-app")
	root := fx.repos["root-app"]
	first := runE2E(t, root, fx.env(), "create", "first", "--scope", fx.scope, "--root-repo", "root-app", "--branch", "feature/x",
		"--no-package", "--yes", "--non-interactive", "--json")
	first.requireCode(t, 0)
	held := fx.rootWT("first")
	listBefore := accJonGit(t, root, "worktree", "list", "--porcelain")
	registryBefore := runE2E(t, root, fx.env(), "list", "--scope", fx.scope, "--json")

	refused := accJonCreate(t, fx, "second", "feature/x", nil)
	refused.requireCode(t, 1)
	for _, want := range []string{evalPath(t, held), "'first'", "flutree status first", "add-repo first"} {
		if !strings.Contains(refused.stderr, want) {
			t.Fatalf("the error must contain %q:\n%s", want, refused.stderr)
		}
	}
	if strings.Contains(refused.stderr, "--reuse-worktree") {
		t.Fatalf("--reuse-worktree no longer exists and must not be offered:\n%s", refused.stderr)
	}
	if exists(fx.container("second")) {
		t.Fatal("nothing may be created")
	}
	if got := accJonGit(t, root, "worktree", "list", "--porcelain"); got != listBefore {
		t.Errorf("worktrees changed:\n%s\nwas:\n%s", got, listBefore)
	}
	if after := runE2E(t, root, fx.env(), "list", "--scope", fx.scope, "--json"); after.stdout != registryBefore.stdout {
		t.Errorf("registry changed:\n%s\nwas:\n%s", after.stdout, registryBefore.stdout)
	}
}

func TestACC_JON10_ReuseWorktreeFlagIsGone(t *testing.T) {
	fx := newAccJonFixture(t, "root-app")
	res := accJonCreate(t, fx, "ticket", "feature/x", nil, "--reuse-worktree")
	res.requireCode(t, 2)
	if exists(fx.container("ticket")) {
		t.Fatal("nothing may be created")
	}
}

// ------------------------------------------------------------------ MCP

// TestACC_JON09_MCPBranchForIsDeclaredAndWorks drives the same
// flow through MCP only: the tools declare branch_for (and no longer reuse_worktree), the
// refusal carries each ref in details, and branch_for resolves it.
func TestACC_JON09_MCPBranchForIsDeclaredAndWorks(t *testing.T) {
	mcpBranchFor(t, false)
}

// TestACC_JON09_MCPCaseInsensitiveRepoRefusesTheRemoteSpellingAndAcceptsTheLocalOne
// simulates a case-insensitive volume (core.ignorecase=true) on any OS.
func TestACC_JON09_MCPCaseInsensitiveRepoRefusesTheRemoteSpellingAndAcceptsTheLocalOne(t *testing.T) {
	mcpBranchFor(t, true)
}

func mcpBranchFor(t *testing.T, simulateIgnoreCase bool) {
	ws := planFixture(t)
	env := testEnv(ws.home)
	accJonPush(t, ws.rootRepo, "Feature/x", "ticket.txt", "origin\n")
	runGit(t, ws.rootRepo, "branch", "feature/x", "main")
	if simulateIgnoreCase {
		runGit(t, ws.rootRepo, "config", "core.ignorecase", "true")
	}
	caseInsensitive := accCaseInsensitive(t, ws.rootRepo)
	pick, pickSource := "Feature/x", "origin"
	if caseInsensitive {
		pick, pickSource = "feature/x", "local"
	}

	var listed struct {
		Tools []struct {
			Name        string `json:"name"`
			Description string `json:"description"`
			InputSchema struct {
				Properties map[string]any `json:"properties"`
			} `json:"inputSchema"`
		} `json:"tools"`
	}
	if err := json.Unmarshal(mcpRPC(t, ws.rootRepo, env, "tools/list", map[string]any{}), &listed); err != nil {
		t.Fatal(err)
	}
	seen := 0
	for _, def := range listed.Tools {
		if def.Name != "plan_create" && def.Name != "create_workspace" {
			continue
		}
		seen++
		if _, ok := def.InputSchema.Properties["branch_for"]; !ok {
			t.Errorf("%s must declare branch_for", def.Name)
		}
		if _, ok := def.InputSchema.Properties["reuse_worktree"]; ok {
			t.Errorf("%s must not declare reuse_worktree any more", def.Name)
		}
		for _, want := range []string{"branch_for", "same_commit"} {
			if !strings.Contains(def.Description+fmt.Sprint(def.InputSchema.Properties), want) {
				t.Errorf("%s must describe %s", def.Name, want)
			}
		}
	}
	if seen != 2 {
		t.Fatalf("plan_create and create_workspace must both be listed, saw %d", seen)
	}
	instructions, _ := mcpInitializeResult(t, ws.rootRepo, env)
	guide := readMCPResource(t, ws.rootRepo, env, "flutree://guide")
	for name, text := range map[string]string{"instructions": instructions, "guide": guide} {
		for _, want := range []string{"branch_for", "case_variants"} {
			if !strings.Contains(text, want) {
				t.Errorf("%s must mention %s", name, want)
			}
		}
	}

	args := planArgs(ws, "ticket")
	args["branch"] = "feature/x"
	args["from_existing"] = true
	res := callMCPTool(t, ws.rootRepo, env, "plan_create", args)
	if !res.IsError {
		t.Fatalf("different commits must refuse the plan: %s", res.text(t))
	}
	var payload struct {
		Category string         `json:"category"`
		Hint     string         `json:"hint"`
		Details  map[string]any `json:"details"`
	}
	if err := json.Unmarshal([]byte(res.text(t)), &payload); err != nil {
		t.Fatal(err)
	}
	if payload.Category != "precondition" || len(asSlice(t, payload.Details["refs"])) != 2 || !strings.Contains(payload.Hint, "branch_for") {
		t.Fatalf("payload = %s", res.text(t))
	}

	if caseInsensitive {
		// The remote spelling cannot become a local branch here: refused at plan
		// time, with the working way in the hint, and nothing is created.
		args["branch_for"] = map[string]string{"root-app": "Feature/x"}
		refusal := callMCPTool(t, ws.rootRepo, env, "plan_create", args)
		if !refusal.IsError || !strings.Contains(refusal.text(t), "cannot hold both spellings") || !strings.Contains(refusal.text(t), "branch_for") {
			t.Fatalf("the remote spelling must be refused with the local one as the way out: %s", refusal.text(t))
		}
		if strings.Contains(refusal.text(t), "Failed to create local branch") {
			t.Fatalf("git's raw failure must never surface: %s", refusal.text(t))
		}
		if !strings.Contains(payload.Hint, "feature/x") || strings.Contains(payload.Hint, `"Feature/x"`) {
			t.Errorf("the different-commits hint may only offer the local spelling: %s", payload.Hint)
		}
	}
	args["branch_for"] = map[string]string{"root-app": pick}
	plan := toolJSON(t, ws.rootRepo, env, "plan_create", args)
	entries := map[string]map[string]any{}
	for _, item := range asSlice(t, plan["branch_plan"]) {
		entry := asMap(t, item)
		entries[entry["repo"].(string)] = entry
	}
	if entries["root-app"]["branch"] != pick || entries["root-app"]["source"] != pickSource {
		t.Fatalf("branch_plan = %v", entries)
	}
	args["confirm"] = true
	created := toolJSON(t, ws.rootRepo, env, "create_workspace", args)
	if created["created"] != true {
		t.Fatalf("created = %v", created)
	}
	if got := strings.TrimSpace(runGit(t, filepath.Join(ws.home, "Documents", "worktrees", "ticket", "root", "root-app"), "branch", "--show-current")); got != pick {
		t.Errorf("root branch = %q, want %s", got, pick)
	}

	// branch_for needs from_existing.
	bad := planArgs(ws, "other")
	bad["branch_for"] = map[string]string{"root-app": "Feature/x"}
	if cat := toolErrorCategory(t, ws.rootRepo, env, "plan_create", bad); cat != "input" {
		t.Errorf("branch_for without from_existing: category %q, want input", cat)
	}
}

// TestACC_JON07_BranchPatternChecksTheRealSpellingOfAnExistingBranch: the
// pattern holds for the requested branch (feature/x) but origin only has
// Feature/x, the spelling --from-existing would use: the plan is refused and
// nothing is created.
func TestACC_JON07_BranchPatternChecksTheRealSpellingOfAnExistingBranch(t *testing.T) {
	fx := newAccJonFixture(t, "root-app")
	root := fx.repos["root-app"]
	accJonPush(t, root, "Feature/x", "ticket.txt", "origin\n")
	runE2E(t, t.TempDir(), fx.env(), "config", "set", "--project", root, "branch_pattern", "^(feature|fix)/").requireCode(t, 0)

	res := accJonCreate(t, fx, "ticket", "feature/x", nil)
	res.requireCode(t, 2)
	if !strings.Contains(res.stderr, "Feature/x") || !strings.Contains(res.stderr, "^(feature|fix)/") {
		t.Errorf("the refusal must name the real branch and the pattern:\n%s", res.stderr)
	}
	if exists(fx.container("ticket")) {
		t.Fatal("nothing may be created")
	}
	if got := accJonGit(t, root, "branch", "--list", "Feature/x", "feature/x"); got != "" {
		t.Errorf("no local branch may be created: %q", got)
	}

	// A branch that matches in its real spelling still joins. It lives under
	// another prefix: on a case-insensitive volume a new feature/y would land in
	// origin's existing Feature/ folder and be listed as Feature/y.
	accJonPush(t, root, "fix/y", "y.txt", "origin\n")
	accJonCreate(t, fx, "ticket2", "fix/y", nil).requireCode(t, 0)
}
