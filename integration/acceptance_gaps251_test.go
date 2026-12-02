//go:build !windows

package integration_test

import (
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
