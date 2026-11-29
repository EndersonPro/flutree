//go:build !windows

// Not built on Windows: it shares the POSIX-only acceptance helpers.

package integration_test

// Acceptance cases of catalog section 9 (sync base into workspace): SYN-01..04.
// Test names carry the catalog ID. Scratch, HOME and PUB_CACHE live in
// t.TempDir() and git never prompts.

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

type accSynRepo struct {
	Repo                string   `json:"repo"`
	Role                string   `json:"role"`
	Branch              string   `json:"branch"`
	Base                string   `json:"base"`
	Action              string   `json:"action"`
	Applied             bool     `json:"applied"`
	Reason              string   `json:"reason"`
	Ahead               int      `json:"ahead"`
	Behind              int      `json:"behind"`
	Conflicts           []string `json:"conflicts"`
	PubspecChanged      bool     `json:"pubspec_changed"`
	OverridesRegenerate []string `json:"overrides_regenerated"`
}

type accSynResult struct {
	Schema      string       `json:"schema"`
	Workspace   string       `json:"workspace"`
	DryRun      bool         `json:"dry_run"`
	Strategy    string       `json:"strategy"`
	Repos       []accSynRepo `json:"repos"`
	LinkRefresh *struct {
		Applied bool     `json:"applied"`
		Repos   []string `json:"repos"`
		Error   string   `json:"error"`
	} `json:"link_refresh"`
	Summary struct {
		Repos     int `json:"repos"`
		UpToDate  int `json:"up_to_date"`
		Updated   int `json:"updated"`
		Skipped   int `json:"skipped"`
		Conflicts int `json:"conflicts"`
		Failed    int `json:"failed"`
	} `json:"summary"`
}

func (r accSynResult) repo(t *testing.T, name string) accSynRepo {
	t.Helper()
	for _, repo := range r.Repos {
		if repo.Repo == name {
			return repo
		}
	}
	t.Fatalf("repo %q missing from the sync result: %+v", name, r.Repos)
	return accSynRepo{}
}

// accSynWorkspace creates a workspace with a root and two packages.
func accSynWorkspace(t *testing.T) e2eWorkspace {
	t.Helper()
	return createWorkspace(t, "feature-syn", []string{"pkg-a", "pkg-b"}, "")
}

func accSynEnv(t *testing.T, ws e2eWorkspace) []string {
	t.Helper()
	return accLifeHarden(t, testEnv(ws.home))
}

// accSynSource is the source repository of a workspace member ("root-app" or a package).
func accSynSource(ws e2eWorkspace, repo string) string { return filepath.Join(ws.scope, repo) }

// accSynWorktree is the worktree of a workspace member.
func accSynWorktree(ws e2eWorkspace, repo string) string {
	if repo == "root-app" {
		return ws.rootWT
	}
	return ws.pkgWTs[repo]
}

// accSynAdvanceOrigin pushes one commit to origin/main of repo from a throwaway
// clone, as a teammate would, and returns its SHA. The source repository and the
// workspace worktrees are not touched.
func accSynAdvanceOrigin(t *testing.T, ws e2eWorkspace, repo, file, content string) string {
	t.Helper()
	origin := strings.TrimSpace(runGit(t, accSynSource(ws, repo), "remote", "get-url", "origin"))
	clone := filepath.Join(t.TempDir(), "mate")
	runGit(t, filepath.Dir(clone), "clone", "-q", "-b", "main", origin, clone)
	runGit(t, clone, "config", "user.email", "mate@example.com")
	runGit(t, clone, "config", "user.name", "Mate")
	writeFile(t, filepath.Join(clone, file), content)
	runGit(t, clone, "add", "-A")
	runGit(t, clone, "commit", "-q", "-m", "upstream "+file)
	runGit(t, clone, "push", "-q", "origin", "main")
	return strings.TrimSpace(runGit(t, clone, "rev-parse", "HEAD"))
}

// accSynCommit makes one commit in a workspace worktree and returns its SHA.
func accSynCommit(t *testing.T, ws e2eWorkspace, repo, file, content string) string {
	t.Helper()
	wt := accSynWorktree(ws, repo)
	writeFile(t, filepath.Join(wt, file), content)
	runGit(t, wt, "add", "-A")
	runGit(t, wt, "-c", "user.email=me@example.com", "-c", "user.name=Me", "commit", "-q", "-m", "own "+file)
	return accSynHead(t, wt)
}

