//go:build !windows

// Not built on Windows: branch names that differ only by case and POSIX paths.

package integration_test

// Acceptance cases JON-01..06: `create --from-existing` joins or restores a
// ticket whose branches already exist locally or on origin. Test names carry
// the catalog ID, e.g. TestACC_JON01_...

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

type accJonFixture struct {
	home  string
	scope string
	repos map[string]string
}

// newAccJonFixture creates one Flutter repo (with its own bare origin) per name.
func newAccJonFixture(t *testing.T, names ...string) accJonFixture {
	t.Helper()
	fx := accJonFixture{home: t.TempDir(), scope: filepath.Join(t.TempDir(), "scope"), repos: map[string]string{}}
	for _, name := range names {
		path := filepath.Join(fx.scope, name)
		initRepoWithPackageName(t, path, strings.ReplaceAll(name, "-", "_"))
		fx.repos[name] = path
	}
	return fx
}

func (fx accJonFixture) env() []string { return append(testEnv(fx.home), "GIT_TERMINAL_PROMPT=0") }

func (fx accJonFixture) container(name string) string {
	return filepath.Join(fx.home, "Documents", "worktrees", name)
}

func (fx accJonFixture) rootWT(name string) string {
	return filepath.Join(fx.container(name), "root", "root-app")
}

func (fx accJonFixture) pkgWT(name, pkg string) string {
	return filepath.Join(fx.container(name), "packages", pkg)
}

// accJonPush commits file=content on a new branch of repo, pushes it to origin
// and leaves the source clone as if it never saw the branch (no local branch,
// no remote-tracking ref). It returns the pushed commit.
func accJonPush(t *testing.T, repo, branch, file, content string) string {
	t.Helper()
	runGit(t, repo, "checkout", "-q", "-b", branch, "main")
	writeFile(t, filepath.Join(repo, file), content)
	runGit(t, repo, "add", file)
	runGit(t, repo, "commit", "-q", "-m", "work on "+branch)
	sha := strings.TrimSpace(runGit(t, repo, "rev-parse", "HEAD"))
	runGit(t, repo, "push", "-q", "-u", "origin", branch)
	runGit(t, repo, "checkout", "-q", "main")
	runGit(t, repo, "branch", "-q", "-D", branch)
	runGit(t, repo, "update-ref", "-d", "refs/remotes/origin/"+branch)
	return sha
}

// accJonCreate runs `create <name> --from-existing` with the root and packages.
func accJonCreate(t *testing.T, fx accJonFixture, name, branch string, packages []string, extra ...string) e2eResult {
	t.Helper()
	args := []string{"create", name, "--scope", fx.scope, "--root-repo", "root-app", "--branch", branch,
		"--from-existing", "--yes", "--non-interactive", "--json"}
	if len(packages) == 0 {
		args = append(args, "--no-package")
	}
	for _, pkg := range packages {
		args = append(args, "--package", pkg, "--package-base", pkg+"=main")
	}
	return runE2E(t, fx.repos["root-app"], fx.env(), append(args, extra...)...)
}

func accJonDecode(t *testing.T, raw string) map[string]any {
	t.Helper()
	var out map[string]any
	if err := json.Unmarshal([]byte(raw), &out); err != nil {
		t.Fatalf("not JSON: %v\n%s", err, raw)
	}
	return out
}

// accJonPlan returns the branch_plan entries keyed by repo.
func accJonPlan(t *testing.T, doc map[string]any) map[string]map[string]any {
	t.Helper()
	list, ok := doc["branch_plan"].([]any)
	if !ok {
		t.Fatalf("branch_plan missing or not a list: %v", doc["branch_plan"])
	}
	out := map[string]map[string]any{}
	for _, item := range list {
		entry := item.(map[string]any)
		out[entry["repo"].(string)] = entry
	}
	return out
}

func accJonGit(t *testing.T, cwd string, args ...string) string {
	t.Helper()
	return strings.TrimSpace(runGit(t, cwd, args...))
}

