package git

import (
	"errors"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/EndersonPro/flutree/internal/domain"
)

// collidingRepo builds a repository whose refs collide on a case-insensitive
// file system: refs/heads/feature/x and refs/remotes/origin/feature/x are
// packed, then refs/heads/Feature/x and refs/remotes/origin/Feature/x are
// written as loose refs (the folder of a packed ref is gone after the prune, so
// the loose ones are created without touching it). It runs on every platform:
// on macOS and Windows the two spellings share a folder name on disk, on Linux
// they do not, and flutree must give the same answer.
func collidingRepo(t *testing.T, localFeatureAtMain, remoteFeatureAtMain bool) (dir, mainSHA, otherSHA string) {
	t.Helper()
	dir = t.TempDir()
	gitT(t, dir, "init", "-q", "-b", "main")
	gitT(t, dir, "commit", "-q", "--allow-empty", "-m", "base")
	mainSHA = revParse(t, dir, "HEAD")
	gitT(t, dir, "commit", "-q", "--allow-empty", "-m", "work")
	otherSHA = revParse(t, dir, "HEAD")
	gitT(t, dir, "reset", "-q", "--hard", mainSHA)
	gitT(t, dir, "remote", "add", "origin", "https://example.invalid/none.git")

	gitT(t, dir, "update-ref", "refs/heads/feature/x", mainSHA)
	gitT(t, dir, "update-ref", "refs/remotes/origin/feature/x", mainSHA)
	gitT(t, dir, "pack-refs", "--all", "--prune")

	upper := mainSHA
	if !localFeatureAtMain {
		upper = otherSHA
	}
	gitT(t, dir, "update-ref", "refs/heads/Feature/x", upper)
	upperRemote := mainSHA
	if !remoteFeatureAtMain {
		upperRemote = otherSHA
	}
	gitT(t, dir, "update-ref", "refs/remotes/origin/Feature/x", upperRemote)
	return dir, mainSHA, otherSHA
}

func revParse(t *testing.T, dir, rev string) string {
	t.Helper()
	out, err := exec.Command("git", "-C", dir, "rev-parse", rev).Output()
	if err != nil {
		t.Fatal(err)
	}
	return strings.TrimSpace(string(out))
}

func TestInspectBranchCaseVariantsAtOneCommitResolveAsOneBranchEvenWhenRefsCollideOnDisk(t *testing.T) {
	dir, _, _ := collidingRepo(t, true, true)
	state, err := (&Gateway{}).InspectBranch(dir, "feature/x", true)
	if err != nil {
		t.Fatal(err)
	}
	if state.Name != "feature/x" || state.Remote != "feature/x" || state.Source != domain.BranchSourceBoth ||
		state.Resolution != domain.BranchResolutionSameCommit || strings.Join(state.CaseVariants, ",") != "Feature/x,feature/x" ||
		state.Ahead != 0 || state.Behind != 0 {
		t.Fatalf("state = %+v, want one branch feature/x resolved as same_commit with both spellings listed", state)
	}
}

func TestInspectBranchKeepsTheRemotesRealSpellingForTheUpstream(t *testing.T) {
	dir := t.TempDir()
	gitT(t, dir, "init", "-q", "-b", "main")
	gitT(t, dir, "commit", "-q", "--allow-empty", "-m", "base")
	sha := revParse(t, dir, "HEAD")
	gitT(t, dir, "remote", "add", "origin", "https://example.invalid/none.git")
	gitT(t, dir, "update-ref", "refs/heads/feature/x", sha)
	gitT(t, dir, "pack-refs", "--all", "--prune")
	gitT(t, dir, "update-ref", "refs/remotes/origin/Feature/x", sha)

	state, err := (&Gateway{}).InspectBranch(dir, "feature/x", true)
	if err != nil {
		t.Fatal(err)
	}
	if state.Name != "feature/x" || state.Remote != "Feature/x" || state.Source != domain.BranchSourceBoth || state.Resolution != domain.BranchResolutionSameCommit {
		t.Fatalf("state = %+v, want the local feature/x tracking the remote's Feature/x", state)
	}
	if err := (&Gateway{}).SetUpstream(dir, state.Name, state.Remote); err != nil {
		t.Fatal(err)
	}
	if got := strings.TrimSpace(readGit(t, dir, "rev-parse", "--abbrev-ref", "feature/x@{upstream}")); got != "origin/Feature/x" {
		t.Fatalf("upstream = %q, want origin/Feature/x", got)
	}
}

