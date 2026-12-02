//go:build !windows

package integration_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// J1 and J2 (2.5.x gaps): --dry-run never prompts, and the root base branch is
// detected like the package bases instead of defaulting to the literal main.

// gapsDevelopOnlyRepo makes a repository whose only branch is develop, with an
// origin whose HEAD points at develop.
func gapsDevelopOnlyRepo(t *testing.T, path, pkgName string) {
	t.Helper()
	initRepoWithPackageName(t, path, pkgName)
	gapsOnlyBranch(t, path, "develop")
	runGit(t, path, "push", "-u", "origin", "develop")
	// The bare origin's HEAD may name main (init.defaultBranch), and git
	// refuses to delete the current branch: point it at develop first.
	origin := strings.TrimSpace(runGit(t, path, "remote", "get-url", "origin"))
	runGit(t, path, "--git-dir", origin, "symbolic-ref", "HEAD", "refs/heads/develop")
	runGit(t, path, "push", "origin", "--delete", "main")
	runGit(t, path, "remote", "set-head", "origin", "develop")
	runGit(t, path, "update-ref", "-d", "refs/remotes/origin/main")
}

// gapsOnlyBranch checks out branch and deletes every other local branch (the
// host's init.defaultBranch may have left a master next to main).
func gapsOnlyBranch(t *testing.T, path, branch string) {
	t.Helper()
	runGit(t, path, "checkout", "-B", branch)
	for _, b := range strings.Fields(runGit(t, path, "for-each-ref", "--format=%(refname:short)", "refs/heads")) {
		if b != branch {
			runGit(t, path, "branch", "-D", b)
		}
	}
}

func gapsScope(t *testing.T) (home, scope string) {
	t.Helper()
	home, scope = t.TempDir(), filepath.Join(t.TempDir(), "workspace")
	gapsDevelopOnlyRepo(t, filepath.Join(scope, "app"), "app")
	gapsDevelopOnlyRepo(t, filepath.Join(scope, "pkg"), "pkg")
	return home, scope
}

// J1: --dry-run with stdin closed and no --package-base never prompts, in text
// and in JSON, and marks the detected bases.
func TestGapsJ1DryRunNeverPrompts(t *testing.T) {
	bin := buildCLI(t)
	home, scope := gapsScope(t)
	env := testEnv(home)
	args := []string{"create", "t", "--scope", scope, "--root-repo", "app", "--package", "pkg", "--dry-run"}

	text := runCLI(t, bin, scope, env, "", args...)
	out := text.stdout + text.stderr
	if text.code != 0 {
		t.Fatalf("text dry-run exit %d:\n%s", text.code, out)
	}
	if strings.Contains(out, "Base branch for package") || strings.Contains(out, "Prompt aborted") {
		t.Fatalf("dry-run prompted:\n%s", out)
	}
	if !strings.Contains(out, "develop (detected)") {
		t.Fatalf("plan does not mark the detected base:\n%s", out)
	}

	js := runCLI(t, bin, scope, env, "", append(args, "--json")...)
	if js.code != 0 {
		t.Fatalf("json dry-run exit %d:\n%s%s", js.code, js.stdout, js.stderr)
	}
	var doc struct {
		Root struct {
			BaseBranch string `json:"base_branch"`
			BaseSource string `json:"base_source"`
		} `json:"root"`
		Packages []struct {
			BaseBranch string `json:"base_branch"`
			BaseSource string `json:"base_source"`
		} `json:"packages"`
	}
	if err := json.Unmarshal([]byte(js.stdout), &doc); err != nil {
		t.Fatalf("json: %v\n%s", err, js.stdout)
	}
	if doc.Root.BaseBranch != "develop" || doc.Root.BaseSource != "origin_head" {
		t.Fatalf("root base = %+v, want develop from origin_head", doc.Root)
	}
	if len(doc.Packages) != 1 || doc.Packages[0].BaseBranch != "develop" || doc.Packages[0].BaseSource != "origin_head" {
		t.Fatalf("package bases = %+v, want develop from origin_head", doc.Packages)
	}
}