// accJonGitMaybe runs git and returns its output even when git fails.
func accJonGitMaybe(cwd string, args ...string) (string, error) {
	cmd := exec.Command("git", args...)
	cmd.Dir = cwd
	out, err := cmd.Output()
	return string(out), err
}

// ------------------------------------------------------------------ JON-01

func TestACC_JON01_CreateFromExistingTracksOriginBranchesWithoutNewBranches(t *testing.T) {
	fx := newAccJonFixture(t, "root-app", "pkg-a", "pkg-b")
	shas := map[string]string{}
	for name, repo := range fx.repos {
		shas[name] = accJonPush(t, repo, "feature/x", "ticket.txt", name+"\n")
	}
	res := accJonCreate(t, fx, "ticket", "feature/x", []string{"pkg-a", "pkg-b"})
	res.requireCode(t, 0)

	worktrees := map[string]string{"root-app": fx.rootWT("ticket"), "pkg-a": fx.pkgWT("ticket", "pkg-a"), "pkg-b": fx.pkgWT("ticket", "pkg-b")}
	plan := accJonPlan(t, accJonDecode(t, res.stdout))
	for name, wt := range worktrees {
		if got := accJonGit(t, wt, "rev-parse", "--abbrev-ref", "feature/x@{upstream}"); got != "origin/feature/x" {
			t.Errorf("%s: upstream = %q, want origin/feature/x", name, got)
		}
		if got := accJonGit(t, wt, "rev-parse", "HEAD"); got != shas[name] {
			t.Errorf("%s: HEAD = %s, want the pushed commit %s (no new branch, no extra commit)", name, got, shas[name])
		}
		if got := accJonGit(t, wt, "branch", "--show-current"); got != "feature/x" {
			t.Errorf("%s: branch = %q, want feature/x", name, got)
		}
		entry := plan[name]
		if entry == nil || entry["source"] != "origin" || entry["branch"] != "feature/x" {
			t.Errorf("%s: branch_plan entry = %v, want source origin on feature/x", name, entry)
		}
	}
}

// ------------------------------------------------------------------ JON-02

func TestACC_JON02_PlanShowsExistingVersusNewPerRepoAndAsksBeforeCreating(t *testing.T) {
	fx := newAccJonFixture(t, "root-app", "pkg-a")
	accJonPush(t, fx.repos["root-app"], "feature/x", "ticket.txt", "root\n")

	// Non-interactive without --yes: the plan is shown, nothing is created.
	args := []string{"create", "ticket", "--scope", fx.scope, "--root-repo", "root-app", "--branch", "feature/x",
		"--from-existing", "--non-interactive", "--package", "pkg-a", "--package-base", "pkg-a=main"}
	res := runE2E(t, fx.repos["root-app"], fx.env(), args...)
	res.requireCode(t, 4)
	var rootLine, pkgLine string
	for _, line := range strings.Split(res.stdout, "\n") {
		switch {
		case strings.Contains(line, "root-app") && strings.Contains(line, "source=origin"):
			rootLine = line
		case strings.Contains(line, "pkg-a") && strings.Contains(line, "source=new"):
			pkgLine = line
		}
	}
	if rootLine == "" || pkgLine == "" {
		t.Fatalf("the plan must show root-app as source=origin and pkg-a as source=new:\n%s", res.stdout)
	}
	if exists(fx.container("ticket")) {
		t.Fatal("nothing may be created before the user approves the plan")
	}
	if got := accJonGit(t, fx.repos["pkg-a"], "branch", "--list", "feature/x"); got != "" {
		t.Fatalf("pkg-a must not gain a branch before approval: %q", got)
	}

	// A mixed plan is fine once approved: the existing branch is reused, the other is new.
	res = accJonCreate(t, fx, "ticket", "feature/x", []string{"pkg-a"})
	res.requireCode(t, 0)
	plan := accJonPlan(t, accJonDecode(t, res.stdout))
	if plan["root-app"]["source"] != "origin" || plan["pkg-a"]["source"] != "new" {
		t.Fatalf("branch_plan = %v", plan)
	}
	if got := accJonGit(t, fx.pkgWT("ticket", "pkg-a"), "branch", "--show-current"); got != "feature/x" {
		t.Errorf("pkg-a branch = %q, want the new feature/x", got)
	}
}

