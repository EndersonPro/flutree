//go:build !windows

// Not built on Windows: it reuses the link scenario, which asserts POSIX paths.

package integration_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/EndersonPro/flutree/internal/domain"
)

// Acceptance cases CFG-13..CFG-14 and CRT-21..CRT-24 (gaps 2.4, I4): branch
// names that follow team conventions. {ticket} keeps its case, {name} and
// {desc} are slugs, branch_pattern refuses a branch that does not match, and
// only folders are lowercased.

const (
	btTemplate = "feature/{ticket}/{desc}"
	btBranch   = "feature/ABC-123/refactor-taxes"
	btName     = "abc-123-refactor-taxes"
	btPattern  = "^feature/[A-Z]+-[0-9]+/[a-z0-9-]+$"
)

func btWorktrees(home string) string { return filepath.Join(home, "Documents", "worktrees") }

func btBranchOf(t *testing.T, dir string) string {
	t.Helper()
	return strings.TrimSpace(runGit(t, dir, "branch", "--show-current"))
}

// newBranchTemplateScenario is the hub-less link scenario (root-app depends on
// pkg-a) with the workspace NOT created yet.
func newBranchTemplateScenario(t *testing.T, name string) *linkScenario {
	t.Helper()
	s := &linkScenario{
		home: t.TempDir(), scope: filepath.Join(t.TempDir(), "workspace"), name: name,
		origin: map[string]string{}, wt: map[string]string{}, branch: btBranch,
		repos: []string{"root-app", "pkg-a"},
	}
	s.env = testEnv(s.home)
	for repo, pkg := range map[string]string{"root-app": "root_app", "pkg-a": "pkg_a"} {
		initRepoWithPackageName(t, filepath.Join(s.scope, repo), pkg)
		s.origin[repo] = strings.TrimSpace(runGit(t, filepath.Join(s.scope, repo), "remote", "get-url", "origin"))
	}
	s.root = filepath.Join(s.scope, "root-app")
	writeFile(t, filepath.Join(s.scope, "root-app", "pubspec.yaml"), "name: root_app\n"+linkSDK+"\ndependencies:\n  pkg_a:\n    git:\n      url: "+s.origin["pkg-a"]+"\n      ref: main\n")
	writeFile(t, filepath.Join(s.scope, "pkg-a", "pubspec.yaml"), "name: pkg_a\n"+linkSDK)
	for _, repo := range s.repos {
		runGit(t, filepath.Join(s.scope, repo), "add", "-A")
		runGit(t, filepath.Join(s.scope, repo), "commit", "-m", "pubspec")
		runGit(t, filepath.Join(s.scope, repo), "push", "origin", "main")
	}
	return s
}

func (s *linkScenario) setProject(t *testing.T, key, value string) {
	t.Helper()
	runE2E(t, t.TempDir(), s.env, "config", "set", "--project", s.root, key, value).requireCode(t, 0)
}

// create runs a non-interactive create of the scenario and registers the worktrees.
func (s *linkScenario) create(t *testing.T, workspace string, extra ...string) e2eResult {
	t.Helper()
	args := []string{"create"}
	if s.name != "" && workspace != "" {
		args = append(args, workspace)
	}
	args = append(args, "--scope", s.scope, "--root-repo", "root-app", "--yes", "--non-interactive",
		"--package", "pkg-a", "--package-base", "pkg-a=main")
	res := runE2E(t, s.root, s.env, append(args, extra...)...)
	base := filepath.Join(btWorktrees(s.home), s.name)
	s.wt["root-app"] = filepath.Join(base, "root", "root-app")
	s.wt["pkg-a"] = filepath.Join(base, "packages", "pkg-a")
	return res
}

func btRequireInputError(t *testing.T, res e2eResult, want ...string) {
	t.Helper()
	res.requireCode(t, 2)
	out := res.stdout + res.stderr
	for _, w := range want {
		if !strings.Contains(out, w) {
			t.Errorf("output lacks %q:\n%s", w, out)
		}
	}
}

// CFG-13: the template expands {ticket} verbatim, {desc} and {name} as slugs;
// the workspace folder stays lowercase; --ticket/--desc name the workspace.
func TestACC_CFG13_TemplateWithTicketAndDescKeepsTheTicketCaseOnTheBranchOnly(t *testing.T) {
	s := newBranchTemplateScenario(t, btName)
	s.setProject(t, "branch_template", btTemplate)

	res := s.create(t, "", "--ticket", "ABC-123", "--desc", "refactor taxes", "--json")
	res.requireCode(t, 0)
	for _, repo := range s.repos {
		if got := btBranchOf(t, s.wt[repo]); got != btBranch {
			t.Errorf("%s branch = %q, want %q", repo, got, btBranch)
		}
	}
	if !strings.Contains(res.stdout, btBranch) {
		t.Errorf("the report must show the exact branch:\n%s", res.stdout)
	}
	if _, err := os.Stat(filepath.Join(btWorktrees(s.home), btName)); err != nil {
		t.Errorf("the workspace folder must be the lowercase slug %q: %v", btName, err)
	}
	if exists(filepath.Join(btWorktrees(s.home), "ABC-123")) {
		t.Error("no folder may keep the ticket case")
	}
}