// J1: with nothing to detect, --dry-run exits 2 naming the missing flag.
func TestGapsJ1DryRunMissingValueNamesFlag(t *testing.T) {
	bin := buildCLI(t)
	home, scope := t.TempDir(), filepath.Join(t.TempDir(), "workspace")
	initRepoWithPackageName(t, filepath.Join(scope, "app"), "app")
	pkg := filepath.Join(scope, "pkg")
	initRepoWithPackageName(t, pkg, "pkg")
	// No origin/HEAD and no main, master or develop: nothing to detect.
	gapsOnlyBranch(t, pkg, "trunk-x")
	runGit(t, pkg, "remote", "remove", "origin")

	res := runCLI(t, bin, scope, testEnv(home), "", "create", "t", "--scope", scope, "--root-repo", "app", "--package", "pkg", "--dry-run", "--json")
	out := res.stdout + res.stderr
	if res.code != 2 {
		t.Fatalf("exit %d, want 2:\n%s", res.code, out)
	}
	if !strings.Contains(out, "--package-base") || strings.Contains(out, "Prompt aborted") {
		t.Fatalf("error does not name --package-base:\n%s", out)
	}
	if !strings.Contains(out, "trunk-x") {
		t.Fatalf("error does not list the existing branches:\n%s", out)
	}
}

// J2: a repository with only develop creates a workspace without --base-branch.
func TestGapsJ2RootBaseDetected(t *testing.T) {
	bin := buildCLI(t)
	home, scope := t.TempDir(), filepath.Join(t.TempDir(), "workspace")
	app := filepath.Join(scope, "app")
	gapsDevelopOnlyRepo(t, app, "app")
	// Local default only: no origin/HEAD either.
	runGit(t, app, "remote", "remove", "origin")

	res := runCLI(t, bin, scope, testEnv(home), "", "create", "j2", "--scope", scope, "--root-repo", "app", "--no-package", "--non-interactive", "--yes", "--json")
	if res.code != 0 {
		t.Fatalf("create exit %d:\n%s%s", res.code, res.stdout, res.stderr)
	}
	if !strings.Contains(res.stdout, `"develop"`) {
		t.Fatalf("result does not use develop:\n%s", res.stdout)
	}
	wt := filepath.Join(home, "Documents", "worktrees", "j2", "root", "app")
	if _, err := os.Stat(wt); err != nil {
		t.Fatalf("root worktree not created at %s: %v", wt, err)
	}
}

// J2: no detectable root base is refused at plan time, listing the branches,
// and an explicit --base-branch that does not exist is refused at plan time.
func TestGapsJ2RootBaseRefusedAtPlanTime(t *testing.T) {
	bin := buildCLI(t)
	home, scope := t.TempDir(), filepath.Join(t.TempDir(), "workspace")
	app := filepath.Join(scope, "app")
	initRepoWithPackageName(t, app, "app")
	gapsOnlyBranch(t, app, "trunk-x")
	runGit(t, app, "remote", "remove", "origin")

	res := runCLI(t, bin, scope, testEnv(home), "", "create", "j2", "--scope", scope, "--root-repo", "app", "--no-package", "--dry-run")
	out := res.stdout + res.stderr
	if res.code != 2 || !strings.Contains(out, "trunk-x") || !strings.Contains(out, "--base-branch") {
		t.Fatalf("exit %d, want 2 listing branches and naming --base-branch:\n%s", res.code, out)
	}

	res = runCLI(t, bin, scope, testEnv(home), "", "create", "j2", "--scope", scope, "--root-repo", "app", "--no-package", "--base-branch", "nope", "--dry-run")
	out = res.stdout + res.stderr
	if res.code != 2 || !strings.Contains(out, "'nope' does not exist") || strings.Contains(out, "fatal:") {
		t.Fatalf("exit %d, want plan-time refusal of nope:\n%s", res.code, out)
	}

	// The explicit flag keeps working.
	res = runCLI(t, bin, scope, testEnv(home), "", "create", "j2", "--scope", scope, "--root-repo", "app", "--no-package", "--base-branch", "trunk-x", "--dry-run", "--json")
	if res.code != 0 || !strings.Contains(res.stdout, `"base_source": "flag"`) {
		t.Fatalf("explicit base exit %d:\n%s%s", res.code, res.stdout, res.stderr)
	}
}