func accSynHead(t *testing.T, dir string) string {
	t.Helper()
	return strings.TrimSpace(runGit(t, dir, "rev-parse", "HEAD"))
}

func accSynRun(t *testing.T, ws e2eWorkspace, args ...string) (e2eResult, accSynResult) {
	t.Helper()
	res := runE2E(t, t.TempDir(), accSynEnv(t, ws), append([]string{"sync", ws.name}, args...)...)
	var out accSynResult
	if strings.TrimSpace(res.stdout) != "" && accSynHas(args, "--json") {
		if err := json.Unmarshal([]byte(res.stdout), &out); err != nil {
			t.Fatalf("sync --json is not valid JSON: %v\n%s", err, res.stdout)
		}
	}
	return res, out
}

func accSynHas(list []string, want string) bool {
	for _, s := range list {
		if s == want {
			return true
		}
	}
	return false
}

// accSynGitMayFail runs git and returns its error instead of failing the test.
func accSynGitMayFail(dir string, args ...string) (string, error) {
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), noAutoCRLFEnv...)
	out, err := cmd.CombinedOutput()
	return string(out), err
}

// accSynWorld snapshots what a read-only sync must not change: every worktree
// HEAD and every source repository's local branches.
func accSynWorld(t *testing.T, ws e2eWorkspace) map[string]string {
	t.Helper()
	out := map[string]string{}
	for _, repo := range []string{"root-app", "pkg-a", "pkg-b"} {
		out["head:"+repo] = accSynHead(t, accSynWorktree(ws, repo))
		out["status:"+repo] = runGit(t, accSynWorktree(ws, repo), "status", "--porcelain")
		out["branches:"+repo] = runGit(t, accSynSource(ws, repo), "for-each-ref", "--format=%(refname) %(objectname)", "refs/heads")
	}
	return out
}

func accSynRequireSame(t *testing.T, label string, before, after map[string]string) {
	t.Helper()
	for key, want := range before {
		if after[key] != want {
			t.Errorf("%s: %s changed\nbefore: %q\nafter:  %q", label, key, want, after[key])
		}
	}
}

func accSynRequireClean(t *testing.T, wt string) {
	t.Helper()
	if status := strings.TrimSpace(runGit(t, wt, "status", "--porcelain")); status != "" {
		t.Errorf("%s must be clean:\n%s", wt, status)
	}
	if exists(filepath.Join(strings.TrimSpace(runGit(t, wt, "rev-parse", "--absolute-git-dir")), "MERGE_HEAD")) {
		t.Errorf("%s is left in the middle of a merge", wt)
	}
}

func accSynParents(t *testing.T, wt string) int {
	t.Helper()
	return len(strings.Fields(runGit(t, wt, "rev-list", "--parents", "-n", "1", "HEAD"))) - 1
}

// ------------------------------------------------------------------ SYN-01