// ------------------------------------------------------------------ JON-03

func TestACC_JON03_DivergedLocalBranchIsRefusedWithAheadAndBehind(t *testing.T) {
	fx := newAccJonFixture(t, "root-app", "pkg-a")
	root := fx.repos["root-app"]
	accJonPush(t, root, "feature/x", "ticket.txt", "origin side\n")
	// A local feature/x that forked from main and has its own commit: ahead 1, behind 1.
	runGit(t, root, "fetch", "-q", "origin", "feature/x")
	runGit(t, root, "branch", "feature/x", "main")
	runGit(t, root, "checkout", "-q", "feature/x")
	writeFile(t, filepath.Join(root, "local.txt"), "local side\n")
	runGit(t, root, "add", "local.txt")
	runGit(t, root, "commit", "-q", "-m", "local work")
	runGit(t, root, "checkout", "-q", "main")
	localTip := accJonGit(t, root, "rev-parse", "feature/x")

	res := accJonCreate(t, fx, "ticket", "feature/x", []string{"pkg-a"})
	res.requireCode(t, 1)
	doc := accJonDecode(t, res.stderr)
	errInfo := doc["error"].(map[string]any)
	if errInfo["category"] != "precondition" || !strings.Contains(errInfo["message"].(string), "diverged") {
		t.Fatalf("want a precondition error about divergence: %v", errInfo)
	}
	details := errInfo["details"].(map[string]any)
	if details["repo"] != "root-app" || details["branch"] != "feature/x" || details["ahead"] != float64(1) || details["behind"] != float64(1) {
		t.Fatalf("details = %v, want root-app feature/x ahead 1 behind 1", details)
	}
	if exists(fx.container("ticket")) {
		t.Fatal("a refused plan must create nothing")
	}
	if got := accJonGit(t, fx.repos["pkg-a"], "branch", "--list", "feature/x"); got != "" {
		t.Fatalf("a refused plan must not create branches in other repositories: %q", got)
	}
	if got := accJonGit(t, root, "rev-parse", "feature/x"); got != localTip {
		t.Fatalf("the diverged local branch must stay untouched: %s != %s", got, localTip)
	}
}

// ------------------------------------------------------------------ JON-04

func TestACC_JON04_CaseInsensitiveMatchUsesAndReportsTheRealBranchNames(t *testing.T) {
	// F-CASE: root on Feature/ABC-1/x, packages on feature/abc-1/x.
	fx := newAccJonFixture(t, "root-app", "pkg-a")
	accJonPush(t, fx.repos["root-app"], "Feature/ABC-1/x", "ticket.txt", "root\n")
	accJonPush(t, fx.repos["pkg-a"], "feature/abc-1/x", "ticket.txt", "pkg\n")

	res := accJonCreate(t, fx, "ticket", "feature/abc-1/x", []string{"pkg-a"})
	res.requireCode(t, 0)
	doc := accJonDecode(t, res.stdout)
	plan := accJonPlan(t, doc)
	if plan["root-app"]["branch"] != "Feature/ABC-1/x" || plan["root-app"]["requested_branch"] != "feature/abc-1/x" || plan["root-app"]["source"] != "origin" {
		t.Errorf("root-app entry = %v, want the real name Feature/ABC-1/x reported", plan["root-app"])
	}
	if plan["pkg-a"]["branch"] != "feature/abc-1/x" {
		t.Errorf("pkg-a entry = %v", plan["pkg-a"])
	}
	if got := accJonGit(t, fx.rootWT("ticket"), "branch", "--show-current"); got != "Feature/ABC-1/x" {
		t.Errorf("root worktree branch = %q, want the real name", got)
	}
	if got := accJonGit(t, fx.rootWT("ticket"), "rev-parse", "--abbrev-ref", "Feature/ABC-1/x@{upstream}"); got != "origin/Feature/ABC-1/x" {
		t.Errorf("root upstream = %q", got)
	}
	if got := accJonGit(t, fx.repos["root-app"], "branch", "--list", "feature/abc-1/x"); got != "" {
		t.Errorf("no case-variant branch may be created in root-app: %q", got)
	}
	if got := doc["record"].(map[string]any)["branch"]; got != "Feature/ABC-1/x" {
		t.Errorf("record.branch = %v, want the real root branch", got)
	}
}

