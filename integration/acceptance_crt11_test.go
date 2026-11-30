//go:build !windows

package integration_test

// Acceptance case CRT-11: plain `create` with a branch that another worktree
// already has checked out names that worktree and creates nothing.

import (
	"path/filepath"
	"strings"
	"testing"
)

func TestACC_CRT11_BranchCheckedOutInAnotherWorktreeNamesItAndCreatesNothing(t *testing.T) {
	fx := newAccJonFixture(t, "root-app", "pkg-a")
	elsewhere := filepath.Join(t.TempDir(), "elsewhere")
	runGit(t, fx.repos["pkg-a"], "worktree", "add", "-b", "feature/y", elsewhere, "main")

	res := runE2E(t, fx.repos["root-app"], fx.env(), "create", "ticket", "--scope", fx.scope, "--root-repo", "root-app",
		"--branch", "feature/y", "--package", "pkg-a", "--package-base", "pkg-a=main", "--reuse-existing-branch",
		"--yes", "--non-interactive", "--json")
	// The branch exists only in pkg-a; root-app creates feature/y fresh. The
	// refusal comes before anything is made.
	res.requireCode(t, 1)
	if !strings.Contains(res.stderr, "already checked out in another worktree") || !strings.Contains(res.stderr, evalPath(t, elsewhere)) {
		t.Fatalf("the error must name the worktree %s:\n%s", elsewhere, res.stderr)
	}
	if exists(fx.container("ticket")) {
		t.Fatal("nothing may be created")
	}
	if got := accJonGit(t, fx.repos["root-app"], "branch", "--list", "feature/y"); got != "" {
		t.Errorf("root-app must not keep a branch from a refused create: %q", got)
	}
}