func TestACC_SYN01_FetchAndMergeOriginBasePerRepoWithAReport(t *testing.T) {
	t.Run("fast-forward, merge and up to date in one run", func(t *testing.T) {
		ws := accSynWorkspace(t)
		accSynCommit(t, ws, "root-app", "own.txt", "mine\n")
		rootOwn := accSynHead(t, ws.rootWT)
		accSynAdvanceOrigin(t, ws, "root-app", "theirs.txt", "theirs\n")
		pkgAOrigin := accSynAdvanceOrigin(t, ws, "pkg-a", "a.txt", "a\n")
		pkgBBefore := accSynHead(t, ws.pkgWTs["pkg-b"])
		sourceMain := runGit(t, accSynSource(ws, "root-app"), "rev-parse", "main")

		// Without --yes there is no terminal: nothing is applied.
		before := accSynWorld(t, ws)
		res, _ := accSynRun(t, ws, "--json")
		res.requireCode(t, 2)
		accSynRequireSame(t, "sync without --yes", before, accSynWorld(t, ws))

		// A dry run reports the plan and writes nothing to the worktrees.
		res, plan := accSynRun(t, ws, "--dry-run", "--json")
		res.requireCode(t, 0)
		if plan.Schema != "flutree.sync/v1" || !plan.DryRun || plan.Strategy != "merge" {
			t.Errorf("dry run header = %+v", plan)
		}
		if got := plan.repo(t, "root-app"); got.Action != "merge" || got.Applied || got.Ahead != 1 || got.Behind != 1 || got.Base != "main" {
			t.Errorf("dry run root = %+v, want a planned merge (ahead 1, behind 1)", got)
		}
		if got := plan.repo(t, "pkg-a"); got.Action != "fast_forward" || got.Applied || got.Behind != 1 {
			t.Errorf("dry run pkg-a = %+v, want a planned fast-forward", got)
		}
		accSynRequireSame(t, "sync --dry-run", before, accSynWorld(t, ws))

		res, out := accSynRun(t, ws, "--yes", "--json")
		res.requireCode(t, 0)
		if out.Schema != "flutree.sync/v1" || out.Workspace != ws.name || out.DryRun {
			t.Errorf("header = %+v", out)
		}
		root, pkgA, pkgB := out.repo(t, "root-app"), out.repo(t, "pkg-a"), out.repo(t, "pkg-b")
		if root.Role != "root" || root.Action != "merge" || !root.Applied || root.Branch != "feature/"+ws.name {
			t.Errorf("root = %+v, want an applied merge on the workspace branch", root)
		}
		if pkgA.Role != "package" || pkgA.Action != "fast_forward" || !pkgA.Applied {
			t.Errorf("pkg-a = %+v, want an applied fast-forward", pkgA)
		}
		if pkgB.Action != "up_to_date" || pkgB.Applied {
			t.Errorf("pkg-b = %+v, want up_to_date", pkgB)
		}
		if out.Summary.Repos != 3 || out.Summary.Updated != 2 || out.Summary.UpToDate != 1 || out.Summary.Skipped != 0 {
			t.Errorf("summary = %+v", out.Summary)
		}

		if got := accSynHead(t, ws.pkgWTs["pkg-a"]); got != pkgAOrigin {
			t.Errorf("pkg-a HEAD = %s, want origin/main %s", got, pkgAOrigin)
		}
		if got := accSynHead(t, ws.pkgWTs["pkg-b"]); got != pkgBBefore {
			t.Errorf("pkg-b HEAD moved: %s -> %s", pkgBBefore, got)
		}
		if n := accSynParents(t, ws.rootWT); n != 2 {
			t.Errorf("root HEAD has %d parents, want a merge commit (2)", n)
		}
		for _, f := range []string{"own.txt", "theirs.txt"} {
			if !exists(filepath.Join(ws.rootWT, f)) {
				t.Errorf("root lost %s after the merge", f)
			}
		}
		if out := runGit(t, ws.rootWT, "merge-base", "--is-ancestor", rootOwn, "HEAD"); out != "" {
			t.Errorf("own commit must stay in the history: %s", out)
		}
		// The local base branch of the source repositories is never moved.
		if got := runGit(t, accSynSource(ws, "root-app"), "rev-parse", "main"); got != sourceMain {
			t.Errorf("local main moved: %s -> %s", sourceMain, got)
		}
		accSynRequireClean(t, ws.rootWT)
	})

	t.Run("--ff-only skips a diverged branch", func(t *testing.T) {
		ws := accSynWorkspace(t)
		accSynCommit(t, ws, "root-app", "own.txt", "mine\n")
		accSynAdvanceOrigin(t, ws, "root-app", "theirs.txt", "theirs\n")
		accSynAdvanceOrigin(t, ws, "pkg-a", "a.txt", "a\n")
		rootBefore := accSynHead(t, ws.rootWT)

		res, out := accSynRun(t, ws, "--ff-only", "--yes", "--json")
		res.requireCode(t, 3)
		if root := out.repo(t, "root-app"); root.Action != "skipped" || !strings.Contains(root.Reason, "ff-only") {
			t.Errorf("root = %+v, want skipped naming --ff-only", root)
		}
		if got := accSynHead(t, ws.rootWT); got != rootBefore {
			t.Errorf("root moved under --ff-only: %s -> %s", rootBefore, got)
		}
		if pkgA := out.repo(t, "pkg-a"); pkgA.Action != "fast_forward" || !pkgA.Applied {
			t.Errorf("pkg-a = %+v, want an applied fast-forward", pkgA)
		}
	})

	t.Run("--rebase replays own commits on origin/base", func(t *testing.T) {
		ws := accSynWorkspace(t)
		accSynCommit(t, ws, "root-app", "own.txt", "mine\n")
		theirs := accSynAdvanceOrigin(t, ws, "root-app", "theirs.txt", "theirs\n")

		res, out := accSynRun(t, ws, "--rebase", "--yes", "--json")
		res.requireCode(t, 0)
		if out.Strategy != "rebase" {
			t.Errorf("strategy = %q", out.Strategy)
		}
		if root := out.repo(t, "root-app"); root.Action != "rebase" || !root.Applied {
			t.Errorf("root = %+v, want an applied rebase", root)
		}
		if n := accSynParents(t, ws.rootWT); n != 1 {
			t.Errorf("rebased HEAD has %d parents, want 1", n)
		}
		if runGit(t, ws.rootWT, "merge-base", "--is-ancestor", theirs, "HEAD") != "" || !exists(filepath.Join(ws.rootWT, "own.txt")) {
			t.Errorf("rebase must put own.txt on top of origin/main")
		}
		accSynRequireClean(t, ws.rootWT)
	})

	t.Run("--rebase and --ff-only exclude each other", func(t *testing.T) {
		ws := accSynWorkspace(t)
		res, _ := accSynRun(t, ws, "--rebase", "--ff-only", "--yes", "--json")
		res.requireCode(t, 2)
	})
}