func TestACC_CFG13_TemplateFlagWorksWithoutAnyConfigAndExplicitNameStaysTheFolder(t *testing.T) {
	s := newBranchTemplateScenario(t, "my-task")
	s.create(t, "my-task", "--branch-template", "{ticket}/{name}/{desc}", "--ticket", "Qa-7", "--desc", "Hello World").requireCode(t, 0)
	if got := btBranchOf(t, s.wt["root-app"]); got != "Qa-7/my-task/hello-world" {
		t.Errorf("branch = %q", got)
	}
}

func TestACC_CFG13_AMissingPlaceholderValueIsAnInputErrorNamingTheFlag(t *testing.T) {
	s := newBranchTemplateScenario(t, "ticket-x")
	s.setProject(t, "branch_template", btTemplate)

	res := s.create(t, "ticket-x", "--desc", "x")
	btRequireInputError(t, res, "Branch template 'feature/{ticket}/{desc}' needs --ticket.")
	res = s.create(t, "ticket-x", "--ticket", "ABC-1")
	btRequireInputError(t, res, "needs --desc.")
	if exists(filepath.Join(btWorktrees(s.home), "ticket-x")) {
		t.Error("a refused create must leave nothing behind")
	}
	// An explicit --branch needs none of them.
	s.create(t, "ticket-x", "--branch", "Feature/Explicit-1").requireCode(t, 0)
	if got := btBranchOf(t, s.wt["root-app"]); got != "Feature/Explicit-1" {
		t.Errorf("--branch must win and keep its case, got %q", got)
	}
}

// CFG-14: templates are validated where they are set.
func TestACC_CFG14_TemplateValidationAcceptsTheNewPlaceholdersAndRejectsUnknownOnes(t *testing.T) {
	s := newBranchTemplateScenario(t, "x")
	for _, ok := range []string{"feature/{name}", "feature/{ticket}", "{desc}", btTemplate} {
		s.setProject(t, "branch_template", ok)
	}
	for _, bad := range []string{"feature/x", "feature/{id}", "feature/{name}/{other}"} {
		res := runE2E(t, t.TempDir(), s.env, "config", "set", "--project", s.root, "branch_template", bad)
		btRequireInputError(t, res, "branch_template")
	}
	if got := runE2E(t, t.TempDir(), s.env, "config", "get", "--project", s.root, "branch_template"); !strings.Contains(got.stdout, btTemplate) {
		t.Errorf("a rejected value must leave the stored template alone:\n%s", got.stdout)
	}
	// branch_pattern must be a regular expression.
	btRequireInputError(t, runE2E(t, t.TempDir(), s.env, "config", "set", "--project", s.root, "branch_pattern", "(["), "branch_pattern")
	s.setProject(t, "branch_pattern", btPattern)
	got := runE2E(t, t.TempDir(), s.env, "config", "get", "--project", s.root, "branch_pattern")
	got.requireCode(t, 0)
	if !strings.Contains(got.stdout, btPattern) {
		t.Errorf("config get lacks the pattern:\n%s", got.stdout)
	}
}

// CRT-21: branch_pattern refuses a non-matching branch in create.
func TestACC_CRT21_PatternRefusesANonMatchingBranchInCreateAndShowsThePattern(t *testing.T) {
	s := newBranchTemplateScenario(t, "pattern-1")
	s.setProject(t, "branch_pattern", btPattern)

	res := s.create(t, "pattern-1") // default feature/pattern-1 does not match
	btRequireInputError(t, res, "feature/pattern-1", btPattern)
	if exists(filepath.Join(btWorktrees(s.home), "pattern-1")) {
		t.Error("nothing may be created")
	}
	res = s.create(t, "pattern-1", "--branch", "feature/abc-1/x")
	btRequireInputError(t, res, btPattern) // lowercase ticket does not match [A-Z]+
	s.create(t, "pattern-1", "--branch", btBranch).requireCode(t, 0)
}

// CRT-22: the same pattern applies to create --from-existing.
func TestACC_CRT22_PatternRefusesANonMatchingBranchInFromExisting(t *testing.T) {
	s := newBranchTemplateScenario(t, "pattern-2")
	for _, repo := range s.repos {
		runGit(t, filepath.Join(s.scope, repo), "branch", "feature/pattern-2")
	}
	s.setProject(t, "branch_pattern", btPattern)

	res := s.create(t, "pattern-2", "--from-existing", "--branch", "feature/pattern-2")
	btRequireInputError(t, res, btPattern)
	if exists(filepath.Join(btWorktrees(s.home), "pattern-2")) {
		t.Error("nothing may be created")
	}
}

