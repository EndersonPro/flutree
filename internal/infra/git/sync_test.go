package git

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/EndersonPro/flutree/internal/domain"
)

func gitOut(t *testing.T, dir string, args ...string) string {
	t.Helper()
	gitT(t, dir, args...)
	out, err := (&Gateway{}).run(dir, args...)
	if err != nil {
		t.Fatal(err)
	}
	return strings.TrimSpace(out)
}

// syncFixture is a clone of a bare origin with a feature branch checked out.
func syncFixture(t *testing.T) (origin, work string) {
	t.Helper()
	// The gateway's own merge and rebase create commits: give git an identity
	// so the test never depends on the developer's global configuration.
	for _, kv := range [][2]string{
		{"GIT_AUTHOR_NAME", "t"}, {"GIT_AUTHOR_EMAIL", "t@e.x"},
		{"GIT_COMMITTER_NAME", "t"}, {"GIT_COMMITTER_EMAIL", "t@e.x"},
	} {
		t.Setenv(kv[0], kv[1])
	}
	root := t.TempDir()
	origin = filepath.Join(root, "origin.git")
	gitT(t, root, "init", "-q", "--bare", "-b", "main", origin)
	seed := filepath.Join(root, "seed")
	gitT(t, root, "clone", "-q", origin, seed)
	gitT(t, seed, "checkout", "-q", "-b", "main")
	if err := os.WriteFile(filepath.Join(seed, "f.txt"), []byte("base\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	gitT(t, seed, "add", "-A")
	gitT(t, seed, "commit", "-q", "-m", "base")
	gitT(t, seed, "push", "-q", "origin", "main")
	work = filepath.Join(root, "work")
	gitT(t, root, "clone", "-q", "-b", "main", origin, work)
	gitT(t, work, "checkout", "-q", "-b", "feature")
	t.Cleanup(func() {})
	// advance origin from the seed clone
	if err := os.WriteFile(filepath.Join(seed, "f.txt"), []byte("theirs\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	gitT(t, seed, "commit", "-q", "-am", "theirs")
	gitT(t, seed, "push", "-q", "origin", "main")
	return origin, work
}

func TestFetchOriginBaseUpdatesOnlyTheRemoteTrackingRef(t *testing.T) {
	_, work := syncFixture(t)
	g := &Gateway{}
	localMain := gitOut(t, work, "rev-parse", "main")
	if err := g.FetchOriginBase(work, "main"); err != nil {
		t.Fatal(err)
	}
	if got := gitOut(t, work, "rev-parse", "main"); got != localMain {
		t.Errorf("local main moved: %s -> %s", localMain, got)
	}
	ahead, behind, err := g.AheadBehindOrigin(work, "main")
	if err != nil || ahead != 0 || behind != 1 {
		t.Fatalf("ahead=%d behind=%d err=%v", ahead, behind, err)
	}
	if err := g.FetchOriginBase(work, "nope"); err != domain.ErrOriginBaseMissing {
		t.Errorf("a missing base is ErrOriginBaseMissing, got %v", err)
	}
}

func TestSyncUpdateAbortsAConflictAndVerifiesTheWorktree(t *testing.T) {
	_, work := syncFixture(t)
	g := &Gateway{}
	if err := os.WriteFile(filepath.Join(work, "f.txt"), []byte("mine\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	gitT(t, work, "commit", "-q", "-am", "mine")
	head := gitOut(t, work, "rev-parse", "HEAD")
	if err := g.FetchOriginBase(work, "main"); err != nil {
		t.Fatal(err)
	}
	predicted, err := g.PredictSyncConflicts(work, "main")
	if err != nil || len(predicted) != 1 || predicted[0] != "f.txt" {
		t.Fatalf("predicted = %v, %v", predicted, err)
	}
	for _, action := range []string{domain.SyncActionMerge, domain.SyncActionRebase} {
		files, err := g.SyncUpdate(work, "main", action)
		if err != nil || len(files) != 1 || files[0] != "f.txt" {
			t.Fatalf("%s: conflicts = %v, err = %v", action, files, err)
		}
		state, _ := g.SyncWorktreeState(work)
		if state.Operation != "" || state.Branch != "feature" || gitOut(t, work, "rev-parse", "HEAD") != head {
			t.Fatalf("%s left the worktree changed: %+v", action, state)
		}
		if dirty, _ := g.IsDirty(work); dirty {
			t.Fatalf("%s left the worktree dirty", action)
		}
	}
}

func TestSyncUpdateFastForwardAndChangedFiles(t *testing.T) {
	_, work := syncFixture(t)
	g := &Gateway{}
	if err := g.FetchOriginBase(work, "main"); err != nil {
		t.Fatal(err)
	}
	upstream, err := g.UpstreamChangedFiles(work, "main")
	if err != nil || len(upstream) != 1 || upstream[0] != "f.txt" {
		t.Fatalf("upstream = %v, %v", upstream, err)
	}
	before, _ := g.HeadSHA(work)
	if files, err := g.SyncUpdate(work, "main", domain.SyncActionFastForward); err != nil || len(files) != 0 {
		t.Fatalf("ff: %v %v", files, err)
	}
	after, _ := g.HeadSHA(work)
	changed, err := g.ChangedFiles(work, before, after)
	if err != nil || len(changed) != 1 || changed[0] != "f.txt" {
		t.Fatalf("changed = %v, %v", changed, err)
	}
}