// ------------------------------------------------------------------ SYN-02

func TestACC_SYN02_ConflictInOneRepoIsAbortedReportedAndTheRestIsSynced(t *testing.T) {
	ws := accSynWorkspace(t)
	accSynCommit(t, ws, "root-app", "shared.txt", "mine\n")
	rootOwn := accSynHead(t, ws.rootWT)
	accSynAdvanceOrigin(t, ws, "root-app", "shared.txt", "theirs\n")
	pkgAOrigin := accSynAdvanceOrigin(t, ws, "pkg-a", "a.txt", "a\n")

	// The dry run predicts the conflict without touching anything.
	before := accSynWorld(t, ws)
	res, plan := accSynRun(t, ws, "--dry-run", "--json")
	res.requireCode(t, 0)
	if root := plan.repo(t, "root-app"); root.Action != "conflict" || root.Applied || len(root.Conflicts) != 1 || root.Conflicts[0] != "shared.txt" {
		t.Errorf("dry run root = %+v, want a predicted conflict in shared.txt", root)
	}
	accSynRequireSame(t, "sync --dry-run", before, accSynWorld(t, ws))

	res, out := accSynRun(t, ws, "--yes", "--json")
	res.requireCode(t, 1)
	root := out.repo(t, "root-app")
	if root.Action != "conflict" || root.Applied || len(root.Conflicts) != 1 || root.Conflicts[0] != "shared.txt" {
		t.Errorf("root = %+v, want a conflict in shared.txt", root)
	}
	if out.Summary.Conflicts != 1 || out.Summary.Updated != 1 {
		t.Errorf("summary = %+v, want 1 conflict and 1 updated", out.Summary)
	}
	if pkgA := out.repo(t, "pkg-a"); pkgA.Action != "fast_forward" || !pkgA.Applied {
		t.Errorf("pkg-a = %+v, other repositories still sync after a conflict", pkgA)
	}
	if got := accSynHead(t, ws.pkgWTs["pkg-a"]); got != pkgAOrigin {
		t.Errorf("pkg-a HEAD = %s, want %s", got, pkgAOrigin)
	}
	if got := accSynHead(t, ws.rootWT); got != rootOwn {
		t.Errorf("the aborted merge must leave root HEAD at %s, got %s", rootOwn, got)
	}
	accSynRequireClean(t, ws.rootWT)
	if got, _ := os.ReadFile(filepath.Join(ws.rootWT, "shared.txt")); string(got) != "mine\n" {
		t.Errorf("shared.txt = %q, the aborted merge must restore the own version", got)
	}

	t.Run("a rebase conflict is aborted too", func(t *testing.T) {
		ws := accSynWorkspace(t)
		accSynCommit(t, ws, "root-app", "shared.txt", "mine\n")
		rootOwn := accSynHead(t, ws.rootWT)
		accSynAdvanceOrigin(t, ws, "root-app", "shared.txt", "theirs\n")
		res, out := accSynRun(t, ws, "--rebase", "--yes", "--json")
		res.requireCode(t, 1)
		if root := out.repo(t, "root-app"); root.Action != "conflict" || len(root.Conflicts) == 0 {
			t.Errorf("root = %+v", root)
		}
		if got := accSynHead(t, ws.rootWT); got != rootOwn {
			t.Errorf("an aborted rebase must restore HEAD %s, got %s", rootOwn, got)
		}
		accSynRequireClean(t, ws.rootWT)
		gitDir := strings.TrimSpace(runGit(t, ws.rootWT, "rev-parse", "--absolute-git-dir"))
		if exists(filepath.Join(gitDir, "rebase-merge")) || exists(filepath.Join(gitDir, "rebase-apply")) {
			t.Errorf("rebase state left behind in %s", gitDir)
		}
	})
}