func TestACC_JON04_TwoNamesDifferingOnlyByCaseAreAnError(t *testing.T) {
	fx := newAccJonFixture(t, "root-app")
	root := fx.repos["root-app"]
	accJonPush(t, root, "Feature/x", "ticket.txt", "origin\n")
	runGit(t, root, "branch", "feature/x", "main") // local name differs only by case from origin's
	res := accJonCreate(t, fx, "ticket", "feature/x", nil)
	res.requireCode(t, 1)
	if !strings.Contains(res.stderr, "differ only by case") || !strings.Contains(res.stderr, "Feature/x") {
		t.Fatalf("the error must name both spellings:\n%s", res.stderr)
	}
	if exists(fx.container("ticket")) {
		t.Fatal("nothing may be created")
	}
}

// ------------------------------------------------------------------ JON-05

func TestACC_JON05_RecreatingAfterCompleteLosesNoLocalWork(t *testing.T) {
	fx := newAccJonFixture(t, "root-app")
	root := fx.repos["root-app"]
	originTip := accJonPush(t, root, "feature/x", "ticket.txt", "origin\n")
	accJonCreate(t, fx, "ticket", "feature/x", nil).requireCode(t, 0)

	wt := fx.rootWT("ticket")
	writeFile(t, filepath.Join(wt, "local.txt"), "unpushed work\n")
	runGit(t, wt, "add", "local.txt")
	runGit(t, wt, "commit", "-q", "-m", "unpushed")
	localTip := accJonGit(t, wt, "rev-parse", "HEAD")
	runE2E(t, root, fx.env(), "complete", "ticket", "--yes", "--non-interactive").requireCode(t, 0)
	if exists(wt) {
		t.Fatal("complete must remove the worktree")
	}

	res := accJonCreate(t, fx, "ticket-again", "feature/x", nil)
	res.requireCode(t, 0)
	entry := accJonPlan(t, accJonDecode(t, res.stdout))["root-app"]
	if entry["source"] != "both" || entry["ahead"] != float64(1) || entry["behind"] != float64(0) {
		t.Errorf("branch_plan = %v, want both, ahead 1, behind 0", entry)
	}
	again := fx.rootWT("ticket-again")
	if got := accJonGit(t, again, "rev-parse", "HEAD"); got != localTip {
		t.Errorf("HEAD = %s, want the local commit %s kept", got, localTip)
	}
	if !exists(filepath.Join(again, "local.txt")) {
		t.Error("the unpushed work must be in the recreated worktree")
	}
	if got := accJonGit(t, root, "rev-parse", "refs/remotes/origin/feature/x"); got != originTip {
		t.Errorf("origin/feature/x moved: %s != %s", got, originTip)
	}
}