func readGit(t *testing.T, dir string, args ...string) string {
	t.Helper()
	out, err := exec.Command("git", append([]string{"-C", dir}, args...)...).Output()
	if err != nil {
		t.Fatalf("git %v: %v", args, err)
	}
	return string(out)
}

func TestInspectBranchCaseVariantsAtDifferentCommitsAreRefusedWithCountsEvenWhenRefsCollideOnDisk(t *testing.T) {
	dir, mainSHA, otherSHA := collidingRepo(t, false, false)
	_, err := (&Gateway{}).InspectBranch(dir, "feature/x", true)
	var flutreeErr *domain.AppError
	if !errors.As(err, &flutreeErr) {
		t.Fatalf("err = %v, want a flutree precondition error", err)
	}
	details, _ := flutreeErr.Details.(map[string]any)
	refs, _ := details["refs"].([]domain.CaseVariantRef)
	if len(refs) != 4 {
		t.Fatalf("details.refs = %+v, want the 2 local and 2 remote refs", details["refs"])
	}
	for _, ref := range refs {
		want := mainSHA
		if ref.Name == "Feature/x" {
			want = otherSHA
		}
		if ref.Commit != want || len(ref.Against) == 0 {
			t.Errorf("ref %+v: want commit %s and ahead/behind against the others", ref, want)
		}
		for _, c := range ref.Against {
			wantAhead, wantBehind := 0, 1
			if ref.Name == "Feature/x" {
				wantAhead, wantBehind = 1, 0
			}
			if c.Ahead != wantAhead || c.Behind != wantBehind {
				t.Errorf("ref %s against %s = ahead %d behind %d, want %d/%d", ref.Ref, c.Other, c.Ahead, c.Behind, wantAhead, wantBehind)
			}
		}
	}
	if !strings.Contains(flutreeErr.Hint, "--branch-for") || !strings.Contains(flutreeErr.Message, "differ only by case") {
		t.Errorf("message/hint = %q / %q", flutreeErr.Message, flutreeErr.Hint)
	}

	// Naming the exact ref resolves it: only that spelling is considered.
	state, err := (&Gateway{}).InspectBranchExact(dir, "Feature/x", true)
	if err != nil {
		t.Fatal(err)
	}
	if state.Name != "Feature/x" || state.Remote != "Feature/x" || state.Source != domain.BranchSourceBoth || state.Resolution != "" || len(state.CaseVariants) != 0 {
		t.Fatalf("exact state = %+v", state)
	}
}

func TestInspectBranchExactWithoutThatSpellingIsAnInputErrorListingTheSpellings(t *testing.T) {
	dir, _, _ := collidingRepo(t, true, true)
	_, err := (&Gateway{}).InspectBranchExact(dir, "FEATURE/x", true)
	var flutreeErr *domain.AppError
	if !errors.As(err, &flutreeErr) || flutreeErr.Category != domain.CategoryInput || !strings.Contains(flutreeErr.Hint, "Feature/x, feature/x") {
		t.Fatalf("err = %v", err)
	}
}

// caseInsensitiveRepo has a local feature/x and an origin-only Feature/x at
// another commit; core.ignorecase=true simulates a case-insensitive volume on
// any OS (git sets it on such volumes).
func caseInsensitiveRepo(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	gitT(t, dir, "init", "-q", "-b", "main")
	gitT(t, dir, "commit", "-q", "--allow-empty", "-m", "base")
	mainSHA := revParse(t, dir, "HEAD")
	gitT(t, dir, "commit", "-q", "--allow-empty", "-m", "work")
	otherSHA := revParse(t, dir, "HEAD")
	gitT(t, dir, "reset", "-q", "--hard", mainSHA)
	gitT(t, dir, "remote", "add", "origin", "https://example.invalid/none.git")
	gitT(t, dir, "update-ref", "refs/heads/feature/x", mainSHA)
	gitT(t, dir, "pack-refs", "--all", "--prune")
	gitT(t, dir, "update-ref", "refs/remotes/origin/Feature/x", otherSHA)
	gitT(t, dir, "config", "core.ignorecase", "true")
	return dir
}