// ------------------------------------------------------------------ SYN-03

func TestACC_SYN03_DirtyDetachedOrBaselessReposAreSkippedWithAReason(t *testing.T) {
	ws := accSynWorkspace(t)
	accSynAdvanceOrigin(t, ws, "root-app", "theirs.txt", "theirs\n")
	accSynAdvanceOrigin(t, ws, "pkg-a", "a.txt", "a\n")
	accSynAdvanceOrigin(t, ws, "pkg-b", "b.txt", "b\n")
	writeFile(t, filepath.Join(ws.pkgWTs["pkg-a"], "README.md"), "uncommitted edit\n")
	runGit(t, ws.pkgWTs["pkg-b"], "checkout", "--detach", "-q")
	dirtyHead, detachedHead := accSynHead(t, ws.pkgWTs["pkg-a"]), accSynHead(t, ws.pkgWTs["pkg-b"])

	res, out := accSynRun(t, ws, "--yes", "--json")
	res.requireCode(t, 3)
	pkgA := out.repo(t, "pkg-a")
	if pkgA.Action != "skipped" || pkgA.Applied || !strings.Contains(pkgA.Reason, "uncommitted") {
		t.Errorf("dirty pkg-a = %+v, want skipped with an uncommitted-changes reason", pkgA)
	}
	pkgB := out.repo(t, "pkg-b")
	if pkgB.Action != "skipped" || !strings.Contains(pkgB.Reason, "detached") {
		t.Errorf("detached pkg-b = %+v, want skipped with a detached reason", pkgB)
	}
	if root := out.repo(t, "root-app"); root.Action != "fast_forward" || !root.Applied {
		t.Errorf("root = %+v, the clean repository is still synced", root)
	}
	if out.Summary.Skipped != 2 || out.Summary.Updated != 1 {
		t.Errorf("summary = %+v, want 2 skipped and 1 updated", out.Summary)
	}
	if got, _ := os.ReadFile(filepath.Join(ws.pkgWTs["pkg-a"], "README.md")); string(got) != "uncommitted edit\n" {
		t.Errorf("the uncommitted edit must survive, got %q", got)
	}
	if accSynHead(t, ws.pkgWTs["pkg-a"]) != dirtyHead || accSynHead(t, ws.pkgWTs["pkg-b"]) != detachedHead {
		t.Error("skipped repositories must not move")
	}

	t.Run("a merge in progress is skipped", func(t *testing.T) {
		ws := accSynWorkspace(t)
		accSynAdvanceOrigin(t, ws, "pkg-a", "a.txt", "theirs\n")
		wt := ws.pkgWTs["pkg-a"]
		accSynCommit(t, ws, "pkg-a", "a.txt", "mine\n")
		// Leave the worktree in the middle of a merge of its own.
		runGit(t, wt, "branch", "other", "HEAD~1")
		runGit(t, wt, "checkout", "-q", "other")
		accSynCommit(t, ws, "pkg-a", "a.txt", "other\n")
		runGit(t, wt, "checkout", "-q", "feature/"+ws.name)
		if _, err := accSynGitMayFail(wt, "merge", "other"); err == nil {
			t.Fatal("expected the setup merge to conflict")
		}
		head := accSynHead(t, wt)
		res, out := accSynRun(t, ws, "--yes", "--json")
		res.requireCode(t, 3)
		if got := out.repo(t, "pkg-a"); got.Action != "skipped" || !strings.Contains(got.Reason, "in progress") {
			t.Errorf("pkg-a = %+v, want skipped: merge in progress", got)
		}
		if accSynHead(t, wt) != head {
			t.Error("a skipped repository must not move")
		}
	})
}

// ------------------------------------------------------------------ SYN-04

