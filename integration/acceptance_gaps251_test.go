//go:build !windows

package integration_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// K1–K4 (2.5.1 gaps).

// K3: a stray local branch literally named origin/develop makes the short name
// origin/develop ambiguous. The base is still recorded as the branch name
// develop, create warns about the stray branch (never deletes it), and sync,
// status and push --dry-run work on the workspace.
func TestGapsK3StrayOriginBranchKeepsTheBaseAName(t *testing.T) {
	bin := buildCLI(t)
	home, scope := gapsScope(t)
	pkg := filepath.Join(scope, "pkg")
	runGit(t, pkg, "branch", "origin/develop")
	env := testEnv(home)

	res := runCLI(t, bin, scope, env, "", "create", "k3", "--scope", scope, "--root-repo", "app", "--package", "pkg", "--non-interactive", "--yes")
	out := res.stdout + res.stderr
	if res.code != 0 {
		t.Fatalf("create exit %d:\n%s", res.code, out)
	}
	if strings.Contains(out, "remotes/origin") {
		t.Fatalf("create recorded a remote ref as the base:\n%s", out)
	}
	if !strings.Contains(out, "local branch 'origin/develop'") || !strings.Contains(out, "ambiguous") {
		t.Fatalf("create does not warn about the stray origin/develop branch:\n%s", out)
	}
	if strings.TrimSpace(runGit(t, pkg, "branch", "--list", "origin/develop")) == "" {
		t.Fatal("the stray branch was deleted")
	}
	reg, err := os.ReadFile(filepath.Join(home, "Documents", "worktrees", ".worktrees_registry.json"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(reg), "remotes/origin") || !strings.Contains(string(reg), `"base_branch": "develop"`) {
		t.Fatalf("registry base is not the branch name:\n%s", reg)
	}

	for _, args := range [][]string{
		{"sync", "k3", "--ff-only", "--yes", "--json"},
		{"status", "k3", "--json"},
		{"push", "k3", "--dry-run", "--json"},
	} {
		r := runCLI(t, bin, scope, env, "", args...)
		o := r.stdout + r.stderr
		if r.code != 0 || strings.Contains(o, "remotes/origin") || strings.Contains(o, "ambiguous argument") {
			t.Fatalf("%v exit %d:\n%s", args, r.code, o)
		}
	}

	doc := runCLI(t, bin, scope, env, "", "doctor")
	if o := doc.stdout + doc.stderr; !strings.Contains(o, "origin/develop") || !strings.Contains(o, "ambiguous") {
		t.Fatalf("doctor does not warn about the stray branch:\n%s", o)
	}
}

// K3: a record written by 2.5.1 with base remotes/origin/develop (or
// origin/develop) is read as develop.
func TestGapsK3RecordedRemoteBaseIsNormalized(t *testing.T) {
	bin := buildCLI(t)
	home, scope := gapsScope(t)
	env := testEnv(home)
	if res := runCLI(t, bin, scope, env, "", "create", "k3n", "--scope", scope, "--root-repo", "app", "--package", "pkg", "--non-interactive", "--yes"); res.code != 0 {
		t.Fatalf("create exit %d:\n%s%s", res.code, res.stdout, res.stderr)
	}
	file := filepath.Join(home, "Documents", "worktrees", ".worktrees_registry.json")
	reg, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	broken := strings.Replace(string(reg), `"base_branch": "develop"`, `"base_branch": "remotes/origin/develop"`, 1)
	broken = strings.Replace(broken, `"base_branch": "develop"`, `"base_branch": "origin/develop"`, 1)
	if broken == string(reg) {
		t.Fatalf("fixture: no base_branch to rewrite:\n%s", reg)
	}
	if err := os.WriteFile(file, []byte(broken), 0o644); err != nil {
		t.Fatal(err)
	}
	r := runCLI(t, bin, scope, env, "", "sync", "k3n", "--ff-only", "--yes", "--json")
	if o := r.stdout + r.stderr; r.code != 0 || strings.Contains(o, "remotes/origin") || strings.Contains(o, "origin/origin") {
		t.Fatalf("sync exit %d:\n%s", r.code, o)
	}
}

// gapsCaseRepo is a develop-only root repository holding feature/abc-1/old,
// packed or loose, with core.ignorecase set to ignoreCase.
func gapsCaseRepo(t *testing.T, packed, ignoreCase bool) (home, scope, app string) {
	t.Helper()
	home, scope = t.TempDir(), filepath.Join(t.TempDir(), "workspace")
	app = filepath.Join(scope, "app")
	gapsDevelopOnlyRepo(t, app, "app")
	runGit(t, app, "branch", "feature/abc-1/old")
	if packed {
		runGit(t, app, "pack-refs", "--all")
		if _, err := os.Stat(filepath.Join(app, ".git", "refs", "heads", "feature")); err == nil {
			t.Fatal("fixture: the ref is still loose")
		}
	}
	runGit(t, app, "config", "core.ignorecase", map[bool]string{true: "true", false: "false"}[ignoreCase])
	return home, scope, app
}

// K1: on a case-insensitive repository a new branch whose ref path directory
// collides by case with existing refs is refused at plan time, packed or
// loose, naming the refs and the existing spelling; nothing is created.
func TestGapsK1RefPathCaseCollisionRefusedAtPlanTime(t *testing.T) {
	bin := buildCLI(t)
	for _, packed := range []bool{true, false} {
		home, scope, app := gapsCaseRepo(t, packed, true)
		env := testEnv(home)
		res := runCLI(t, bin, scope, env, "", "create", "k1", "--scope", scope, "--root-repo", "app", "--no-package",
			"--ticket", "ABC-1", "--desc", "new", "--branch-template", "feature/{ticket}/{desc}", "--non-interactive", "--yes")
		out := res.stdout + res.stderr
		if res.code != 2 {
			t.Fatalf("packed=%v: exit %d, want 2:\n%s", packed, res.code, out)
		}
		for _, want := range []string{"feature/ABC-1/new", "feature/abc-1/old", "--ticket abc-1", "--branch feature/abc-1/new"} {
			if !strings.Contains(out, want) {
				t.Fatalf("packed=%v: refusal does not name %q:\n%s", packed, want, out)
			}
		}
		if b := strings.TrimSpace(runGit(t, app, "for-each-ref", "--format=%(refname)", "refs/heads/feature")); b != "refs/heads/feature/abc-1/old" {
			t.Fatalf("packed=%v: refs changed: %s", packed, b)
		}
		if _, err := os.Stat(filepath.Join(home, "Documents", "worktrees", "k1")); err == nil {
			t.Fatalf("packed=%v: the workspace folder was created", packed)
		}
	}
}

// K1: on a case-sensitive repository the same plan only warns.
func TestGapsK1RefPathCaseCollisionWarnsWhenCaseSensitive(t *testing.T) {
	bin := buildCLI(t)
	home, scope, _ := gapsCaseRepo(t, true, false)
	res := runCLI(t, bin, scope, testEnv(home), "", "create", "k1", "--scope", scope, "--root-repo", "app", "--no-package",
		"--branch", "feature/ABC-1/new", "--dry-run")
	out := res.stdout + res.stderr
	if res.code != 0 || !strings.Contains(out, "feature/abc-1/old") || !strings.Contains(out, "case") {
		t.Fatalf("exit %d, want 0 with a case warning:\n%s", res.code, out)
	}
}

// caseInsensitiveDir reports whether dir lives on a case-insensitive volume.
func caseInsensitiveDir(t *testing.T, dir string) bool {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, "probe-case"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	_, err := os.Stat(filepath.Join(dir, "PROBE-CASE"))
	return err == nil
}

// K1: on a case-insensitive volume, a collision forced past the plan check
// (core.ignorecase=false) never leaves a worktree with an unborn HEAD: either
// HEAD resolves, or the post-create check rolls the workspace back.
func TestGapsK1ForcedCollisionNeverLeavesAnUnbornHead(t *testing.T) {
	bin := buildCLI(t)
	for _, packed := range []bool{true, false} {
		home, scope, app := gapsCaseRepo(t, packed, false)
		if !caseInsensitiveDir(t, app) {
			t.Skip("needs a case-insensitive volume (macOS, Windows)")
		}
		res := runCLI(t, bin, scope, testEnv(home), "", "create", "k1f", "--scope", scope, "--root-repo", "app", "--no-package",
			"--branch", "feature/ABC-1/new", "--non-interactive", "--yes")
		wt := filepath.Join(home, "Documents", "worktrees", "k1f", "root", "app")
		if res.code == 0 {
			runGit(t, wt, "rev-parse", "--verify", "HEAD")
			continue
		}
		if !strings.Contains(res.stdout+res.stderr, "HEAD does not resolve") {
			t.Fatalf("packed=%v: exit %d:\n%s%s", packed, res.code, res.stdout, res.stderr)
		}
		if _, err := os.Stat(wt); err == nil {
			t.Fatalf("packed=%v: the worktree with an unborn HEAD was left behind", packed)
		}
	}
}

// K2: a worktree whose HEAD does not resolve is broken in status (text and
// JSON head_ok: false), never clean, with no ahead/behind, and doctor lists it.
func TestGapsK2StatusWithAnUnbornHead(t *testing.T) {
	bin := buildCLI(t)
	home, scope := gapsScope(t)
	env := testEnv(home)
	if res := runCLI(t, bin, scope, env, "", "create", "k2", "--scope", scope, "--root-repo", "app", "--package", "pkg", "--non-interactive", "--yes"); res.code != 0 {
		t.Fatalf("create exit %d:\n%s%s", res.code, res.stdout, res.stderr)
	}
	wt := filepath.Join(home, "Documents", "worktrees", "k2", "root", "app")
	runGit(t, wt, "symbolic-ref", "HEAD", "refs/heads/feature/K2-GONE/x")

	text := runCLI(t, bin, scope, env, "", "status", "k2")
	out := text.stdout + text.stderr
	if !strings.Contains(out, "broken: HEAD does not resolve (refs/heads/feature/K2-GONE/x)") {
		t.Fatalf("status text does not report the unborn HEAD:\n%s", out)
	}
	for _, line := range strings.Split(out, "\n") {
		if strings.Contains(line, "K2-GONE") && (strings.Contains(line, "clean") || strings.Contains(line, "+0/")) {
			t.Fatalf("broken row reads clean or has ahead/behind: %s", line)
		}
	}

	js := runCLI(t, bin, scope, env, "", "status", "k2", "--json")
	var doc struct {
		Root struct {
			HeadOK *bool  `json:"head_ok"`
			Status string `json:"status"`
			Ahead  *int   `json:"ahead"`
		} `json:"root"`
		Packages []struct {
			HeadOK *bool `json:"head_ok"`
		} `json:"packages"`
	}
	if err := json.Unmarshal([]byte(js.stdout), &doc); err != nil {
		t.Fatalf("json: %v\n%s", err, js.stdout)
	}
	if doc.Root.HeadOK == nil || *doc.Root.HeadOK || doc.Root.Status != "broken" || doc.Root.Ahead != nil {
		t.Fatalf("root = %+v, want head_ok false, broken, no ahead", doc.Root)
	}
	if len(doc.Packages) != 1 || doc.Packages[0].HeadOK == nil || !*doc.Packages[0].HeadOK {
		t.Fatalf("package head_ok = %+v, want true", doc.Packages)
	}

	doc2 := runCLI(t, bin, scope, env, "", "doctor")
	if o := doc2.stdout + doc2.stderr; !strings.Contains(o, "HEAD does not resolve") || !strings.Contains(o, "symbolic-ref HEAD") {
		t.Fatalf("doctor does not list the unborn HEAD with what to check:\n%s", o)
	}
}

// gapsAdvanceOrigin pushes one commit to repo's origin/develop from another
// clone and fetches it, so the local develop is 1 commit behind origin/develop.
func gapsAdvanceOrigin(t *testing.T, repo string) {
	t.Helper()
	origin := strings.TrimSpace(runGit(t, repo, "remote", "get-url", "origin"))
	clone := filepath.Join(t.TempDir(), "clone")
	runGit(t, filepath.Dir(clone), "clone", "-q", "-b", "develop", origin, clone)
	runGit(t, clone, "-c", "user.email=a@b.c", "-c", "user.name=t", "commit", "-q", "--allow-empty", "-m", "newer")
	runGit(t, clone, "push", "-q", "origin", "develop")
	runGit(t, repo, "fetch", "-q", "origin")
}

// K4: a local base behind origin/<base> (local refs) is warned about in the
// plan with the two fixes; --sync-with-remote (which fixes it) does not warn.
func TestGapsK4StaleLocalBaseIsWarned(t *testing.T) {
	bin := buildCLI(t)
	home, scope := gapsScope(t)
	gapsAdvanceOrigin(t, filepath.Join(scope, "pkg"))
	env := testEnv(home)
	res := runCLI(t, bin, scope, env, "", "create", "k4", "--scope", scope, "--root-repo", "app", "--package", "pkg", "--dry-run")
	out := res.stdout + res.stderr
	if res.code != 0 {
		t.Fatalf("exit %d:\n%s", res.code, out)
	}
	for _, want := range []string{"pkg: local develop is 1 commit(s) behind origin/develop", "--sync-with-remote", "flutree sync k4 --ff-only"} {
		if !strings.Contains(out, want) {
			t.Fatalf("plan does not warn %q:\n%s", want, out)
		}
	}
	if strings.Contains(out, "app: local develop is") {
		t.Fatalf("an up-to-date repository is warned:\n%s", out)
	}
	res = runCLI(t, bin, scope, env, "", "create", "k4", "--scope", scope, "--root-repo", "app", "--package", "pkg", "--dry-run", "--sync-with-remote")
	if o := res.stdout + res.stderr; res.code != 0 || strings.Contains(o, "behind origin/develop") {
		t.Fatalf("--sync-with-remote: exit %d:\n%s", res.code, o)
	}
}

// K4: with create.base_source=origin each worktree starts from
// refs/remotes/origin/<base>, and the source repositories are never moved.
func TestGapsK4BaseSourceOriginStartsFromOrigin(t *testing.T) {
	bin := buildCLI(t)
	home, scope := gapsScope(t)
	pkg := filepath.Join(scope, "pkg")
	gapsAdvanceOrigin(t, pkg)
	env := testEnv(home)
	localBefore := strings.TrimSpace(runGit(t, pkg, "rev-parse", "refs/heads/develop"))
	originSHA := strings.TrimSpace(runGit(t, pkg, "rev-parse", "refs/remotes/origin/develop"))

	if r := runCLI(t, bin, scope, env, "", "config", "set", "create.base_source", "nope"); r.code != 2 {
		t.Fatalf("invalid value: exit %d:\n%s%s", r.code, r.stdout, r.stderr)
	}
	if r := runCLI(t, bin, scope, env, "", "config", "get", "create.base_source"); strings.TrimSpace(r.stdout) != "local" {
		t.Fatalf("default = %q, want local", r.stdout)
	}
	if r := runCLI(t, bin, scope, env, "", "config", "set", "create.base_source", "origin"); r.code != 0 {
		t.Fatalf("config set exit %d:\n%s%s", r.code, r.stdout, r.stderr)
	}
	plan := runCLI(t, bin, scope, env, "", "create", "k4o", "--scope", scope, "--root-repo", "app", "--package", "pkg", "--dry-run", "--json")
	if plan.code != 0 || !strings.Contains(plan.stdout, `"start_ref": "refs/remotes/origin/develop"`) || strings.Contains(plan.stdout+plan.stderr, "behind origin/develop") {
		t.Fatalf("plan exit %d:\n%s%s", plan.code, plan.stdout, plan.stderr)
	}
	res := runCLI(t, bin, scope, env, "", "create", "k4o", "--scope", scope, "--root-repo", "app", "--package", "pkg", "--non-interactive", "--yes")
	if res.code != 0 {
		t.Fatalf("create exit %d:\n%s%s", res.code, res.stdout, res.stderr)
	}
	wt := filepath.Join(home, "Documents", "worktrees", "k4o", "packages", "pkg")
	if head := strings.TrimSpace(runGit(t, wt, "rev-parse", "HEAD")); head != originSHA {
		t.Fatalf("package worktree starts at %s, want origin/develop %s", head, originSHA)
	}
	if after := strings.TrimSpace(runGit(t, pkg, "rev-parse", "refs/heads/develop")); after != localBefore {
		t.Fatalf("the source repository's develop moved: %s -> %s", localBefore, after)
	}
}

// K4 (review): create.base_source appears in config list and config show.
func TestGapsK4BaseSourceInEffectiveConfigViews(t *testing.T) {
	bin := buildCLI(t)
	home, scope := gapsScope(t)
	env := testEnv(home)
	if r := runCLI(t, bin, scope, env, "", "config", "set", "create.base_source", "origin"); r.code != 0 {
		t.Fatalf("config set exit %d:\n%s%s", r.code, r.stdout, r.stderr)
	}
	for _, args := range [][]string{{"config", "list", "--json"}, {"config", "show", "--json"}} {
		r := runCLI(t, bin, scope, env, "", args...)
		if r.code != 0 || !strings.Contains(r.stdout, "create.base_source") || !strings.Contains(r.stdout, `"origin"`) {
			t.Fatalf("%v exit %d:\n%s%s", args, r.code, r.stdout, r.stderr)
		}
	}
}

// K4 (review): with create.base_source=origin a reused branch needs no
// origin base: --from-existing --offline on a repository without origin/develop.
func TestGapsK4BaseSourceOriginSkipsReusedBranches(t *testing.T) {
	bin := buildCLI(t)
	home, scope := t.TempDir(), filepath.Join(t.TempDir(), "workspace")
	app := filepath.Join(scope, "app")
	gapsDevelopOnlyRepo(t, app, "app")
	runGit(t, app, "remote", "remove", "origin")
	runGit(t, app, "branch", "feature/existing")
	env := testEnv(home)
	if r := runCLI(t, bin, scope, env, "", "config", "set", "create.base_source", "origin"); r.code != 0 {
		t.Fatalf("config set exit %d:\n%s%s", r.code, r.stdout, r.stderr)
	}
	r := runCLI(t, bin, scope, env, "", "create", "k4r", "--scope", scope, "--root-repo", "app", "--no-package",
		"--from-existing", "--offline", "--branch", "feature/existing", "--base-branch", "develop", "--non-interactive", "--yes")
	if r.code != 0 {
		t.Fatalf("exit %d:\n%s%s", r.code, r.stdout, r.stderr)
	}
}