func TestCaseInsensitiveReadsCoreIgnorecaseAndTreatsUnsetAsFalse(t *testing.T) {
	dir := t.TempDir()
	gitT(t, dir, "init", "-q", "-b", "main")
	_ = exec.Command("git", "-C", dir, "config", "--unset", "core.ignorecase").Run() // set by git on case-insensitive volumes only
	if (&Gateway{}).CaseInsensitive(dir) {
		t.Error("unset core.ignorecase must count as case-sensitive")
	}
	gitT(t, dir, "config", "core.ignorecase", "true")
	if !(&Gateway{}).CaseInsensitive(dir) {
		t.Error("core.ignorecase=true must count as case-insensitive")
	}
}

func TestInspectBranchExactRefusesAnOriginSpellingThatCollidesWithALocalBranchOnACaseInsensitiveRepo(t *testing.T) {
	dir := caseInsensitiveRepo(t)
	_, err := (&Gateway{}).InspectBranchExact(dir, "Feature/x", true)
	var flutreeErr *domain.AppError
	if !errors.As(err, &flutreeErr) || flutreeErr.Category != domain.CategoryPrecondition {
		t.Fatalf("err = %v, want a precondition refusal", err)
	}
	for _, want := range []string{"Feature/x", "feature/x", "cannot hold both spellings"} {
		if !strings.Contains(flutreeErr.Message, want) {
			t.Errorf("message %q must contain %q", flutreeErr.Message, want)
		}
	}
	if !strings.Contains(flutreeErr.Hint, "--branch-for "+dirBase(dir)+"=feature/x") || !strings.Contains(flutreeErr.Hint, "branch -m") {
		t.Errorf("hint = %q", flutreeErr.Hint)
	}
	// The local spelling is the workable way.
	state, err := (&Gateway{}).InspectBranchExact(dir, "feature/x", true)
	if err != nil || state.Name != "feature/x" || state.Source != domain.BranchSourceLocal {
		t.Fatalf("state = %+v, err = %v", state, err)
	}
}

func TestInspectBranchExactStillPicksTheOriginSpellingOnACaseSensitiveRepo(t *testing.T) {
	dir := caseInsensitiveRepo(t)
	gitT(t, dir, "config", "core.ignorecase", "false")
	state, err := (&Gateway{}).InspectBranchExact(dir, "Feature/x", true)
	if err != nil || state.Name != "Feature/x" || state.Source != domain.BranchSourceOrigin {
		t.Fatalf("state = %+v, err = %v", state, err)
	}
}

func TestCaseVariantsHintOnACaseInsensitiveRepoOnlyOffersTheLocalSpelling(t *testing.T) {
	dir := caseInsensitiveRepo(t)
	_, err := (&Gateway{}).InspectBranch(dir, "feature/x", true)
	var flutreeErr *domain.AppError
	if !errors.As(err, &flutreeErr) {
		t.Fatalf("err = %v", err)
	}
	if !strings.Contains(flutreeErr.Hint, "for example --branch-for "+dirBase(dir)+"=feature/x;") {
		t.Errorf("hint = %q, want the local spelling as the example", flutreeErr.Hint)
	}
	gitT(t, dir, "config", "core.ignorecase", "false")
	_, err = (&Gateway{}).InspectBranch(dir, "feature/x", true)
	if !errors.As(err, &flutreeErr) || !strings.Contains(flutreeErr.Hint, "for example --branch-for "+dirBase(dir)+"=Feature/x;") {
		t.Errorf("case-sensitive hint must stay as before: %v", err)
	}
}

func dirBase(dir string) string { return filepath.Base(dir) }