func TestACC_SYN04_PubspecChangedByTheMergeRegeneratesTheOverrides(t *testing.T) {
	ws := accSynWorkspace(t)
	overrides := filepath.Join(ws.rootWT, "pubspec_overrides.yaml")
	if got, _ := os.ReadFile(overrides); strings.Contains(string(got), "some_dep") {
		t.Fatalf("precondition: the override file already names some_dep:\n%s", got)
	}
	accSynAdvanceOrigin(t, ws, "root-app", "pubspec.yaml", "name: root_app\ndependency_overrides:\n  some_dep: ^1.2.3\n")
	accSynAdvanceOrigin(t, ws, "pkg-b", "b.txt", "b\n") // no pubspec change there

	res, out := accSynRun(t, ws, "--yes", "--json")
	res.requireCode(t, 0)
	root := out.repo(t, "root-app")
	if !root.PubspecChanged || len(root.OverridesRegenerate) == 0 {
		t.Errorf("root = %+v, want pubspec_changed and overrides_regenerated", root)
	}
	if pkgB := out.repo(t, "pkg-b"); pkgB.PubspecChanged || len(pkgB.OverridesRegenerate) != 0 {
		t.Errorf("pkg-b = %+v, its pubspec did not change", pkgB)
	}
	got, err := os.ReadFile(overrides)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(got), "some_dep: ^1.2.3") {
		t.Errorf("pubspec_overrides.yaml must carry the override the merge brought:\n%s", got)
	}
	if !strings.Contains(string(got), "pkg_a") {
		t.Errorf("the worktree overrides of the packages must stay:\n%s", got)
	}

	t.Run("a dry run reports the pubspec change and writes nothing", func(t *testing.T) {
		ws := accSynWorkspace(t)
		accSynAdvanceOrigin(t, ws, "root-app", "pubspec.yaml", "name: root_app\ndependency_overrides:\n  some_dep: ^1.2.3\n")
		res, plan := accSynRun(t, ws, "--dry-run", "--json")
		res.requireCode(t, 0)
		if root := plan.repo(t, "root-app"); !root.PubspecChanged || root.Applied {
			t.Errorf("dry run root = %+v, want pubspec_changed planned and nothing applied", root)
		}
		if got, _ := os.ReadFile(filepath.Join(ws.rootWT, "pubspec_overrides.yaml")); strings.Contains(string(got), "some_dep") {
			t.Errorf("a dry run must not regenerate the overrides:\n%s", got)
		}
	})
}

// ------------------------------------------------- SYN linked workspaces

// accSynLinked is a linked workspace (link-remote ran, so root-app's
// pubspec.yaml holds an uncommitted managed block) with every branch on origin.
func accSynLinked(t *testing.T) *linkScenario {
	t.Helper()
	s := newAccLinkScenario(t)
	s.pushAll(t)
	s.link(t)
	if !strings.Contains(s.read(t, "root-app", "pubspec.yaml"), "flutree:managed-begin") {
		t.Fatal("precondition: root-app must hold a managed block")
	}
	return s
}

// accSynLinkedAdvance pushes one commit to origin/main of repo from a throwaway
// clone, as a teammate would; edit changes the clone before the commit.
func accSynLinkedAdvance(t *testing.T, s *linkScenario, repo string, edit func(clone string)) {
	t.Helper()
	clone := filepath.Join(t.TempDir(), "mate")
	runGit(t, filepath.Dir(clone), "clone", "-q", "-b", "main", s.origin[repo], clone)
	runGit(t, clone, "config", "user.email", "mate@example.com")
	runGit(t, clone, "config", "user.name", "Mate")
	edit(clone)
	runGit(t, clone, "add", "-A")
	runGit(t, clone, "commit", "-q", "-m", "upstream")
	runGit(t, clone, "push", "-q", "origin", "main")
}

func accSynReplaceInFile(t *testing.T, file, old, repl string) {
	t.Helper()
	raw, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), old) {
		t.Fatalf("%s has no %q", file, old)
	}
	writeFile(t, file, strings.Replace(string(raw), old, repl, 1))
}

func accSynLinkedRun(t *testing.T, s *linkScenario, wantCode int, args ...string) accSynResult {
	t.Helper()
	res := s.run(t, append([]string{"sync", s.name, "--yes", "--json"}, args...)...)
	res.requireCode(t, wantCode)
	var out accSynResult
	decodeJSONInto(t, res.stdout, &out)
	return out
}

