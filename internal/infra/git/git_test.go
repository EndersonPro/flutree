package git

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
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

// linkedRepo is a repository with a local bare origin that has main pushed.
func linkedRepo(t *testing.T) (repo, origin string) {
	t.Helper()
	repo, origin = t.TempDir(), t.TempDir()
	gitT(t, origin, "init", "-q", "--bare")
	gitT(t, repo, "init", "-q", "-b", "main")
	gitT(t, repo, "commit", "-q", "--allow-empty", "-m", "base")
	gitT(t, repo, "remote", "add", "origin", origin)
	gitT(t, repo, "push", "-q", "origin", "main")
	return repo, origin
}

func TestRemoteHeadExistsAsksOriginWithoutFetching(t *testing.T) {
	repo, origin := linkedRepo(t)
	gitT(t, repo, "branch", "Feature/ABC-1/x")
	gitT(t, repo, "push", "-q", "origin", "Feature/ABC-1/x")
	// The push recorded a remote-tracking ref; drop it so a fetch would show.
	gitT(t, repo, "update-ref", "-d", "refs/remotes/origin/Feature/ABC-1/x")
	g := &Gateway{}

	if ok, err := g.RemoteHeadExists(repo, "Feature/ABC-1/x"); err != nil || !ok {
		t.Fatalf("pushed branch: ok=%v err=%v", ok, err)
	}
	// The spelling is exact: a different case is another branch.
	if ok, err := g.RemoteHeadExists(repo, "feature/abc-1/x"); err != nil || ok {
		t.Fatalf("different case must not match: ok=%v err=%v", ok, err)
	}
	if ok, err := g.RemoteHeadExists(repo, "never-pushed"); err != nil || ok {
		t.Fatalf("unpushed branch: ok=%v err=%v", ok, err)
	}
	if out, err := exec.Command("git", "-C", repo, "rev-parse", "--verify", "--quiet", "refs/remotes/origin/Feature/ABC-1/x").CombinedOutput(); err == nil {
		t.Fatalf("RemoteHeadExists must not fetch, but the remote-tracking ref appeared: %s", out)
	}

	gitT(t, repo, "remote", "set-url", "origin", origin+"-gone")
	if _, err := g.RemoteHeadExists(repo, "main"); !errors.Is(err, domain.ErrFetchFailed) {
		t.Fatalf("an unreachable origin must be a typed fetch error, got %v", err)
	}
}

func TestRemoteHeadExistsAndOriginURLWithoutOrigin(t *testing.T) {
	dir := t.TempDir()
	gitT(t, dir, "init", "-q", "-b", "main")
	g := &Gateway{}
	if _, err := g.RemoteHeadExists(dir, "main"); err == nil {
		t.Error("a repository without origin cannot be checked")
	}
	if _, err := g.OriginURL(dir); err == nil {
		t.Error("OriginURL needs an origin remote")
	}
}

