package git

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func pushGit(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@e.x", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@e.x")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return string(out)
}

func TestPushBranchPushesWithUpstreamAndNeverForces(t *testing.T) {
	origin := filepath.Join(t.TempDir(), "origin.git")
	pushGit(t, filepath.Dir(origin), "init", "--bare", "-q", origin)
	repo := t.TempDir()
	pushGit(t, repo, "init", "-q", "-b", "main")
	if err := os.WriteFile(filepath.Join(repo, "a"), []byte("a"), 0o644); err != nil {
		t.Fatal(err)
	}
	pushGit(t, repo, "add", "a")
	pushGit(t, repo, "commit", "-q", "-m", "a")
	pushGit(t, repo, "remote", "add", "origin", origin)
	pushGit(t, repo, "checkout", "-q", "-b", "feature/x")

	g := &Gateway{}
	if tracked, known, err := g.OriginBranchTracked(repo, "feature/x"); err != nil || tracked || known {
		t.Fatalf("no origin ref at all: tracked=%v known=%v err=%v", tracked, known, err)
	}
	if g.UpstreamIsOrigin(repo, "feature/x") {
		t.Fatal("a new branch does not track origin yet")
	}
	if _, err := g.PushBranch(repo, "feature/x", true); err != nil {
		t.Fatal(err)
	}
	if !g.UpstreamIsOrigin(repo, "feature/x") {
		t.Fatal("push -u must set the upstream to origin/feature/x")
	}
	if tracked, known, err := g.OriginBranchTracked(repo, "feature/x"); err != nil || !tracked || !known {
		t.Fatalf("after the push: tracked=%v known=%v err=%v", tracked, known, err)
	}

	// Rewrite history locally: the push must be rejected, never forced.
	pushGit(t, repo, "commit", "-q", "--amend", "-m", "rewritten")
	out, err := g.PushBranch(repo, "feature/x", false)
	if err == nil || !strings.Contains(strings.ToLower(out), "rejected") {
		t.Fatalf("a non-fast-forward push must be rejected, got err=%v\n%s", err, out)
	}
}