// CRT-23: add-repo refuses a branch that does not match.
func TestACC_CRT23_PatternRefusesANonMatchingBranchInAddRepo(t *testing.T) {
	s := newBranchTemplateScenario(t, btName)
	runE2E(t, s.root, s.env, "create", btName, "--scope", s.scope, "--root-repo", "root-app", "--yes", "--non-interactive",
		"--no-package", "--branch", btBranch).requireCode(t, 0)
	s.setProject(t, "branch_pattern", "^release/.+$")

	res := runE2E(t, s.root, s.env, "add-repo", btName, "--scope", s.scope, "--repo", "pkg-a",
		"--package-base", "pkg-a=main", "--non-interactive", "--yes")
	btRequireInputError(t, res, "^release/.+$")
	if exists(filepath.Join(btWorktrees(s.home), btName, "packages", "pkg-a")) {
		t.Error("a refused add-repo must not create the worktree")
	}
	// A package branch that matches is accepted.
	runE2E(t, s.root, s.env, "add-repo", btName, "--scope", s.scope, "--repo", "pkg-a", "--package-base", "pkg-a=main",
		"--package-branch-source", "pkg-a=release/ok", "--non-interactive", "--yes").requireCode(t, 0)
}

// CRT-24: a mixed-case branch is used verbatim everywhere: create, link-remote
// block refs and the push plan.
func TestACC_CRT24_MixedCaseBranchSurvivesCreateLinkRemoteAndPushDryRun(t *testing.T) {
	s := newBranchTemplateScenario(t, btName)
	s.setProject(t, "branch_template", btTemplate)
	s.setProject(t, "branch_pattern", btPattern)
	s.create(t, "", "--ticket", "ABC-123", "--desc", "refactor taxes").requireCode(t, 0)
	for _, repo := range s.repos {
		if got := btBranchOf(t, s.wt[repo]); got != btBranch {
			t.Fatalf("%s branch = %q, want %q", repo, got, btBranch)
		}
	}
	s.pushAll(t)
	for _, repo := range s.repos {
		if got := runGit(t, s.origin[repo], "branch", "--list", btBranch); !strings.Contains(got, btBranch) {
			t.Fatalf("%s: origin lacks the exact branch %q:\n%s", repo, btBranch, got)
		}
	}

	s.link(t)
	pubspec, err := os.ReadFile(filepath.Join(s.wt["root-app"], "pubspec.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(pubspec), "ref: "+btBranch) {
		t.Errorf("the block ref must keep the case (ref: %s):\n%s", btBranch, pubspec)
	}
	if strings.Contains(strings.ToLower(string(pubspec)), "ref: feature/abc-123") && !strings.Contains(string(pubspec), "ref: "+btBranch) {
		t.Errorf("the block ref was lowercased:\n%s", pubspec)
	}

	writeFile(t, filepath.Join(s.wt["pkg-a"], "work.txt"), "work\n")
	runGit(t, s.wt["pkg-a"], "add", "-A")
	runGit(t, s.wt["pkg-a"], "commit", "-m", "work")
	res := s.run(t, "push", s.name, "--dry-run", "--json")
	res.requireCode(t, 0)
	var out domain.PushResult
	decodeJSONInto(t, res.stdout, &out)
	if len(out.Plan) == 0 {
		t.Fatalf("empty push plan:\n%s", res.stdout)
	}
	for _, step := range out.Plan {
		if step.Branch != btBranch {
			t.Errorf("push plan %s branch = %q, want %q", step.Repo, step.Branch, btBranch)
		}
	}
	text := s.run(t, "push", s.name, "--dry-run")
	text.requireCode(t, 0)
	if !strings.Contains(text.stdout, btBranch) {
		t.Errorf("the push plan text must show the exact case:\n%s", text.stdout)
	}
}

// Regression: without the new flags and with old templates nothing changes.
func TestACC_CFG13_DefaultAndOldNameTemplatesAreUnchanged(t *testing.T) {
	s := newBranchTemplateScenario(t, "my-feature")
	s.create(t, "My Feature").requireCode(t, 0)
	if got := btBranchOf(t, s.wt["root-app"]); got != "feature/my-feature" {
		t.Errorf("default branch = %q, want feature/my-feature", got)
	}

	old := newBranchTemplateScenario(t, "task-9")
	old.setProject(t, "branch_template", "team/{name}")
	old.create(t, "task-9").requireCode(t, 0)
	if got := btBranchOf(t, old.wt["root-app"]); got != "team/task-9" {
		t.Errorf("{name} template branch = %q, want team/task-9", got)
	}
	// A name is still required when neither --ticket nor --desc is given.
	runE2E(t, old.root, old.env, "create", "--scope", old.scope, "--root-repo", "root-app", "--yes", "--non-interactive").requireCode(t, 2)
}

// Regression: profile export/import round-trips branch_pattern; the schema stays v1.
func TestACC_CFG13_ProfileRoundTripKeepsBranchPatternAndTemplate(t *testing.T) {
	s := newBranchTemplateScenario(t, btName)
	body := "branch_template: " + btTemplate + "\nbranch_pattern: '" + btPattern + "'\n"
	file := writeProfileFile(t, originOf(t, s.root), body)
	runE2E(t, t.TempDir(), s.env, "profile", "import", file, "--yes").requireCode(t, 0)

	exported := filepath.Join(t.TempDir(), "out.yaml")
	runE2E(t, t.TempDir(), s.env, "profile", "export", "acme", "--out", exported).requireCode(t, 0)
	b, err := os.ReadFile(exported)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(b), "schema: flutree.profile/v1") || !strings.Contains(string(b), "branch_pattern:") || !strings.Contains(string(b), btPattern) {
		t.Errorf("export lacks branch_pattern or changed the schema:\n%s", b)
	}
	second := newBranchTemplateScenario(t, "profile-2")
	// Same origin is not available for another home: import the exported file as is.
	runE2E(t, t.TempDir(), second.env, "profile", "import", exported, "--yes").requireCode(t, 0)
	show := runE2E(t, t.TempDir(), second.env, "profile", "show", "acme", "--json")
	show.requireCode(t, 0)
	if !strings.Contains(show.stdout, "branch_pattern") {
		t.Errorf("profile show lacks branch_pattern:\n%s", show.stdout)
	}

	// The profile decides the pattern and the template for create.
	res := s.create(t, "", "--ticket", "ABC-123", "--desc", "refactor taxes")
	res.requireCode(t, 0)
	if got := btBranchOf(t, s.wt["root-app"]); got != btBranch {
		t.Errorf("profile template branch = %q, want %q", got, btBranch)
	}
	bad := newBranchTemplateScenario(t, "profile-3")
	runE2E(t, t.TempDir(), bad.env, "profile", "import", writeProfileFile(t, originOf(t, bad.root), body), "--yes").requireCode(t, 0)
	btRequireInputError(t, bad.create(t, "profile-3", "--branch", "feature/nope"), btPattern)
}