// Review finding: --offline reaches the link refresh too. With origin
// unreachable, git must never be asked to ls-remote or fetch, and the sync
// still succeeds.
func TestACC_SYN_OfflineSyncKeepsOfflineWhenRelinking(t *testing.T) {
	s := accSynLinked(t)
	accSynLinkedAdvance(t, s, "pkg-a", func(clone string) {
		writeFile(t, filepath.Join(clone, "pubspec.yaml"), "name: pkg_a\n# upstream\n"+linkSDK)
	})
	runGit(t, s.wt["pkg-a"], "fetch", "-q", "origin")

	// Origin is unreachable: a git wrapper on PATH logs and fails every
	// ls-remote and fetch.
	realGit, err := exec.LookPath("git")
	if err != nil {
		t.Fatal(err)
	}
	bin := t.TempDir()
	log := filepath.Join(t.TempDir(), "network.log")
	writeFile(t, filepath.Join(bin, "git"), "#!/bin/sh\ncase \"$*\" in *ls-remote*|*\" fetch \"*) echo \"$@\" >> '"+log+"'; echo 'fatal: unable to access origin' >&2; exit 128;; esac\nexec '"+realGit+"' \"$@\"\n")
	if err := osChmodExec(filepath.Join(bin, "git")); err != nil {
		t.Fatal(err)
	}
	s.env = append(s.env, "PATH="+bin+string(os.PathListSeparator)+os.Getenv("PATH"))

	out := accSynLinkedRun(t, s, 0, "--offline")
	if repo := out.repo(t, "pkg-a"); !repo.Applied || !repo.PubspecChanged {
		t.Errorf("pkg-a = %+v, want the offline sync applied with its pubspec changed", repo)
	}
	if out.LinkRefresh == nil || !out.LinkRefresh.Applied || out.LinkRefresh.Error != "" {
		t.Errorf("link_refresh = %+v, want applied without an error", out.LinkRefresh)
	}
	if raw, _ := os.ReadFile(log); strings.TrimSpace(string(raw)) != "" {
		t.Errorf("--offline must not contact origin, git ran:\n%s", raw)
	}
}

// Review finding: a linked workspace whose only uncommitted changes are the
// managed blocks can be synced for real: the block is set aside while git
// updates the branch and comes back on top of the new upstream content.
func TestACC_SYN_LinkedWorkspaceSyncsWithItsUncommittedManagedBlocks(t *testing.T) {
	for _, tc := range []struct {
		name string
		args []string
	}{{"merge", nil}, {"rebase", []string{"--rebase"}}} {
		t.Run(tc.name, func(t *testing.T) {
			s := accSynLinked(t)
			root := s.wt["root-app"]
			accPshCommit(t, root, "own.txt") // an own commit, so the update is a merge/rebase
			accSynLinkedAdvance(t, s, "root-app", func(clone string) {
				accSynReplaceInFile(t, filepath.Join(clone, "pubspec.yaml"), "# The application.", "# The upstream application.")
			})

			out := accSynLinkedRun(t, s, 0, tc.args...)
			rootRepo := out.repo(t, "root-app")
			if !rootRepo.Applied || rootRepo.Action == "skipped" || rootRepo.Action == "conflict" {
				t.Fatalf("root-app = %+v, want the sync applied", rootRepo)
			}
			got := s.read(t, "root-app", "pubspec.yaml")
			if !strings.Contains(got, "# The upstream application.") {
				t.Errorf("the upstream change must be in pubspec.yaml:\n%s", got)
			}
			if strings.Count(got, "flutree:managed-begin") != 1 || !strings.Contains(got, "flutree:managed-end") {
				t.Errorf("the managed block must be back, exactly once:\n%s", got)
			}
			if status := strings.TrimSpace(runGit(t, root, "status", "--porcelain")); !strings.HasSuffix(status, "pubspec.yaml") || strings.Count(status, "\n") != 0 {
				t.Errorf("only the managed pubspec.yaml may be uncommitted, got:\n%s", status)
			}
			if tc.name == "merge" && accSynParents(t, root) != 2 {
				t.Errorf("the default strategy merges")
			}
			if out.LinkRefresh == nil || !out.LinkRefresh.Applied {
				t.Errorf("link_refresh = %+v, want applied", out.LinkRefresh)
			}
		})
	}

	t.Run("a conflict leaves the worktree byte-identical, block included", func(t *testing.T) {
		s := accSynLinked(t)
		root := s.wt["root-app"]
		accPshCommit(t, root, "clash.txt")
		writeFile(t, filepath.Join(root, "clash.txt"), "mine\n")
		runGit(t, root, "add", "-A")
		runGit(t, root, "-c", "user.email=me@example.com", "-c", "user.name=Me", "commit", "-q", "-m", "mine")
		accSynLinkedAdvance(t, s, "root-app", func(clone string) {
			writeFile(t, filepath.Join(clone, "clash.txt"), "theirs\n")
		})
		pubspecBefore := s.read(t, "root-app", "pubspec.yaml")
		headBefore, statusBefore := accSynHead(t, root), runGit(t, root, "status", "--porcelain")

		out := accSynLinkedRun(t, s, 1)
		if repo := out.repo(t, "root-app"); repo.Action != "conflict" {
			t.Fatalf("root-app = %+v, want a conflict", repo)
		}
		if got := s.read(t, "root-app", "pubspec.yaml"); got != pubspecBefore {
			t.Errorf("pubspec.yaml must be byte-identical after the conflict\nbefore:\n%s\nafter:\n%s", pubspecBefore, got)
		}
		if accSynHead(t, root) != headBefore || runGit(t, root, "status", "--porcelain") != statusBefore {
			t.Error("HEAD and status must be unchanged after the conflict")
		}
	})

	t.Run("any other uncommitted change still skips the repository", func(t *testing.T) {
		s := accSynLinked(t)
		root := s.wt["root-app"]
		accSynLinkedAdvance(t, s, "root-app", func(clone string) { writeFile(t, filepath.Join(clone, "new.txt"), "n\n") })
		writeFile(t, filepath.Join(root, "README.md"), "edited\n")
		pubspecBefore := s.read(t, "root-app", "pubspec.yaml")

		out := accSynLinkedRun(t, s, 3)
		if repo := out.repo(t, "root-app"); repo.Action != "skipped" || !strings.Contains(repo.Reason, "uncommitted") {
			t.Errorf("root-app = %+v, want skipped as dirty", repo)
		}
		if s.read(t, "root-app", "pubspec.yaml") != pubspecBefore || s.read(t, "root-app", "README.md") != "edited\n" {
			t.Error("a skipped repository keeps its files, block included")
		}
	})
}

