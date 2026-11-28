package git

import (
	"errors"
	"os/exec"
	"testing"

	"github.com/EndersonPro/flutree/internal/domain"
)

func gitT(t *testing.T, dir string, args ...string) {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-C", dir, "-c", "user.name=t", "-c", "user.email=t@t", "-c", "commit.gpgsign=false"}, args...)...)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
}

func mergedRepo(t *testing.T, reflogs bool) string {
	t.Helper()
	dir := t.TempDir()
	gitT(t, dir, "init", "-q", "-b", "main")
	if !reflogs {
		gitT(t, dir, "config", "core.logAllRefUpdates", "false")
	}
	gitT(t, dir, "commit", "-q", "--allow-empty", "-m", "base")
	gitT(t, dir, "branch", "feature")
	gitT(t, dir, "checkout", "-q", "feature")
	gitT(t, dir, "commit", "-q", "--allow-empty", "-m", "work")
	gitT(t, dir, "checkout", "-q", "main")
	gitT(t, dir, "merge", "-q", "--ff-only", "feature")
	return dir
}

func TestBranchMergedIntoWithoutReflogIsUnknownNotUnmerged(t *testing.T) {
	dir := mergedRepo(t, false)
	merged, _, err := (&Gateway{}).BranchMergedInto(dir, "feature", "main")
	if merged || !errors.Is(err, domain.ErrMergeStateUnknown) {
		t.Fatalf("merged=%v err=%v; want unknown (ErrMergeStateUnknown), never a silent false", merged, err)
	}
}

func TestBranchMergedIntoWithReflogStillReportsMergedWork(t *testing.T) {
	dir := mergedRepo(t, true)
	merged, compared, err := (&Gateway{}).BranchMergedInto(dir, "feature", "main")
	if err != nil || !merged || compared != "main" {
		t.Fatalf("merged=%v compared=%q err=%v", merged, compared, err)
	}
}

func TestBranchMergedIntoNeverTouchedBranchIsNotMerged(t *testing.T) {
	dir := t.TempDir()
	gitT(t, dir, "init", "-q", "-b", "main")
	gitT(t, dir, "commit", "-q", "--allow-empty", "-m", "base")
	gitT(t, dir, "branch", "feature")
	merged, _, err := (&Gateway{}).BranchMergedInto(dir, "feature", "main")
	if err != nil || merged {
		t.Fatalf("merged=%v err=%v; a branch with no commits of its own is not merged work", merged, err)
	}
}

func TestParseWorktreesParsesMultipleEntries(t *testing.T) {
	input := "" +
		"worktree /tmp/repo\n" +
		"HEAD 1234567\n" +
		"branch refs/heads/main\n" +
		"\n" +
		"worktree /tmp/repo-wt\n" +
		"HEAD 89abcde\n" +
		"branch refs/heads/feature/demo\n" +
		"locked maintenance\n" +
		"\n"

	entries := parseWorktrees(input)
	if len(entries) != 2 {
		t.Fatalf("expected 2 entries, got %d", len(entries))
	}
	if entries[0].Path != "/tmp/repo" || entries[0].Branch != "main" {
		t.Fatalf("unexpected first entry: %+v", entries[0])
	}
	if entries[1].Path != "/tmp/repo-wt" || entries[1].Branch != "feature/demo" {
		t.Fatalf("unexpected second entry: %+v", entries[1])
	}
	if !entries[1].IsLocked || entries[1].PruneReason != "maintenance" {
		t.Fatalf("expected locked maintenance, got %+v", entries[1])
	}
}

func TestRemoteBranchExistsReturnsFalseForEmptyBranch(t *testing.T) {
	g := &Gateway{}
	exists, err := g.RemoteBranchExists("/tmp", "")
	if err == nil {
		t.Fatalf("expected error for empty branch")
	}
	if exists {
		t.Fatalf("expected false for empty branch")
	}
}