func TestACC_JON05_BehindLocalBranchFastForwardsAndNeverResets(t *testing.T) {
	fx := newAccJonFixture(t, "root-app")
	root := fx.repos["root-app"]
	first := accJonPush(t, root, "feature/x", "ticket.txt", "one\n")
	runGit(t, root, "branch", "feature/x", first) // local at the first commit
	// origin advances by one commit from another clone.
	other := filepath.Join(t.TempDir(), "clone")
	runGit(t, filepath.Dir(other), "clone", "-q", "-b", "feature/x", strings.TrimSpace(runGit(t, root, "remote", "get-url", "origin")), other)
	runGit(t, other, "config", "user.email", "o@example.com")
	runGit(t, other, "config", "user.name", "Other")
	writeFile(t, filepath.Join(other, "two.txt"), "two\n")
	runGit(t, other, "add", "two.txt")
	runGit(t, other, "commit", "-q", "-m", "two")
	second := accJonGit(t, other, "rev-parse", "HEAD")
	runGit(t, other, "push", "-q", "origin", "feature/x")

	res := accJonCreate(t, fx, "ticket", "feature/x", nil)
	res.requireCode(t, 0)
	entry := accJonPlan(t, accJonDecode(t, res.stdout))["root-app"]
	if entry["source"] != "both" || entry["ahead"] != float64(0) || entry["behind"] != float64(1) {
		t.Errorf("branch_plan = %v, want both, ahead 0, behind 1", entry)
	}
	if got := accJonGit(t, fx.rootWT("ticket"), "rev-parse", "HEAD"); got != second {
		t.Errorf("HEAD = %s, want the fast-forwarded origin tip %s", got, second)
	}
}

// ------------------------------------------------------------------ JON-06

const accJonBlock = "name: root_app\n# flutree:managed-begin %s\ndependency_overrides:\n  pkg_a:\n    path: ../../packages/pkg-a\n# flutree:managed-end\n"

func accJonBlockPubspec(workspace string) string {
	return strings.Replace(accJonBlock, "%s", workspace, 1)
}

func TestACC_JON06_PushedManagedBlockMarksTheNewWorkspaceLinked(t *testing.T) {
	t.Run("block of this workspace", func(t *testing.T) {
		fx := newAccJonFixture(t, "root-app")
		accJonPush(t, fx.repos["root-app"], "feature/x", "pubspec.yaml", accJonBlockPubspec("ticket"))
		res := accJonCreate(t, fx, "ticket", "feature/x", nil)
		res.requireCode(t, 0)
		doc := accJonDecode(t, res.stdout)
		if doc["linked"] != true {
			t.Fatalf("linked = %v, want true", doc["linked"])
		}
		files := doc["linked_files"].([]any)
		if len(files) != 1 {
			t.Fatalf("linked_files = %v", files)
		}
		file := files[0].(map[string]any)
		if file["file"] != filepath.Join(fx.rootWT("ticket"), "pubspec.yaml") || file["workspace"] != "ticket" || file["line"] != float64(2) {
			t.Errorf("linked_files[0] = %v", file)
		}
		if _, set := doc["linked_as"]; set {
			t.Errorf("linked_as is only reported for another workspace name: %v", doc["linked_as"])
		}
	})

	t.Run("block of another workspace name changes nothing", func(t *testing.T) {
		fx := newAccJonFixture(t, "root-app")
		accJonPush(t, fx.repos["root-app"], "feature/x", "pubspec.yaml", accJonBlockPubspec("original"))
		res := accJonCreate(t, fx, "renamed", "feature/x", nil)
		res.requireCode(t, 0)
		doc := accJonDecode(t, res.stdout)
		if doc["linked"] != true || doc["linked_as"] != "original" {
			t.Fatalf("linked = %v, linked_as = %v, want true and original", doc["linked"], doc["linked_as"])
		}
		got, err := os.ReadFile(filepath.Join(fx.rootWT("renamed"), "pubspec.yaml"))
		if err != nil || string(got) != accJonBlockPubspec("original") {
			t.Fatalf("the pushed pubspec must be left as it is: %v\n%s", err, got)
		}
		if status := accJonGit(t, fx.rootWT("renamed"), "status", "--porcelain"); status != "" {
			t.Fatalf("the worktree must be clean:\n%s", status)
		}
	})

	t.Run("no block", func(t *testing.T) {
		fx := newAccJonFixture(t, "root-app")
		accJonPush(t, fx.repos["root-app"], "feature/x", "ticket.txt", "x\n")
		doc := accJonDecode(t, accJonCreate(t, fx, "ticket", "feature/x", nil).stdout)
		if _, set := doc["linked"]; set {
			t.Errorf("linked must be absent without a block: %v", doc["linked"])
		}
	})
}