// CFG-13 over MCP: plan_create/create_workspace take ticket, desc and
// branch_template; a missing value is an input error; branch_pattern refuses.
func TestACC_CFG13_MCPPlanCreateAndCreateWorkspaceExpandTheTemplate(t *testing.T) {
	ws := planFixture(t)
	env := testEnv(ws.home)

	instructions, _ := mcpInitializeResult(t, ws.rootRepo, env)
	for _, want := range []string{"ticket", "desc", "branch_template", "branch_pattern"} {
		if !strings.Contains(instructions, want) {
			t.Errorf("instructions must mention %s", want)
		}
	}

	args := planArgs(ws, btName)
	args["branch_template"] = btTemplate
	res := callMCPTool(t, ws.rootRepo, env, "plan_create", args)
	if !res.IsError || !strings.Contains(res.text(t), "needs --ticket.") {
		t.Fatalf("a missing ticket must be an input error naming it: %s", res.text(t))
	}
	if got := toolErrorCategory(t, ws.rootRepo, env, "plan_create", args); got != "input" {
		t.Errorf("category = %q, want input", got)
	}

	args["ticket"], args["desc"] = "ABC-123", "refactor taxes"
	plan := toolJSON(t, ws.rootRepo, env, "plan_create", args)
	if asMap(t, plan["root"])["branch"] != btBranch {
		t.Errorf("plan root = %v, want branch %s", plan["root"], btBranch)
	}
	args["confirm"] = true
	toolJSON(t, ws.rootRepo, env, "create_workspace", args)
	base := filepath.Join(btWorktrees(ws.home), btName)
	for _, dir := range []string{filepath.Join(base, "root", "root-app"), filepath.Join(base, "packages", "core-pkg")} {
		if got := btBranchOf(t, dir); got != btBranch {
			t.Errorf("%s branch = %q, want %q", dir, got, btBranch)
		}
	}

	// branch_pattern refuses over MCP too, before anything is created.
	runE2E(t, t.TempDir(), env, "config", "set", "--project", ws.rootRepo, "branch_pattern", "^release/.+$").requireCode(t, 0)
	refused := planArgs(ws, "other")
	if got := toolErrorCategory(t, ws.rootRepo, env, "plan_create", refused); got != "input" {
		t.Errorf("a branch outside branch_pattern: category = %q, want input", got)
	}
}