// ------------------------------------------------------------------ MCP

func TestACC_SYN_MCPToolPlansFirstAndAppliesOnlyWithConfirm(t *testing.T) {
	ws := accSynWorkspace(t)
	pkgAOrigin := accSynAdvanceOrigin(t, ws, "pkg-a", "a.txt", "a\n")
	env := accSynEnv(t, ws)

	c := startMCPClient(t, t.TempDir(), env, false, nil)
	tools := accToolList(t, c)
	tool, ok := tools["sync_workspace"]
	if !ok {
		t.Fatal("tools/list does not offer sync_workspace")
	}
	if !tool.hasConfirm {
		t.Error("sync_workspace changes worktrees: it needs a confirm argument")
	}

	before := accSynWorld(t, ws)
	isErr, out := c.callTool("sync_workspace", map[string]any{"name": ws.name})
	if isErr {
		t.Fatalf("a pending confirmation is a normal result: %v", out)
	}
	if out["needs_user_input"] != true || len(asSlice(t, out["questions"])) == 0 {
		t.Errorf("without confirm the tool must return needs_user_input: %v", out)
	}
	accSynRequireSame(t, "sync_workspace without confirm", before, accSynWorld(t, ws))

	isErr, out = c.callTool("sync_workspace", map[string]any{"name": ws.name, "dry_run": true})
	if isErr || out["schema"] != "flutree.sync/v1" || out["dry_run"] != true {
		t.Fatalf("dry_run must return the plan without asking: err=%v %v", isErr, out)
	}
	accSynRequireSame(t, "sync_workspace dry_run", before, accSynWorld(t, ws))

	isErr, out = c.callTool("sync_workspace", map[string]any{"name": ws.name, "confirm": true})
	if isErr || out["schema"] != "flutree.sync/v1" || out["dry_run"] != false {
		t.Fatalf("confirm=true must apply: err=%v %v", isErr, out)
	}
	if got := accSynHead(t, ws.pkgWTs["pkg-a"]); got != pkgAOrigin {
		t.Errorf("pkg-a HEAD = %s, want %s", got, pkgAOrigin)
	}
}