// ------------------------------------------------------------------ safety

func TestACC_JON_UnreachableOriginIsATypedErrorAndOfflineUsesLocalRefs(t *testing.T) {
	fx := newAccJonFixture(t, "root-app")
	root := fx.repos["root-app"]
	accJonPush(t, root, "feature/x", "ticket.txt", "x\n")
	runGit(t, root, "fetch", "-q", "origin", "feature/x") // origin/feature/x known locally
	runGit(t, root, "remote", "set-url", "origin", filepath.Join(t.TempDir(), "gone.git"))

	res := accJonCreate(t, fx, "ticket", "feature/x", nil)
	res.requireCode(t, 1)
	errInfo := accJonDecode(t, res.stderr)["error"].(map[string]any)
	if errInfo["category"] != "git" || !strings.Contains(errInfo["message"].(string), "fetch failed") {
		t.Fatalf("want the typed fetch error: %v", errInfo)
	}
	if exists(fx.container("ticket")) {
		t.Fatal("nothing may be created from stale refs")
	}

	res = accJonCreate(t, fx, "ticket", "feature/x", nil, "--offline")
	res.requireCode(t, 0)
	doc := accJonDecode(t, res.stdout)
	warnings, _ := doc["warnings"].([]any)
	if len(warnings) == 0 || !strings.Contains(warnings[0].(string), "offline") {
		t.Errorf("--offline must warn that local refs were used: %v", doc["warnings"])
	}
	if entry := accJonPlan(t, doc)["root-app"]; entry["source"] != "origin" {
		t.Errorf("offline plan entry = %v", entry)
	}
}

func TestACC_JON_PlainCreateAndReuseExistingBranchStayUnchanged(t *testing.T) {
	fx := newAccJonFixture(t, "root-app")
	root := fx.repos["root-app"]
	base := []string{"create", "plain", "--scope", fx.scope, "--root-repo", "root-app", "--no-package", "--yes", "--non-interactive", "--json"}
	res := runE2E(t, root, fx.env(), base...)
	res.requireCode(t, 0)
	doc := accJonDecode(t, res.stdout)
	for _, key := range []string{"branch_plan", "linked", "linked_files", "linked_as", "warnings"} {
		if _, set := doc[key]; set {
			t.Errorf("plain create must not report %s", key)
		}
	}
	wt := fx.rootWT("plain")
	if out, _ := accJonGitMaybe(wt, "rev-parse", "--abbrev-ref", "feature/plain@{upstream}"); strings.TrimSpace(out) != "" {
		t.Errorf("plain create must not set an upstream, got %q", out)
	}

	runGit(t, root, "branch", "feature/again", "main")
	reuse := []string{"create", "again", "--scope", fx.scope, "--root-repo", "root-app", "--no-package", "--yes", "--non-interactive", "--json", "--reuse-existing-branch"}
	res = runE2E(t, root, fx.env(), reuse...)
	res.requireCode(t, 0)
	if _, set := accJonDecode(t, res.stdout)["branch_plan"]; set {
		t.Error("--reuse-existing-branch must not report branch_plan")
	}
	// Without the flag an existing branch is still refused in non-interactive mode.
	runGit(t, root, "branch", "feature/third", "main")
	res = runE2E(t, root, fx.env(), "create", "third", "--scope", fx.scope, "--root-repo", "root-app", "--no-package", "--yes", "--non-interactive")
	res.requireCode(t, 2)
	if !strings.Contains(res.stderr, "--reuse-existing-branch") {
		t.Errorf("the previous refusal must stand:\n%s", res.stderr)
	}
}