func TestOriginURLAndTracksFile(t *testing.T) {
	repo, origin := linkedRepo(t)
	g := &Gateway{}
	if got, err := g.OriginURL(repo); err != nil || got != origin {
		t.Fatalf("OriginURL = %q, %v; want %q", got, err, origin)
	}
	if tracked, err := g.TracksFile(repo, "pubspec.lock"); err != nil || tracked {
		t.Fatalf("untracked lock: %v, %v", tracked, err)
	}
	if err := os.WriteFile(filepath.Join(repo, "pubspec.lock"), []byte("packages: {}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	gitT(t, repo, "add", "pubspec.lock")
	if tracked, err := g.TracksFile(repo, "pubspec.lock"); err != nil || !tracked {
		t.Fatalf("tracked lock: %v, %v", tracked, err)
	}
}

// writeAndCommit adds file with content and commits it in dir.
func writeAndCommit(t *testing.T, dir, file, content, message string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, file), []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	gitT(t, dir, "add", file)
	gitT(t, dir, "commit", "-q", "-m", message)
}

// squashRepo has main with a squash commit of feature (two commits) and, when
// extra is true, one more commit on feature that main does not have.
func squashRepo(t *testing.T, extra bool) string {
	t.Helper()
	dir := t.TempDir()
	gitT(t, dir, "init", "-q", "-b", "main")
	writeAndCommit(t, dir, "base.txt", "base\n", "base")
	gitT(t, dir, "checkout", "-q", "-b", "feature")
	writeAndCommit(t, dir, "a.txt", "a\n", "a")
	writeAndCommit(t, dir, "b.txt", "b\n", "b")
	gitT(t, dir, "checkout", "-q", "main")
	gitT(t, dir, "merge", "-q", "--squash", "feature")
	gitT(t, dir, "commit", "-q", "-m", "squash feature")
	if extra {
		gitT(t, dir, "checkout", "-q", "feature")
		writeAndCommit(t, dir, "c.txt", "c\n", "after the squash")
		gitT(t, dir, "checkout", "-q", "main")
	}
	return dir
}

func TestSquashMergedIntoDetectsContentAlreadyInTheBase(t *testing.T) {
	g := &Gateway{}
	merged, err := g.SquashMergedInto(squashRepo(t, false), "feature", "main")
	if err != nil || !merged {
		t.Fatalf("squash-merged branch: merged=%v err=%v", merged, err)
	}
	// The branch is not an ancestor, so the plain check still says unmerged.
	if plain, _, _ := g.BranchMergedInto(squashRepo(t, false), "feature", "main"); plain {
		t.Fatal("setup: a squash merge leaves the branch out of the base history")
	}
}

func TestSquashMergedIntoKeepsUnmergedWorkAndEmptyBranchesUnmerged(t *testing.T) {
	g := &Gateway{}
	if merged, err := g.SquashMergedInto(squashRepo(t, true), "feature", "main"); err != nil || merged {
		t.Fatalf("work after the squash: merged=%v err=%v", merged, err)
	}
	dir := t.TempDir()
	gitT(t, dir, "init", "-q", "-b", "main")
	writeAndCommit(t, dir, "base.txt", "base\n", "base")
	gitT(t, dir, "branch", "untouched")
	if merged, err := g.SquashMergedInto(dir, "untouched", "main"); err != nil || merged {
		t.Fatalf("a branch without commits of its own is never squash-merged: merged=%v err=%v", merged, err)
	}
	if _, err := g.SquashMergedInto(dir, "missing", "main"); err == nil {
		t.Fatal("an unknown branch is an error, never a guess")
	}
	// Conflicting content is not in the base.
	gitT(t, dir, "checkout", "-q", "-b", "clash")
	writeAndCommit(t, dir, "base.txt", "clash\n", "clash")
	gitT(t, dir, "checkout", "-q", "main")
	writeAndCommit(t, dir, "base.txt", "other\n", "other")
	if merged, err := g.SquashMergedInto(dir, "clash", "main"); err != nil || merged {
		t.Fatalf("a conflicting branch: merged=%v err=%v", merged, err)
	}
}

func TestClosestBasePicksTheNearestCandidate(t *testing.T) {
	dir := t.TempDir()
	gitT(t, dir, "init", "-q", "-b", "main")
	writeAndCommit(t, dir, "base.txt", "base\n", "base")
	gitT(t, dir, "checkout", "-q", "-b", "develop")
	writeAndCommit(t, dir, "d1.txt", "d\n", "develop 1")
	writeAndCommit(t, dir, "d2.txt", "d\n", "develop 2")
	gitT(t, dir, "checkout", "-q", "-b", "feature")
	writeAndCommit(t, dir, "f.txt", "f\n", "feature")

	g := &Gateway{}
	got, ok := g.ClosestBase(dir, "feature", []string{"develop", "main", "master"})
	if !ok || got != "develop" {
		t.Fatalf("closest = %q, %v; develop is one commit away, main three", got, ok)
	}
	if got, ok := g.ClosestBase(dir, "feature", []string{"master", "trunk"}); ok {
		t.Fatalf("no candidate resolves, got %q", got)
	}
	if _, ok := g.ClosestBase(dir, "missing", []string{"main"}); ok {
		t.Fatal("an unknown branch has no closest base")
	}
}

func TestOriginDefaultBranchAndBranchGoneFromOrigin(t *testing.T) {
	dir := t.TempDir()
	origin := filepath.Join(t.TempDir(), "origin.git")
	gitT(t, dir, "init", "-q", "-b", "main")
	writeAndCommit(t, dir, "base.txt", "base\n", "base")
	gitT(t, dir, "init", "-q", "--bare", origin)
	gitT(t, dir, "remote", "add", "origin", origin)
	gitT(t, dir, "push", "-q", "-u", "origin", "main")

	g := &Gateway{}
	if name, ok := g.OriginDefaultBranch(dir); ok {
		t.Fatalf("origin/HEAD is not set yet, got %q", name)
	}
	gitT(t, dir, "remote", "set-head", "origin", "main")
	if name, ok := g.OriginDefaultBranch(dir); !ok || name != "main" {
		t.Fatalf("origin default = %q, %v", name, ok)
	}

	gitT(t, dir, "checkout", "-q", "-b", "feature")
	writeAndCommit(t, dir, "f.txt", "f\n", "feature")
	if g.BranchGoneFromOrigin(dir, "feature") {
		t.Fatal("a branch that never tracked origin is not 'gone'")
	}
	gitT(t, dir, "push", "-q", "-u", "origin", "feature")
	if g.BranchGoneFromOrigin(dir, "feature") {
		t.Fatal("still on origin")
	}
	gitT(t, dir, "push", "-q", "origin", "--delete", "feature")
	gitT(t, dir, "fetch", "-q", "--prune", "origin")
	if !g.BranchGoneFromOrigin(dir, "feature") {
		t.Fatal("deleted on origin after tracking it")
	}
}

func TestBranchPRMergedDegradesWhenThereIsNoForgeCLI(t *testing.T) {
	t.Setenv("PATH", t.TempDir()) // no gh
	if merged, known := (&Gateway{}).BranchPRMerged(t.TempDir(), "feature"); merged || known {
		t.Fatalf("without gh the answer is unknown: merged=%v known=%v", merged, known)
	}
}

func TestPruneWorktreesDropsMetadataOfGoneFolders(t *testing.T) {
	dir := t.TempDir()
	gitT(t, dir, "init", "-q", "-b", "main")
	writeAndCommit(t, dir, "base.txt", "base\n", "base")
	wt := filepath.Join(t.TempDir(), "wt")
	gitT(t, dir, "worktree", "add", "-q", "-b", "gone", wt)
	if err := os.RemoveAll(wt); err != nil {
		t.Fatal(err)
	}
	if err := (&Gateway{}).PruneWorktrees(dir); err != nil {
		t.Fatal(err)
	}
	entries, err := (&Gateway{}).ListWorktrees(dir)
	if err != nil || len(entries) != 1 {
		t.Fatalf("only the main worktree must remain: %v %v", entries, err)
	}
}

func TestMergedPRCoversTipRequiresTheCurrentTip(t *testing.T) {
	out := []byte(`[{"number":7,"headRefOid":"aaa111"},{"number":9,"headRefOid":"bbb222"}]`)
	if merged, ok := mergedPRCoversTip(out, "bbb222"); !ok || !merged {
		t.Fatalf("a merged PR whose head is the tip: merged=%v ok=%v", merged, ok)
	}
	// Commits made after the PR merged: the PR no longer covers the branch.
	if merged, ok := mergedPRCoversTip(out, "ccc333"); !ok || merged {
		t.Fatalf("follow-up work after a merged PR must stay unmerged: merged=%v ok=%v", merged, ok)
	}
	if merged, ok := mergedPRCoversTip([]byte(`[]`), "ccc333"); !ok || merged {
		t.Fatalf("no merged PR: merged=%v ok=%v", merged, ok)
	}
	if _, ok := mergedPRCoversTip([]byte(`not json`), "ccc333"); ok {
		t.Fatal("unparseable output is no evidence")
	}
}

func TestClosestBasesReportsTiesAndIgnoresCandidatesOnTheSameCommit(t *testing.T) {
	dir := t.TempDir()
	gitT(t, dir, "init", "-q", "-b", "main")
	writeAndCommit(t, dir, "base.txt", "base\n", "base")
	gitT(t, dir, "branch", "master")
	gitT(t, dir, "checkout", "-q", "-b", "develop")
	writeAndCommit(t, dir, "d.txt", "d\n", "develop only")
	gitT(t, dir, "checkout", "-q", "main")
	gitT(t, dir, "checkout", "-q", "-b", "feature")
	writeAndCommit(t, dir, "f.txt", "f\n", "feature")
	gitT(t, dir, "checkout", "-q", "main")
	writeAndCommit(t, dir, "m.txt", "m\n", "main only")

	g := &Gateway{}
	// develop (1+1) and main (1+1) tie; master sits on the old commit (0+1) and wins alone.
	if got, ok := g.ClosestBases(dir, "feature", []string{"develop", "main"}); !ok || len(got) != 2 || got[0] != "develop" || got[1] != "main" {
		t.Fatalf("ClosestBases = %v, %v; develop and main are equally far", got, ok)
	}
	if got, ok := g.ClosestBases(dir, "feature", []string{"develop", "main", "master"}); !ok || len(got) != 1 || got[0] != "master" {
		t.Fatalf("ClosestBases = %v, %v; master is the closest alone", got, ok)
	}
	if got, _ := g.ClosestBase(dir, "feature", []string{"develop", "main"}); got != "develop" {
		t.Errorf("ClosestBase keeps returning the first of a tie, got %q", got)
	}
	// Two candidates on the same commit are one base, not a tie.
	gitT(t, dir, "branch", "trunk", "main")
	if got, _ := g.ClosestBases(dir, "feature", []string{"main", "trunk"}); len(got) != 1 || got[0] != "main" {
		t.Errorf("same-commit candidates are one base, got %v", got)
	}
}

// --- repositories whose packages live in subfolders -------------------------------

func writeFileT(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestDiscoverListsThePackagesOneLevelBelowARepositoryWithoutARootPubspec(t *testing.T) {
	scope := t.TempDir()
	// An ordinary repository: its root package, and its nested example, count once.
	writeFileT(t, filepath.Join(scope, "app", ".git", "HEAD"), "ref\n")
	writeFileT(t, filepath.Join(scope, "app", "pubspec.yaml"), "name: app\n")
	writeFileT(t, filepath.Join(scope, "app", "example", "pubspec.yaml"), "name: app_example\n")
	// A hub: no pubspec.yaml at the root.
	hub := filepath.Join(scope, "hub")
	writeFileT(t, filepath.Join(hub, ".git", "HEAD"), "ref\n")
	writeFileT(t, filepath.Join(hub, "pkg_b", "pubspec.yaml"), "name: pkg_b\n")
	writeFileT(t, filepath.Join(hub, "pkg_a", "pubspec.yaml"), "name: pkg_a\n")
	writeFileT(t, filepath.Join(hub, "notes", "README.md"), "no package\n")
	writeFileT(t, filepath.Join(hub, ".dart_tool", "pubspec.yaml"), "name: hidden\n")
	writeFileT(t, filepath.Join(hub, "build", "pubspec.yaml"), "name: built\n")
	writeFileT(t, filepath.Join(hub, "deep", "deeper", "pubspec.yaml"), "name: too_deep\n")

	repos, err := (&Gateway{}).DiscoverFlutterRepos(scope)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, r := range repos {
		got = append(got, r.Name+"|"+r.PackageName+"|"+r.Subpath)
	}
	want := []string{"app|app|", "hub|pkg_a|pkg_a", "hub|pkg_b|pkg_b"}
	if len(got) != len(want) || got[0] != want[0] || got[1] != want[1] || got[2] != want[2] {
		t.Fatalf("discovered = %v, want %v", got, want)
	}
	if repos[1].Selector() != "hub:pkg_a" || repos[1].RepoRoot != hub {
		t.Fatalf("selector/root = %q, %q", repos[1].Selector(), repos[1].RepoRoot)
	}
}

func TestDiscoverWithNothingFlutterMentionsTheSubpathForm(t *testing.T) {
	scope := t.TempDir()
	writeFileT(t, filepath.Join(scope, "docs", ".git", "HEAD"), "ref\n")
	writeFileT(t, filepath.Join(scope, "docs", "README.md"), "x\n")
	_, err := (&Gateway{}).DiscoverFlutterRepos(scope)
	var appErr *domain.AppError
	if !errors.As(err, &appErr) || appErr.Category != domain.CategoryPrecondition || !strings.Contains(appErr.Hint, "<repo>:<subpath>") {
		t.Fatalf("hint must mention <repo>:<subpath>: %v", err)
	}
}

func TestInspectRepoPackageAndDetectRepoPackages(t *testing.T) {
	root := t.TempDir()
	writeFileT(t, filepath.Join(root, ".git", "HEAD"), "ref\n")
	writeFileT(t, filepath.Join(root, "pkg_a", "pubspec.yaml"), "name: pkg_a\n")
	writeFileT(t, filepath.Join(root, "libs", "deep", "pubspec.yaml"), "name: deep\n")
	g := &Gateway{}

	if repo, ok, _ := g.InspectRepoPackage(root, "pkg_a"); !ok || repo.PackageName != "pkg_a" || repo.Subpath != "pkg_a" || repo.RepoRoot != root {
		t.Fatalf("pkg_a = %+v, %v", repo, ok)
	}
	// Naming a deeper package explicitly is allowed; detection only goes one level.
	if repo, ok, _ := g.InspectRepoPackage(root, "libs/deep"); !ok || repo.Subpath != "libs/deep" {
		t.Fatalf("libs/deep = %+v, %v", repo, ok)
	}
	for _, bad := range []string{"", ".", "..", "../x", "missing"} {
		if _, ok, _ := g.InspectRepoPackage(root, bad); ok {
			t.Errorf("subpath %q must not be a package", bad)
		}
	}
	found, _ := g.DetectRepoPackages(root)
	if len(found) != 1 || found[0].Subpath != "pkg_a" {
		t.Fatalf("detected = %+v", found)
	}
	writeFileT(t, filepath.Join(root, "pubspec.yaml"), "name: root_pkg\n")
	if found, _ := g.DetectRepoPackages(root); len(found) != 0 {
		t.Fatalf("a repository with a root pubspec.yaml has no packages to detect: %+v", found)
	}
	if _, ok, _ := g.InspectRepoPackage(t.TempDir(), "pkg_a"); ok {
		t.Fatal("a folder that is not a git repository has no packages")
	}
}
